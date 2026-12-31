package daemon

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"pairfob/internal/crypto/aead"
	"pairfob/internal/mux"
	"pairfob/internal/phone"
	"pairfob/internal/runtime"
)

// herdrOpenRuntime is the fake runtime with terminals opened by the real Herdr
// bridge against a script.
// Herdr is embedded one level down, so the fake wins every method they share.
type herdrOpenRuntime struct {
	*runtime.Fake
	herdrBridge
}

type herdrBridge struct{ *runtime.Herdr }

func (r herdrOpenRuntime) OpenTerminal(ctx context.Context, open runtime.TerminalOpen) (runtime.TerminalController, error) {
	return r.herdrBridge.OpenTerminal(ctx, open)
}

// failingHerdrRuntime opens terminals with a program that answers --version with
// the given shell command and otherwise fails like a client that lost its server.
func failingHerdrRuntime(t *testing.T, version string) (herdrOpenRuntime, string) {
	t.Helper()
	sample, err := filepath.Abs("../runtime/testdata/herdr-control-stderr.fake.txt")
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "herdr-fixture")
	body := "#!/bin/sh\nif [ \"$1\" = --version ]; then " + version + "; exit 0; fi\ncat '" + sample + "' >&2\nexit 1\n"
	if err := os.WriteFile(path, []byte(body), 0o700); err != nil {
		t.Fatal(err)
	}
	fake := runtime.NewFake()
	second := fake.Snap.Panes[0]
	second.PaneID = "w0:p2"
	fake.Snap.Panes = append(fake.Snap.Panes, second)
	herdr := runtime.NewHerdr("/unused.sock")
	herdr.TerminalBinary = path
	return herdrOpenRuntime{Fake: fake, herdrBridge: herdrBridge{herdr}}, path
}

func failingHerdr(t *testing.T, version string) (*Engine, *phone.Client, string) {
	t.Helper()
	rt, path := failingHerdrRuntime(t, version)
	engine, client := runtimeRPCClient(t, rt)
	return engine, client, path
}

func openTerminal(client *phone.Client, pane string) error {
	_, err := client.RPC("TerminalOpen", map[string]any{
		"operation_id": terminalOperation(0), "pane_id": pane, "cols": 80, "rows": 24, "takeover": false,
	})
	return err
}

type logLines chan string

func (l logLines) Write(p []byte) (int, error) {
	l <- string(p)
	return len(p), nil
}

// captureLogLines receives log lines one at a time, including those written
// after the RPC has been answered.
func captureLogLines(t *testing.T) logLines {
	t.Helper()
	lines := make(logLines, 32)
	old, flags := log.Writer(), log.Flags()
	log.SetOutput(lines)
	log.SetFlags(0)
	t.Cleanup(func() { log.SetOutput(old); log.SetFlags(flags) })
	return lines
}

func (l logLines) next(t *testing.T) string {
	t.Helper()
	select {
	case line := <-l:
		return line
	case <-time.After(5 * time.Second):
		t.Fatal("no log line")
		return ""
	}
}

func failureLine(pane, version string) *regexp.Regexp {
	return regexp.MustCompile(`^pairfob: terminal open failed rpc=TerminalOpen pane=` + pane +
		` stage=first_frame reason=server_connection exit=1 elapsed_ms=\d+ herdr=` + regexp.QuoteMeta(version) + "\n$")
}

// covers: A3
func TestTerminalOpenFailureLogged(t *testing.T) {
	cases := map[string]struct{ command, logged string }{
		"version":      {"echo 'herdr 0.9.5'", "0.9.5"},
		"other output": {"echo 'herdr 0.9.5 (/opt/example/herdr)'", "unknown"},
		"fails":        {"echo 'herdr 0.9.5'; exit 2", "unknown"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			_, client, _ := failingHerdr(t, tc.command)
			lines := captureLogLines(t)
			if openTerminal(client, "w0:p1") == nil {
				t.Fatal("open succeeded")
			}
			if line := lines.next(t); !failureLine("w0:p1", tc.logged).MatchString(line) {
				t.Fatalf("log = %q", line)
			}
		})
	}
}

// covers: A3
func TestTerminalOpenFailureLogThrottled(t *testing.T) {
	engine, client, _ := failingHerdr(t, "echo 'herdr 0.9.5'")
	now := time.Date(2026, 1, 2, 3, 0, 0, 0, time.UTC)
	engine.traceWatch.now = func() time.Time { return now }
	lines := captureLogLines(t)
	open := func(pane string) {
		t.Helper()
		if openTerminal(client, pane) == nil {
			t.Fatal("open succeeded")
		}
	}
	expect := func(pane string) {
		t.Helper()
		if line := lines.next(t); !failureLine(pane, "0.9.5").MatchString(line) {
			t.Fatalf("log = %q, want pane %s", line, pane)
		}
	}
	open("w0:p1")
	expect("w0:p1")
	open("w0:p1")
	open("w0:p2")
	expect("w0:p2")
	now = now.Add(10*time.Second - time.Millisecond)
	open("w0:p1")
	open("w0:p3") // a missing pane is another pane and reason
	if line := lines.next(t); !strings.Contains(line, "pane=w0:p3 stage=find_pane reason=pane_missing exit=none ") {
		t.Fatalf("log = %q", line)
	}
	now = now.Add(time.Millisecond)
	open("w0:p1")
	expect("w0:p1")
}

var terminalOpenStages = []string{"find_pane", "spawn", "first_frame", "register", "reply"}

// covers: A4
func TestTerminalOpenTraceSuccess(t *testing.T) {
	sink := newOTLPSink(t)
	_, client := runtimeRPCClient(t, runtime.NewFake())
	if err := openTerminal(client, "w0:p1"); err != nil {
		t.Fatal(err)
	}
	got := decodeExport(t, sink.next(t))
	root, ok := got.spans["terminal.open"]
	if !ok || root.parent != "" || root.status != 1 || root.attrs["error.kind"] != "none" {
		t.Fatalf("root = %+v", root)
	}
	for _, name := range terminalOpenStages {
		span, ok := got.spans[name]
		if !ok || span.parent != root.id || span.trace != root.trace || span.status != 1 {
			t.Fatalf("span %s = %+v", name, span)
		}
	}
}

// covers: A4
func TestTerminalOpenTraceFailure(t *testing.T) {
	sink := newOTLPSink(t)
	_, client, _ := failingHerdr(t, "echo 'herdr 0.9.5'")
	lines := captureLogLines(t)
	if openTerminal(client, "w0:p1") == nil {
		t.Fatal("open succeeded")
	}
	lines.next(t)
	got := decodeExport(t, sink.next(t))
	root := got.spans["terminal.open"]
	if root.status != 2 || root.attrs["error.kind"] != "server_connection" || root.attrs["exit_code"] != int64(1) {
		t.Fatalf("root = %+v", root)
	}
	failed := got.spans["first_frame"]
	if failed.parent != root.id || failed.status != 2 || failed.attrs["error.kind"] != "server_connection" {
		t.Fatalf("first_frame = %+v", failed)
	}
	if got.spans["spawn"].status != 1 || got.spans["find_pane"].status != 1 {
		t.Fatalf("earlier stages = %+v", got.spans)
	}
	if _, ok := got.spans["register"]; ok || len(got.spans) != 4 {
		t.Fatalf("spans = %+v", got.spans)
	}
}

// covers: A5
func TestTerminalOpenDiagnosticsContentFree(t *testing.T) {
	sink := newOTLPSink(t)
	_, client, binary := failingHerdr(t, `echo "herdr 0.9.5 $0"`)
	lines := captureLogLines(t)
	if openTerminal(client, "w0:p1") == nil {
		t.Fatal("open succeeded")
	}
	line, body := lines.next(t), string(sink.next(t))
	for _, secret := range []string{"lost connection", "server closed", binary, filepath.Dir(binary), "herdr-fixture"} {
		if strings.Contains(line, secret) || strings.Contains(body, secret) {
			t.Fatalf("diagnostics leak %q: log=%q", secret, line)
		}
	}
	if strings.Contains(body, "w0:p1") {
		t.Fatal("export names the pane")
	}
}

// covers: A6
func TestTerminalOpenFailureReplyUnchanged(t *testing.T) {
	rt, _ := failingHerdrRuntime(t, "echo 'herdr 0.9.5'")
	lines := captureLogLines(t)
	// The phone client drops the message, so the sealed reply is read here.
	engineSide, peer := mux.NewPipePair(16)
	engine := NewEngine(nil, engineSide, rt)
	key := make([]byte, 32)
	s := &sess{routeID: [16]byte{9}, deviceID: "dev_12345678", state: "established",
		s2c: &aead.Direction{Key: append([]byte(nil), key...), Dir: aead.DirServer}}
	engine.mu.Lock()
	engine.sessions[s.routeID] = s
	engine.mu.Unlock()
	receiver := &aead.Direction{Key: key, Dir: aead.DirServer}
	for _, tc := range []struct{ pane, code, message string }{
		{"w0:p1", "herdr_offline", "Herdr is offline"},
		{"w0:p3", "pane_not_found", "pane is no longer available"},
	} {
		params, err := json.Marshal(map[string]any{
			"operation_id": terminalOperation(0), "pane_id": tc.pane, "cols": 80, "rows": 24, "takeover": false,
		})
		if err != nil {
			t.Fatal(err)
		}
		engine.dispatch(s, "req_open", "TerminalOpen", params)
		frame, ok := peer.RecvTimeout(5 * time.Second)
		if !ok {
			t.Fatalf("no reply for %s", tc.pane)
		}
		plain, err := aead.Open(receiver, s.routeID, frame.Payload)
		if err != nil {
			t.Fatal(err)
		}
		var reply struct {
			Error struct{ Code, Message string } `json:"error"`
		}
		if err := json.Unmarshal(plain, &reply); err != nil || reply.Error.Code != tc.code || reply.Error.Message != tc.message {
			t.Fatalf("reply for %s = %s", tc.pane, plain)
		}
		// Each failure logs in the background; a line left behind would turn up
		// in the next test's capture.
		lines.next(t)
	}
}

// covers: A6
func TestTerminalOpenDiagnosticsDoNotDelayReply(t *testing.T) {
	release := make(chan struct{})
	arrived := make(chan struct{}, 1)
	collector := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		arrived <- struct{}{}
		<-release
	}))
	t.Cleanup(collector.Close)
	t.Cleanup(func() { close(release) })
	t.Setenv("PAIRFOB_OTLP_TRACES_ENDPOINT", collector.URL)
	_, client, _ := failingHerdr(t, "exec sleep 30")
	lines := captureLogLines(t)
	// A reply held up by either one would reach the phone as "timeout" instead.
	if err := openTerminal(client, "w0:p1"); err == nil || err.Error() != "herdr_offline" {
		t.Fatalf("reply = %v", err)
	}
	// The version lookup is still waiting on the program, so no line exists yet.
	select {
	case line := <-lines:
		t.Fatalf("reply waited for the diagnostics: %q", line)
	default:
	}
	if line := lines.next(t); !failureLine("w0:p1", "unknown").MatchString(line) {
		t.Fatalf("log = %q", line)
	}
	// The export did reach the collector, which has not answered yet.
	select {
	case <-arrived:
	case <-time.After(5 * time.Second):
		t.Fatal("no OTLP export received")
	}
}
