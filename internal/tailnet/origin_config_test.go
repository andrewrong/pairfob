package tailnet

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/fstest"

	"pairfob/internal/daemon"
	"pairfob/internal/runtime"
)

// Old cached phone pages validate /api/config exactly.
func TestOriginConfigFieldsStable(t *testing.T) {
	listener, err := Listen("127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	g := New(listener, "http://"+listener.Addr().String())
	g.Attach(daemon.NewEngine(nil, g, runtime.NewFake()))
	t.Cleanup(g.Close)
	rec := httptest.NewRecorder()
	g.handler(fstest.MapFS{}).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/config", nil))
	var got map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{"protocol": float64(2), "build": "tailnet", "p2p": false, "push": false, "release_check": false, "telemetry": false}
	if len(got) != len(want) {
		t.Fatalf("fields = %v, want %v", got, want)
	}
	for k, v := range want {
		if got[k] != v {
			t.Fatalf("%s = %v, want %v", k, got[k], v)
		}
	}
}
