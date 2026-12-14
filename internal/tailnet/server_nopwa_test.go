package tailnet

import (
	"io"
	"net/http"
	"strings"
	"testing"
	"testing/fstest"
)

// covers: A2
func TestGatewayWithoutEmbeddedPWA(t *testing.T) {
	listener, err := Listen("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	origin := "http://" + listener.Addr().String()
	gateway := newWithStatic(listener, origin, fstest.MapFS{".keep": &fstest.MapFile{}})
	go func() { _ = gateway.Serve() }()
	t.Cleanup(gateway.Close)

	get := func(path string) (int, string) {
		resp, err := http.Get(origin + path)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(body)
	}
	for _, path := range []string{"/", "/pair"} {
		code, body := get(path)
		if code != http.StatusServiceUnavailable || !strings.Contains(body, "scripts/embed-pwa.sh") {
			t.Fatalf("GET %s = %d %q, want 503 mentioning scripts/embed-pwa.sh", path, code, body)
		}
	}
	if code, _ := get("/v2/health"); code != http.StatusOK {
		t.Fatalf("/v2/health = %d, want 200", code)
	}
	if code, _ := get("/api/config"); code != http.StatusOK {
		t.Fatalf("/api/config = %d, want 200", code)
	}
}
