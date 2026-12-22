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
	"strings"
	"testing"

	"github.com/labstack/echo/v5"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/types/known/timestamppb"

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
		if strings.HasPrefix(f.Name, memoexport.AttachmentsDir) {
			require.EqualValues(t, zip.Store, f.Method)
		}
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

func TestPreparedExportIsAuthenticatedSingleUseAndExpires(t *testing.T) {
	ctx := t.Context()
	st, cfg := teststore.NewTestingStoreWithProfile(ctx, t)
	defer st.Close()
	const path = "/file/users/admin/export"
	const secret = "test"
	service := NewFileServerService(cfg, st, secret)
	app := echo.New()
	service.RegisterRoutes(app)
	session := func(username string) (string, string) {
		t.Helper()
		user, err := st.CreateUser(ctx, &store.User{Username: username, Role: store.RoleAdmin})
		require.NoError(t, err)
		jwt, _, err := auth.GenerateAccessTokenV2(user.ID, user.Username, string(user.Role), string(user.RowStatus), user.PasswordHash, []byte(secret))
		require.NoError(t, err)
		token, until, err := auth.GenerateRefreshToken(user.ID, username, []byte(secret))
		require.NoError(t, err)
		require.NoError(t, st.AddUserRefreshToken(ctx, user.ID, &storepb.RefreshTokensUserSetting_RefreshToken{
			TokenId: username, ExpiresAt: timestamppb.New(until),
		}))
		return "Bearer " + jwt, auth.RefreshTokenCookieName + "=" + token
	}
	bearer, cookie := session("admin")
	_, secondCookie := session("another")
	request := func(method, url, auth, cookies string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, url, nil)
		req.Header.Set("Authorization", auth)
		req.Header.Set("Cookie", cookies)
		res := httptest.NewRecorder()
		app.ServeHTTP(res, req)
		return res
	}
	require.Equal(t, 401, request(http.MethodPost, path, "", cookie).Code)
	require.Equal(t, 412, request(http.MethodPost, path, bearer, "").Code)
	require.Equal(t, 412, request(http.MethodPost, path, bearer, secondCookie).Code)
	prepare := func() string {
		t.Helper()
		res := request(http.MethodPost, path, bearer, cookie)
		require.Equal(t, 200, res.Code)
		var result map[string]string
		require.NoError(t, json.Unmarshal(res.Body.Bytes(), &result))
		require.NotEmpty(t, result["id"])
		return "?prepared=" + result["id"]
	}
	query := prepare()
	job := service.prepared.Load()
	require.NotNil(t, job)
	require.FileExists(t, job.file.Name())
	require.Equal(t, 429, request(http.MethodGet, path, bearer, cookie).Code)
	require.Equal(t, 401, request(http.MethodGet, path+query, "", "").Code)
	require.Equal(t, 404, request(http.MethodGet, path+query, "", secondCookie).Code)
	require.Equal(t, 404, request(http.MethodGet, "/file/users/another/export"+query, "", cookie).Code)
	require.Equal(t, 404, request(http.MethodGet, "/file/workspace/export"+query, "", cookie).Code)
	require.Equal(t, 404, request(http.MethodGet, path+"?prepared=", "", cookie).Code)
	res := request(http.MethodGet, path+query, "", cookie)
	require.Equal(t, 200, res.Code)
	require.Equal(t, memoexport.MediaType, res.Header().Get("Content-Type"))
	_, err := memoexport.Read(bytes.NewReader(res.Body.Bytes()), int64(res.Body.Len()))
	require.NoError(t, err)
	require.NoFileExists(t, job.file.Name())
	require.Equal(t, 404, request(http.MethodGet, path+query, "", cookie).Code)
	require.False(t, service.exporting.Load())
	next := prepare()
	service.expireExport(job)
	current := service.prepared.Load()
	require.NotNil(t, current)
	service.expireExport(current)
	require.NoFileExists(t, current.file.Name())
	require.False(t, service.exporting.Load())
	require.Equal(t, 404, request(http.MethodGet, path+next, "", cookie).Code)
}

func TestWorkspaceExportScopeAndRestore(t *testing.T) {
	ctx := t.Context()
	st, cfg := teststore.NewTestingStoreWithProfile(ctx, t)
	defer st.Close()
	admin, err := st.CreateUser(ctx, &store.User{Username: "admin", Role: store.RoleAdmin})
	require.NoError(t, err)
	member, err := st.CreateUser(ctx, &store.User{Username: "member", Role: store.RoleUser})
	require.NoError(t, err)
	create := func(author *store.User, id string, visibility store.Visibility) *store.Memo {
		t.Helper()
		memo, err := st.CreateMemo(ctx, &store.Memo{UID: id, CreatorID: author.ID, Content: id, Visibility: visibility})
		require.NoError(t, err)
		return memo
	}
	create(admin, "mine", store.Private)
	create(member, "private", store.Private)
	public := create(member, "public", store.Public)
	shared := create(member, "shared", store.Protected)
	comment := create(member, "comment", store.Protected)
	_, err = st.UpsertMemoRelation(ctx, &store.MemoRelation{MemoID: comment.ID, RelatedMemoID: public.ID, Type: store.MemoRelationComment})
	require.NoError(t, err)
	archived := create(member, "archived", store.Public)
	state := store.Archived
	require.NoError(t, st.UpdateMemo(ctx, &store.UpdateMemo{ID: archived.ID, RowStatus: &state}))
	_, err = st.CreateAttachment(ctx, &store.Attachment{CreatorID: member.ID, UID: "photo", Filename: "pic.png", Type: "image/png", Size: 3, Blob: []byte("png"), MemoID: &shared.ID})
	require.NoError(t, err)

	service := NewFileServerService(cfg, st, "test")
	app := echo.New()
	service.RegisterRoutes(app)
	download := func(user *store.User) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, "/file/workspace/export", nil)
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
	require.Equal(t, http.StatusForbidden, download(member).Code)
	res := download(admin)
	require.Equal(t, http.StatusOK, res.Code)
	require.Contains(t, res.Header().Get("Content-Disposition"), "memos-workspace-")
	require.Contains(t, res.Header().Get("Cache-Control"), "no-store")
	data := bytes.NewReader(res.Body.Bytes())
	pack, err := zip.NewReader(data, data.Size())
	require.NoError(t, err)
	require.Len(t, pack.File, 2)
	for _, f := range pack.File {
		require.EqualValues(t, zip.Store, f.Method)
		// Opening the exported files individually is still supported.
		rc, err := f.Open()
		require.NoError(t, err)
		content, err := io.ReadAll(rc)
		require.NoError(t, err)
		require.NoError(t, rc.Close())
		one, err := memoexport.Read(bytes.NewReader(content), int64(len(content)))
		require.NoError(t, err)
		require.Equal(t, memoexport.WorkspaceAccountPath(one.Manifest.Scope.User.Username), f.Name)
		_, err = memoexport.ReadAccount(bytes.NewReader(content), int64(len(content)), "unrelated")
		require.ErrorIs(t, err, memoexport.ErrAccountMismatch)
	}
	for username, expected := range map[string][]string{"admin": {"mine"}, "member": {"public", "shared"}} {
		archive, err := memoexport.ReadAccount(data, data.Size(), username)
		require.NoError(t, err)
		var ids []string
		for _, memo := range archive.Memos {
			ids = append(ids, memo.UID)
			require.Equal(t, username, memo.Creator)
			if memo.UID == "shared" {
				require.Len(t, memo.Attachments, 1)
				var photo bytes.Buffer
				require.NoError(t, archive.CopyAttachment(&photo, &memo.Attachments[0]))
				require.Equal(t, "png", photo.String())
			}
		}
		require.ElementsMatch(t, expected, ids)
	}
	_, err = memoexport.ReadAccount(data, data.Size(), "other")
	require.ErrorIs(t, err, memoexport.ErrAccountMismatch)
}
