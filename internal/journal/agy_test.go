package journal

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const agyTestID = "conv-12345678"

var agyRef = Ref{Source: "herdr:antigravity_cli", Agent: "agy", Kind: "id", Value: agyTestID}

func agyLogsDir(root string) string {
	return filepath.Join(root, "brain", agyTestID, ".system_generated", "logs")
}

func writeAgy(t *testing.T, root, name, body string) string {
	t.Helper()
	dir := agyLogsDir(root)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

const agyFixture = `{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","status":"DONE","content":"<ADDITIONAL_METADATA>meta-secret</ADDITIONAL_METADATA>\n<USER_SETTINGS_CHANGE>settings-secret</USER_SETTINGS_CHANGE>\n<USER_REQUEST>\nlist files\n</USER_REQUEST>"}
{"step_index":1,"source":"SYSTEM","type":"SYSTEM_MESSAGE","status":"DONE","content":"system-secret"}
{"step_index":2,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","thinking":"pondering","content":"I will look","tool_calls":[{"name":"run_command","args":{"cmd":"ls"}}]}
{"step_index":3,"source":"MODEL","type":"GENERIC","status":"DONE","content":"a.txt b.txt"}
{"step_index":4,"source":"SYSTEM","type":"CHECKPOINT","status":"DONE","content":"checkpoint-secret"}
{"step_index":5,"source":"MODEL","type":"PLANNER_RESPONSE","status":"DONE","content":"two files"}
`

func TestAgySupportsAndAvailable(t *testing.T) {
	t.Parallel()
	// covers: A1
	root := t.TempDir()
	writeAgy(t, root, "transcript_full.jsonl", agyFixture)
	r := &Reader{AgyRoot: root}
	if !r.Supports(agyRef) || !r.Available(agyRef) {
		t.Fatal("agy session should be readable")
	}
	for name, ref := range map[string]Ref{
		"path":    {Source: "herdr:antigravity_cli", Agent: "agy", Kind: "path", Value: "/x/y"},
		"source":  {Source: "herdr:other", Agent: "agy", Kind: "id", Value: agyTestID},
		"agent":   {Source: "herdr:antigravity_cli", Agent: "codex", Kind: "id", Value: agyTestID},
		"missing": {Source: "herdr:antigravity_cli", Agent: "agy", Kind: "id", Value: "conv-missing1"},
	} {
		if r.Available(ref) {
			t.Fatalf("%s: should be unavailable", name)
		}
	}
	if (&Reader{}).Supports(agyRef) {
		t.Fatal("empty AgyRoot must not support agy")
	}
}

func TestAgyHistoryMessages(t *testing.T) {
	t.Parallel()
	// covers: A2
	root := t.TempDir()
	writeAgy(t, root, "transcript_full.jsonl", agyFixture)
	page, err := (&Reader{AgyRoot: root}).Read(agyRef, nil, 50)
	if err != nil {
		t.Fatal(err)
	}
	want := []Message{{"user", "list files"}, {"assistant", "I will look"}, {"assistant", "two files"}}
	if len(page.Messages) != len(want) {
		t.Fatalf("messages=%+v", page.Messages)
	}
	for i, m := range want {
		if page.Messages[i] != m {
			t.Fatalf("message %d=%+v want %+v", i, page.Messages[i], m)
		}
	}
}

func TestAgyTraceToolCalls(t *testing.T) {
	t.Parallel()
	// covers: A3
	root := t.TempDir()
	writeAgy(t, root, "transcript_full.jsonl", agyFixture)
	r := &Reader{AgyRoot: root}
	page, err := r.ReadTrace(agyRef, nil, 50)
	if err != nil {
		t.Fatal(err)
	}
	var types []string
	var tool Event
	for _, e := range page.Items {
		types = append(types, e.Type)
		if e.Type == "tool" {
			tool = e
		}
	}
	if got := strings.Join(types, ","); got != "user,thinking,assistant,tool,assistant" {
		t.Fatalf("types=%s", got)
	}
	if tool.Name != "run_command" || tool.Input != `{"cmd":"ls"}` || tool.Output != "a.txt b.txt" {
		t.Fatalf("tool=%+v", tool)
	}
	detail, err := r.ReadTraceDetail(agyRef, tool.DetailRef)
	if err != nil || detail.Output != "a.txt b.txt" {
		t.Fatalf("detail=%+v err=%v", detail, err)
	}
}

func TestAgyFallbackAndPartialLine(t *testing.T) {
	t.Parallel()
	// covers: A4
	root := t.TempDir()
	body := `{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","content":"<USER_REQUEST>hi</USER_REQUEST>"}
not json
{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","content":"hello"}
{"step_index":2,"source":"MODEL","type":"PLANNER_RESPONSE","content":"par`
	writeAgy(t, root, "transcript.jsonl", body)
	page, err := (&Reader{AgyRoot: root}).Read(agyRef, nil, 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Messages) != 2 || page.Messages[0].Text != "hi" || page.Messages[1].Text != "hello" {
		t.Fatalf("messages=%+v", page.Messages)
	}
}

func TestAgyRejectsEscapingSymlink(t *testing.T) {
	t.Parallel()
	// covers: A5
	root := t.TempDir()
	outside := filepath.Join(t.TempDir(), "evil.jsonl")
	if err := os.WriteFile(outside, []byte(agyFixture), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(agyLogsDir(root), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(agyLogsDir(root), "transcript_full.jsonl")); err != nil {
		t.Fatal(err)
	}
	r := &Reader{AgyRoot: root}
	if r.Available(agyRef) {
		t.Fatal("escaping symlink must be unavailable")
	}
	if _, err := r.Read(agyRef, nil, 10); err == nil {
		t.Fatal("read must fail")
	}
}
