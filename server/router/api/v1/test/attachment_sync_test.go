package test

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/fieldmaskpb"

	v1pb "github.com/usememos/memos/proto/gen/api/v1"
	storepb "github.com/usememos/memos/proto/gen/store"
	apiv1 "github.com/usememos/memos/server/router/api/v1"
	"github.com/usememos/memos/store"
	teststore "github.com/usememos/memos/store/test"
)

// Both service and store must resolve relative references against the same temp directory.
func newIntegrationService(t *testing.T) *TestService {
	t.Helper()
	st, cfg := teststore.NewTestingStoreWithProfile(t.Context(), t)
	ts := &TestService{Service: apiv1.NewAPIV1Service("test", cfg, st), Store: st, Profile: cfg, Secret: "test"}
	t.Cleanup(ts.Cleanup)
	return ts
}

func setStorage(t *testing.T, ts *TestService, kind storepb.InstanceStorageSetting_StorageType, template string) {
	t.Helper()
	_, err := ts.Store.UpsertInstanceSetting(t.Context(), &storepb.InstanceSetting{
		Key: storepb.InstanceSettingKey_STORAGE, Value: &storepb.InstanceSetting_StorageSetting{
			StorageSetting: &storepb.InstanceStorageSetting{StorageType: kind, FilepathTemplate: template, UploadSizeLimitMb: 8},
		},
	})
	require.NoError(t, err)
}

func TestLocalUploadAndMigrationKeepEachFile(t *testing.T) {
	ts := newIntegrationService(t)
	admin, err := ts.CreateHostUser(t.Context(), "owner")
	require.NoError(t, err)
	ctx := ts.CreateUserContext(t.Context(), admin.ID)
	setStorage(t, ts, storepb.InstanceStorageSetting_LOCAL, "photos/{filename}")
	const count = 12
	var wg sync.WaitGroup
	errs := make([]error, count)
	for i := range count {
		wg.Go(func() {
			_, errs[i] = ts.Service.CreateAttachment(ctx, &v1pb.CreateAttachmentRequest{AttachmentId: fmt.Sprintf("photo-%d", i), Attachment: &v1pb.Attachment{Filename: "同名 #图%.heic", Content: []byte(fmt.Sprintf("image-photo-%d", i))}})
		})
	}
	wg.Wait()
	for _, err := range errs {
		require.NoError(t, err)
	}
	check := func(local bool) []*store.Attachment {
		t.Helper()
		limit := count + 1
		entries, err := ts.Store.ListAttachments(ctx, &store.FindAttachment{GetBlob: true, Limit: &limit})
		require.NoError(t, err)
		require.Len(t, entries, count)
		refs := map[string]bool{}
		for _, a := range entries {
			require.Equal(t, "image/heic", a.Type)
			if local {
				require.False(t, filepath.IsAbs(a.Reference))
				require.NotEmpty(t, a.Reference)
				require.False(t, refs[a.Reference])
				refs[a.Reference] = true
			} else {
				require.Empty(t, a.Reference)
			}
			data, err := ts.Service.GetAttachmentBlob(a)
			require.NoError(t, err)
			require.Equal(t, "image-"+a.UID, string(data))
		}
		return entries
	}
	check(true)
	setStorage(t, ts, storepb.InstanceStorageSetting_LOCAL, "sorted/{year}/{filename}")
	for pass := range 2 {
		result, err := ts.Service.MigrateLocalAttachmentsToTemplate(ctx, &v1pb.MigrateLocalAttachmentsToTemplateRequest{BatchSize: count})
		require.NoError(t, err)
		require.EqualValues(t, count*(1-pass), result.Migrated)
		require.EqualValues(t, count*pass, result.Skipped)
		check(true)
	}
	setStorage(t, ts, storepb.InstanceStorageSetting_DATABASE, "photos/{filename}")
	_, err = ts.Service.MigrateLocalAttachmentsToDatabase(ctx, &v1pb.MigrateLocalAttachmentsToDatabaseRequest{BatchSize: count})
	require.NoError(t, err)
	check(false)
	setStorage(t, ts, storepb.InstanceStorageSetting_LOCAL, "restored/{filename}")
	_, err = ts.Service.MigrateDatabaseAttachmentsToLocal(ctx, &v1pb.MigrateDatabaseAttachmentsToLocalRequest{BatchSize: count})
	require.NoError(t, err)
	rows := check(true)
	shared := rows[0]
	duplicate, err := ts.Store.CreateAttachment(ctx, &store.Attachment{UID: "legacy", CreatorID: admin.ID, Reference: shared.Reference, StorageType: storepb.AttachmentStorageType_LOCAL, Filename: shared.Filename})
	require.NoError(t, err)
	require.NoError(t, ts.Store.DeleteAttachment(ctx, &store.DeleteAttachment{ID: duplicate.ID}))
	check(true)
}

func TestAttachmentOwnershipIsValidatedBeforeChanges(t *testing.T) {
	ts := newIntegrationService(t)
	owner, err := ts.CreateRegularUser(t.Context(), "owner")
	require.NoError(t, err)
	other, err := ts.CreateRegularUser(t.Context(), "other")
	require.NoError(t, err)
	ctx := ts.CreateUserContext(t.Context(), owner.ID)
	theirs := ts.CreateUserContext(t.Context(), other.ID)
	create := func(ctx context.Context, name string) *v1pb.Attachment {
		t.Helper()
		file, err := ts.Service.CreateAttachment(ctx, &v1pb.CreateAttachmentRequest{Attachment: &v1pb.Attachment{Filename: name, Content: []byte(name)}})
		require.NoError(t, err)
		return file
	}
	first, additional, foreign := create(ctx, "first"), create(ctx, "next"), create(theirs, "foreign")
	memo, err := ts.Service.CreateMemo(ctx, &v1pb.CreateMemoRequest{Memo: &v1pb.Memo{Content: "before", Attachments: []*v1pb.Attachment{first}}})
	require.NoError(t, err)
	_, err = ts.Service.CreateAttachment(theirs, &v1pb.CreateAttachmentRequest{Attachment: &v1pb.Attachment{Filename: "unwanted", Memo: &memo.Name, Content: []byte("sample")}})
	require.Equal(t, codes.PermissionDenied, status.Code(err))
	invalid := []*v1pb.Attachment{additional, foreign}
	_, err = ts.Service.UpdateMemo(ctx, &v1pb.UpdateMemoRequest{Memo: &v1pb.Memo{Name: memo.Name, Content: "after", Attachments: invalid}, UpdateMask: &fieldmaskpb.FieldMask{Paths: []string{"content", "attachments"}}})
	require.Equal(t, codes.PermissionDenied, status.Code(err))
	_, err = ts.Service.CreateMemo(ctx, &v1pb.CreateMemoRequest{Memo: &v1pb.Memo{Content: "rejected", Attachments: invalid}})
	require.Equal(t, codes.PermissionDenied, status.Code(err))
	memos, err := ts.Store.ListMemos(ctx, &store.FindMemo{CreatorID: &owner.ID})
	require.NoError(t, err)
	require.Len(t, memos, 1)
	require.Equal(t, "before", memos[0].Content)
	attached, err := ts.Service.ListMemoAttachments(ctx, &v1pb.ListMemoAttachmentsRequest{Name: memo.Name})
	require.NoError(t, err)
	require.Len(t, attached.Attachments, 1)
	require.Equal(t, first.Name, attached.Attachments[0].Name)
	next, err := ts.Service.GetAttachment(ctx, &v1pb.GetAttachmentRequest{Name: additional.Name})
	require.NoError(t, err)
	require.Nil(t, next.Memo)
	page, err := ts.Service.ListAttachments(ctx, &v1pb.ListAttachmentsRequest{PageSize: 1})
	require.NoError(t, err)
	require.Len(t, page.Attachments, 1)
	require.Equal(t, additional.Name, page.Attachments[0].Name)
	require.NotEmpty(t, page.NextPageToken)
	page, err = ts.Service.ListAttachments(ctx, &v1pb.ListAttachmentsRequest{PageToken: page.NextPageToken, PageSize: 1})
	require.NoError(t, err)
	require.Len(t, page.Attachments, 1)
	require.Equal(t, first.Name, page.Attachments[0].Name)
	require.Empty(t, page.NextPageToken)

	// Legacy cross-owner references must survive deletion of the linking memo.
	foreignFiles, err := ts.Store.ListAttachments(ctx, &store.FindAttachment{CreatorID: &other.ID})
	require.NoError(t, err)
	require.Len(t, foreignFiles, 1)
	require.NoError(t, ts.Store.UpdateAttachment(ctx, &store.UpdateAttachment{ID: foreignFiles[0].ID, MemoID: &memos[0].ID}))
	_, err = ts.Service.SetMemoAttachments(ctx, &v1pb.SetMemoAttachmentsRequest{Name: memo.Name, Attachments: []*v1pb.Attachment{first}})
	require.Equal(t, codes.PermissionDenied, status.Code(err))
	_, err = ts.Service.DeleteMemo(ctx, &v1pb.DeleteMemoRequest{Name: memo.Name})
	require.NoError(t, err)
	untouched, err := ts.Service.GetAttachment(theirs, &v1pb.GetAttachmentRequest{Name: foreign.Name})
	require.NoError(t, err)
	require.Nil(t, untouched.Memo)
	_, err = ts.Service.GetAttachment(ctx, &v1pb.GetAttachmentRequest{Name: first.Name})
	require.Equal(t, codes.NotFound, status.Code(err))
}

func TestResumableUploadOwnerOffsetAndRetry(t *testing.T) {
	ts := newIntegrationService(t)
	setStorage(t, ts, storepb.InstanceStorageSetting_DATABASE, "")
	user, err := ts.CreateRegularUser(t.Context(), "sender")
	require.NoError(t, err)
	ctx := ts.CreateUserContext(t.Context(), user.ID)
	open := func() *v1pb.UploadAttachmentResponse {
		t.Helper()
		resp, err := ts.Service.UploadAttachment(ctx, &v1pb.UploadAttachmentRequest{Upload: &v1pb.UploadAttachmentRequest_Spec{Spec: &v1pb.UploadAttachmentSpec{Attachment: &v1pb.Attachment{Filename: "sample.bin"}, TotalSize: 6}}})
		require.NoError(t, err)
		return resp
	}
	init := open()
	upload := &v1pb.UploadAttachmentRequest_UploadId{UploadId: init.UploadId}
	first := &v1pb.UploadAttachmentRequest{Upload: upload, Data: []byte("abc")}
	for range 2 {
		resp, err := ts.Service.UploadAttachment(ctx, first)
		require.NoError(t, err)
		require.EqualValues(t, 3, resp.CommittedSize)
	}
	other, err := ts.CreateRegularUser(t.Context(), "stranger")
	require.NoError(t, err)
	_, err = ts.Service.UploadAttachment(ts.CreateUserContext(t.Context(), other.ID), first)
	require.Equal(t, codes.NotFound, status.Code(err))
	_, err = ts.Service.UploadAttachment(ctx, &v1pb.UploadAttachmentRequest{Upload: upload, WriteOffset: 1, Data: []byte("def")})
	require.Equal(t, codes.OutOfRange, status.Code(err))
	_, err = ts.Service.UploadAttachment(ctx, &v1pb.UploadAttachmentRequest{Upload: upload, WriteOffset: 3, Data: bytes.Repeat([]byte("x"), int(init.MaxChunkSize)+1)})
	require.Equal(t, codes.ResourceExhausted, status.Code(err))
	_, err = ts.Service.UploadAttachment(ctx, &v1pb.UploadAttachmentRequest{Upload: upload, WriteOffset: 3, FinishWrite: true})
	require.Equal(t, codes.FailedPrecondition, status.Code(err))
	resp, err := ts.Service.UploadAttachment(ctx, &v1pb.UploadAttachmentRequest{Upload: upload})
	require.NoError(t, err)
	require.EqualValues(t, 3, resp.CommittedSize)
	finish := &v1pb.UploadAttachmentRequest{Upload: upload, WriteOffset: 3, Data: []byte("def"), FinishWrite: true}
	var name string
	for range 2 {
		resp, err := ts.Service.UploadAttachment(ctx, finish)
		require.NoError(t, err)
		require.NotNil(t, resp.Attachment)
		if name != "" {
			require.Equal(t, name, resp.Attachment.Name)
		}
		name = resp.Attachment.Name
	}
	rows, err := ts.Store.ListAttachments(ctx, &store.FindAttachment{GetBlob: true})
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.Equal(t, "abcdef", string(rows[0].Blob))
	cancel := &v1pb.UploadAttachmentRequest{Upload: &v1pb.UploadAttachmentRequest_UploadId{UploadId: open().UploadId}, Cancel: true}
	_, err = ts.Service.UploadAttachment(ctx, cancel)
	require.NoError(t, err)
	cancel.Cancel = false
	_, err = ts.Service.UploadAttachment(ctx, cancel)
	require.Equal(t, codes.NotFound, status.Code(err))
	files, err := os.ReadDir(filepath.Join(ts.Profile.Data, ".memos-uploads"))
	require.NoError(t, err)
	require.Empty(t, files)
}

func TestS3UploadDoesNotOverwriteExistingObject(t *testing.T) {
	ts := newIntegrationService(t)
	user, err := ts.CreateRegularUser(t.Context(), "sender")
	require.NoError(t, err)
	ctx := ts.CreateUserContext(t.Context(), user.ID)
	var mu sync.Mutex
	objects := map[string]string{"/assets/image.jpg": "original"}
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if r.Method == http.MethodDelete {
			delete(objects, r.URL.Path)
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if r.Method != http.MethodPut || r.Header.Get("If-None-Match") != "*" {
			http.Error(w, "missing conditional write", http.StatusBadRequest)
			return
		}
		body, err := io.ReadAll(r.Body)
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if _, exists := objects[r.URL.Path]; exists {
			w.WriteHeader(http.StatusPreconditionFailed)
			return
		}
		objects[r.URL.Path] = string(body)
		w.WriteHeader(http.StatusOK)
	}))
	defer backend.Close()
	_, err = ts.Store.UpsertInstanceSetting(ctx, &storepb.InstanceSetting{
		Key: storepb.InstanceSettingKey_STORAGE, Value: &storepb.InstanceSetting_StorageSetting{
			StorageSetting: &storepb.InstanceStorageSetting{
				StorageType: storepb.InstanceStorageSetting_S3, FilepathTemplate: "{filename}",
				S3Config: &storepb.StorageS3Config{Endpoint: backend.URL, AccessKeyId: "test", AccessKeySecret: "test", Region: "us-east-1", Bucket: "assets", UsePathStyle: true},
			},
		},
	})
	require.NoError(t, err)
	upload := func(filename string) error {
		_, err := ts.Service.CreateAttachment(ctx, &v1pb.CreateAttachmentRequest{
			AttachmentId: "snapshot", Attachment: &v1pb.Attachment{Filename: filename, Type: "image/jpeg", Content: []byte("new bytes")},
		})
		return err
	}
	require.NoError(t, upload("image.jpg"))
	// The same UID cannot be inserted twice. Only the uncommitted object is removed.
	require.Error(t, upload("other.jpg"))
	mu.Lock()
	defer mu.Unlock()
	require.Equal(t, map[string]string{"/assets/image.jpg": "original", "/assets/image_snapshot.jpg": "new bytes"}, objects)
}
