package test

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/types/known/fieldmaskpb"

	v1pb "github.com/usememos/memos/proto/gen/api/v1"
	storepb "github.com/usememos/memos/proto/gen/store"
	"github.com/usememos/memos/server/auth"
	"github.com/usememos/memos/store"
)

func TestPasswordChangeRevokesOtherSessions(t *testing.T) {
	ts := newIntegrationService(t)
	ctx := t.Context()
	owner, err := ts.CreateRegularUser(ctx, "owner")
	require.NoError(t, err)
	admin, err := ts.CreateHostUser(ctx, "admin")
	require.NoError(t, err)
	actor := ts.CreateUserContext(ctx, owner.ID)
	authenticator := auth.NewAuthenticator(ts.Store, ts.Secret)
	token, _, err := auth.GenerateAccessTokenV2(owner.ID, owner.Username, string(owner.Role), string(owner.RowStatus), owner.PasswordHash, []byte(ts.Secret))
	require.NoError(t, err)
	_, err = authenticator.AuthenticateByAccessTokenV2(ctx, token)
	require.NoError(t, err)
	refresh := func(id string) string {
		t.Helper()
		require.NoError(t, ts.Store.AddUserRefreshToken(ctx, owner.ID, &storepb.RefreshTokensUserSetting_RefreshToken{TokenId: id}))
		signed, _, err := auth.GenerateRefreshToken(owner.ID, id, []byte(ts.Secret))
		require.NoError(t, err)
		return signed
	}
	current, other := refresh("active"), refresh("other")
	change := func(as context.Context, pass string) {
		t.Helper()
		_, err := ts.Service.UpdateUser(as, &v1pb.UpdateUserRequest{
			User:       &v1pb.User{Name: fmt.Sprintf("users/%d", owner.ID), Password: pass},
			UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"password"}},
		})
		require.NoError(t, err)
	}
	change(metadata.NewIncomingContext(actor, metadata.Pairs("cookie", auth.RefreshTokenCookieName+"="+current)), "new user password")
	_, err = authenticator.AuthenticateByAccessTokenV2(ctx, token)
	require.Error(t, err)
	_, _, err = authenticator.AuthenticateByRefreshToken(ctx, current)
	require.NoError(t, err)
	_, _, err = authenticator.AuthenticateByRefreshToken(ctx, other)
	require.ErrorIs(t, err, auth.ErrInvalidSession)
	change(ts.CreateUserContext(ctx, admin.ID), "admin reset")
	_, _, err = authenticator.AuthenticateByRefreshToken(ctx, current)
	require.ErrorIs(t, err, auth.ErrInvalidSession)
}

func TestRedactionAndSecretRetention(t *testing.T) {
	ts := newIntegrationService(t)
	admin, err := ts.CreateHostUser(t.Context(), "owner")
	require.NoError(t, err)
	ctx := ts.CreateUserContext(t.Context(), admin.ID)
	member, err := ts.CreateRegularUser(ctx, "member")
	require.NoError(t, err)
	name := fmt.Sprintf("users/%d", member.ID)
	for _, test := range []struct {
		ctx   context.Context
		email string
	}{
		{t.Context(), ""}, {ctx, member.Email}, {ts.CreateUserContext(ctx, member.ID), member.Email},
	} {
		user, err := ts.Service.GetUser(test.ctx, &v1pb.GetUserRequest{Name: name})
		require.NoError(t, err)
		require.Equal(t, test.email, user.Email)
	}
	profile, err := ts.Service.GetInstanceProfile(t.Context(), &v1pb.GetInstanceProfileRequest{})
	require.NoError(t, err)
	require.Empty(t, profile.Admin.Email)
	update := func(setting *v1pb.InstanceSetting) *v1pb.InstanceSetting {
		t.Helper()
		res, err := ts.Service.UpdateInstanceSetting(ctx, &v1pb.UpdateInstanceSettingRequest{Setting: setting})
		require.NoError(t, err)
		require.NotContains(t, protojson.Format(res), "do-not-return")
		return res
	}
	setting := update(&v1pb.InstanceSetting{Name: "instance/settings/MEMO_RELATED", Value: &v1pb.InstanceSetting_MemoRelatedSetting_{
		MemoRelatedSetting: &v1pb.InstanceSetting_MemoRelatedSetting{MapSetting: &v1pb.InstanceSetting_MemoRelatedSetting_MapSetting{
			Provider: v1pb.InstanceSetting_MemoRelatedSetting_MapSetting_AMAP, AmapApiKey: "do-not-return-key", AmapSecurityKey: "do-not-return-signature",
		}},
	}})
	require.True(t, setting.GetMemoRelatedSetting().MapSetting.HasAmapApiKey)
	fromPublic, err := ts.Service.GetInstanceSetting(t.Context(), &v1pb.GetInstanceSettingRequest{Name: setting.Name})
	require.NoError(t, err)
	require.NotContains(t, protojson.Format(fromPublic), "do-not-return")
	update(setting)
	stored, err := ts.Store.GetInstanceMemoRelatedSetting(ctx)
	require.NoError(t, err)
	require.Equal(t, "do-not-return-key", stored.MapSetting.AmapApiKey)
	require.Equal(t, "do-not-return-signature", stored.MapSetting.AmapSecurityKey)
	setting.GetMemoRelatedSetting().MapSetting.ClearAmapSecurityKey = true
	require.False(t, update(setting).GetMemoRelatedSetting().MapSetting.HasAmapSecurityKey)

	storage := update(&v1pb.InstanceSetting{Name: "instance/settings/STORAGE", Value: &v1pb.InstanceSetting_StorageSetting_{
		StorageSetting: &v1pb.InstanceSetting_StorageSetting{StorageType: v1pb.InstanceSetting_StorageSetting_S3, S3Config: &v1pb.InstanceSetting_StorageSetting_S3Config{
			Endpoint: "https://storage.example", Bucket: "a", Region: "local", AccessKeyId: "id", AccessKeySecret: "do-not-return-s3",
		}},
	}})
	require.True(t, storage.GetStorageSetting().S3Config.HasAccessKeySecret)
	update(storage)
	storedS3, err := ts.Store.GetInstanceStorageSetting(ctx)
	require.NoError(t, err)
	require.Equal(t, "do-not-return-s3", storedS3.S3Config.AccessKeySecret)
	storage.GetStorageSetting().S3Config.Endpoint = "https://other.example"
	_, err = ts.Service.UpdateInstanceSetting(ctx, &v1pb.UpdateInstanceSettingRequest{Setting: storage})
	require.Equal(t, codes.InvalidArgument, status.Code(err))
	_, err = ts.Service.GetInstanceSetting(t.Context(), &v1pb.GetInstanceSettingRequest{Name: storage.Name})
	require.Equal(t, codes.Unauthenticated, status.Code(err))
}

func TestAccountCleanupOnlyTouchesOwnedFiles(t *testing.T) {
	ts := newIntegrationService(t)
	ctx := t.Context()
	admin, err := ts.CreateHostUser(ctx, "owner")
	require.NoError(t, err)
	user, err := ts.CreateRegularUser(ctx, "sample")
	require.NoError(t, err)
	actor := ts.CreateUserContext(ctx, admin.ID)
	_, err = ts.Service.DeleteUser(actor, &v1pb.DeleteUserRequest{Name: fmt.Sprintf("users/%d", admin.ID)})
	require.Equal(t, codes.FailedPrecondition, status.Code(err))
	memo, err := ts.Store.CreateMemo(ctx, &store.Memo{CreatorID: user.ID, UID: "note", Content: "owned", Visibility: store.Private})
	require.NoError(t, err)
	var attachments []*store.Attachment
	for i, id := range []int32{user.ID, admin.ID} {
		filename := fmt.Sprintf("file-%d", i)
		file := &store.Attachment{UID: filename, CreatorID: id, Filename: filename, Reference: filename, MemoID: &memo.ID, StorageType: storepb.AttachmentStorageType_LOCAL}
		require.NoError(t, os.WriteFile(filepath.Join(ts.Profile.Data, filename), []byte("data"), 0600))
		a, err := ts.Store.CreateAttachment(ctx, file)
		require.NoError(t, err)
		require.NoError(t, os.MkdirAll(filepath.Dir(a.ThumbnailPath(ts.Profile.Data)), 0700))
		require.NoError(t, os.WriteFile(a.ThumbnailPath(ts.Profile.Data), []byte("cached"), 0600))
		attachments = append(attachments, a)
	}
	target := &v1pb.DeleteUserRequest{Name: fmt.Sprintf("users/%d", user.ID)}
	_, err = ts.Service.DeleteUser(actor, target)
	require.NoError(t, err)
	for i, a := range attachments {
		row, err := ts.Store.GetAttachment(ctx, &store.FindAttachment{ID: &a.ID})
		require.NoError(t, err)
		path := filepath.Join(ts.Profile.Data, a.Reference)
		if i == 0 {
			require.Nil(t, row)
			require.NoFileExists(t, path)
			require.NoFileExists(t, a.ThumbnailPath(ts.Profile.Data))
		} else {
			require.NotNil(t, row)
			require.Nil(t, row.MemoID)
			require.FileExists(t, path)
			require.FileExists(t, a.ThumbnailPath(ts.Profile.Data))
		}
	}
	remaining, err := ts.Store.GetUser(ctx, &store.FindUser{ID: &user.ID})
	require.NoError(t, err)
	require.Nil(t, remaining)
}

func TestSignInBudget(t *testing.T) {
	ts := newIntegrationService(t)
	req := &v1pb.SignInRequest{Credentials: &v1pb.SignInRequest_PasswordCredentials_{PasswordCredentials: &v1pb.SignInRequest_PasswordCredentials{
		Username: "sample", Password: strings.Repeat("x", 8),
	}}}
	for range 10 {
		_, err := ts.Service.SignIn(t.Context(), req)
		require.Equal(t, codes.InvalidArgument, status.Code(err))
	}
	_, err := ts.Service.SignIn(t.Context(), req)
	require.Equal(t, codes.ResourceExhausted, status.Code(err))
}
