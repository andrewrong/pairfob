package daemon

import (
	"encoding/json"
	"time"

	"pairfob/internal/crypto/aead"
	"pairfob/internal/envelope"
)

func (e *Engine) sendPoke(reason, paneID string) {
	e.pokeSessions(reason, paneID, nil)
}

// pokeSessions sends one Poke to the established sessions in only, or to all
// of them when only is nil. One failing session does not stop the others.
func (e *Engine) pokeSessions(reason, paneID string, only map[*sess]bool) {
	params := map[string]any{"reason": reason}
	if paneID != "" {
		params["pane_id"] = paneID
	}
	body, err := json.Marshal(map[string]any{"v": 1, "op": "Poke", "params": params})
	if err != nil {
		return
	}
	e.mu.Lock()
	sessions := make([]*sess, 0, len(e.sessions))
	for _, s := range e.sessions {
		if s.state == "established" && (only == nil || only[s]) {
			sessions = append(sessions, s)
		}
	}
	e.mu.Unlock()
	for _, s := range sessions {
		s.sendMu.Lock()
		if !s.sendEpochLive() {
			s.sendMu.Unlock()
			continue
		}
		e.mu.Lock()
		active := s.state == "established" && e.sessions[s.routeID] == s && s.s2c != nil
		e.mu.Unlock()
		if !active {
			s.sendMu.Unlock()
			continue
		}
		payload, err := aead.Seal(s.s2c, s.routeID, body)
		if err == nil {
			_ = e.sendSessionFrame(s, envelope.Frame{Version: 1, Typ: envelope.TypFWD, RouteID: s.routeID, Payload: payload})
		}
		s.sendMu.Unlock()
	}
}

type runtimeAvailability uint8

const (
	runtimeUnknown runtimeAvailability = iota
	runtimeOffline
	runtimeOnline
)

func transitionRuntimeAvailability(current runtimeAvailability, online bool) (runtimeAvailability, string) {
	next, reason := runtimeOffline, "herdr_offline"
	if online {
		next, reason = runtimeOnline, "herdr_online"
	}
	if current == next {
		return next, ""
	}
	return next, reason
}

// MonitorPush runs the default-session monitor and leases bounded monitors for
// named sessions observed by authenticated RPCs. Event subscriptions accelerate
// refreshes; authoritative snapshots remain the convergence source.
func (e *Engine) MonitorPush(stop <-chan struct{}, every time.Duration) {
	e.runRuntimeMonitors(stop, every)
}
