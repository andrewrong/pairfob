package daemon

import (
	"testing"

	"pairfob/internal/runtime"
)

func transcribeCapability(t *testing.T) any {
	t.Helper()
	_, client := runtimeRPCClient(t, runtime.NewFake())
	raw, err := client.RPC("GetConfig", map[string]any{})
	if err != nil {
		t.Fatal(err)
	}
	capabilities, _ := decodeResult(t, raw)["capabilities"].(map[string]any)
	return capabilities["transcribe_audio"]
}

// covers: A5
func TestGetConfigTranscribeCapability(t *testing.T) {
	t.Run("default is advertised", func(t *testing.T) {
		t.Setenv("PAIRFOB_TRANSCRIBE_URL", "")
		if got := transcribeCapability(t); got != true {
			t.Fatalf("transcribe_audio = %v, want true", got)
		}
	})
	t.Run("custom url is advertised", func(t *testing.T) {
		t.Setenv("PAIRFOB_TRANSCRIBE_URL", "http://127.0.0.1:9")
		if got := transcribeCapability(t); got != true {
			t.Fatalf("transcribe_audio = %v, want true", got)
		}
	})
	t.Run("off disables", func(t *testing.T) {
		t.Setenv("PAIRFOB_TRANSCRIBE_URL", "off")
		if got := transcribeCapability(t); got != false {
			t.Fatalf("transcribe_audio = %v, want false", got)
		}
	})
}
