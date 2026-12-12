package frontend

import (
	"bytes"
	"compress/gzip"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/labstack/echo/v5"
	"github.com/stretchr/testify/require"
)

func TestSPACacheAndCompression(t *testing.T) {
	e := echo.New()
	const js = "/assets/index-aBcDE123.js"
	serveFiles(e, fstest.MapFS{
		"index.html":      {Data: []byte("shell")},
		js[1:]:            {Data: []byte("script")},
		js[1:] + ".gz":    {Data: []byte("compressed")},
		"assets/icon.svg": {Data: []byte("image")},
	})
	e.GET("/healthz", func(c *echo.Context) error { return c.String(200, "ready") })
	for _, tc := range []struct {
		path, accept string
		status       int
		body         string
		immutable    bool
	}{
		{"/", "", 200, "shell", false}, {"/index.html", "", 200, "shell", false}, {"/calendar?date=2026-12-05", "", 200, "shell", false},
		{"/memories", "", 200, "shell", false}, {"/assets/icon.svg", "", 200, "image", false}, {"/assets/missing-abcdefgh.js", "", 404, "", false},
		{js, "gzip", 200, "compressed", true}, {js, "br, gzip;q=0", 200, "script", true}, {js, "br, gzip; q=0.8", 200, "compressed", true},
		{js, "", 200, "script", true}, {"/healthz", "gzip", 200, "ready", false},
	} {
		req := httptest.NewRequest(http.MethodGet, tc.path, nil)
		req.Header.Set("Accept-Encoding", tc.accept)
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, req)
		require.Equal(t, tc.status, rec.Code, tc.path)
		if tc.body != "" {
			require.Equal(t, tc.body, rec.Body.String(), tc.path)
		}
		if tc.immutable {
			require.Contains(t, rec.Header().Get("Cache-Control"), "immutable")
		} else if tc.path != "/healthz" {
			require.Contains(t, rec.Header().Get("Cache-Control"), "no-store")
		}
		require.Equal(t, tc.body == "compressed", rec.Header().Get("Content-Encoding") == "gzip")
	}
	for _, verb := range []string{http.MethodGet, http.MethodHead} {
		req := httptest.NewRequest(verb, js, nil)
		req.Header.Set("Accept-Encoding", "gzip")
		rec := httptest.NewRecorder()
		e.ServeHTTP(rec, req)
		require.Equal(t, http.StatusOK, rec.Code)
		require.Contains(t, rec.Header().Get("Vary"), "Accept-Encoding")
		require.Equal(t, "10", rec.Header().Get("Content-Length"))
		if verb == http.MethodHead {
			require.Empty(t, rec.Body.Bytes())
		}
	}
}

func TestEmbeddedAssetsMatch(t *testing.T) {
	files, err := fs.Glob(embeddedFiles, "dist/assets/*.gz")
	require.NoError(t, err)
	for _, name := range files {
		compressed, err := embeddedFiles.ReadFile(name)
		require.NoError(t, err)
		reader, err := gzip.NewReader(bytes.NewReader(compressed))
		require.NoError(t, err)
		actual, err := io.ReadAll(reader)
		require.NoError(t, err)
		require.NoError(t, reader.Close())
		source, err := embeddedFiles.ReadFile(strings.TrimSuffix(name, ".gz"))
		require.NoError(t, err)
		require.True(t, bytes.Equal(source, actual), name)
		require.False(t, bytes.Contains(source, []byte("__VITE_PRELOAD__")), name)
	}
}
