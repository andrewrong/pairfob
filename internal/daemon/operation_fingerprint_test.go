package daemon

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"pairfob/internal/envelope"
	"pairfob/internal/mux"
	"pairfob/internal/phone"
	"pairfob/internal/runtime"
	"pairfob/internal/state"
)

const fingerprintTestText = "invented-demo-secret"

// textOperations are the mutations whose intent carries what the user typed.
func textOperations() map[string]map[string]any {
	return map[string]map[string]any{
		"SendText":    {"operation_id": "op_sendtext00000001", "pane_id": "w0:p1", "text": fingerprintTestText, "submit": true},
		"PromptAgent": {"operation_id": "op_prompt0000000001", "pane_id": "w0:p1", "text": fingerprintTestText},
		"SendKeys":    {"operation_id": "op_sendkeys00000001", "pane_id": "w0:p1", "keys": []string{"enter"}, "intent": "pad"},
	}
}

// startedDaemonClient starts a daemon over an existing state directory, as a
// process start does, and connects one phone to it.
func startedDaemonClient(t *testing.T, store *state.Store, rt runtime.Runtime, deviceID string, psk []byte) *phone.Client {
	t.Helper()
	hub := mux.NewHub("pf_fingerprint")
	engineSide, hubDaemon := mux.NewPipePair(128)
	engine, err := NewPersistentEngine(hub, engineSide, rt, store, nil)
	if err != nil {
		t.Fatal(err)
	}
	// Each start gets its own in-memory relay, which knows no earlier token.
	engine.Reconnect = ""
	stopDaemon := pump(t, hubDaemon, func(frame envelope.Frame) { hub.HandleDaemon(hubDaemon, frame) })
	t.Cleanup(func() { close(stopDaemon) })
	if err := engine.Register("pf_fingerprint"); err != nil {
		t.Fatal(err)
	}
	stopEngine := make(chan struct{})
	go engine.RecvLoop(stopEngine)
	t.Cleanup(func() { close(stopEngine) })
	engine.PutDevice(deviceID, psk)
	clientSide, hubClient := mux.NewPipePair(128)
	stopClient := pump(t, hubClient, func(frame envelope.Frame) { hub.HandleClient(hubClient, frame) })
	t.Cleanup(func() { close(stopClient) })
	client := &phone.Client{Conn: clientSide, DeviceID: deviceID, PSK: psk, DaemonPK: engine.PK}
	if err := client.Resume(engine.DaemonID); err != nil {
		t.Fatal(err)
	}
	client.StartRPCMux()
	return client
}

func fingerprintFixture(t *testing.T) (*state.Store, string, []byte) {
	t.Helper()
	store, err := state.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	psk := make([]byte, 32)
	if _, err := rand.Read(psk); err != nil {
		t.Fatal(err)
	}
	return store, "dev_" + hex.EncodeToString(psk[:8]), psk
}

func storedFingerprint(t *testing.T, store *state.Store, operationID string) string {
	t.Helper()
	rows, err := store.LoadOperations()
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		if row.OperationID == operationID {
			return row.Fingerprint
		}
	}
	t.Fatalf("operation %s was not stored: %+v", operationID, rows)
	return ""
}

func paneInputs(fake *runtime.Fake) int {
	pane := fake.Panes["w0:p1"]
	return len(pane.Texts) + len(pane.Keys)
}

// covers: A7
func TestOperationFingerprintKeyed(t *testing.T) {
	t.Parallel()
	for op, params := range textOperations() {
		t.Run(op, func(t *testing.T) {
			t.Parallel()
			operationID := params["operation_id"].(string)
			// The same request on two separately started daemons must not leave
			// the same value on disk: anything a reader of the file can compute
			// from a guess at the text would be equal.
			var stored []string
			for range 2 {
				store, deviceID, psk := fingerprintFixture(t)
				fake := runtime.NewFake()
				client := startedDaemonClient(t, store, fake, deviceID, psk)
				first, err := client.RPC(op, params)
				if err != nil {
					t.Fatal(err)
				}
				applied := paneInputs(fake)
				replay, err := client.RPC(op, params)
				if err != nil || string(replay) != string(first) {
					t.Fatalf("replay in one process = %s err=%v, want %s", replay, err, first)
				}
				if applied == 0 || paneInputs(fake) != applied {
					t.Fatalf("pane inputs = %d after replay, %d before", paneInputs(fake), applied)
				}
				stored = append(stored, storedFingerprint(t, store, operationID))
				raw, err := os.ReadFile(filepath.Join(store.Dir, "operations.json"))
				if err != nil {
					t.Fatal(err)
				}
				textSum := sha256.Sum256([]byte(fingerprintTestText))
				if strings.Contains(string(raw), fingerprintTestText) || strings.Contains(string(raw), hex.EncodeToString(textSum[:])) {
					t.Fatalf("operations.json reveals the text: %s", raw)
				}
			}
			if stored[0] == stored[1] {
				t.Fatalf("two daemons stored the same fingerprint %s", stored[0])
			}
		})
	}
}

// covers: A7
func TestOperationReplayAfterRestartConflicts(t *testing.T) {
	t.Parallel()
	for op, params := range textOperations() {
		t.Run(op, func(t *testing.T) {
			t.Parallel()
			store, deviceID, psk := fingerprintFixture(t)
			fake := runtime.NewFake()
			if _, err := startedDaemonClient(t, store, fake, deviceID, psk).RPC(op, params); err != nil {
				t.Fatal(err)
			}
			applied := paneInputs(fake)
			before := storedFingerprint(t, store, params["operation_id"].(string))

			restarted := startedDaemonClient(t, store, fake, deviceID, psk)
			if _, err := restarted.RPC(op, params); err == nil || err.Error() != "conflict" {
				t.Fatalf("replay after restart: err=%v, want conflict", err)
			}
			if paneInputs(fake) != applied {
				t.Fatalf("replay after restart ran again: %d inputs, want %d", paneInputs(fake), applied)
			}
			if after := storedFingerprint(t, store, params["operation_id"].(string)); after != before {
				t.Fatalf("stored entry was rewritten: %s != %s", after, before)
			}
		})
	}
}
