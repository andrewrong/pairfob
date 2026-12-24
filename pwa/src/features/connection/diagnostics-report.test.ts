import { afterEach, beforeEach, describe, expect, spyOn, test } from "bun:test";
import "../../../test-support/boot-dom";
import { recordConnectionDiagnostic, type ConnectionDiagnostic } from "../../lib/protocol/connection-diagnostics";
import type { LiveSession, SessionEvent } from "../../lib/protocol/session-types";
import { clearCapabilities } from "../operations/capabilities-store";
import { applyRuntimeIdentity } from "./runtime-store";
import { resetGenerationsForTests } from "./generations";
import { endIdentityRead, refreshHerdConfig } from "./runtime";

const MARKER = "pairfob.connection-diagnostics.reported.v1";

function config(diagnostics?: boolean): Record<string, unknown> {
  const capabilities: Record<string, boolean> = {};
  for (const key of [
    "create_conversation", "create_tab", "split_pane", "prompt_agent", "history",
    "list_worktrees", "create_worktree", "open_worktree", "resize_pane", "swap_pane", "zoom_pane",
  ]) capabilities[key] = false;
  if (diagnostics !== undefined) capabilities.connection_diagnostics = diagnostics;
  return {
    protocol: 1, build: "v1.0.0", daemon_id: "d_aaaaaaaaaaaaaaaaaaaa", hostname: "herdbox", runtime: "herdr",
    vapid_public: "", submit_keys: ["Enter"], idle_pause_ms: 5000, push_delivery: "webpush", push_enabled: false,
    capabilities, agent_kinds: [],
  };
}

/** A computer connection: every GetConfig and report goes through the real observation path. */
function computer(diagnostics?: boolean) {
  const sent: ConnectionDiagnostic[][] = [];
  const listeners = new Set<(event: SessionEvent) => void>();
  const state = { failure: null as Error | null };
  const session = {
    getConfig: async () => config(diagnostics),
    reportConnectionDiagnostics: async (records: ConnectionDiagnostic[]) => {
      sent.push(records);
      if (state.failure) throw state.failure;
      return {};
    },
    onEvent: (listener: (event: SessionEvent) => void) => {
      listeners.add(listener);
      return () => listeners.delete(listener);
    },
  } as unknown as LiveSession;
  const readConfig = async () => {
    await refreshHerdConfig({
      saveCredential: async () => undefined,
      reloadComputers: async () => undefined,
      refreshFromSession: async () => undefined,
      commitView: () => undefined,
      currentLive: () => session,
      currentCredential: () => null,
    });
    // Let the unawaited report settle.
    await new Promise((resolve) => setTimeout(resolve, 0));
  };
  const reconnect = () => {
    for (const listener of listeners) listener({ type: "disconnected", code: "disconnected", message: "gone" });
  };
  return { state, sent, readConfig, reconnect };
}

let clock: ReturnType<typeof spyOn<DateConstructor, "now">> | null = null;
let now = 0;

/** Record one diagnostic at the next millisecond and return that time. */
function note(): number {
  now += 1;
  recordConnectionDiagnostic({ event: "session_open" });
  return now;
}

const times = (batch: ConnectionDiagnostic[] | undefined) => batch?.map((record) => record.at);

beforeEach(() => {
  // Ahead of anything recorded so far (earlier cases included), and marked as already reported.
  now = Math.max(now, Date.now()) + 1_000;
  sessionStorage.setItem(MARKER, String(now));
  clock = spyOn(Date, "now").mockImplementation(() => now);
});

afterEach(() => {
  clock?.mockRestore();
  sessionStorage.removeItem(MARKER);
  endIdentityRead();
  clearCapabilities();
  applyRuntimeIdentity({ herdHost: "", runtimeKind: "" });
  resetGenerationsForTests();
});

describe("connection diagnostics report", () => {
  // covers: A4
  test("each established session sends only records after the marker, once", async () => {
    const mac = computer(true);
    const first = note();
    const second = note();
    await mac.readConfig();
    expect(mac.sent.map(times)).toEqual([[first, second]]);
    expect(sessionStorage.getItem(MARKER)).toBe(String(second));

    const third = note();
    await mac.readConfig();
    expect(mac.sent).toHaveLength(1);

    mac.reconnect();
    await mac.readConfig();
    expect(times(mac.sent[1])).toEqual([third]);
    expect(sessionStorage.getItem(MARKER)).toBe(String(third));
  });

  // covers: A4
  test("a failed report keeps the marker and waits for the next session", async () => {
    const mac = computer(true);
    const marker = sessionStorage.getItem(MARKER);
    const first = note();
    mac.state.failure = new Error("timeout");
    await mac.readConfig();
    await mac.readConfig();
    expect(mac.sent).toHaveLength(1);
    expect(sessionStorage.getItem(MARKER)).toBe(marker);

    mac.state.failure = null;
    mac.reconnect();
    await mac.readConfig();
    // The unsent record again, plus the outcome of the failed attempt.
    expect(mac.sent[1]?.map((record) => [record.at, record.event, record.code])).toEqual([
      [first, "session_open", undefined],
      [first, "diag_report", "other"],
    ]);
    expect(sessionStorage.getItem(MARKER)).toBe(String(first));
  });

  // covers: A4
  test("a later report by another page does not hide this page's unreported records", async () => {
    const mac = computer(true);
    const early = note();
    // localStorage is shared with every page of the origin; the other page has its own records.
    localStorage.setItem(MARKER, String(early + 2_000));
    try {
      await mac.readConfig();
      expect(mac.sent.map(times)).toEqual([[early]]);
    } finally {
      localStorage.removeItem(MARKER);
    }
  });

  // covers: A4
  test("without storage the page still remembers what it reported", async () => {
    const mac = computer(true);
    const blocked = spyOn(sessionStorage, "setItem").mockImplementation(() => { throw new Error("quota"); });
    try {
      const first = note();
      await mac.readConfig();
      mac.reconnect();
      const second = note();
      await mac.readConfig();
      expect(mac.sent.map(times)).toEqual([[first], [second]]);
    } finally {
      blocked.mockRestore();
    }
  });

  test("a computer without the capability gets nothing", async () => {
    for (const mac of [computer(), computer(false)]) {
      note();
      await mac.readConfig();
      expect(mac.sent).toHaveLength(0);
    }
  });
});
