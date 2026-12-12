package tailnet

import (
	"bytes"
	"compress/gzip"
	"io/fs"
	"net/http"
	"path"
	"strconv"
	"strings"
	"sync"
)

// gzipCache compresses embedded static files on first request and keeps the
// result by path. The embedded files never change, so entries never expire.
type gzipCache struct {
	mu      sync.Mutex
	entries map[string][]byte
}

func compressibleExt(ext string) bool {
	switch ext {
	case ".js", ".mjs", ".css", ".html", ".svg", ".json", ".webmanifest":
		return true
	}
	return false
}

func acceptsGzip(r *http.Request) bool {
	for _, v := range r.Header.Values("Accept-Encoding") {
		for _, part := range strings.Split(v, ",") {
			name, params, _ := strings.Cut(strings.TrimSpace(part), ";")
			if !strings.EqualFold(strings.TrimSpace(name), "gzip") {
				continue
			}
			q := strings.ReplaceAll(strings.ToLower(params), " ", "")
			if q == "q=0" || strings.HasPrefix(q, "q=0.0") && strings.Trim(q[2:], "0.") == "" {
				continue
			}
			return true
		}
	}
	return false
}

// serve writes the gzipped file at urlPath and reports whether it did. It
// returns false when the request or file is not eligible, leaving w untouched.
func (c *gzipCache) serve(w http.ResponseWriter, r *http.Request, static fs.FS) bool {
	urlPath := path.Clean(r.URL.Path)
	if urlPath == "/" {
		urlPath = "/index.html"
	}
	if !compressibleExt(path.Ext(urlPath)) {
		return false
	}
	w.Header().Add("Vary", "Accept-Encoding")
	if !acceptsGzip(r) {
		return false
	}
	name := strings.TrimPrefix(urlPath, "/")
	body, ok := c.get(name, static)
	if !ok {
		return false
	}
	h := w.Header()
	h.Set("Content-Encoding", "gzip")
	h.Set("Content-Type", contentType(name))
	h.Set("Content-Length", strconv.Itoa(len(body)))
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = w.Write(body)
	}
	return true
}

func contentType(name string) string {
	switch path.Ext(name) {
	case ".js", ".mjs":
		return "text/javascript; charset=utf-8"
	case ".css":
		return "text/css; charset=utf-8"
	case ".html":
		return "text/html; charset=utf-8"
	case ".svg":
		return "image/svg+xml"
	case ".json":
		return "application/json"
	}
	return "application/manifest+json"
}

func (c *gzipCache) get(name string, static fs.FS) ([]byte, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if b, ok := c.entries[name]; ok {
		return b, true
	}
	raw, err := fs.ReadFile(static, name)
	if err != nil {
		return nil, false
	}
	var buf bytes.Buffer
	zw, _ := gzip.NewWriterLevel(&buf, gzip.BestCompression)
	if _, err := zw.Write(raw); err != nil || zw.Close() != nil {
		return nil, false
	}
	if c.entries == nil {
		c.entries = map[string][]byte{}
	}
	c.entries[name] = buf.Bytes()
	return buf.Bytes(), true
}
