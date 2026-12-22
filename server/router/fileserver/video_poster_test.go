package fileserver

import (
	"bytes"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/labstack/echo/v5"
	"github.com/stretchr/testify/require"

	storepb "github.com/usememos/memos/proto/gen/store"
	"github.com/usememos/memos/store"
	teststore "github.com/usememos/memos/store/test"
)

func TestVideoPoster(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("video posters require FFmpeg")
	}
	ctx := t.Context()
	st, profile := teststore.NewTestingStoreWithProfile(ctx, t)
	defer st.Close()
	author, err := st.CreateUser(ctx, &store.User{Username: "author", Role: store.RoleAdmin})
	require.NoError(t, err)
	memo, err := st.CreateMemo(ctx, &store.Memo{UID: "clip", CreatorID: author.ID, Visibility: store.Public})
	require.NoError(t, err)
	app := echo.New()
	NewFileServerService(profile, st, "test").RegisterRoutes(app)
	for _, example := range []struct{ name, duration string }{{"longclip", "1.5"}, {"shortclip", "0.16"}} {
		t.Run(example.name, func(t *testing.T) {
			file := example.name + ".mp4"
			path := filepath.Join(profile.Data, file)
			output, err := exec.CommandContext(ctx, "ffmpeg", "-loglevel", "error", "-f", "lavfi", "-i", "testsrc2=size=800x400:duration="+example.duration, "-c:v", "mpeg4", path).CombinedOutput()
			require.NoError(t, err, string(output))
			original, err := os.ReadFile(path)
			require.NoError(t, err)
			a, err := st.CreateAttachment(ctx, &store.Attachment{UID: example.name, Filename: file, Type: "video/mp4", Size: int64(len(original)), CreatorID: author.ID, MemoID: &memo.ID, StorageType: storepb.AttachmentStorageType_LOCAL, Reference: file})
			require.NoError(t, err)
			get := func(thumb bool) *httptest.ResponseRecorder {
				url := "/file/attachments/" + example.name + "/" + file
				if thumb {
					url += "?thumbnail=true"
				}
				req := httptest.NewRequest(http.MethodGet, url, nil)
				if !thumb {
					req.Header.Set("Range", "bytes=0-23")
				}
				rec := httptest.NewRecorder()
				app.ServeHTTP(rec, req)
				return rec
			}
			poster := get(true)
			require.Equal(t, http.StatusOK, poster.Code)
			require.Equal(t, "image/jpeg", poster.Header().Get("Content-Type"))
			info, err := jpeg.DecodeConfig(bytes.NewReader(poster.Body.Bytes()))
			require.NoError(t, err)
			require.Equal(t, 600, info.Width)
			require.Equal(t, 300, info.Height)
			require.Equal(t, poster.Body.Bytes(), get(true).Body.Bytes())
			partial := get(false)
			require.Equal(t, http.StatusPartialContent, partial.Code)
			require.Equal(t, original[:24], partial.Body.Bytes())
			require.FileExists(t, a.ThumbnailPath(profile.Data))
			private := store.Private
			require.NoError(t, st.UpdateMemo(ctx, &store.UpdateMemo{ID: memo.ID, Visibility: &private}))
			require.Equal(t, http.StatusUnauthorized, get(true).Code)
			public := store.Public
			require.NoError(t, st.UpdateMemo(ctx, &store.UpdateMemo{ID: memo.ID, Visibility: &public}))
			require.NoError(t, os.Remove(path))
			require.Equal(t, http.StatusNotFound, get(true).Code)

			// Database objects have to be staged before seeking within them.
			staged, err := (&FileServerService{}).videoPoster(ctx, &store.Attachment{Blob: original, Size: int64(len(original))})
			require.NoError(t, err)
			require.Equal(t, poster.Body.Bytes(), staged)
		})
	}
}

func TestVideoPosterRejectsInvalidAndOversizeInput(t *testing.T) {
	s := &FileServerService{}
	_, err := s.videoPoster(t.Context(), &store.Attachment{Size: maxStagedVideoSize + 1})
	require.ErrorContains(t, err, "staging limit")
	data, err := s.videoPoster(t.Context(), &store.Attachment{Blob: []byte("invalid video")})
	require.Error(t, err)
	require.Empty(t, data)
}
