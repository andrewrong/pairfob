/**
 * Voice input controller: record → upload → TranscribeAudio → insert at the
 * caret. Every collaborator is injected, so the flow is testable without a
 * microphone, a network or a DOM.
 */

import { ProtocolError } from "../../../lib/protocol/errors";

export type VoicePhase = "idle" | "recording" | "transcribing";

export type VoiceNoticeKey = "busy" | "unavailable" | "failed" | "micDenied" | "draftFull" | "empty";

export type VoiceState = {
  phase: VoicePhase;
  /** Epoch ms when the current recording started; 0 when not recording. */
  startedAt: number;
  notice: VoiceNoticeKey | null;
};

export type TrackLike = { stop(): void };
export type StreamLike = { getTracks(): TrackLike[] };
export type RecorderLike = {
  readonly mimeType: string;
  ondataavailable: ((event: { data: Blob }) => void) | null;
  onstop: (() => void) | null;
  start(): void;
  stop(): void;
};

/** Durations the phone measured itself; sent to the daemon for tracing. */
/** Sent as the client_timing field of TranscribeAudio. */
export type ClientTiming = { record_ms: number; upload_ms: number };

export type VoiceDeps = {
  getUserMedia(): Promise<StreamLike>;
  /** Preferred container first (audio/mp4, then audio/webm); undefined lets the browser choose. */
  preferredMime(): string | undefined;
  createRecorder(stream: StreamLike, mimeType: string | undefined): RecorderLike;
  setTimeout(fn: () => void, ms: number): unknown;
  clearTimeout(handle: unknown): void;
  now(): number;
  /** Monotonic milliseconds (performance.now()) for measuring durations. */
  perfNow(): number;
  /** Upload one recording through the upload v2 channel; resolves to the upload id. */
  upload(file: File): Promise<string>;
  transcribe(uploadId: string, timing: ClientTiming): Promise<string>;
  /** Insert at the caret without sending. False when the text does not fit. */
  insert(text: string): boolean;
  /** The pane the recording started in is still the live one. */
  sameScope(): boolean;
};

export type VoiceController = {
  state(): VoiceState;
  subscribe(listener: () => void): () => void;
  /** Tap: start when idle, stop (and transcribe) when recording. */
  toggle(): Promise<void>;
  /** Abandon the recording or the pending transcription; nothing is inserted. */
  cancel(): void;
  dismissNotice(): void;
};

/** Longest single recording; the daemon-side transcription budget is sized for this. */
export const VOICE_MAX_MS = 110_000;

const IDLE: VoiceState = { phase: "idle", startedAt: 0, notice: null };

function noticeFor(error: unknown): VoiceNoticeKey {
  const code = error instanceof ProtocolError ? error.code : "";
  if (code === "transcribe_busy") return "busy";
  if (code === "transcribe_unavailable") return "unavailable";
  return "failed";
}

function fileFor(blob: Blob, mimeType: string): File {
  const base = (mimeType || blob.type || "audio/webm").split(";")[0]!.trim() || "audio/webm";
  const ext = base === "audio/mp4" ? "m4a" : "webm";
  return new File([blob], `voice.${ext}`, { type: base });
}

export function createVoiceController(deps: VoiceDeps): VoiceController {
  let state: VoiceState = IDLE;
  const listeners = new Set<() => void>();
  // Bumped by every start and cancel: a stale async continuation sees a new
  // value and backs off, so a cancelled recording never uploads or inserts.
  let epoch = 0;
  let starting = false;
  let micNoticeShown = false;
  let active: { stream: StreamLike; recorder: RecorderLike; timer: unknown; perfStart: number } | null = null;

  const publish = (next: VoiceState): void => {
    state = next;
    for (const listener of [...listeners]) listener();
  };
  const finish = (notice: VoiceNoticeKey | null): void => publish({ ...IDLE, notice });
  const release = (stream: StreamLike): void => {
    for (const track of stream.getTracks()) track.stop();
  };

  const clampMs = (ms: number): number => Math.min(600_000, Math.max(0, Math.round(ms)));

  const transcribe = async (file: File, mine: number, recordMs: number): Promise<void> => {
    try {
      const uploadStart = deps.perfNow();
      const uploadId = await deps.upload(file);
      if (mine !== epoch) return;
      const timing = { record_ms: clampMs(recordMs), upload_ms: clampMs(deps.perfNow() - uploadStart) };
      const text = (await deps.transcribe(uploadId, timing)).trim();
      if (mine !== epoch) return;
      if (!deps.sameScope()) return finish(null);
      if (!text) return finish("empty");
      finish(deps.insert(text) ? null : "draftFull");
    } catch (error) {
      if (mine === epoch) finish(noticeFor(error));
    }
  };

  const stopRecording = (): void => {
    const current = active;
    if (!current) return;
    active = null;
    deps.clearTimeout(current.timer);
    const mine = epoch;
    const recordMs = deps.perfNow() - current.perfStart;
    const chunks: Blob[] = [];
    current.recorder.ondataavailable = (event) => { if (event.data.size > 0) chunks.push(event.data); };
    current.recorder.onstop = () => {
      release(current.stream);
      if (mine !== epoch) return;
      const blob = new Blob(chunks, { type: current.recorder.mimeType });
      if (blob.size === 0) return finish("empty");
      void transcribe(fileFor(blob, current.recorder.mimeType), mine, recordMs);
    };
    publish({ ...state, phase: "transcribing", startedAt: 0 });
    current.recorder.stop();
  };

  const startRecording = async (): Promise<void> => {
    if (starting) return;
    starting = true;
    const mine = ++epoch;
    publish({ ...IDLE });
    try {
      const stream = await deps.getUserMedia();
      if (mine !== epoch) return release(stream);
      const recorder = deps.createRecorder(stream, deps.preferredMime());
      const timer = deps.setTimeout(stopRecording, VOICE_MAX_MS);
      active = { stream, recorder, timer, perfStart: deps.perfNow() };
      recorder.start();
      publish({ phase: "recording", startedAt: deps.now(), notice: null });
    } catch (error) {
      if (mine !== epoch) return;
      const denied = error instanceof DOMException && error.name === "NotAllowedError";
      if (denied && micNoticeShown) return finish(null);
      if (denied) micNoticeShown = true;
      finish(denied ? "micDenied" : "failed");
    } finally {
      starting = false;
    }
  };

  return {
    state: () => state,
    subscribe(listener) {
      listeners.add(listener);
      return () => { listeners.delete(listener); };
    },
    async toggle() {
      if (state.phase === "recording") return stopRecording();
      if (state.phase === "idle") await startRecording();
    },
    cancel() {
      epoch++;
      const current = active;
      active = null;
      if (current) {
        deps.clearTimeout(current.timer);
        current.recorder.ondataavailable = null;
        current.recorder.onstop = null;
        current.recorder.stop();
        release(current.stream);
      }
      if (state !== IDLE) publish(IDLE);
    },
    dismissNotice() {
      if (state.notice) publish({ ...state, notice: null });
    },
  };
}
