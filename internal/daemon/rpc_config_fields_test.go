package daemon

import (
	"reflect"
	"sort"
	"testing"

	"pairfob/internal/runtime"
)

// Old cached phone pages validate the GetConfig field set exactly.
func TestGetConfigFieldsStable(t *testing.T) {
	_, client := runtimeRPCClient(t, runtime.NewFake())
	raw, err := client.RPC("GetConfig", map[string]any{})
	if err != nil {
		t.Fatal(err)
	}
	got := decodeResult(t, raw)
	keys := make([]string, 0, len(got))
	for k := range got {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	want := []string{"agent_kinds", "build", "capabilities", "daemon_id", "hostname", "idle_pause_ms",
		"protocol", "push_delivery", "push_enabled", "runtime", "submit_keys", "vapid_public"}
	if !reflect.DeepEqual(keys, want) {
		t.Fatalf("GetConfig fields = %v, want %v", keys, want)
	}
	caps, _ := got["capabilities"].(map[string]any)
	wantCaps := []string{"agent_inspect", "agent_trace_sessions", "create_conversation", "create_tab", "create_worktree",
		"delete_file", "history", "list_worktrees", "open_worktree", "prompt_agent", "rename_file", "resize_pane",
		"split_pane", "swap_pane", "transcribe_audio", "upload_file", "upload_file_v2", "zoom_pane"}
	capKeys := make([]string, 0, len(caps))
	for k := range caps {
		capKeys = append(capKeys, k)
	}
	sort.Strings(capKeys)
	if !reflect.DeepEqual(capKeys, wantCaps) {
		t.Fatalf("capabilities = %v, want %v", capKeys, wantCaps)
	}
}
