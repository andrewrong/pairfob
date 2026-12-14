import { describe, expect, test } from "bun:test";
import { NO_OPERATION_CAPABILITIES, parseRuntimeOperationsConfig } from "../operations.ts";
import { validateSessionMessage } from "./client.ts";

describe("transcribe protocol", () => {
  test("transcribe error codes are accepted from the daemon", () => {
    for (const code of ["transcribe_busy", "transcribe_unavailable", "transcribe_failed"]) {
      const msg = validateSessionMessage({ v: 1, id: "req_1", ok: false, error: { code, message: "x" } });
      expect(msg).toEqual({ kind: "response", id: "req_1", ok: false, error: { code, message: "x" } });
    }
  });

  test("transcribe_audio capability is parsed and optional", () => {
    const base = {
      protocol: 1, build: "0.1.0", daemon_id: "d_test", hostname: "h", runtime: "fake", vapid_public: "",
      submit_keys: ["Enter"], idle_pause_ms: 0, push_delivery: "webpush", push_enabled: false, agent_kinds: [],
    };
    const { transcribe_audio, ...legacy } = NO_OPERATION_CAPABILITIES as Record<string, boolean>;
    expect(parseRuntimeOperationsConfig({ ...base, capabilities: { ...legacy, transcribe_audio: true } }).capabilities.transcribe_audio).toBe(true);
    expect(parseRuntimeOperationsConfig({ ...base, capabilities: legacy }).capabilities.transcribe_audio).toBe(false);
  });
});
