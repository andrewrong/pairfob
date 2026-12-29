package daemon

import (
	"encoding/json"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"pairfob/internal/phone"
)

const testTranscribeKey = "sk-test-secret-key-123"

type typelessCall struct {
	auth   string
	fields map[string]string
	file   []byte
}

// fakeTypeless is a stand-in for the local typeless-rs endpoint. statuses
// lists the status of successive calls (the last one repeats); a 200 answers
// with the given text.
type fakeTypeless struct {
	mu       sync.Mutex
	calls    []typelessCall
	statuses []int
	text     string
	during   func() // when set, runs while a request is in flight
}

func newFakeTypeless(t *testing.T, text string, statuses ...int) *fakeTypeless {
	t.Helper()
	f := &fakeTypeless{text: text, statuses: statuses}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		call := typelessCall{auth: r.Header.Get("Authorization"), fields: map[string]string{}}
		if r.URL.Path == "/v1/audio/transcriptions" && r.Method == http.MethodPost {
			_, params, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
			if err == nil {
				mr := multipart.NewReader(r.Body, params["boundary"])
				for {
					part, err := mr.NextPart()
					if err != nil {
						break
					}
					data, _ := io.ReadAll(part)
					if part.FormName() == "file" {
						call.file = data
					} else {
						call.fields[part.FormName()] = string(data)
					}
				}
			}
		}
		f.mu.Lock()
		idx := len(f.calls)
		f.calls = append(f.calls, call)
		status := f.statuses[min(idx, len(f.statuses)-1)]
		during := f.during
		f.mu.Unlock()
		if during != nil {
			during()
		}
		if status != http.StatusOK {
			http.Error(w, `{"error":"engine_busy"}`, status)
			return
		}
		_, _ = w.Write([]byte(`{"text":"` + f.text + `","raw_text":"RAW"}`))
	}))
	t.Cleanup(srv.Close)
	t.Setenv("PAIRFOB_TRANSCRIBE_URL", srv.URL)
	return f
}

func (f *fakeTypeless) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.calls)
}

func (f *fakeTypeless) call(i int) typelessCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls[i]
}

func transcribeRPC(client *phone.Client, uploadID string) (map[string]any, error) {
	raw, err := client.RPCTimeout("TranscribeAudio", map[string]any{"upload_id": uploadID}, testUploadTimeout)
	if err != nil {
		return nil, err
	}
	var out map[string]any
	_ = json.Unmarshal(raw, &out)
	return out, nil
}

// uploadAudio uploads and commits a small recording over the v2 channel.
func uploadAudio(t *testing.T, client *phone.Client, n int, mimeType string, data []byte) (string, map[string]any) {
	t.Helper()
	uuid := testUUID(900 + n)
	suffix := testUUID(n)[24:]
	beginV2(t, client, uuid, "op_tbegin"+suffix, "rec", data, mimeType, "w0:p1")
	if _, err := writeV2(t, client, uuid, "op_twrite"+suffix, 0, data, "w0:p1"); err != nil {
		t.Fatal(err)
	}
	committed, err := commitV2(t, client, uuid, "op_tcommit"+suffix, "w0:p1")
	if err != nil {
		t.Fatal(err)
	}
	return uuid, committed
}

func transcribeEnv(t *testing.T) {
	t.Helper()
	t.Setenv("KEEPER_SECRETS", t.TempDir())
	t.Setenv("TYPELESS_RS_API_KEY", testTranscribeKey)
}

func fastSleep(engine *Engine) *[]time.Duration {
	var mu sync.Mutex
	var slept []time.Duration
	engine.transcribeSleep = func(d time.Duration) {
		mu.Lock()
		defer mu.Unlock()
		slept = append(slept, d)
	}
	return &slept
}

// covers: A1
func TestTranscribeAudioCallsTypeless(t *testing.T) {
	transcribeEnv(t)
	fake := newFakeTypeless(t, "hello world", http.StatusOK)
	_, _, _, client := uploadFixture(t)
	audio := []byte("RIFF-fake-audio-bytes")
	uuid, _ := uploadAudio(t, client, 1, "audio/webm", audio)

	result, err := transcribeRPC(client, uuid)
	if err != nil {
		t.Fatalf("TranscribeAudio: %v", err)
	}
	if result["text"] != "hello world" {
		t.Fatalf("result = %v, want text from the text field (not raw_text)", result)
	}
	if fake.count() != 1 {
		t.Fatalf("typeless calls = %d, want 1", fake.count())
	}
	call := fake.call(0)
	if call.auth != "Bearer "+testTranscribeKey {
		t.Fatalf("Authorization = %q", call.auth)
	}
	if call.fields["model"] != "default" || call.fields["language"] != "auto" {
		t.Fatalf("form fields = %v", call.fields)
	}
	if string(call.file) != string(audio) {
		t.Fatalf("uploaded file = %q, want %q", call.file, audio)
	}
}

// covers: A2
func TestTranscribeAudioRetriesBusy(t *testing.T) {
	t.Run("recovers after busy", func(t *testing.T) {
		transcribeEnv(t)
		fake := newFakeTypeless(t, "ok now", 503, 503, 200)
		_, _, engine, client := uploadFixture(t)
		slept := fastSleep(engine)
		uuid, _ := uploadAudio(t, client, 2, "audio/webm", []byte("audio"))
		result, err := transcribeRPC(client, uuid)
		if err != nil || result["text"] != "ok now" {
			t.Fatalf("result=%v err=%v", result, err)
		}
		if fake.count() != 3 || len(*slept) != 2 || (*slept)[0] != time.Second || (*slept)[1] != 2*time.Second {
			t.Fatalf("calls=%d slept=%v, want 3 calls and backoff 1s,2s", fake.count(), *slept)
		}
	})
	t.Run("still busy", func(t *testing.T) {
		transcribeEnv(t)
		fake := newFakeTypeless(t, "", 503)
		_, _, engine, client := uploadFixture(t)
		slept := fastSleep(engine)
		uuid, _ := uploadAudio(t, client, 3, "audio/webm", []byte("audio"))
		if _, err := transcribeRPC(client, uuid); err == nil || err.Error() != "transcribe_busy" {
			t.Fatalf("err=%v, want transcribe_busy", err)
		}
		var total time.Duration
		for _, d := range *slept {
			total += d
		}
		if fake.count() < 3 || total > 30*time.Second {
			t.Fatalf("calls=%d total backoff=%v, want several retries within 30s", fake.count(), total)
		}
	})
}

// covers: A2
func TestTranscribeAudioUnavailable(t *testing.T) {
	transcribeEnv(t)
	srv := httptest.NewServer(http.NotFoundHandler())
	url := srv.URL
	srv.Close() // nothing listens any more
	t.Setenv("PAIRFOB_TRANSCRIBE_URL", url)
	_, _, engine, client := uploadFixture(t)
	fastSleep(engine)
	uuid, _ := uploadAudio(t, client, 4, "audio/webm", []byte("audio"))
	_, err := transcribeRPC(client, uuid)
	if err == nil || err.Error() != "transcribe_unavailable" {
		t.Fatalf("err=%v, want transcribe_unavailable", err)
	}
}

// covers: A3
func TestTranscribeKeySources(t *testing.T) {
	run := func(t *testing.T, n int) string {
		t.Helper()
		fake := newFakeTypeless(t, "x", http.StatusOK)
		_, _, _, client := uploadFixture(t)
		uuid, _ := uploadAudio(t, client, n, "audio/webm", []byte("audio"))
		if _, err := transcribeRPC(client, uuid); err != nil {
			t.Fatal(err)
		}
		return fake.call(0).auth
	}
	t.Run("file wins over env", func(t *testing.T) {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, "pairfob.env"), []byte("OTHER=1\nTYPELESS_RS_API_KEY=file-key\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		t.Setenv("KEEPER_SECRETS", dir)
		t.Setenv("TYPELESS_RS_API_KEY", "env-key")
		if got := run(t, 5); got != "Bearer file-key" {
			t.Fatalf("Authorization = %q, want file key", got)
		}
	})
	t.Run("missing file falls back to env", func(t *testing.T) {
		t.Setenv("KEEPER_SECRETS", t.TempDir())
		t.Setenv("TYPELESS_RS_API_KEY", "env-key")
		if got := run(t, 6); got != "Bearer env-key" {
			t.Fatalf("Authorization = %q, want env key", got)
		}
	})
	t.Run("no key sends no header", func(t *testing.T) {
		t.Setenv("KEEPER_SECRETS", t.TempDir())
		t.Setenv("TYPELESS_RS_API_KEY", "")
		if got := run(t, 7); got != "" {
			t.Fatalf("Authorization = %q, want none", got)
		}
	})
	t.Run("key never reaches errors", func(t *testing.T) {
		transcribeEnv(t)
		newFakeTypeless(t, "", 500)
		_, _, _, client := uploadFixture(t)
		uuid, _ := uploadAudio(t, client, 8, "audio/webm", []byte("audio"))
		_, err := transcribeRPC(client, uuid)
		if err == nil || err.Error() != "transcribe_failed" || strings.Contains(err.Error(), testTranscribeKey) {
			t.Fatalf("err=%v, want transcribe_failed without key", err)
		}
	})
}

// covers: A4
func TestTranscribeAudioRejectsBadUpload(t *testing.T) {
	transcribeEnv(t)
	fake := newFakeTypeless(t, "x", http.StatusOK)
	_, _, engine, client := uploadFixture(t)

	if _, err := transcribeRPC(client, testUUID(990)); err == nil || err.Error() != "workspace_not_found" {
		t.Fatalf("unknown upload err=%v, want workspace_not_found", err)
	}

	uuid, _ := uploadAudio(t, client, 10, "audio/webm", []byte("audio"))
	other := attachPhone(t, engine)
	if _, err := transcribeRPC(other, uuid); err == nil || err.Error() != "workspace_not_found" {
		t.Fatalf("other device err=%v, want workspace_not_found", err)
	}

	pending := testUUID(991)
	beginV2(t, client, pending, "op_tpending0000000001", "rec", []byte("audio"), "audio/webm", "w0:p1")
	if _, err := transcribeRPC(client, pending); err == nil || err.Error() != "conflict" {
		t.Fatalf("uncommitted err=%v, want conflict", err)
	}

	text, _ := uploadAudio(t, client, 11, "image/png", []byte("not audio"))
	if _, err := transcribeRPC(client, text); err == nil || err.Error() != "invalid_argument" {
		t.Fatalf("non-audio err=%v, want invalid_argument", err)
	}
	if fake.count() != 0 {
		t.Fatalf("typeless was called %d times for rejected uploads", fake.count())
	}
}

// covers: A4
func TestTranscribeAudioDeletesRecording(t *testing.T) {
	for name, status := range map[string]int{"success": 200, "failure": 500} {
		t.Run(name, func(t *testing.T) {
			transcribeEnv(t)
			newFakeTypeless(t, "x", status)
			_, _, _, client := uploadFixture(t)
			uuid, committed := uploadAudio(t, client, 12, "audio/webm", []byte("audio"))
			path, _ := committed["path"].(string)
			if _, err := os.Stat(path); err != nil {
				t.Fatalf("recording missing before transcribe: %v", err)
			}
			_, _ = transcribeRPC(client, uuid)
			if _, err := os.Stat(path); !os.IsNotExist(err) {
				t.Fatalf("recording still present after transcribe (%s): %v", name, err)
			}
		})
	}
}

// covers: A6
func TestTranscribeAudioRefusesNonRegularRecording(t *testing.T) {
	cases := map[string]func(t *testing.T, path string){
		"symlink": func(t *testing.T, path string) {
			other := filepath.Join(t.TempDir(), "other.webm")
			if err := os.WriteFile(other, []byte("not this recording"), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(other, path); err != nil {
				t.Fatal(err)
			}
		},
		"directory": func(t *testing.T, path string) {
			if err := os.Mkdir(path, 0o700); err != nil {
				t.Fatal(err)
			}
		},
	}
	for name, replace := range cases {
		t.Run(name, func(t *testing.T) {
			transcribeEnv(t)
			fake := newFakeTypeless(t, "x", http.StatusOK)
			_, _, _, client := uploadFixture(t)
			uuid, committed := uploadAudio(t, client, 13, "audio/webm", []byte("audio"))
			path, _ := committed["path"].(string)
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
			replace(t, path)

			if _, err := transcribeRPC(client, uuid); err == nil || err.Error() != "transcribe_failed" {
				t.Fatalf("err=%v, want transcribe_failed", err)
			}
			if fake.count() != 0 {
				t.Fatalf("typeless was called %d times", fake.count())
			}
		})
	}
}
