package journal

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The lines below are invented in the shape of a Claude transcript. An
// api-request-blob line has type, sessionId, hash and message, and neither
// timestamp nor version.

func oversizedBlob() map[string]any {
	return map[string]any{
		"type": "api-request-blob", "sessionId": claudeTestID, "hash": strings.Repeat("a", 64),
		"message": map[string]any{"role": "user", "content": []any{map[string]any{
			"type": "tool_result", "tool_use_id": "call-1",
			"content": []any{map[string]any{"type": "image", "source": map[string]any{"type": "base64", "data": strings.Repeat("A", 3<<20)}}},
		}}},
	}
}

func claudeText(role, text string) map[string]any {
	return map[string]any{"type": role, "timestamp": "2026-01-02T03:04:05Z", "message": map[string]any{"role": role, "content": text}}
}

func claudeTranscript(t *testing.T, lines ...any) (*Reader, string) {
	t.Helper()
	root := t.TempDir()
	path := claudeTestPath(root)
	writeLines(t, path, lines...)
	return &Reader{ClaudeRoot: root}, path
}

func traceTexts(items []Event) []string {
	out := []string{}
	for _, item := range items {
		out = append(out, item.Type+":"+item.Text)
	}
	return out
}

func readTexts(t *testing.T, reader *Reader, limit int) []string {
	t.Helper()
	page, err := reader.ReadTrace(claudeTestRef(), nil, limit)
	if err != nil {
		t.Fatal(err)
	}
	return traceTexts(page.Items)
}

func appendRaw(t *testing.T, path string, data []byte) {
	t.Helper()
	file, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if _, err := file.Write(data); err != nil {
		t.Fatal(err)
	}
}

// covers: A1
func TestTraceSkipsOversizedIgnoredLine(t *testing.T) {
	reader, _ := claudeTranscript(t,
		claudeText("user", "q1"), oversizedBlob(), claudeText("assistant", "a1"), oversizedBlob(), claudeText("user", "q2"), oversizedBlob(),
	)
	got := readTexts(t, reader, 20)
	if want := []string{"user:q1", "assistant:a1", "user:q2"}; !slices.Equal(got, want) {
		t.Fatalf("items=%q want %q", got, want)
	}
}

// covers: A2
func TestTracePagingAcrossOversizedLine(t *testing.T) {
	var lines []any
	var want []string
	for _, n := range []string{"1", "2", "3", "4", "5"} {
		lines = append(lines, claudeText("user", "q"+n), oversizedBlob(), claudeText("assistant", "a"+n), oversizedBlob())
		want = append(want, "user:q"+n, "assistant:a"+n)
	}
	reader, _ := claudeTranscript(t, lines...)
	var got []string
	var cursor *string
	for pages := 0; ; pages++ {
		if pages > len(want) {
			t.Fatal("paging does not reach the beginning")
		}
		page, err := reader.ReadTrace(claudeTestRef(), cursor, 2)
		if err != nil {
			t.Fatal(err)
		}
		got = append(traceTexts(page.Items), got...)
		if cursor = page.NextCursor; cursor == nil {
			break
		}
	}
	if !slices.Equal(got, want) {
		t.Fatalf("items=%q want %q", got, want)
	}
}

// covers: A6
func TestTraceUnfinishedOversizedTail(t *testing.T) {
	reader, path := claudeTranscript(t, claudeText("user", "q1"))
	line, err := json.Marshal(claudeText("assistant", strings.Repeat("x", 3<<20)))
	if err != nil {
		t.Fatal(err)
	}
	blob, err := json.Marshal(oversizedBlob())
	if err != nil {
		t.Fatal(err)
	}
	appendRaw(t, path, blob[:len(blob)-10])
	if got, want := readTexts(t, reader, 20), []string{"user:q1"}; !slices.Equal(got, want) {
		t.Fatalf("unfinished items=%q want %q", got, want)
	}
	appendRaw(t, path, append(blob[len(blob)-10:], '\n'))
	appendRaw(t, path, line[:100])
	appendRaw(t, path, line[100:len(line)-1])
	if got, want := readTexts(t, reader, 20), []string{"user:q1"}; !slices.Equal(got, want) {
		t.Fatalf("unfinished reply items=%q want %q", got, want)
	}
	appendRaw(t, path, []byte("}\n"))
	next, err := json.Marshal(claudeText("user", "q2"))
	if err != nil {
		t.Fatal(err)
	}
	appendRaw(t, path, append(next, '\n'))
	got := readTexts(t, reader, 20)
	if len(got) != 3 || got[0] != "user:q1" || !strings.HasPrefix(got[1], "assistant:") || got[2] != "user:q2" {
		t.Fatalf("finished items=%.200q", got)
	}
}

// covers: A3
func TestTraceOversizedVisibleLinePlaceholder(t *testing.T) {
	big := strings.Repeat("A", 3<<20)
	const note = "这条内容太大，未显示"
	toolResult := map[string]any{"type": "user", "timestamp": "2026-01-02T03:04:05Z", "message": map[string]any{
		"role": "user", "content": []any{map[string]any{"type": "tool_result", "tool_use_id": "call-1", "content": big}},
	}}
	// "type" sorts after "message" here, so it follows the large content.
	cases := []struct {
		name string
		line any
		want []string
	}{
		{"user", claudeText("user", big), []string{"user:" + note}},
		{"assistant", claudeText("assistant", big), []string{"assistant:" + note}},
		{"tool result", toolResult, []string{"user:" + note}},
		{"queued prompt", map[string]any{"type": "attachment", "attachment": map[string]any{"type": "queued_command", "prompt": big}}, []string{"user:" + note}},
		{"no type", map[string]any{"data": big}, []string{"assistant:" + note}},
		{"other attachment", map[string]any{"type": "attachment", "attachment": map[string]any{"type": "file", "content": big}}, nil},
		{"injected", map[string]any{"type": "user", "isMeta": true, "message": map[string]any{"role": "user", "content": big}}, nil},
		{"summary", map[string]any{"type": "summary", "summary": big, "note": `"type":"user" {[`}, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			reader, _ := claudeTranscript(t, claudeText("user", "q1"), tc.line, claudeText("assistant", "a1"))
			want := append(append([]string{"user:q1"}, tc.want...), "assistant:a1")
			if got := readTexts(t, reader, 20); !slices.Equal(got, want) {
				t.Fatalf("items=%.300q want %q", got, want)
			}
		})
	}
	codex := []struct {
		name    string
		payload map[string]any
		want    []string
	}{
		{"codex output", map[string]any{"type": "function_call_output", "output": big}, []string{"assistant:" + note}},
		{"codex user", map[string]any{"type": "message", "role": "user", "content": []any{map[string]any{"type": "input_text", "text": big}}}, []string{"user:" + note}},
		{"codex developer", map[string]any{"type": "message", "role": "developer", "content": []any{map[string]any{"type": "input_text", "text": big}}}, nil},
	}
	for _, tc := range codex {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			id := "session_12345678"
			writeLines(t, filepath.Join(root, "sessions", "rollout-"+id+".jsonl"), map[string]any{"type": "response_item", "payload": tc.payload})
			page, err := (&Reader{CodexRoot: root}).ReadTrace(Ref{Source: "herdr:codex", Agent: "codex", Kind: "id", Value: id}, nil, 20)
			if err != nil {
				t.Fatal(err)
			}
			if got := traceTexts(page.Items); !slices.Equal(got, tc.want) && len(got)+len(tc.want) > 0 {
				t.Fatalf("items=%.300q want %q", got, tc.want)
			}
		})
	}
}

func TestTraceBlobBeforeNewestTurnKeepsEarlierItems(t *testing.T) {
	reader, _ := claudeTranscript(t, claudeText("user", "q1"), claudeText("assistant", "a1"), oversizedBlob(), claudeText("user", "q2"))
	if got, want := readTexts(t, reader, 20), []string{"user:q1", "assistant:a1", "user:q2"}; !slices.Equal(got, want) {
		t.Fatalf("items=%q want %q", got, want)
	}
}

func historyTexts(t *testing.T, reader *Reader, ref Ref, limit int) []string {
	t.Helper()
	out := []string{}
	var cursor *string
	for {
		page, err := reader.Read(ref, cursor, limit)
		if err != nil {
			t.Fatal(err)
		}
		for _, message := range page.Messages {
			// History pages run oldest first; a pi page cursor goes backwards.
			out = append(out, message.Role+":"+message.Text)
		}
		if cursor = page.NextCursor; cursor == nil {
			return out
		}
	}
}

// covers: A4
func TestHistoryOversizedLine(t *testing.T) {
	big := strings.Repeat("A", 3<<20)
	lines := []any{claudeText("user", "q1"), oversizedBlob(), claudeText("assistant", big), claudeText("assistant", "a1")}
	// Skipped lines do not count against the per-request scan bound.
	for range 12 {
		lines = append(lines, oversizedBlob())
	}
	reader, _ := claudeTranscript(t, append(lines, claudeText("user", "q2"))...)
	want := []string{"user:q1", "assistant:这条内容太大，未显示", "assistant:a1", "user:q2"}
	for _, limit := range []int{1, 20} {
		if got := historyTexts(t, reader, claudeTestRef(), limit); !slices.Equal(got, want) {
			t.Fatalf("limit %d items=%.300q want %q", limit, got, want)
		}
	}
}

// covers: A4
func TestPiOversizedLine(t *testing.T) {
	big := strings.Repeat("A", 3<<20)
	text := func(value string) []any { return []any{map[string]any{"type": "text", "text": value}} }
	reader, ref, _ := piFixture(t,
		msg("user0001", nil, "user", "q1"),
		map[string]any{"type": "custom_message", "id": "hidden01", "parentId": "user0001", "display": false, "content": big},
		msg("asst0001", "hidden01", "assistant", text(big)),
		msg("tool0001", "asst0001", "toolResult", text(big)),
		msg("user0002", "tool0001", "user", big),
		msg("asst0002", "user0002", "assistant", text("a2")),
	)
	const note = "这条内容太大，未显示"
	page, err := reader.ReadTrace(ref, nil, 50)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"user:q1", "assistant:" + note, "assistant:" + note, "user:" + note, "assistant:a2"}
	if got := traceTexts(page.Items); !slices.Equal(got, want) {
		t.Fatalf("trace=%.300q want %q", got, want)
	}
	// History never shows tool results.
	want = []string{"user:q1", "assistant:" + note, "user:" + note, "assistant:a2"}
	if got := historyTexts(t, reader, ref, 50); !slices.Equal(got, want) {
		t.Fatalf("history=%.300q want %q", got, want)
	}
}

func toolDetail(t *testing.T, reader *Reader, ref Ref, detailRef string) TraceDetail {
	t.Helper()
	detail, err := reader.ReadTraceDetail(ref, detailRef)
	if err != nil {
		t.Fatal(err)
	}
	return detail
}

func firstToolRef(t *testing.T, reader *Reader, ref Ref) string {
	t.Helper()
	page, err := reader.ReadTrace(ref, nil, 50)
	if err != nil {
		t.Fatal(err)
	}
	for _, item := range page.Items {
		if item.Type == "tool" {
			return item.DetailRef
		}
	}
	t.Fatalf("no tool in %+v", page.Items)
	return ""
}

// covers: A5
func TestTraceDetailOversizedLine(t *testing.T) {
	big := strings.Repeat("A", 3<<20)
	use := func(input string, ids ...string) map[string]any {
		blocks := []any{}
		for _, id := range ids {
			blocks = append(blocks, map[string]any{"type": "tool_use", "id": id, "name": "Read", "input": map[string]any{"path": input}})
		}
		return map[string]any{"type": "assistant", "message": map[string]any{"role": "assistant", "content": blocks}}
	}
	result := func(id, output string) map[string]any {
		return map[string]any{"type": "user", "message": map[string]any{"role": "user", "content": []any{
			map[string]any{"type": "tool_result", "tool_use_id": id, "content": output},
		}}}
	}
	t.Run("tool line", func(t *testing.T) {
		reader, path := claudeTranscript(t, use("x", "call-1"))
		detailRef := firstToolRef(t, reader, claudeTestRef())
		writeLines(t, path, use(big, "call-1"))
		if _, err := reader.ReadTraceDetail(claudeTestRef(), detailRef); !errors.Is(err, ErrCursorConflict) {
			t.Fatalf("err=%v", err)
		}
	})
	t.Run("output line", func(t *testing.T) {
		reader, _ := claudeTranscript(t, use("x", "call-1"), result("call-1", big))
		detailRef := firstToolRef(t, reader, claudeTestRef())
		if _, err := reader.ReadTraceDetail(claudeTestRef(), detailRef); !errors.Is(err, ErrCursorConflict) {
			t.Fatalf("err=%v", err)
		}
	})
	t.Run("another tool's output and a blob", func(t *testing.T) {
		reader, _ := claudeTranscript(t, use("x", "call-1", "call-2"), oversizedBlob(), result("call-2", big), result("call-1", "done"), claudeText("user", big))
		detailRef := firstToolRef(t, reader, claudeTestRef())
		if got := toolDetail(t, reader, claudeTestRef(), detailRef); got.Output != "done" {
			t.Fatalf("output=%.100q", got.Output)
		}
	})
	t.Run("pi output line", func(t *testing.T) {
		reader, ref, _ := piFixture(t,
			msg("asst0001", nil, "assistant", []any{map[string]any{"type": "toolCall", "id": "call-1", "name": "Read", "arguments": map[string]any{}}}),
			map[string]any{"type": "message", "id": "tool0001", "parentId": "asst0001", "message": map[string]any{"role": "toolResult", "toolCallId": "call-1", "content": big}},
		)
		detailRef := firstToolRef(t, reader, ref)
		if _, err := reader.ReadTraceDetail(ref, detailRef); !errors.Is(err, ErrCursorConflict) {
			t.Fatalf("err=%v", err)
		}
	})
}

// A line longer than the whole scan budget leaves no line start in the window;
// paging must still reach the beginning.
func TestTracePagingAcrossOversizedLineBeyondScanBudget(t *testing.T) {
	huge := map[string]any{"type": "api-request-blob", "message": strings.Repeat("A", maxScanBytes+1<<20)}
	reader, _ := claudeTranscript(t, claudeText("user", "q1"), huge)
	var got []string
	var cursor *string
	for pages := 0; ; pages++ {
		if pages > 3 {
			t.Fatal("paging does not reach the beginning")
		}
		page, err := reader.ReadTrace(claudeTestRef(), cursor, 20)
		if err != nil {
			t.Fatal(err)
		}
		got = append(traceTexts(page.Items), got...)
		if cursor = page.NextCursor; cursor == nil {
			break
		}
	}
	if want := []string{"user:q1"}; !slices.Equal(got, want) {
		t.Fatalf("items=%.300q want %q", got, want)
	}
}
