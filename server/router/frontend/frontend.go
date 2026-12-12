package frontend

import (
	"context"
	"embed"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"path"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/labstack/echo/v5"
	"github.com/labstack/echo/v5/middleware"

	"github.com/usememos/memos/internal/profile"
	"github.com/usememos/memos/store"
)

//go:embed dist/*
var embeddedFiles embed.FS

var hashedAsset = regexp.MustCompile(`^/assets/[^/]+-[a-zA-Z0-9_-]{8,}\.[a-zA-Z0-9]+$`)

type FrontendService struct {
	Profile *profile.Profile
	Store   *store.Store
}

func NewFrontendService(profile *profile.Profile, store *store.Store) *FrontendService {
	return &FrontendService{Profile: profile, Store: store}
}

// Serve installs the embedded SPA and precompressed, fingerprinted assets.
func (*FrontendService) Serve(_ context.Context, e *echo.Echo) {
	files, err := fs.Sub(embeddedFiles, "dist")
	if err != nil {
		panic(err)
	}
	serveFiles(e, files)
}

func serveFiles(e *echo.Echo, files fs.FS) {
	static := middleware.StaticWithConfig(middleware.StaticConfig{Filesystem: files, HTML5: true})
	e.Use(func(next echo.HandlerFunc) echo.HandlerFunc {
		serve := static(next)
		return func(c *echo.Context) error {
			req := c.Request()
			p := req.URL.Path // The router can report the same wildcard for /, /calendar and assets.
			if req.Method != http.MethodGet && req.Method != http.MethodHead || strings.HasPrefix(p, "/api/") || strings.HasPrefix(p, "/memos.api.v1.") ||
				strings.HasPrefix(p, "/file/") || strings.HasPrefix(p, "/mcp") || strings.HasPrefix(p, "/rss") || p == "/healthz" {
				return next(c)
			}
			h := c.Response().Header()
			h.Set(echo.HeaderCacheControl, "no-cache, no-store, must-revalidate")
			if !strings.HasPrefix(p, "/assets/") {
				return serve(c)
			}
			name := strings.TrimPrefix(p, "/")
			// A missing JS chunk must not receive an immutable HTML fallback.
			f, err := fs.Stat(files, name)
			if err != nil || f.IsDir() || strings.HasSuffix(name, ".gz") {
				return echo.ErrNotFound
			}
			if hashedAsset.MatchString(p) {
				h.Set(echo.HeaderCacheControl, "public, max-age=31536000, immutable")
			}
			if ext := path.Ext(name); ext == ".js" || ext == ".css" {
				h.Add(echo.HeaderVary, "Accept-Encoding")
				if req.Header.Get("Range") == "" && acceptsGzip(req.Header.Get("Accept-Encoding")) {
					if compressed, err := files.Open(name + ".gz"); err == nil {
						defer compressed.Close()
						// embed.FS supports seeking. Stream it directly without a
						// separate copy of the entire bundle for each page load.
						src, ok := compressed.(io.ReadSeeker)
						if info, err := compressed.Stat(); ok && err == nil && info.Mode().IsRegular() {
							h.Set("Content-Encoding", "gzip")
							h.Set("Content-Type", mime.TypeByExtension(ext))
							h.Set("Content-Length", strconv.FormatInt(info.Size(), 10))
							http.ServeContent(c.Response(), req, name, time.Time{}, src)
							return nil
						}
					}
				}
			}
			return serve(c)
		}
	})
}

func acceptsGzip(value string) bool {
	for _, encoding := range strings.Split(value, ",") {
		typ, params, _ := strings.Cut(strings.TrimSpace(encoding), ";")
		if !strings.EqualFold(strings.TrimSpace(typ), "gzip") {
			continue
		}
		if params == "" {
			return true
		}
		key, val, _ := strings.Cut(strings.TrimSpace(params), "=")
		q, err := strconv.ParseFloat(strings.TrimSpace(val), 64)
		return strings.EqualFold(key, "q") && err == nil && q > 0 && q <= 1
	}
	return false
}
