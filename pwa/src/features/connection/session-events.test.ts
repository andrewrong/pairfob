import { afterEach, beforeEach, describe, expect, test } from "bun:test";
import "../../../test-support/boot-dom";
import type { LiveSession, PairResult } from "../../lib/protocol/client";
import { attachLiveSession, liveSession, setCredential } from "../computers/catalog-store";
import { connectionStore, noteRelayRtt } from "./connection-store";
import { setScreen } from "../../app/navigation-store";
import { resetObservationLifecycle, selectPane, setAgentChat } from "../session/session-store";
import { batch } from "../../shared/model/domain-store";
import { ComputerSessions } from "../computers/session-pool";
import { observeSessionEvent, type SessionEventPorts } from "./session-events";

const pair: PairResult = { daemonId: "A", deviceId: "dev", fp: "f" } as unknown as PairResult;

let stops: Array<() => void> = [];
let calls: string[] = [];
let session: LiveSession;
let pool: ComputerSessions;

const eventPorts: SessionEventPorts = {
  documentVisible: () => true,
  commitView: () => calls.push("commitView"),
  clearNotice: () => calls.push("clear"),
  showStatus: () => calls.push("status"),
  startPolling: () => calls.push("start"),
  stopPolling: () => calls.push("stop"),
  retireAgentTraceReads: () => undefined,
  refreshRuntime: async () => {
    calls.push("runtime");
  },
  refreshSnapshot: async () => {
    calls.push("snapshot");
  },
  wakePane: () => calls.push("pane"),
  handleGuidedEvent: () => false,
  handleFullTerminalEvent: () => false,
  handleInactiveTerminal: async () => {
    calls.push("inactive");
  },
  handleActiveTerminal: async () => {
    calls.push("active");
  },
  sessionEventNotice: () => "",
};

beforeEach(async () => {
  stops = [];
  calls = [];
  resetObservationLifecycle();
  selectPane("");
  setAgentChat(false);
  setScreen("home");
  session = {
    isConnected: () => true,
    onEvent: () => () => undefined,
    close() {},
  } as unknown as LiveSession;
  pool = new ComputerSessions(3);
  await pool.activate(pair, async () => session);
  attachLiveSession(session);
  batch(() => {
    setCredential(pair);
    noteRelayRtt(null);

  });
});

afterEach(() => {
  for (const stop of stops) stop();
  attachLiveSession(null);
  resetObservationLifecycle();
});

describe("session event observation", () => {
  test("foreground checking and the first retry keep the live presentation without a warning", () => {
    session.isChecking = () => true;

    for (const type of ["checking", "disconnected", "reconnecting"] as const) {
      calls = [];
      observeSessionEvent(pool, "A", session, { type }, eventPorts);
      expect(calls).toEqual(["stop", "clear", "commitView"]);
    }
    session.isChecking = () => false;
    calls = [];
    observeSessionEvent(pool, "A", session, { type: "connected" }, eventPorts);
    expect(calls).toEqual(["clear", "start", "commitView", "runtime"]);
  });

  test("a latency RTT publication switching sessions cannot write the old event's state", () => {
    stops.push(connectionStore.subscribe(() => {
      if (connectionStore.get().relayRttMs === 8 && liveSession() === session) {
        attachLiveSession({ isConnected: () => true } as unknown as LiveSession);
      }
    }));
    observeSessionEvent(pool, "A", session, { type: "latency", rttMs: 8 }, eventPorts);
    expect(calls).toEqual([]);
  });

  test("an ordinary latency update rounds the RTT", () => {
    observeSessionEvent(pool, "A", session, { type: "latency", rttMs: 8.2 }, eventPorts);
    expect(connectionStore.get().relayRttMs).toBe(8);
    expect(calls).toEqual([]);
  });

  test("an agent-status poke orders the pane tail wake after its snapshot", async () => {
    setScreen("pane");
    selectPane("p1");
    setAgentChat(true);
    let finishSnapshot!: () => void;
    const ports: SessionEventPorts = {
      ...eventPorts,
      refreshSnapshot: async () => {
        calls.push("snapshot:start");
        await new Promise<void>((resolve) => { finishSnapshot = resolve; });
        calls.push("snapshot:done");
      },
    };
    observeSessionEvent(pool, "A", session, { type: "poke", paneId: "p1", reason: "agent_status" }, ports);
    expect(calls).toEqual(["snapshot:start"]);
    finishSnapshot();
    await Promise.resolve();
    await Promise.resolve();
    expect(calls).toEqual(["snapshot:start", "snapshot:done", "pane"]);
  });

  test("poke routing and inactive-terminal ownership stay per-session", () => {
    observeSessionEvent(pool, "A", session, { type: "poke", reason: "herdr_online" }, eventPorts);
    expect(calls).toEqual(["runtime"]);
    calls = [];
    attachLiveSession(null);
    observeSessionEvent(pool, "A", session, { type: "terminal", code: "revoked" }, eventPorts);
    expect(calls).toEqual(["inactive"]);
  });

  test("a disconnect publication switching sessions stops only the retiring owner's effects", () => {
    stops.push(connectionStore.subscribe(() => {
      if (connectionStore.get().relayRttMs === null && liveSession() === session) {
        attachLiveSession({ isConnected: () => true } as unknown as LiveSession);

      }
    }));
    observeSessionEvent(pool, "A", session, { type: "disconnected" }, eventPorts);
    expect(liveSession()).not.toBe(session);
    // The old owner's stop/status/paint must not run for the replacement.
    expect(calls).toEqual([]);
  });
});
