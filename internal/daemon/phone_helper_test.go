package daemon

import (
	"crypto/rand"
	"encoding/hex"
	"testing"

	"pairfob/internal/envelope"
	"pairfob/internal/mux"
	"pairfob/internal/phone"
)

func attachPhone(t *testing.T, engine *Engine) *phone.Client {
	t.Helper()
	psk := make([]byte, 32)
	if _, err := rand.Read(psk); err != nil {
		t.Fatal(err)
	}
	deviceID := "dev_" + hex.EncodeToString(psk[:8])
	engine.PutDevice(deviceID, psk)
	clientSide, hubClient := mux.NewPipePair(128)
	stopClient := pump(t, hubClient, func(frame envelope.Frame) { engine.Hub.HandleClient(hubClient, frame) })
	t.Cleanup(func() { close(stopClient) })
	client := &phone.Client{Conn: clientSide, DeviceID: deviceID, PSK: psk, DaemonPK: engine.PK}
	if err := client.Resume(engine.DaemonID); err != nil {
		t.Fatal(err)
	}
	return client
}

func clientRoute(engine *Engine, client *phone.Client) [16]byte {
	engine.mu.Lock()
	defer engine.mu.Unlock()
	for rid, s := range engine.sessions {
		if s.deviceID == client.DeviceID {
			return rid
		}
	}
	return [16]byte{}
}
