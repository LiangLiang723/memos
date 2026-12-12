package fileserver

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/labstack/echo/v5"
	"github.com/stretchr/testify/require"

	storepb "github.com/usememos/memos/proto/gen/store"
	"github.com/usememos/memos/store"
	teststore "github.com/usememos/memos/store/test"
)

func TestAttachmentStreamCacheAndVisibility(t *testing.T) {
	ctx := t.Context()
	st, profile := teststore.NewTestingStoreWithProfile(ctx, t)
	defer st.Close()
	user, err := st.CreateUser(ctx, &store.User{Username: "author", Role: store.RoleAdmin})
	require.NoError(t, err)
	m, err := st.CreateMemo(ctx, &store.Memo{UID: "day", CreatorID: user.ID, Visibility: store.Public})
	require.NoError(t, err)
	picture := image.NewRGBA(image.Rect(0, 0, 760, 380))
	for i := range 380 {
		for j := range 760 {
			picture.SetRGBA(j, i, color.RGBA{R: uint8(i), G: uint8(j), B: 55, A: 255})
		}
	}
	var jpegBytes bytes.Buffer
	require.NoError(t, jpeg.Encode(&jpegBytes, picture, nil))
	original := jpegBytes.Bytes()
	name := filepath.Join(profile.Data, "file.jpg")
	require.NoError(t, os.WriteFile(name, original, 0600))
	a, err := st.CreateAttachment(ctx, &store.Attachment{
		UID: "testimg", Filename: "成长 #1%.jpg", Type: "image/jpeg", Size: int64(len(original)), CreatorID: user.ID,
		MemoID: &m.ID, StorageType: storepb.AttachmentStorageType_LOCAL, Reference: "file.jpg",
	})
	require.NoError(t, err)
	app := echo.New()
	NewFileServerService(profile, st, "fixture").RegisterRoutes(app)
	get := func(thumb bool, rng, since string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, fmt.Sprintf("/file/attachments/testimg/test.jpg?thumbnail=%t", thumb), nil)
		if rng != "" {
			req.Header.Set("Range", rng)
		}
		if since != "" {
			req.Header.Set("If-Modified-Since", since)
		}
		rec := httptest.NewRecorder()
		app.ServeHTTP(rec, req)
		return rec
	}
	result := get(false, "bytes=3-35", "")
	require.Equal(t, http.StatusPartialContent, result.Code)
	require.Equal(t, original[3:36], result.Body.Bytes())
	require.Equal(t, "private, no-cache", result.Header().Get("Cache-Control"))
	modified := time.Unix(a.UpdatedTs, 0).UTC().Format(http.TimeFormat)
	require.Equal(t, http.StatusNotModified, get(false, "", modified).Code)
	const n = 8
	var wg sync.WaitGroup
	responses := make([]*httptest.ResponseRecorder, n)
	for i := range n {
		wg.Go(func() { responses[i] = get(true, "", "") })
	}
	wg.Wait()
	for _, response := range responses {
		require.Equal(t, 200, response.Code)
		require.Equal(t, responses[0].Body.Bytes(), response.Body.Bytes())
		thumbnail, err := jpeg.DecodeConfig(bytes.NewReader(response.Body.Bytes()))
		require.NoError(t, err)
		require.Equal(t, 600, thumbnail.Width)
	}
	require.Equal(t, 304, get(true, "", modified).Code)
	require.Equal(t, responses[0].Body.Bytes()[5:35], get(true, "bytes=5-34", "").Body.Bytes())
	archived := store.Archived
	require.NoError(t, st.UpdateMemo(ctx, &store.UpdateMemo{ID: m.ID, RowStatus: &archived}))
	require.Equal(t, 401, get(true, "", modified).Code)
	private, normal := store.Private, store.Normal
	require.NoError(t, st.UpdateMemo(ctx, &store.UpdateMemo{ID: m.ID, RowStatus: &normal, Visibility: &private}))
	require.Equal(t, 401, get(false, "bytes=0-5", "").Code)
	require.Equal(t, 401, get(true, "", modified).Code)
	public := store.Public
	require.NoError(t, st.UpdateMemo(ctx, &store.UpdateMemo{ID: m.ID, Visibility: &public}))
	require.NoError(t, os.Remove(name))
	require.Equal(t, http.StatusNotFound, get(true, "", "").Code)
	require.Equal(t, http.StatusNotFound, get(false, "", modified).Code)
}
