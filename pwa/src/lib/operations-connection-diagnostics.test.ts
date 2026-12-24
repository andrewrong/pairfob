import { describe, expect, test } from "bun:test";
import { NO_OPERATION_CAPABILITIES, parseRuntimeOperationsConfig } from "./operations";

const { connection_diagnostics: _omitted, ...oldCapabilities } = { ...NO_OPERATION_CAPABILITIES } as Record<string, boolean>;

function config(capabilities: Record<string, unknown>) {
  return {
    protocol: 1, build: "v1", daemon_id: "d_aaaaaaaaaaaaaaaaaaaa", hostname: "herdbox", runtime: "herdr",
    vapid_public: "", submit_keys: ["Enter"], idle_pause_ms: 5000, push_delivery: "webpush", push_enabled: false,
    agent_kinds: [], capabilities,
  };
}

const read = (capabilities: Record<string, unknown>) =>
  (parseRuntimeOperationsConfig(config(capabilities)).capabilities as Record<string, boolean>).connection_diagnostics;

describe("connection_diagnostics capability", () => {
  // covers: A6
  test("an older computer without the key is accepted and reads as false", () => {
    expect(read(oldCapabilities)).toBe(false);
  });

  // covers: A6
  test("an advertised capability is read, a non-boolean one is rejected", () => {
    expect(read({ ...oldCapabilities, connection_diagnostics: true })).toBe(true);
    expect(() => read({ ...oldCapabilities, connection_diagnostics: "yes" })).toThrow();
  });
});
