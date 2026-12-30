package journal

import (
	"strings"
	"testing"
)

func claudeToolUse(id string) map[string]any {
	return map[string]any{"type": "assistant", "message": map[string]any{"role": "assistant", "content": []any{
		map[string]any{"type": "tool_use", "id": id, "name": "Read", "input": map[string]any{"path": "a.txt"}},
	}}}
}

func claudeToolResult(id, output string) map[string]any {
	return map[string]any{"type": "user", "message": map[string]any{"role": "user", "content": []any{
		map[string]any{"type": "tool_result", "tool_use_id": id, "content": output},
	}}}
}

func toolStates(t *testing.T, reader *Reader, ref Ref) string {
	t.Helper()
	page, err := reader.ReadTraceSummary(ref, nil, 50)
	if err != nil {
		t.Fatal(err)
	}
	var states []string
	for _, item := range page.Items {
		if item.Type == "tool" {
			states = append(states, item.State)
		}
	}
	return strings.Join(states, ",")
}

// covers: A3
func TestTraceOversizedVisibleLinePlaceholderEndsTool(t *testing.T) {
	big := strings.Repeat("A", 3<<20)
	// The blob names call-1 but is not its result.
	blob := oversizedBlob()
	t.Run("claude", func(t *testing.T) {
		reader, _ := claudeTranscript(t, claudeToolUse("call-1"), blob, claudeToolUse("call-2"), claudeToolResult("call-2", big), claudeToolUse("call-3"))
		if got, want := toolStates(t, reader, claudeTestRef()), "running,done,running"; got != want {
			t.Fatalf("states=%s want %s", got, want)
		}
	})
	t.Run("agy", func(t *testing.T) {
		root := t.TempDir()
		writeLines(t, root+"/brain/"+agyTestID+"/.system_generated/logs/transcript_full.jsonl",
			map[string]any{"type": "PLANNER_RESPONSE", "tool_calls": []any{map[string]any{"name": "view_file", "args": map[string]any{}}}},
			map[string]any{"type": "GENERIC", "content": big})
		if got := toolStates(t, &Reader{AgyRoot: root}, agyRef); got != "done" {
			t.Fatalf("states=%s", got)
		}
	})
	for _, tc := range []struct {
		name    string
		isError bool
		want    string
	}{{"pi", false, "done,running"}, {"pi error", true, "error,running"}} {
		t.Run(tc.name, func(t *testing.T) {
			call := func(id string) map[string]any {
				return map[string]any{"type": "toolCall", "id": id, "name": "Read", "arguments": map[string]any{}}
			}
			reader, ref, _ := piFixture(t,
				msg("asst0001", nil, "assistant", []any{call("call-1"), call("call-2")}),
				map[string]any{"type": "message", "id": "tool0001", "parentId": "asst0001", "message": map[string]any{
					"role": "toolResult", "toolCallId": "call-1", "content": big, "isError": tc.isError,
				}},
			)
			if got := toolStates(t, reader, ref); got != tc.want {
				t.Fatalf("states=%s want %s", got, tc.want)
			}
		})
	}
}

// A blob repeats the results of earlier calls; it is not where a tool's own
// output is, so a tool without output keeps its detail.
//
// covers: A5
func TestTraceDetailOversizedLineIgnoresBlobNamingTheCall(t *testing.T) {
	reader, _ := claudeTranscript(t, claudeToolUse("call-1"), claudeToolResult("call-1", ""), oversizedBlob())
	detail := toolDetail(t, reader, claudeTestRef(), firstToolRef(t, reader, claudeTestRef()))
	if detail.Input != `{"path":"a.txt"}` || detail.Output != "" {
		t.Fatalf("detail=%.200v", detail)
	}
}
