import { ProtocolError } from "../../../lib/protocol/errors";
import { liveSession } from "../../computers/catalog-store";
import type { AttachmentScope } from "../attachments/attach-model";
import { currentAttachmentScope, transferPort } from "../attachments/attachments-context";
import { createVoiceController, type RecorderLike, type VoiceController, type VoiceDeps } from "./voice-controller";
import { insertAtCaret } from "./voice-insert";

const MIME_PREFERENCE = ["audio/mp4", "audio/webm"];

function sameScope(a: AttachmentScope | null, b: AttachmentScope | null): boolean {
  return a !== null && b !== null && a.daemonId === b.daemonId && a.paneId === b.paneId;
}

function adaptRecorder(recorder: MediaRecorder): RecorderLike {
  const adapted: RecorderLike = {
    get mimeType() { return recorder.mimeType; },
    ondataavailable: null,
    onstop: null,
    start: () => recorder.start(),
    stop: () => { if (recorder.state !== "inactive") recorder.stop(); },
  };
  recorder.addEventListener("dataavailable", (event) => adapted.ondataavailable?.({ data: event.data }));
  recorder.addEventListener("stop", () => adapted.onstop?.());
  return adapted;
}

/** Browser-backed collaborators; the scope is the pane the recording started in. */
function browserDeps(): VoiceDeps {
  let scope: AttachmentScope | null = null;
  return {
    async getUserMedia() {
      scope = currentAttachmentScope();
      return navigator.mediaDevices.getUserMedia({ audio: true });
    },
    preferredMime: () => MIME_PREFERENCE.find((type) => MediaRecorder.isTypeSupported?.(type)),
    createRecorder: (stream, mimeType) => adaptRecorder(new MediaRecorder(stream as MediaStream, mimeType ? { mimeType } : undefined)),
    setTimeout: (fn, ms) => setTimeout(fn, ms),
    clearTimeout: (handle) => clearTimeout(handle as ReturnType<typeof setTimeout>),
    now: () => Date.now(),
    perfNow: () => performance.now(),
    async upload(file) {
      const session = liveSession();
      if (!scope || !session) throw new ProtocolError("disconnected", "连接已断开");
      // The attachment transfer, but never the tray: a recording is not an attachment.
      const state = await (await transferPort()).upload(session, scope.paneId, file);
      if (state.state !== "committed") throw new ProtocolError("conflict", "录音上传未完成");
      return state.upload_id;
    },
    async transcribe(uploadId, timing) {
      const session = liveSession();
      if (!session?.transcribeAudio) throw new ProtocolError("unsupported", "电脑端不支持语音转写");
      return (await session.transcribeAudio(uploadId, timing)).text;
    },
    insert: insertAtCaret,
    sameScope: () => sameScope(scope, currentAttachmentScope()),
  };
}

let shared: VoiceController | null = null;

/** The one voice controller of the page; at most one recording exists at a time. */
export function voiceController(): VoiceController {
  shared ??= createVoiceController(browserDeps());
  return shared;
}
