package daemon

import (
	"os"
	"path/filepath"
	"testing"

	"pairfob/internal/journal"
	"pairfob/internal/runtime"
)

func TestAgyPaneHistoryAvailable(t *testing.T) {
	// covers: A6
	root := t.TempDir()
	id := "conv-12345678"
	dir := filepath.Join(root, "brain", id, ".system_generated", "logs")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	line := `{"step_index":0,"source":"MODEL","type":"PLANNER_RESPONSE","content":"hi"}` + "\n"
	if err := os.WriteFile(filepath.Join(dir, "transcript_full.jsonl"), []byte(line), 0o600); err != nil {
		t.Fatal(err)
	}
	fake := runtime.NewFake()
	fake.Snap.Panes[0].Agent = "agy"
	fake.Snap.Panes[0].AgentSession = &runtime.AgentSessionRef{Source: "herdr:antigravity_cli", Agent: "agy", Kind: "id", Value: id}
	engine := NewEngine(nil, nil, fake)
	engine.Journal = &journal.Reader{AgyRoot: root}
	snap, err := engine.snapshot(nil)
	if err != nil {
		t.Fatal(err)
	}
	if !snap.Panes[0].HistoryAvailable {
		t.Fatal("agy pane history not available")
	}
}
