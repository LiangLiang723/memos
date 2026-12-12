package test

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/usememos/memos/core/memoexport"
	v1pb "github.com/usememos/memos/proto/gen/api/v1"
	storepb "github.com/usememos/memos/proto/gen/store"
	"github.com/usememos/memos/store"
)

func TestDiaryViewsAndActions(t *testing.T) {
	ts := newIntegrationService(t)
	u, err := ts.CreateHostUser(t.Context(), "parent")
	require.NoError(t, err)
	g, err := ts.CreateRegularUser(t.Context(), "guest")
	require.NoError(t, err)
	ctx := ts.CreateUserContext(t.Context(), u.ID)
	guest := ts.CreateUserContext(t.Context(), g.ID)
	setStorage(t, ts, storepb.InstanceStorageSetting_LOCAL, "assets/{filename}")
	_, err = ts.Service.ListDiaryEntries(t.Context(), &v1pb.ListDiaryEntriesRequest{})
	require.Equal(t, codes.Unauthenticated, status.Code(err))
	stamp := time.Date(2024, 2, 29, 17, 59, 0, 0, time.UTC)
	const original = "### 生日\n\n> #成长  Ａ\n\n`#成长`\n\n- [ ] #成长/旅行\n\n```\n#成长\n```\n"
	for _, item := range []struct {
		id, body string
		author   *store.User
	}{
		{"first", original, u}, {"second", "二月 #nsfw", u}, {"third", "第三篇", u}, {"guest", "其他用户", g},
	} {
		_, err := ts.Service.CreateMemo(ts.CreateUserContext(t.Context(), item.author.ID), &v1pb.CreateMemoRequest{
			MemoId: item.id, Memo: &v1pb.Memo{Content: item.body, Visibility: v1pb.Visibility_PUBLIC, CreateTime: timestamppb.New(stamp)},
		})
		require.NoError(t, err)
	}
	name := "memos/first"
	_, err = ts.Service.CreateAttachment(ctx, &v1pb.CreateAttachmentRequest{Attachment: &v1pb.Attachment{Memo: &name, Filename: "语音.m4a", Type: "audio/mp4", Content: []byte("test")}})
	require.NoError(t, err)
	_, err = ts.Service.CreateAttachment(guest, &v1pb.CreateAttachmentRequest{Attachment: &v1pb.Attachment{Filename: "other.jpg", Type: "image/jpeg", Content: []byte("12345")}})
	require.NoError(t, err)
	firstUID := "first"
	parent, err := ts.Store.GetMemo(ctx, &store.FindMemo{UID: &firstUID})
	require.NoError(t, err)
	_, err = ts.Store.CreateAttachment(ctx, &store.Attachment{UID: "outside", CreatorID: u.ID, Type: "image/jpeg", Filename: "outside.jpg", StorageType: storepb.AttachmentStorageType_EXTERNAL, Reference: "https://example.com/outside.jpg", MemoID: &parent.ID})
	require.NoError(t, err)
	own, err := ts.Service.GetStorageUsage(ctx, &v1pb.GetStorageUsageRequest{})
	require.NoError(t, err)
	require.Len(t, own.Categories, 1)
	require.Equal(t, "audio", own.Categories[0].Kind)
	require.EqualValues(t, 4, own.Categories[0].Bytes)
	require.Nil(t, own.AvailableBytes)
	all, err := ts.Service.GetStorageUsage(ctx, &v1pb.GetStorageUsageRequest{Instance: true})
	require.NoError(t, err)
	require.Len(t, all.Categories, 2)
	require.EqualValues(t, 1, all.UnlinkedCount)
	require.EqualValues(t, 5, all.UnlinkedBytes)
	_, err = ts.Service.GetStorageUsage(guest, &v1pb.GetStorageUsageRequest{Instance: true})
	require.Equal(t, codes.PermissionDenied, status.Code(err))

	req := &v1pb.ListDiaryEntriesRequest{StartTime: timestamppb.New(stamp), EndTime: timestamppb.New(stamp.Add(time.Second)), PageSize: 2}
	first, err := ts.Service.ListDiaryEntries(ctx, req)
	require.NoError(t, err)
	require.Len(t, first.Entries, 2)
	require.NotEmpty(t, first.NextPageToken)
	require.Equal(t, "memos/third", first.Entries[0].Name)
	require.True(t, first.Entries[1].Hidden)
	require.Empty(t, first.Entries[1].Excerpt)
	req.PageToken = first.NextPageToken
	page, err := ts.Service.ListDiaryEntries(ctx, req)
	require.NoError(t, err)
	require.Len(t, page.Entries, 1)
	require.Empty(t, page.NextPageToken)
	require.Equal(t, name, page.Entries[0].Name)
	require.Len(t, page.Entries[0].Media, 1)
	req.PageToken = "broken"
	_, err = ts.Service.ListDiaryEntries(ctx, req)
	require.Equal(t, codes.InvalidArgument, status.Code(err))

	type batch = v1pb.BatchUpdateDiaryEntriesRequest
	_, err = ts.Service.BatchUpdateDiaryEntries(ctx, &batch{Action: v1pb.BatchUpdateDiaryEntriesRequest_ARCHIVE, Names: []string{name, "memos/guest"}})
	require.Equal(t, codes.FailedPrecondition, status.Code(err))
	uid := "first"
	read := func() *store.Memo {
		m, e := ts.Store.GetMemo(ctx, &store.FindMemo{UID: &uid})
		require.NoError(t, e)
		return m
	}
	require.Equal(t, store.Normal, read().RowStatus)
	for _, action := range []v1pb.BatchUpdateDiaryEntriesRequest_Action{v1pb.BatchUpdateDiaryEntriesRequest_ARCHIVE, v1pb.BatchUpdateDiaryEntriesRequest_RESTORE} {
		result, err := ts.Service.BatchUpdateDiaryEntries(ctx, &batch{Action: action, Names: []string{name, "memos/second"}})
		require.NoError(t, err)
		require.EqualValues(t, 2, result.Changed)
	}
	require.Equal(t, store.Normal, read().RowStatus)
	_, err = ts.Service.BatchUpdateDiaryEntries(ctx, &batch{Action: v1pb.BatchUpdateDiaryEntriesRequest_RENAME_TAG, Tag: "成长", NewTag: "成长记录", Names: []string{name}})
	require.NoError(t, err)
	require.Equal(t, "### 生日\n\n> #成长记录  Ａ\n\n`#成长`\n\n- [ ] #成长/旅行\n\n```\n#成长\n```\n", read().Content)
	_, err = ts.Service.BatchUpdateDiaryEntries(ctx, &batch{Action: v1pb.BatchUpdateDiaryEntriesRequest_ADD_TAG, Tag: "里程碑", Names: []string{name, "memos/third"}})
	require.NoError(t, err)
	require.Contains(t, read().Payload.Tags, "里程碑")
	_, err = ts.Service.BatchUpdateDiaryEntries(ctx, &batch{Action: v1pb.BatchUpdateDiaryEntriesRequest_REMOVE_TAG, Tag: "里程碑", Names: []string{name, "memos/third"}})
	require.NoError(t, err)
	require.NotContains(t, read().Content, "里程碑")
	_, err = ts.Service.BatchUpdateDiaryEntries(ctx, &batch{Action: v1pb.BatchUpdateDiaryEntriesRequest_ADD_TAG, Tag: "bad tag", Names: []string{name}})
	require.Equal(t, codes.InvalidArgument, status.Code(err))
	require.Equal(t, stamp.Unix(), read().CreatedTs)

	// The second edit would produce an empty entry. The first update must be rolled back.
	_, err = ts.Service.CreateMemo(ctx, &v1pb.CreateMemoRequest{MemoId: "onlytag", Memo: &v1pb.Memo{Content: "#成长记录", Visibility: v1pb.Visibility_PRIVATE}})
	require.NoError(t, err)
	before := read().Content
	_, err = ts.Service.BatchUpdateDiaryEntries(ctx, &batch{Action: v1pb.BatchUpdateDiaryEntriesRequest_REMOVE_TAG, Tag: "成长记录", Names: []string{name, "memos/onlytag"}})
	require.Equal(t, codes.FailedPrecondition, status.Code(err))
	require.Equal(t, before, read().Content)
	require.Contains(t, read().Payload.Tags, "成长记录")
}

func TestDiaryNotificationPreviews(t *testing.T) {
	ts := newIntegrationService(t)
	owner, err := ts.CreateHostUser(t.Context(), "auser")
	require.NoError(t, err)
	guest, err := ts.CreateRegularUser(t.Context(), "buser")
	require.NoError(t, err)
	ctx := ts.CreateUserContext(t.Context(), owner.ID)
	gctx := ts.CreateUserContext(t.Context(), guest.ID)
	parent, err := ts.Service.CreateMemo(ctx, &v1pb.CreateMemoRequest{Memo: &v1pb.Memo{Content: "父级", Visibility: v1pb.Visibility_PUBLIC}})
	require.NoError(t, err)
	_, err = ts.Service.CreateMemoComment(gctx, &v1pb.CreateMemoCommentRequest{Name: parent.Name, CommentId: "response", Comment: &v1pb.Memo{Content: "回复", Visibility: v1pb.Visibility_PROTECTED}})
	require.NoError(t, err)
	req := &v1pb.ListUserNotificationsRequest{Parent: fmt.Sprintf("users/%d", owner.ID), IncludePreview: true}
	_, err = ts.Service.ListUserNotifications(gctx, req)
	require.Equal(t, codes.PermissionDenied, status.Code(err))
	check := func() *v1pb.UserNotification_CommentPreview {
		items, err := ts.Service.ListUserNotifications(ctx, req)
		require.NoError(t, err)
		require.Len(t, items.Notifications, 1)
		require.NotNil(t, items.Notifications[0].ActivityId)
		return items.Notifications[0].Preview
	}
	require.Equal(t, "回复", check().CommentExcerpt)
	require.Equal(t, "父级", check().OriginalExcerpt)
	require.Equal(t, "buser", check().SenderName)
	uid := "response"
	child, err := ts.Store.GetMemo(ctx, &store.FindMemo{UID: &uid})
	require.NoError(t, err)
	private := store.Private
	require.NoError(t, ts.Store.UpdateMemo(ctx, &store.UpdateMemo{ID: child.ID, Visibility: &private}))
	require.Empty(t, check().CommentExcerpt)
	require.Empty(t, check().Comment)
	require.NoError(t, ts.Store.DeleteMemo(ctx, &store.DeleteMemo{ID: child.ID}))
	require.Equal(t, parent.Name, check().Original)
	require.Empty(t, check().CommentExcerpt)
}

func archiveFixture(t *testing.T, bad bool) []byte {
	t.Helper()
	var buf bytes.Buffer
	now := time.Date(2025, 8, 5, 3, 0, 0, 0, time.UTC)
	when := memoexport.FormatTime(now.Unix())
	writer := memoexport.NewWriter(&buf, now)
	require.NoError(t, writer.WriteManifest(&memoexport.Manifest{
		Generator: memoexport.Generator{Name: "memos", Version: "test"}, ExportTime: when,
		Scope:  memoexport.Scope{Kind: memoexport.ScopeKindUser, User: &memoexport.ScopeUser{Username: "diary"}},
		Counts: &memoexport.Counts{Memos: 3, Attachments: 1},
	}))
	attachment := memoexport.Attachment{UID: "photo", Filename: "中文 #1.jpg", Type: "image/jpeg", CreateTime: when, Path: memoexport.AttachmentPath("photo", "中文 #1.jpg")}
	var err error
	attachment.SHA256, attachment.Size, err = writer.WriteAttachment(attachment.Path, bytes.NewReader([]byte("jpeg-data")))
	require.NoError(t, err)
	if bad {
		attachment.SHA256 = fmt.Sprintf("%064d", 1)
	}
	original := memoexport.Memo{UID: "note", Creator: "diary", Visibility: "PUBLIC", State: "NORMAL", Pinned: true, CreateTime: when, UpdateTime: when,
		Location: &memoexport.Location{Latitude: 31, Longitude: 120, Placeholder: "公园"}, Attachments: []memoexport.Attachment{attachment},
		Reactions: []memoexport.Reaction{{Creator: "diary", ReactionType: "❤", CreateTime: when}}}
	require.NoError(t, writer.WriteMemo(&original, []byte("第一篇 #成长")))
	child := memoexport.Memo{UID: "reply", Creator: "diary", Visibility: "PROTECTED", State: "NORMAL", Parent: "note", CreateTime: when, UpdateTime: when}
	require.NoError(t, writer.WriteMemo(&child, []byte("一条评论")))
	child.UID = "missing"
	child.Parent = "someone-else"
	require.NoError(t, writer.WriteMemo(&child, []byte("失去原文的评论")))
	require.NoError(t, writer.Close())
	return buf.Bytes()
}

func TestDiaryRestore(t *testing.T) {
	ts := newIntegrationService(t)
	user, err := ts.CreateHostUser(t.Context(), "diary")
	require.NoError(t, err)
	setStorage(t, ts, storepb.InstanceStorageSetting_LOCAL, "photos/{filename}")
	guest, err := ts.CreateRegularUser(t.Context(), "outsider")
	require.NoError(t, err)
	ctx := ts.CreateUserContext(t.Context(), user.ID)
	other := ts.CreateUserContext(t.Context(), guest.ID)
	type request = v1pb.ImportMemoArchiveRequest
	rpc := ts.Service.ImportMemoArchive
	upload := func(data []byte) string {
		open := &request{Action: v1pb.ImportMemoArchiveRequest_OPEN, Target: fmt.Sprintf("users/%d", user.ID), TotalSize: int64(len(data))}
		_, err := rpc(other, open)
		require.Equal(t, codes.PermissionDenied, status.Code(err))
		session, err := rpc(ctx, open)
		require.NoError(t, err)
		for i, part := range [][]byte{data[:32], data[32:]} {
			for range 2 {
				_, err = rpc(ctx, &request{Action: v1pb.ImportMemoArchiveRequest_WRITE, UploadId: session.UploadId, Data: part, WriteOffset: int64(i * 32)})
				require.NoError(t, err)
			}
		}
		return session.UploadId
	}
	bad := upload(archiveFixture(t, true))
	_, err = rpc(ctx, &request{Action: v1pb.ImportMemoArchiveRequest_PREVIEW, UploadId: bad})
	require.Equal(t, codes.InvalidArgument, status.Code(err))
	_, err = rpc(ctx, &request{Action: v1pb.ImportMemoArchiveRequest_CANCEL, UploadId: bad})
	require.NoError(t, err)
	_, err = rpc(ctx, &request{Action: v1pb.ImportMemoArchiveRequest_PREVIEW, UploadId: bad})
	require.Equal(t, codes.NotFound, status.Code(err))
	data := archiveFixture(t, false)
	id := upload(data)
	confirm := &request{Action: v1pb.ImportMemoArchiveRequest_COMMIT, UploadId: id}
	_, err = rpc(ctx, confirm)
	require.Equal(t, codes.FailedPrecondition, status.Code(err))
	preview, err := rpc(ctx, &request{Action: v1pb.ImportMemoArchiveRequest_PREVIEW, UploadId: id})
	require.NoError(t, err)
	require.EqualValues(t, 3, preview.Memos)
	require.EqualValues(t, 1, preview.Attachments)
	require.EqualValues(t, 1, preview.MissingParents)
	require.EqualValues(t, 1, preview.Comments)
	require.EqualValues(t, 2, preview.NonPrivate)
	items, err := ts.Store.ListMemos(ctx, &store.FindMemo{})
	require.NoError(t, err)
	require.Empty(t, items)
	if ts.Profile.Driver == "sqlite" {
		// Force a late write error after memo inserts and attachment staging.
		db := ts.Store.GetDriver().GetDB()
		_, err = db.ExecContext(ctx, "CREATE TRIGGER reject_file BEFORE INSERT ON attachment BEGIN SELECT RAISE(ABORT, 'test failure'); END")
		require.NoError(t, err)
		_, err = rpc(ctx, confirm)
		require.Equal(t, codes.Internal, status.Code(err))
		items, err = ts.Store.ListMemos(ctx, &store.FindMemo{})
		require.NoError(t, err)
		require.Empty(t, items)
		dirs, err := filepath.Glob(filepath.Join(ts.Profile.Data, "restore-*"))
		require.NoError(t, err)
		require.Empty(t, dirs)
		_, err = db.ExecContext(ctx, "DROP TRIGGER reject_file")
		require.NoError(t, err)
	}
	for range 2 {
		loaded, err := rpc(ctx, confirm)
		require.NoError(t, err)
		require.True(t, loaded.Committed)
	}
	items, err = ts.Store.ListMemos(ctx, &store.FindMemo{})
	require.NoError(t, err)
	require.Len(t, items, 3)
	for _, item := range items {
		require.Equal(t, store.Private, item.Visibility)
		switch item.UID {
		case "note":
			require.True(t, item.Pinned)
			require.Equal(t, "公园", item.Payload.Location.Placeholder)
			require.Contains(t, item.Payload.Tags, "成长")
		case "reply":
			require.NotNil(t, item.ParentUID)
			require.Equal(t, "note", *item.ParentUID)
		case "missing":
			require.Equal(t, store.Archived, item.RowStatus)
		default:
			t.Fatalf("unexpected UID %q", item.UID)
		}
	}
	files, err := ts.Store.ListAttachments(ctx, &store.FindAttachment{})
	require.NoError(t, err)
	require.Len(t, files, 1)
	content, err := os.ReadFile(filepath.Join(ts.Profile.Data, files[0].Reference))
	require.NoError(t, err)
	require.Equal(t, "jpeg-data", string(content))
	reactions, err := ts.Store.ListReactions(ctx, &store.FindReaction{})
	require.NoError(t, err)
	require.Len(t, reactions, 1)
	another := upload(data)
	preview, err = rpc(ctx, &request{Action: v1pb.ImportMemoArchiveRequest_PREVIEW, UploadId: another})
	require.NoError(t, err)
	require.EqualValues(t, 0, preview.Memos)
	require.EqualValues(t, 3, preview.Skipped)
}
