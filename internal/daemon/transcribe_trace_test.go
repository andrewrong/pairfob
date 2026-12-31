package daemon

import (
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"pairfob/internal/phone"
)

// --- minimal protobuf reader, independent of the production encoder ---

type pbField struct {
	num  int
	wire int
	v    uint64
	b    []byte
}

func pbParse(t *testing.T, data []byte) []pbField {
	t.Helper()
	var out []pbField
	for len(data) > 0 {
		key, n := binary.Uvarint(data)
		if n <= 0 {
			t.Fatalf("bad protobuf key")
		}
		data = data[n:]
		f := pbField{num: int(key >> 3), wire: int(key & 7)}
		switch f.wire {
		case 0:
			f.v, n = binary.Uvarint(data)
			if n <= 0 {
				t.Fatalf("bad varint")
			}
			data = data[n:]
		case 1:
			if len(data) < 8 {
				t.Fatalf("short fixed64")
			}
			f.v = binary.LittleEndian.Uint64(data)
			data = data[8:]
		case 2:
			l, n := binary.Uvarint(data)
			if n <= 0 || uint64(len(data)-n) < l {
				t.Fatalf("bad length")
			}
			f.b = data[n : n+int(l)]
			data = data[n+int(l):]
		default:
			t.Fatalf("unsupported wire type %d", f.wire)
		}
		out = append(out, f)
	}
	return out
}

func pbSub(t *testing.T, fs []pbField, num int) [][]pbField {
	t.Helper()
	var out [][]pbField
	for _, f := range fs {
		if f.num == num && f.wire == 2 {
			out = append(out, pbParse(t, f.b))
		}
	}
	return out
}

func pbBytes(fs []pbField, num int) []byte {
	for _, f := range fs {
		if f.num == num && f.wire == 2 {
			return f.b
		}
	}
	return nil
}

func pbNum(fs []pbField, num int) uint64 {
	for _, f := range fs {
		if f.num == num && f.wire != 2 {
			return f.v
		}
	}
	return 0
}

func pbAttrs(t *testing.T, fs []pbField, num int) map[string]any {
	t.Helper()
	out := map[string]any{}
	for _, kv := range pbSub(t, fs, num) {
		val := pbSub(t, kv, 2)
		if len(val) != 1 {
			t.Fatalf("attribute without value")
		}
		key := string(pbBytes(kv, 1))
		if s := pbBytes(val[0], 1); s != nil {
			out[key] = string(s)
		} else {
			out[key] = int64(pbNum(val[0], 3))
		}
	}
	return out
}

type testSpan struct {
	name, id, parent, trace string
	start, end              uint64
	attrs                   map[string]any
	status                  uint64 // 1 ok, 2 error
}

type decodedExport struct {
	service string
	spans   map[string]testSpan
}

func decodeExport(t *testing.T, body []byte) decodedExport {
	t.Helper()
	out := decodedExport{spans: map[string]testSpan{}}
	for _, rs := range pbSub(t, pbParse(t, body), 1) {
		for _, res := range pbSub(t, rs, 1) {
			if v, ok := pbAttrs(t, res, 1)["service.name"].(string); ok {
				out.service = v
			}
		}
		for _, ss := range pbSub(t, rs, 2) {
			for _, sp := range pbSub(t, ss, 2) {
				s := testSpan{
					name:   string(pbBytes(sp, 5)),
					id:     hex.EncodeToString(pbBytes(sp, 2)),
					parent: hex.EncodeToString(pbBytes(sp, 4)),
					trace:  hex.EncodeToString(pbBytes(sp, 1)),
					start:  pbNum(sp, 7),
					end:    pbNum(sp, 8),
					attrs:  pbAttrs(t, sp, 9),
				}
				for _, status := range pbSub(t, sp, 15) {
					s.status = pbNum(status, 3)
				}
				out.spans[s.name] = s
			}
		}
	}
	return out
}

type otlpSink struct {
	bodies chan []byte
	ctype  chan string
}

func newOTLPSink(t *testing.T) *otlpSink {
	t.Helper()
	s := &otlpSink{bodies: make(chan []byte, 8), ctype: make(chan string, 8)}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		s.ctype <- r.Header.Get("Content-Type")
		s.bodies <- b
	}))
	t.Cleanup(srv.Close)
	t.Setenv("PAIRFOB_OTLP_TRACES_ENDPOINT", srv.URL+"/insert/opentelemetry/v1/traces")
	return s
}

func (s *otlpSink) next(t *testing.T) []byte {
	t.Helper()
	select {
	case b := <-s.bodies:
		return b
	case <-time.After(5 * time.Second):
		t.Fatal("no OTLP export received")
		return nil
	}
}

func transcribeTimed(client *phone.Client, uploadID string, timing map[string]any) (map[string]any, error) {
	params := map[string]any{"upload_id": uploadID}
	if timing != nil {
		params["client_timing"] = timing
	}
	raw, err := client.RPCTimeout("TranscribeAudio", params, testUploadTimeout)
	if err != nil {
		return nil, err
	}
	var out map[string]any
	_ = json.Unmarshal(raw, &out)
	return out, nil
}

// covers: A1
func TestTranscribeTrace(t *testing.T) {
	transcribeEnv(t)
	newFakeTypeless(t, "hello world", http.StatusOK)
	sink := newOTLPSink(t)
	_, _, _, client := uploadFixture(t)
	uuid, _ := uploadAudio(t, client, 20, "audio/webm", []byte("audio"))
	if _, err := transcribeTimed(client, uuid, map[string]any{"record_ms": 1500, "upload_ms": 300}); err != nil {
		t.Fatal(err)
	}
	body := sink.next(t)
	if ct := <-sink.ctype; ct != "application/x-protobuf" {
		t.Fatalf("Content-Type = %q", ct)
	}
	got := decodeExport(t, body)
	if got.service != "pairfob" {
		t.Fatalf("service.name = %q", got.service)
	}
	for _, name := range []string{"voice.transcribe", "phone.record", "phone.upload", "typeless.request"} {
		if _, ok := got.spans[name]; !ok {
			t.Fatalf("span %s missing; got %v", name, got.spans)
		}
	}
	root := got.spans["voice.transcribe"]
	if root.parent != "" || len(root.trace) != 32 || len(root.id) != 16 {
		t.Fatalf("bad root span %+v", root)
	}
	for _, name := range []string{"phone.record", "phone.upload", "typeless.request"} {
		s := got.spans[name]
		if s.parent != root.id || s.trace != root.trace {
			t.Fatalf("%s parent=%s trace=%s, want %s/%s", name, s.parent, s.trace, root.id, root.trace)
		}
	}
	if d := got.spans["phone.record"].end - got.spans["phone.record"].start; d != 1500*1e6 {
		t.Fatalf("phone.record duration = %d ns", d)
	}
	if d := got.spans["phone.upload"].end - got.spans["phone.upload"].start; d != 300*1e6 {
		t.Fatalf("phone.upload duration = %d ns", d)
	}
	if got.spans["typeless.request"].attrs["http.status_code"] != int64(200) {
		t.Fatalf("typeless attrs = %v", got.spans["typeless.request"].attrs)
	}
	if root.attrs["result.chars"] != int64(len("hello world")) || root.attrs["error.kind"] != "none" {
		t.Fatalf("root attrs = %v", root.attrs)
	}
}

// covers: A2
func TestTranscribeTraceLeaksNothing(t *testing.T) {
	transcribeEnv(t)
	const sentinel = "SENTINEL-TRANSCRIPT-TEXT"
	typeless := newFakeTypeless(t, sentinel, http.StatusOK)
	_ = typeless
	sink := newOTLPSink(t)
	_, _, _, client := uploadFixture(t)
	uuid, committed := uploadAudio(t, client, 21, "audio/webm", []byte("audio"))
	path, _ := committed["path"].(string)
	if _, err := transcribeTimed(client, uuid, map[string]any{"record_ms": 10, "upload_ms": 5}); err != nil {
		t.Fatal(err)
	}
	body := string(sink.next(t))
	for _, secret := range []string{sentinel, path, uuid, "127.0.0.1", "http://", testTranscribeKey} {
		if secret != "" && strings.Contains(body, secret) {
			t.Fatalf("export leaks %q", secret)
		}
	}
}

// covers: A4
func TestTranscribeRequestID(t *testing.T) {
	transcribeEnv(t)
	var header string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		header = r.Header.Get("X-Request-Id")
		_, _ = w.Write([]byte(`{"text":"x"}`))
	}))
	t.Cleanup(srv.Close)
	t.Setenv("PAIRFOB_TRANSCRIBE_URL", srv.URL)
	sink := newOTLPSink(t)
	_, _, _, client := uploadFixture(t)
	uuid, _ := uploadAudio(t, client, 22, "audio/webm", []byte("audio"))
	if _, err := transcribeTimed(client, uuid, nil); err != nil {
		t.Fatal(err)
	}
	got := decodeExport(t, sink.next(t))
	id, _ := got.spans["typeless.request"].attrs["request.id"].(string)
	if len(id) != 32 || id != header {
		t.Fatalf("request.id attr=%q header=%q, want equal 32 hex chars", id, header)
	}
	if _, err := hex.DecodeString(id); err != nil {
		t.Fatalf("request id not hex: %v", err)
	}
	if _, ok := got.spans["phone.record"]; ok {
		t.Fatal("phone.record must be absent without client_timing")
	}
}

// covers: A5
func TestTranscribeClientTimingOptional(t *testing.T) {
	transcribeEnv(t)
	newFakeTypeless(t, "fine", http.StatusOK)
	_, _, _, client := uploadFixture(t)
	for i, timing := range []map[string]any{nil, {"record_ms": 1, "upload_ms": 2}} {
		uuid, _ := uploadAudio(t, client, 30+i, "audio/webm", []byte("audio"))
		out, err := transcribeTimed(client, uuid, timing)
		if err != nil || out["text"] != "fine" {
			t.Fatalf("timing=%v: out=%v err=%v", timing, out, err)
		}
	}
	uuid, _ := uploadAudio(t, client, 32, "audio/webm", []byte("audio"))
	if _, err := transcribeTimed(client, uuid, map[string]any{"record_ms": 600001, "upload_ms": 0}); err == nil {
		t.Fatal("record_ms above 600000 must be rejected")
	}
}

func captureTraceparent(t *testing.T) *[]string {
	t.Helper()
	got := new([]string)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*got = append(*got, r.Header.Get("traceparent"))
		_, _ = w.Write([]byte(`{"text":"tp"}`))
	}))
	t.Cleanup(srv.Close)
	t.Setenv("PAIRFOB_TRANSCRIBE_URL", srv.URL)
	return got
}

// covers: A1
func TestTranscribeTraceparent(t *testing.T) {
	transcribeEnv(t)
	seen := captureTraceparent(t)
	sink := newOTLPSink(t)
	_, _, _, client := uploadFixture(t)
	uuid, _ := uploadAudio(t, client, 40, "audio/webm", []byte("audio"))
	if _, err := transcribeTimed(client, uuid, nil); err != nil {
		t.Fatal(err)
	}
	got := decodeExport(t, sink.next(t))
	req := got.spans["typeless.request"]
	want := "00-" + req.trace + "-" + req.id + "-01"
	if len(*seen) != 1 || (*seen)[0] != want {
		t.Fatalf("traceparent = %v, want %q", *seen, want)
	}
	if len(req.trace) != 32 || len(req.id) != 16 {
		t.Fatalf("bad ids %q %q", req.trace, req.id)
	}
}

// covers: A2
func TestTranscribeNoTraceparentWhenDisabled(t *testing.T) {
	transcribeEnv(t)
	t.Setenv("PAIRFOB_OTLP_TRACES_ENDPOINT", "")
	seen := captureTraceparent(t)
	_, _, _, client := uploadFixture(t)
	uuid, _ := uploadAudio(t, client, 41, "audio/webm", []byte("audio"))
	out, err := transcribeTimed(client, uuid, nil)
	if err != nil || out["text"] != "tp" {
		t.Fatalf("out=%v err=%v", out, err)
	}
	if len(*seen) != 1 || (*seen)[0] != "" {
		t.Fatalf("traceparent = %v, want none", *seen)
	}
}
