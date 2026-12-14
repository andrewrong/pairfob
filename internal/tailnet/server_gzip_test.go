package tailnet

import (
	"bytes"
	"compress/gzip"
	"io"
	"io/fs"
	"net/http"
	"path"
	"strings"
	"testing"
)

func startGzipGateway(t *testing.T) string {
	t.Helper()
	listener, err := Listen("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	origin := "http://" + listener.Addr().String()
	gateway := New(listener, origin)
	go func() { _ = gateway.Serve() }()
	t.Cleanup(gateway.Close)
	return origin
}

// rawGet issues a request without Go's transparent gzip handling.
func rawGet(t *testing.T, url, acceptEncoding string) (*http.Response, []byte) {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	if acceptEncoding != "" {
		req.Header.Set("Accept-Encoding", acceptEncoding)
	}
	client := &http.Client{Transport: &http.Transport{DisableCompression: true}}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp, body
}

func assetsByExt(t *testing.T, exts ...string) []string {
	t.Helper()
	entries, err := fs.ReadDir(uiFiles, "ui/generated/assets")
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range entries {
		for _, x := range exts {
			if path.Ext(e.Name()) == x {
				out = append(out, e.Name())
			}
		}
	}
	return out
}

func TestGatewayGzipsTextAssets(t *testing.T) {
	requireEmbeddedUI(t)
	// covers: A1
	origin := startGzipGateway(t)
	names := assetsByExt(t, ".js", ".css")
	if len(names) == 0 {
		t.Fatal("no js/css assets embedded")
	}
	for _, name := range names {
		want, err := fs.ReadFile(uiFiles, "ui/generated/assets/"+name)
		if err != nil {
			t.Fatal(err)
		}
		resp, body := rawGet(t, origin+"/assets/"+name, "gzip")
		if got := resp.Header.Get("Content-Encoding"); got != "gzip" {
			t.Fatalf("%s Content-Encoding = %q", name, got)
		}
		if got := resp.Header.Get("Vary"); !strings.Contains(got, "Accept-Encoding") {
			t.Fatalf("%s Vary = %q", name, got)
		}
		if got := resp.Header.Get("Cache-Control"); got != "public, max-age=31536000, immutable" {
			t.Fatalf("%s Cache-Control = %q", name, got)
		}
		zr, err := gzip.NewReader(bytes.NewReader(body))
		if err != nil {
			t.Fatalf("%s gzip: %v", name, err)
		}
		got, err := io.ReadAll(zr)
		if err != nil || !bytes.Equal(got, want) {
			t.Fatalf("%s decompressed mismatch (err=%v)", name, err)
		}
		if len(body) >= len(want) {
			t.Fatalf("%s not smaller: %d >= %d", name, len(body), len(want))
		}
	}
}

func TestGatewayServesIdentityWithoutGzip(t *testing.T) {
	requireEmbeddedUI(t)
	// covers: A2
	origin := startGzipGateway(t)
	name := assetsByExt(t, ".js")[0]
	want, err := fs.ReadFile(uiFiles, "ui/generated/assets/"+name)
	if err != nil {
		t.Fatal(err)
	}
	for _, ae := range []string{"", "identity", "br"} {
		resp, body := rawGet(t, origin+"/assets/"+name, ae)
		if got := resp.Header.Get("Content-Encoding"); got != "" {
			t.Fatalf("Accept-Encoding %q: Content-Encoding = %q", ae, got)
		}
		if !bytes.Equal(body, want) {
			t.Fatalf("Accept-Encoding %q: body differs from embedded file", ae)
		}
	}
}

func TestGatewayGzipScope(t *testing.T) {
	requireEmbeddedUI(t)
	// covers: A3
	origin := startGzipGateway(t)
	resp, body := rawGet(t, origin+"/", "gzip")
	if resp.Header.Get("Content-Encoding") != "gzip" || resp.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("html: encoding=%q cache=%q", resp.Header.Get("Content-Encoding"), resp.Header.Get("Cache-Control"))
	}
	zr, err := gzip.NewReader(bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	html, _ := io.ReadAll(zr)
	wantHTML, _ := fs.ReadFile(uiFiles, "ui/generated/index.html")
	if !bytes.Equal(html, wantHTML) {
		t.Fatal("html decompressed mismatch")
	}

	resp, _ = rawGet(t, origin+"/api/config", "gzip")
	if resp.Header.Get("Content-Encoding") != "" || resp.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("config: encoding=%q cache=%q", resp.Header.Get("Content-Encoding"), resp.Header.Get("Cache-Control"))
	}

	for _, name := range assetsByExt(t, ".png", ".webp", ".woff2", ".woff") {
		resp, _ = rawGet(t, origin+"/assets/"+name, "gzip")
		if resp.Header.Get("Content-Encoding") != "" {
			t.Fatalf("%s Content-Encoding = %q", name, resp.Header.Get("Content-Encoding"))
		}
		if resp.Header.Get("Cache-Control") != "public, max-age=31536000, immutable" {
			t.Fatalf("%s cache = %q", name, resp.Header.Get("Cache-Control"))
		}
	}
}
