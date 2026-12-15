package daemon

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// covers: A3
func TestTranscribeTraceDisabled(t *testing.T) {
	transcribeEnv(t)
	t.Setenv("PAIRFOB_OTLP_TRACES_ENDPOINT", "")
	newFakeTypeless(t, "still here", http.StatusOK)
	_, _, _, client := uploadFixture(t)
	uuid, _ := uploadAudio(t, client, 40, "audio/webm", []byte("audio"))
	out, err := transcribeTimed(client, uuid, map[string]any{"record_ms": 1, "upload_ms": 1})
	if err != nil || out["text"] != "still here" {
		t.Fatalf("out=%v err=%v", out, err)
	}
}

// covers: A3
func TestTranscribeTraceExportFailure(t *testing.T) {
	transcribeEnv(t)
	dead := httptest.NewServer(http.NotFoundHandler())
	url := dead.URL
	dead.Close()
	t.Setenv("PAIRFOB_OTLP_TRACES_ENDPOINT", url+"/v1/traces")
	newFakeTypeless(t, "still here", http.StatusOK)
	_, _, _, client := uploadFixture(t)
	uuid, _ := uploadAudio(t, client, 41, "audio/webm", []byte("audio"))
	out, err := transcribeTimed(client, uuid, map[string]any{"record_ms": 1, "upload_ms": 1})
	if err != nil || out["text"] != "still here" {
		t.Fatalf("out=%v err=%v", out, err)
	}
}
