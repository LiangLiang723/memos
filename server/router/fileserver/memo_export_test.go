package fileserver

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/labstack/echo/v5"
	"github.com/stretchr/testify/require"

	"github.com/usememos/memos/core/memoexport"
	storepb "github.com/usememos/memos/proto/gen/store"
	"github.com/usememos/memos/server/auth"
	"github.com/usememos/memos/store"
	teststore "github.com/usememos/memos/store/test"
)

func TestExportScopeAttachmentsAndFailure(t *testing.T) {
	ctx := t.Context()
	st, cfg := teststore.NewTestingStoreWithProfile(ctx, t)
	defer st.Close()
	dir := cfg.Data
	admin, err := st.CreateUser(ctx, &store.User{Username: "admin", Role: store.RoleAdmin})
	require.NoError(t, err)
	owner, err := st.CreateUser(ctx, &store.User{Username: "writer", Role: store.RoleUser})
	require.NoError(t, err)
	makeMemo := func(user *store.User, uid string) *store.Memo {
		t.Helper()
		m, err := st.CreateMemo(ctx, &store.Memo{UID: uid, Content: "note " + uid, CreatorID: user.ID, Visibility: store.Private})
		require.NoError(t, err)
		return m
	}
	root := makeMemo(owner, "root")
	archived := store.Archived
	require.NoError(t, st.UpdateMemo(ctx, &store.UpdateMemo{ID: root.ID, RowStatus: &archived}))
	comment := makeMemo(owner, "comment")
	_, err = st.UpsertMemoRelation(ctx, &store.MemoRelation{MemoID: comment.ID, RelatedMemoID: root.ID, Type: store.MemoRelationComment})
	require.NoError(t, err)
	makeMemo(admin, "excluded")
	require.NoError(t, os.WriteFile(filepath.Join(dir, "sample"), []byte("local"), 0600))
	for _, entry := range []*store.Attachment{
		{CreatorID: owner.ID, UID: "sample", Filename: "笔记 #1%.jpg", Size: 5, StorageType: storepb.AttachmentStorageType_LOCAL, Reference: "sample", MemoID: &root.ID},
		{CreatorID: owner.ID, UID: "blob", Filename: "CON.txt", Type: "text/plain; charset=UTF-8", Size: 4, Blob: []byte("data"), MemoID: &comment.ID},
		{CreatorID: owner.ID, UID: "unlinked", Filename: "orphan.txt", Size: 1, Blob: []byte("a")},
		{CreatorID: admin.ID, UID: "foreign", Filename: "other.txt", Size: 1, Blob: []byte("b"), MemoID: &root.ID},
	} {
		_, err = st.CreateAttachment(ctx, entry)
		require.NoError(t, err)
	}
	service := NewFileServerService(cfg, st, "test")
	app := echo.New()
	service.RegisterRoutes(app)
	download := func(user *store.User) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, "/file/users/writer/export", nil)
		if user != nil {
			token, _, err := auth.GenerateAccessTokenV2(user.ID, user.Username, string(user.Role), string(user.RowStatus), user.PasswordHash, []byte("test"))
			require.NoError(t, err)
			req.Header.Set("Authorization", "Bearer "+token)
		}
		res := httptest.NewRecorder()
		app.ServeHTTP(res, req)
		return res
	}
	require.Equal(t, http.StatusUnauthorized, download(nil).Code)
	require.Equal(t, http.StatusForbidden, download(owner).Code)
	service.exporting.Store(true)
	require.Equal(t, http.StatusTooManyRequests, download(admin).Code)
	service.exporting.Store(false)
	res := download(admin)
	require.Equal(t, http.StatusOK, res.Code)
	require.Equal(t, memoexport.MediaType, res.Header().Get("Content-Type"))
	require.Contains(t, res.Header().Get("Cache-Control"), "no-store")
	zr, err := zip.NewReader(bytes.NewReader(res.Body.Bytes()), int64(res.Body.Len()))
	require.NoError(t, err)
	contents := make(map[string][]byte)
	for _, f := range zr.File {
		file, err := f.Open()
		require.NoError(t, err)
		contents[f.Name], err = io.ReadAll(file)
		require.NoError(t, err)
		require.NoError(t, file.Close())
	}
	require.Len(t, contents, 7)
	var manifest memoexport.Manifest
	require.NoError(t, json.Unmarshal(contents["manifest.json"], &manifest))
	require.Equal(t, "writer", manifest.Scope.User.Username)
	require.Equal(t, 2, manifest.Counts.Memos)
	require.Equal(t, 2, manifest.Counts.Attachments)
	for uid, want := range map[string]string{"root": "local", "comment": "data"} {
		var m memoexport.Memo
		require.NoError(t, json.Unmarshal(contents[memoexport.RecordPath(uid)], &m))
		if uid == "comment" {
			require.Equal(t, "root", m.Parent)
		} else {
			require.Equal(t, "ARCHIVED", m.State)
		}
		require.Equal(t, "note "+uid, string(contents[m.ContentPath]))
		require.Len(t, m.Attachments, 1)
		entry := m.Attachments[0]
		require.Equal(t, want, string(contents[entry.Path]))
		require.Equal(t, fmt.Sprintf("%x", sha256.Sum256([]byte(want))), entry.SHA256)
		require.Equal(t, "application/octet-stream", entry.Type)
		require.NotContains(t, entry.Path, "/CON.txt")
	}
	require.NoError(t, os.Remove(filepath.Join(dir, "sample")))
	res = download(admin)
	require.Equal(t, http.StatusInternalServerError, res.Code)
	require.NotContains(t, res.Header().Get("Content-Type"), "zip")
	require.False(t, service.exporting.Load())
}

func TestAttachmentErrorsAndPrivateCacheHeaders(t *testing.T) {
	ctx := t.Context()
	st, cfg := teststore.NewTestingStoreWithProfile(ctx, t)
	defer st.Close()
	owner, err := st.CreateUser(ctx, &store.User{Username: "owner", Role: store.RoleUser})
	require.NoError(t, err)
	a, err := st.CreateAttachment(ctx, &store.Attachment{UID: "media", Filename: "sample.mp4", Type: "video/mp4", Size: 4, StorageType: storepb.AttachmentStorageType_LOCAL, Reference: "media", CreatorID: owner.ID})
	require.NoError(t, err)
	token, _, err := auth.GenerateAccessTokenV2(owner.ID, owner.Username, string(owner.Role), string(owner.RowStatus), owner.PasswordHash, []byte("test"))
	require.NoError(t, err)
	service := NewFileServerService(cfg, st, "test")
	app := echo.New()
	service.RegisterRoutes(app)
	get := func(bearer string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, "/file/attachments/"+a.UID+"/sample.mp4", nil)
		if bearer != "" {
			req.Header.Set("Authorization", "Bearer "+bearer)
		}
		req.Header.Set("Range", "bytes=1-2")
		res := httptest.NewRecorder()
		app.ServeHTTP(res, req)
		return res
	}
	require.Equal(t, http.StatusUnauthorized, get("").Code)
	missing := get(token)
	require.Equal(t, http.StatusNotFound, missing.Code)
	require.Contains(t, missing.Header().Get("Content-Type"), "application/json")
	require.NoError(t, os.WriteFile(filepath.Join(cfg.Data, a.Reference), []byte("abcd"), 0600))
	res := get(token)
	require.Equal(t, http.StatusPartialContent, res.Code)
	require.Equal(t, "bc", res.Body.String())
	require.Equal(t, "private, no-cache", res.Header().Get("Cache-Control"))
	require.Equal(t, "application/octet-stream", service.sanitizeContentType("Text/HTML; charset=utf-8"))
}
