package test

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/fieldmaskpb"
	"google.golang.org/protobuf/types/known/timestamppb"

	v1pb "github.com/usememos/memos/proto/gen/api/v1"
	storepb "github.com/usememos/memos/proto/gen/store"
)

func TestWorkspaceDiaryScope(t *testing.T) {
	ts := newIntegrationService(t)
	a, err := ts.CreateHostUser(t.Context(), "family")
	require.NoError(t, err)
	u, err := ts.CreateRegularUser(t.Context(), "reader")
	require.NoError(t, err)
	admin := ts.CreateUserContext(t.Context(), a.ID)
	reader := ts.CreateUserContext(t.Context(), u.ID)
	setStorage(t, ts, storepb.InstanceStorageSetting_LOCAL, "assets/{filename}")
	stamp := timestamppb.New(time.Date(2024, 2, 29, 17, 59, 0, 0, time.UTC))
	for _, item := range []struct {
		uid        string
		visibility v1pb.Visibility
	}{
		{"private", v1pb.Visibility_PRIVATE}, {"shared", v1pb.Visibility_PROTECTED}, {"published", v1pb.Visibility_PUBLIC},
		{"archived", v1pb.Visibility_PUBLIC}, {"hidden", v1pb.Visibility_PROTECTED}, {"mine", v1pb.Visibility_PRIVATE},
	} {
		ctx := admin
		if item.uid == "mine" {
			ctx = reader
		}
		body := item.uid + " #family"
		if item.uid == "hidden" {
			body += " #nsfw"
		}
		memo := &v1pb.Memo{Content: body, Visibility: item.visibility, CreateTime: stamp}
		if item.uid != "published" && item.uid != "hidden" {
			memo.Location = &v1pb.Location{Latitude: 31.23, Longitude: 121.47}
		}
		m, err := ts.Service.CreateMemo(ctx, &v1pb.CreateMemoRequest{MemoId: item.uid, Memo: memo})
		require.NoError(t, err)
		_, err = ts.Service.CreateAttachment(ctx, &v1pb.CreateAttachmentRequest{Attachment: &v1pb.Attachment{Memo: &m.Name, Filename: item.uid + ".jpg", Type: "image/jpeg", Content: []byte("test")}})
		require.NoError(t, err)
	}
	_, err = ts.Service.CreateMemoComment(reader, &v1pb.CreateMemoCommentRequest{Name: "memos/published", CommentId: "reply", Comment: &v1pb.Memo{Content: "comment", Visibility: v1pb.Visibility_PUBLIC}})
	require.NoError(t, err)
	_, err = ts.Service.BatchUpdateDiaryEntries(admin, &v1pb.BatchUpdateDiaryEntriesRequest{Names: []string{"memos/archived"}, Action: v1pb.BatchUpdateDiaryEntriesRequest_ARCHIVE})
	require.NoError(t, err)
	for filter, expected := range map[string][]string{
		"has_location":          {"memos/shared", "memos/mine"},
		"has_location == false": {"memos/published", "memos/hidden"},
		fmt.Sprintf("has_location && creator_id == %d", u.ID): {"memos/mine"},
	} {
		page, err := ts.Service.ListMemos(reader, &v1pb.ListMemosRequest{Filter: filter})
		require.NoError(t, err)
		var names []string
		for _, entry := range page.Memos {
			names = append(names, entry.Name)
		}
		require.ElementsMatch(t, expected, names)
	}
	for _, byUpdate := range []bool{false, true} {
		req := &v1pb.ListDiaryEntriesRequest{Workspace: true, PageSize: 2, ByUpdate: byUpdate}
		var names []string
		for {
			page, e := ts.Service.ListDiaryEntries(reader, req)
			require.NoError(t, e)
			for _, m := range page.Entries {
				names = append(names, m.Name)
				if m.Name == "memos/mine" {
					require.Equal(t, fmt.Sprintf("users/%d", u.ID), m.Creator)
				} else {
					require.Equal(t, fmt.Sprintf("users/%d", a.ID), m.Creator)
				}
				require.NotEmpty(t, m.CreatorDisplayName)
				if m.Name == "memos/hidden" {
					require.True(t, m.Hidden)
					require.Empty(t, m.Media)
					require.Empty(t, m.Excerpt)
					require.Empty(t, m.Tags)
					require.Empty(t, m.Place)
				} else {
					require.Len(t, m.Media, 1)
					require.Equal(t, m.Name[len("memos/"):]+".jpg", m.Media[0].Filename)
				}
			}
			if page.NextPageToken == "" {
				break
			}
			req.PageToken = page.NextPageToken
			require.Less(t, len(names), 5)
		}
		require.ElementsMatch(t, []string{"memos/mine", "memos/shared", "memos/published", "memos/hidden"}, names)
		list, e := ts.Service.ListMemos(reader, &v1pb.ListMemosRequest{})
		require.NoError(t, e)
		var expected []string
		for _, m := range list.Memos {
			expected = append(expected, m.Name)
		}
		require.ElementsMatch(t, expected, names)
	}
	own, err := ts.Service.ListDiaryEntries(reader, &v1pb.ListDiaryEntriesRequest{})
	require.NoError(t, err)
	require.Len(t, own.Entries, 1)
	archived, err := ts.Service.ListDiaryEntries(reader, &v1pb.ListDiaryEntriesRequest{Workspace: true, Archived: true})
	require.NoError(t, err)
	require.Empty(t, archived.Entries)
	view, err := ts.Service.ListDiaryEntries(admin, &v1pb.ListDiaryEntriesRequest{Workspace: true})
	require.NoError(t, err)
	for _, m := range view.Entries {
		require.NotEqual(t, "memos/mine", m.Name)
	}
	_, err = ts.Service.BatchUpdateDiaryEntries(reader, &v1pb.BatchUpdateDiaryEntriesRequest{Names: []string{"memos/mine", "memos/shared"}, Action: v1pb.BatchUpdateDiaryEntriesRequest_ARCHIVE})
	require.Equal(t, codes.FailedPrecondition, status.Code(err))
	usage, err := ts.Service.GetStorageUsage(reader, &v1pb.GetStorageUsageRequest{Workspace: true})
	require.NoError(t, err)
	require.Nil(t, usage.AvailableBytes)
	require.Len(t, usage.Categories, 1)
	require.EqualValues(t, 4, usage.Categories[0].Count)
	require.EqualValues(t, 16, usage.Categories[0].Bytes)
}

func TestWorkspacePreferences(t *testing.T) {
	ts := newIntegrationService(t)
	a, err := ts.CreateHostUser(t.Context(), "admin")
	require.NoError(t, err)
	u, err := ts.CreateRegularUser(t.Context(), "reader")
	require.NoError(t, err)
	admin := ts.CreateUserContext(t.Context(), a.ID)
	reader := ts.CreateUserContext(t.Context(), u.ID)
	name := fmt.Sprintf("users/%d/settings/GENERAL", u.ID)
	initial, err := ts.Service.GetUserSetting(reader, &v1pb.GetUserSettingRequest{Name: name})
	require.NoError(t, err)
	require.Empty(t, initial.GetGeneralSetting().PersonalViews)
	value := &v1pb.UserSetting_GeneralSetting{PersonalViews: []string{"map", "calendar", "birthday"}}
	req := &v1pb.UpdateUserSettingRequest{Setting: &v1pb.UserSetting{Name: name, Value: &v1pb.UserSetting_GeneralSetting_{GeneralSetting: value}}, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"personal_views"}}}
	_, err = ts.Service.UpdateUserSetting(admin, req)
	require.Equal(t, codes.PermissionDenied, status.Code(err))
	_, err = ts.Service.UpdateUserSetting(reader, req)
	require.NoError(t, err)
	value.PersonalViews = nil
	value.Theme = "paper"
	req.UpdateMask.Paths = []string{"theme"}
	changed, err := ts.Service.UpdateUserSetting(reader, req)
	require.NoError(t, err)
	require.Equal(t, []string{"map", "calendar", "birthday"}, changed.GetGeneralSetting().PersonalViews)
	req.UpdateMask.Paths = []string{"personal_views"}
	value.PersonalViews = []string{"unknown"}
	_, err = ts.Service.UpdateUserSetting(reader, req)
	require.Equal(t, codes.InvalidArgument, status.Code(err))
	value.PersonalViews = nil
	changed, err = ts.Service.UpdateUserSetting(reader, req)
	require.NoError(t, err)
	require.Empty(t, changed.GetGeneralSetting().PersonalViews)
	require.Equal(t, "paper", changed.GetGeneralSetting().Theme)

	get := &v1pb.GetDiarySettingsRequest{}
	_, err = ts.Service.GetDiarySettings(t.Context(), get)
	require.Equal(t, codes.Unauthenticated, status.Code(err))
	settings, err := ts.Service.GetDiarySettings(reader, get)
	require.NoError(t, err)
	require.Empty(t, settings.Birthday)
	date := "2023-02-29"
	update := &v1pb.UpdateDiarySettingsRequest{Birthday: &date}
	_, err = ts.Service.UpdateDiarySettings(reader, update)
	require.Equal(t, codes.PermissionDenied, status.Code(err))
	_, err = ts.Service.UpdateDiarySettings(admin, update)
	require.Equal(t, codes.InvalidArgument, status.Code(err))
	for _, date = range []string{"2024-02-29", ""} {
		_, err = ts.Service.UpdateDiarySettings(admin, update)
		require.NoError(t, err)
		settings, err = ts.Service.GetDiarySettings(reader, get)
		require.NoError(t, err)
		require.Equal(t, date, settings.Birthday)
		_, err = ts.Service.GetInstanceSetting(t.Context(), &v1pb.GetInstanceSettingRequest{Name: "instance/settings/DIARY"})
		require.Error(t, err)
	}
}
