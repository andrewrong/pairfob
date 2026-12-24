package daemon

import (
	"reflect"
	"sort"
	"testing"

	"pairfob/internal/runtime"
)

// Old cached phone pages validate GetConfig by exact field set, so neither the
// top-level keys nor the capability keys may change.
func TestGetConfigFieldsStable(t *testing.T) {
	t.Setenv("PAIRFOB_TRANSCRIBE_URL", "")
	_, client := runtimeRPCClient(t, runtime.NewFake())
	raw, err := client.RPC("GetConfig", map[string]any{})
	if err != nil {
		t.Fatal(err)
	}
	got := decodeResult(t, raw)
	wantTop := []string{
		"agent_kinds", "build", "capabilities", "daemon_id", "hostname", "idle_pause_ms",
		"protocol", "push_delivery", "push_enabled", "runtime", "submit_keys", "vapid_public",
	}
	if keys := sortedKeys(got); !reflect.DeepEqual(keys, wantTop) {
		t.Fatalf("top-level fields = %v, want %v", keys, wantTop)
	}
	caps, _ := got["capabilities"].(map[string]any)
	wantCaps := []string{
		"agent_inspect", "agent_trace_sessions", "connection_diagnostics", "create_conversation", "create_tab",
		"create_worktree",
		"delete_file", "history", "list_worktrees", "open_worktree", "prompt_agent", "rename_file",
		"resize_pane", "split_pane", "swap_pane", "transcribe_audio", "upload_file", "upload_file_v2", "zoom_pane",
	}
	if keys := sortedKeys(caps); !reflect.DeepEqual(keys, wantCaps) {
		t.Fatalf("capability keys = %v, want %v", keys, wantCaps)
	}
}

func sortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func TestGetConfigAdvertisesConnectionDiagnostics(t *testing.T) {
	// covers: A3
	_, client := runtimeRPCClient(t, runtime.NewFake())
	raw, err := client.RPC("GetConfig", map[string]any{})
	if err != nil {
		t.Fatal(err)
	}
	caps, _ := decodeResult(t, raw)["capabilities"].(map[string]any)
	if caps["connection_diagnostics"] != true {
		t.Fatalf("connection_diagnostics = %v, want true", caps["connection_diagnostics"])
	}
}
