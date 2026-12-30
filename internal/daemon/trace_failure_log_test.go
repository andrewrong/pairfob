package daemon

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"pairfob/internal/journal"
	"pairfob/internal/runtime"
)

// unreadableTrace binds two panes to a transcript that cannot be opened, so
// that chat reads end internal.
func unreadableTrace(t *testing.T) (*Engine, func(method, pane string), string) {
	t.Helper()
	if os.Geteuid() == 0 {
		t.Skip("root can open any file")
	}
	root := t.TempDir()
	sessionID := "session_12345678"
	path := filepath.Join(root, "sessions", "rollout-"+sessionID+".jsonl")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("SECRET conversation\n"), 0o000); err != nil {
		t.Fatal(err)
	}
	fake := runtime.NewFake()
	fake.Snap.Panes[0].Agent = "codex"
	fake.Snap.Panes[0].AgentSession = &runtime.AgentSessionRef{Source: "herdr:codex", Agent: "codex", Kind: "id", Value: sessionID}
	second := fake.Snap.Panes[0]
	second.PaneID = "w0:p2"
	fake.Snap.Panes = append(fake.Snap.Panes, second)
	engine, client := runtimeRPCClient(t, fake)
	engine.Journal = &journal.Reader{CodexRoot: root}
	read := func(method, pane string) {
		t.Helper()
		if _, err := client.RPC(method, map[string]any{"pane_id": pane}); err == nil || err.Error() != "internal" {
			t.Fatalf("%s: %v", method, err)
		}
	}
	return engine, read, root
}

// covers: A7
func TestAgentTraceFailureLogged(t *testing.T) {
	_, read, root := unreadableTrace(t)
	buf := captureLog(t)
	for _, method := range []string{"AgentTrace", "AgentTraceSummary"} {
		buf.Reset()
		pane := "w0:p1"
		if method == "AgentTraceSummary" {
			pane = "w0:p2"
		}
		read(method, pane)
		got := buf.String()
		want := "pairfob: chat read failed rpc=" + method + " pane=" + pane + " category=open\n"
		if got != want {
			t.Fatalf("log=%q want %q", got, want)
		}
		for _, secret := range []string{root, "rollout", "session_12345678", "SECRET"} {
			if strings.Contains(got, secret) {
				t.Fatalf("log leaks %q: %q", secret, got)
			}
		}
	}
}

// covers: A7
func TestAgentTraceFailureLogThrottled(t *testing.T) {
	engine, read, _ := unreadableTrace(t)
	now := time.Date(2026, 1, 2, 3, 0, 0, 0, time.UTC)
	engine.traceWatch.now = func() time.Time { return now }
	buf := captureLog(t)
	lines := func() int { return strings.Count(buf.String(), "chat read failed") }

	read("AgentTrace", "w0:p1")
	read("AgentTrace", "w0:p1")
	read("AgentTraceSummary", "w0:p1")
	if lines() != 1 {
		t.Fatalf("one pane and category: %q", buf.String())
	}
	read("AgentTrace", "w0:p2")
	if lines() != 2 {
		t.Fatalf("another pane: %q", buf.String())
	}
	now = now.Add(10*time.Minute - time.Second)
	read("AgentTrace", "w0:p1")
	if lines() != 2 {
		t.Fatalf("within ten minutes: %q", buf.String())
	}
	now = now.Add(time.Second)
	read("AgentTrace", "w0:p1")
	if lines() != 3 {
		t.Fatalf("after ten minutes: %q", buf.String())
	}
}
