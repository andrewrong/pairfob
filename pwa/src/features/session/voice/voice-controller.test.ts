import { beforeEach, describe, expect, test } from "bun:test";
import { ProtocolError } from "../../../lib/protocol/errors";
import {
  createVoiceController,
  VOICE_MAX_MS,
  type RecorderLike,
  type VoiceController,
  type VoiceDeps,
} from "./voice-controller";

type Rig = {
  controller: VoiceController;
  draft: { text: string; caret: number };
  uploads: File[];
  transcribed: string[];
  timings: unknown[];
  perf: number;
  stoppedTracks: number;
  timers: Map<number, { fn: () => void; ms: number }>;
  recorder: RecorderLike | null;
  transcribeResult: () => Promise<string>;
  micError: Error | null;
  inScope: boolean;
};

let rig: Rig;

async function flush(): Promise<void> {
  for (let i = 0; i < 30; i++) await Promise.resolve();
}

beforeEach(() => {
  let nextTimer = 1;
  let clock = 1_000;
  rig = {
    draft: { text: "hello world", caret: 5 },
    uploads: [],
    transcribed: [],
    timings: [],
    perf: 0,
    stoppedTracks: 0,
    timers: new Map(),
    recorder: null,
    transcribeResult: async () => "你好",
    micError: null,
    inScope: true,
    controller: undefined as unknown as VoiceController,
  };
  const deps: VoiceDeps = {
    getUserMedia: async () => {
      if (rig.micError) throw rig.micError;
      return { getTracks: () => [{ stop: () => { rig.stoppedTracks++; } }] };
    },
    preferredMime: () => "audio/mp4",
    createRecorder: (_stream, mimeType) => {
      const recorder: RecorderLike = {
        mimeType: mimeType ?? "audio/webm",
        ondataavailable: null,
        onstop: null,
        start() {},
        stop() {
          recorder.ondataavailable?.({ data: new Blob([new Uint8Array(2048)], { type: recorder.mimeType }) });
          recorder.onstop?.();
        },
      };
      rig.recorder = recorder;
      return recorder;
    },
    setTimeout: (fn, ms) => { const id = nextTimer++; rig.timers.set(id, { fn, ms }); return id; },
    clearTimeout: (handle) => { rig.timers.delete(handle as number); },
    now: () => clock++,
    perfNow: () => rig.perf,
    upload: async (file) => { rig.uploads.push(file); rig.perf += 300; return "12345678-1234-4234-8234-123456789abc"; },
    transcribe: async (uploadId, timing) => { rig.transcribed.push(uploadId); rig.timings.push(timing); return rig.transcribeResult(); },
    insert: (text) => {
      rig.draft.text = rig.draft.text.slice(0, rig.draft.caret) + text + rig.draft.text.slice(rig.draft.caret);
      return true;
    },
    sameScope: () => rig.inScope,
  };
  rig.controller = createVoiceController(deps);
});

describe("voice inserts transcript", () => {
  // covers: A2
  test("stopping uploads the recording, transcribes it and inserts at the caret without sending", async () => {
    await rig.controller.toggle();
    expect(rig.controller.state().phase).toBe("recording");
    await rig.controller.toggle();
    expect(rig.controller.state().phase).toBe("transcribing");
    await flush();
    expect(rig.uploads).toHaveLength(1);
    expect(rig.uploads[0]!.type).toBe("audio/mp4");
    expect(rig.uploads[0]!.size).toBe(2048);
    expect(rig.transcribed).toEqual(["12345678-1234-4234-8234-123456789abc"]);
    expect(rig.draft.text).toBe("hello你好 world");
    expect(rig.controller.state().phase).toBe("idle");
    expect(rig.controller.state().notice).toBeNull();
  });

  // covers: A5
  test("transcribe receives the measured record and upload milliseconds", async () => {
    rig.perf = 100;
    await rig.controller.toggle();
    rig.perf = 1600;
    await rig.controller.toggle();
    await flush();
    expect(rig.timings).toEqual([{ record_ms: 1500, upload_ms: 300 }]);
  });

  test("a transcript that arrives after the pane changed is dropped", async () => {
    await rig.controller.toggle();
    await rig.controller.toggle();
    rig.inScope = false;
    await flush();
    expect(rig.draft.text).toBe("hello world");
    expect(rig.controller.state().phase).toBe("idle");
  });

  // covers: A2
  test("cancel while transcribing inserts nothing", async () => {
    let release!: (text: string) => void;
    rig.transcribeResult = () => new Promise<string>((resolve) => { release = resolve; });
    await rig.controller.toggle();
    await rig.controller.toggle();
    await flush();
    rig.controller.cancel();
    release("late");
    await flush();
    expect(rig.draft.text).toBe("hello world");
    expect(rig.controller.state().phase).toBe("idle");
  });
});

describe("voice errors keep draft", () => {
  // covers: A3
  test.each([
    ["transcribe_busy", "busy"],
    ["transcribe_unavailable", "unavailable"],
    ["transcribe_failed", "failed"],
  ] as const)("%s shows its notice and leaves the draft untouched", async (code, notice) => {
    rig.transcribeResult = async () => { throw new ProtocolError(code, "x"); };
    await rig.controller.toggle();
    await rig.controller.toggle();
    await flush();
    expect(rig.controller.state().notice).toBe(notice);
    expect(rig.controller.state().phase).toBe("idle");
    expect(rig.draft.text).toBe("hello world");
  });

  // covers: A3
  test("a denied microphone is reported and nothing records", async () => {
    rig.micError = new DOMException("denied", "NotAllowedError");
    await rig.controller.toggle();
    expect(rig.controller.state().notice).toBe("micDenied");
    expect(rig.controller.state().phase).toBe("idle");
  });
});

describe("voice auto stop", () => {
  // covers: A4
  test("recording stops itself at 110 s, transcribes and releases the microphone", async () => {
    await rig.controller.toggle();
    const limit = [...rig.timers.values()].find((timer) => timer.ms === VOICE_MAX_MS);
    expect(limit).toBeDefined();
    expect(rig.stoppedTracks).toBe(0);
    limit!.fn();
    await flush();
    expect(rig.stoppedTracks).toBe(1);
    expect(rig.transcribed).toHaveLength(1);
    expect(rig.draft.text).toBe("hello你好 world");
  });

  // covers: A4
  test("a manual stop releases the microphone and clears the limit timer", async () => {
    await rig.controller.toggle();
    await rig.controller.toggle();
    await flush();
    expect(rig.stoppedTracks).toBe(1);
    expect(rig.timers.size).toBe(0);
  });

  // covers: A4
  test("cancel while recording releases the microphone and uploads nothing", async () => {
    await rig.controller.toggle();
    rig.controller.cancel();
    await flush();
    expect(rig.stoppedTracks).toBe(1);
    expect(rig.uploads).toHaveLength(0);
    expect(rig.controller.state().phase).toBe("idle");
  });
});
