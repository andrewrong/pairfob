import { Loader2, Mic, Square, X } from "lucide-react";
import { useEffect, useState, useSyncExternalStore } from "react";
import { Button } from "../../../shared/ui/primitives/button";
import { haptic } from "../../../lib/dom";
import { computersStore } from "../../computers/catalog-store";
import { connectionStore } from "../../connection/connection-store";
import { capabilitiesStore } from "../../operations/capabilities-store";
import { sessionStore } from "../session-store";
import { voiceT } from "./voice-copy";
import { voiceController } from "./voice-runtime";
import { voiceSupported } from "./voice-support";

function subscribeSupport(listener: () => void): () => void {
  const unsubs = [
    sessionStore.subscribe(listener),
    computersStore.subscribe(listener),
    connectionStore.subscribe(listener),
    capabilitiesStore.subscribe(listener),
  ];
  return () => unsubs.forEach((unsubscribe) => unsubscribe());
}

function clock(startedAt: number, now: number): string {
  const seconds = Math.max(0, Math.floor((now - startedAt) / 1000));
  return `${Math.floor(seconds / 60)}:${String(seconds % 60).padStart(2, "0")}`;
}

/**
 * Microphone button for the batch compose controls: tap to record, tap to stop
 * and transcribe, the text lands at the caret and is never sent. Absent (not
 * disabled) whenever voice input cannot work here.
 */
export function VoiceButton() {
  const supported = useSyncExternalStore(subscribeSupport, voiceSupported);
  const controller = voiceController();
  const state = useSyncExternalStore(controller.subscribe, controller.state);
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    if (state.phase !== "recording") return;
    setNow(Date.now());
    const id = setInterval(() => setNow(Date.now()), 500);
    return () => clearInterval(id);
  }, [state.phase]);
  // Leaving the pane or losing support abandons a recording in flight.
  useEffect(() => { if (!supported) controller.cancel(); }, [supported, controller]);
  useEffect(() => () => controller.cancel(), [controller]);
  if (!supported) return null;
  const recording = state.phase === "recording";
  const busy = state.phase === "transcribing";
  return <>
    <Button
      className={`voice-btn${recording ? " voice-recording" : ""}`}
      aria-label={voiceT(recording ? "voice.stop" : busy ? "voice.transcribing" : "voice.start")}
      aria-busy={busy}
      disabled={busy}
      onClick={() => { haptic(2); void controller.toggle(); }}
    >
      {busy ? <Loader2 className="voice-spin" size={20} aria-hidden="true" />
        : recording ? <Square size={18} aria-hidden="true" /> : <Mic size={20} aria-hidden="true" />}
      {recording && <span className="voice-timer"><span className="voice-dot" aria-hidden="true" />{clock(state.startedAt, now)}</span>}
    </Button>
    {(recording || busy) && <Button className="voice-cancel" aria-label={voiceT("voice.cancel")} onClick={() => controller.cancel()}>
      <X size={16} aria-hidden="true" />
    </Button>}
    <span className="voice-notice" role="status" aria-live="polite" hidden={!state.notice}
      onClick={() => controller.dismissNotice()}>
      {state.notice ? voiceT(`voice.${state.notice}`) : ""}
    </span>
  </>;
}
