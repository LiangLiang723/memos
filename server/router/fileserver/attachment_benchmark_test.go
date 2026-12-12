package fileserver

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/labstack/echo/v5"
	"github.com/stretchr/testify/require"

	"github.com/usememos/memos/internal/profile"
	"github.com/usememos/memos/internal/version"
	storepb "github.com/usememos/memos/proto/gen/store"
	"github.com/usememos/memos/store"
	"github.com/usememos/memos/store/db"
)

// BenchmarkLocalAttachmentRange includes Echo routing, SQLite lookup, access
// checks and serving a verified 64 KiB slice. No external network is involved.
func BenchmarkLocalAttachmentRange(b *testing.B) {
	for _, size := range []int{8, 64, 128} {
		b.Run(fmt.Sprintf("%dMiB", size), func(b *testing.B) {
			ctx := b.Context()
			dir := b.TempDir()
			cfg := &profile.Profile{Data: dir, Driver: "sqlite", DSN: filepath.Join(dir, "fixture.db"), Version: version.GetCurrentVersion()}
			driver, err := db.NewDBDriver(cfg)
			require.NoError(b, err)
			st := store.New(driver, cfg)
			defer st.Close()
			require.NoError(b, st.Migrate(ctx))
			u, err := st.CreateUser(ctx, &store.User{Username: "owner", Role: store.RoleAdmin})
			require.NoError(b, err)
			m, err := st.CreateMemo(ctx, &store.Memo{UID: "sample", CreatorID: u.ID, Visibility: store.Public})
			require.NoError(b, err)
			const filename = "archive.bin"
			f, err := os.Create(filepath.Join(dir, filename))
			require.NoError(b, err)
			block := bytes.Repeat([]byte("local-range-test"), (1<<20)/16)
			for range size {
				_, err = f.Write(block)
				require.NoError(b, err)
			}
			require.NoError(b, f.Close())
			_, err = st.CreateAttachment(ctx, &store.Attachment{UID: "asset", CreatorID: u.ID, Filename: filename,
				Type: "application/octet-stream", Size: int64(size) << 20, MemoID: &m.ID, StorageType: storepb.AttachmentStorageType_LOCAL, Reference: filename})
			require.NoError(b, err)
			app := echo.New()
			NewFileServerService(cfg, st, "benchmark").RegisterRoutes(app)
			request := func() {
				req := httptest.NewRequest(http.MethodGet, "/file/attachments/asset/archive.bin", nil)
				req.Header.Set("Range", "bytes=1048576-1114111")
				rec := httptest.NewRecorder()
				app.ServeHTTP(rec, req)
				if rec.Code != http.StatusPartialContent || !bytes.Equal(rec.Body.Bytes(), block[:65536]) {
					b.Fatalf("incorrect range: status=%d bytes=%d", rec.Code, rec.Body.Len())
				}
			}
			request()
			b.ReportAllocs()
			for b.Loop() {
				request()
			}
		})
	}
}
