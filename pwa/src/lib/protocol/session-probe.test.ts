import { Window } from "happy-dom";
import { afterEach, beforeEach, describe, expect, spyOn, test } from "bun:test";
import { Direction, DIR_C, DIR_S } from "./aead.ts";
import { watchPageVisibility } from "./page-activity.ts";
import { Typ, type Frame } from "./envelope.ts";
import type { FrameChannel } from "./frame-channel.ts";
import { ProtocolError } from "./errors.ts";
import { SessionTransport } from "./session-transport.ts";
import { SessionProbe, type ProbeHost } from "./session-probe.ts";

const realm = new Window();

class Page extends realm.EventTarget {
  visibilityState = "visible";
  show(hidden: boolean): void {
    this.visibilityState = hidden ? "hidden" : "visible";
    this.dispatchEvent(new realm.Event("visibilitychange"));
  }
}
class Channel implements FrameChannel {
  readonly kind = "relay" as const;
  sent: Frame[] = [];
  closed = false;
  handler: (frame: Frame) => void = () => undefined;
  send(frame: Frame): void { this.sent.push(frame); }
  close(): void { this.closed = true; }
  use(handler: (frame: Frame) => void): void { this.handler = handler; }
  onClose(): () => void { return () => undefined; }
  async next(): Promise<Frame> { throw new Error("unused"); }
}
let page: Page;
let documentDescriptor: PropertyDescriptor | undefined;
beforeEach(() => {
  documentDescriptor = Object.getOwnPropertyDescriptor(globalThis, "document");
  page = new Page();
  Object.defineProperty(globalThis, "document", { configurable: true, value: page });
});
afterEach(() => {
  if (documentDescriptor) Object.defineProperty(globalThis, "document", documentDescriptor);
  else Reflect.deleteProperty(globalThis, "document");
});

function transport(channel: FrameChannel): SessionTransport {
  const key = new Uint8Array(32).fill(1);
  const sid = new Uint8Array(16).fill(2);
  return new SessionTransport(channel, sid, new Direction(key, DIR_C), new Direction(key, DIR_S), () => undefined);
}

describe("foreground heartbeat recovery", () => {
  test("background time and queued PONG do not destroy the existing transport", () => {
    let beat = () => undefined;
    let now = 0;
    const interval = spyOn(globalThis, "setInterval").mockImplementation(((fn: () => void) => { beat = fn; return 1; }) as typeof setInterval);
    const clock = spyOn(performance, "now").mockImplementation(() => now);
    const channel = new Channel();
    const session = transport(channel);
    try {
      const ping = channel.sent[0]!;
      page.show(true);
      now = 120_000;
      beat();
      expect(channel.closed).toBe(false);
      expect(channel.sent).toHaveLength(1);
      page.show(false);
      beat(); // Timers can run before the queued PONG after suspension.
      expect(channel.closed).toBe(false);
      channel.handler({ ...ping, typ: Typ.PONG });
      now += 25_000;
      beat();
      expect(channel.closed).toBe(false);
      expect(channel.sent).toHaveLength(2);
      now += 25_000;
      beat(); // A real unresponsive foreground connection still fails.
      expect(channel.closed).toBe(true);
    } finally {
      session.close(); interval.mockRestore(); clock.mockRestore();
    }
  });

  test("an invalid queued PONG still fails closed", () => {
    const channel = new Channel();
    const session = transport(channel);
    page.show(true);
    page.show(false);
    channel.handler({ ...channel.sent[0]!, typ: Typ.PONG, payload: new Uint8Array(8).fill(99) });
    expect(channel.closed).toBe(true);
    session.close();
  });
});

function driverFixture() {
  const calls: Array<{ timeout: number | undefined; resolve: (value: unknown) => void; reject: (error: Error) => void }> = [];
  const failures: ProtocolError[] = [];
  const session = {
    kind: "relay",
    diagnose: () => undefined,
    rpc: (_op: string, _params: unknown, timeout?: number) => new Promise((resolve, reject) => calls.push({ timeout, resolve, reject })),
    suspend: (error: ProtocolError) => failures.push(error),
  } as unknown as SessionTransport;
  const events: string[] = [];
  const host = { prepareRelay: () => undefined, cancelPreparedRelay: () => undefined, getTransport: () => session, emit: (event: { type: string }) => events.push(event.type) } as ProbeHost;
  const driver = new SessionProbe(host);
  const visibility = () => driver.setPageHidden(page.visibilityState === "hidden");
  page.addEventListener("visibilitychange", visibility);
  return { driver, session, calls, failures, events, host };
}
const settle = async () => { for (let i = 0; i < 6; i++) await Promise.resolve(); };

describe("foreground probes", () => {
  test("duplicate resume events share one 3s probe", async () => {
    const f = driverFixture();
    page.show(true);
    f.driver.probe(f.session, "probe");
    expect(f.calls).toHaveLength(0);
    page.show(false);
    f.driver.probe(f.session, "probe");
    f.driver.probe(f.session, "probe");
    expect(f.calls).toHaveLength(1);
    expect(f.calls[0]!.timeout).toBe(3_000);
    expect(f.events).toEqual(["checking"]);
    f.calls[0]!.resolve({});
    await settle();
    expect(f.failures).toHaveLength(0);
    expect(f.events).toEqual(["checking", "connected"]);
    f.driver.dispose();
  });

  test("a failed foreground probe falls back after the bounded budget", async () => {
    const f = driverFixture();
    f.driver.probe(f.session, "probe");
    f.calls[0]!.reject(new ProtocolError("timeout", "test"));
    await settle();
    expect(f.failures).toHaveLength(1);
    expect(f.failures[0]!.diagnostics?.reason).toBe("foreground_probe_failed");
    f.driver.dispose();
  });

  test("a probe from an earlier foreground cannot tear down the resumed connection", async () => {
    const f = driverFixture();
    f.driver.probe(f.session, "probe");
    page.show(true);
    page.show(false);
    f.driver.probe(f.session, "probe");
    f.calls[0]!.reject(new ProtocolError("timeout", "old"));
    await settle();
    expect(f.failures).toHaveLength(0);
    f.driver.probe(f.session, "probe");
    expect(f.calls).toHaveLength(2);
    f.calls[1]!.resolve({});
    await settle();
    f.driver.dispose();
  });
});


describe("probe readiness ownership", () => {
  test("an old success cannot mark a later foreground ready", async () => {
    const f = driverFixture();
    f.driver.probe(f.session, "probe");
    page.show(true);
    page.show(false);
    f.driver.probe(f.session, "probe");
    f.calls[0]!.resolve({});
    await settle();
    expect(f.events).toEqual(["checking", "checking"]);
    f.calls[1]!.resolve({});
    await settle();
    expect(f.events.at(-1)).toBe("connected");
    f.driver.dispose();
  });

  test("disposing a probe suppresses its late success", async () => {
    const f = driverFixture();
    f.driver.probe(f.session, "probe");
    f.driver.dispose();
    f.calls[0]!.resolve({});
    await settle();
    expect(f.events).toEqual(["checking"]);
  });

  test("relay recovery also waits for a fresh response", async () => {
    const f = driverFixture();
    f.driver.probe(f.session, "probe");
    expect(f.events).toEqual(["checking"]);
    f.calls[0]!.resolve({});
    await settle();
    expect(f.events).toEqual(["checking", "connected"]);
    f.driver.dispose();
  });
});

describe("transport lifecycle integration", () => {
  test("session visibility handling supplies the probe skipped by an earlier main listener", async () => {
    let f: ReturnType<typeof driverFixture>;
    // main.ts registers before a live session exists.
    page.addEventListener("visibilitychange", () => {
      if (page.visibilityState === "visible") f.driver.probe(f.session, "probe");
    });
    f = driverFixture();
    const unwatch = watchPageVisibility((hidden) => {
      f.driver.setPageHidden(hidden);
      if (!hidden) f.driver.probe(f.session, "probe");
    });
    page.show(true);
    page.show(false);
    expect(f.calls).toHaveLength(1);
    f.calls[0]!.resolve({});
    await settle();
    unwatch();
    f.driver.dispose();
  });
});


describe("bounded foreground recovery", () => {
  function timedFixture() {
    const timers = new Map<number, () => void>();
    const timer = spyOn(globalThis, "setTimeout").mockImplementation(((fn: () => void, ms: number) => {
      timers.set(ms, fn); return ms;
    }) as typeof setTimeout);
    const clear = spyOn(globalThis, "clearTimeout").mockImplementation(((id: number) => { timers.delete(id); }) as typeof clearTimeout);
    const f = driverFixture();
    let warmed = 0, cancelled = 0;
    Object.assign(f.host, { prepareRelay: () => { warmed++; }, cancelPreparedRelay: () => { cancelled++; } });
    return { ...f, timers, warmed: () => warmed, cancelled: () => cancelled,
      cleanup: () => { f.driver.dispose(); timer.mockRestore(); clear.mockRestore(); } };
  }
  test("healthy response cancels warmup before any extra socket opens", async () => {
    const f = timedFixture();
    try {
      f.driver.probe(f.session, "probe");
      f.calls[0]!.resolve({}); await settle();
      expect(f.warmed()).toBe(0); expect(f.cancelled()).toBe(1);
      expect(f.timers.size).toBe(0); expect(f.events.at(-1)).toBe("connected");
    } finally { f.cleanup(); }
  });
  test("slow probe prepares once and discards backup after old connection recovers", async () => {
    const f = timedFixture();
    try {
      f.driver.probe(f.session, "probe"); f.driver.probe(f.session, "path");
      f.timers.get(500)!(); expect(f.warmed()).toBe(1);
      f.calls[0]!.resolve({}); await settle();
      expect(f.cancelled()).toBe(1); expect(f.failures).toHaveLength(0);
    } finally { f.cleanup(); }
  });
  for (const action of ["hidden", "dispose"] as const) {
    test(`${action} cancels deadlines and suppresses late success`, async () => {
      const f = timedFixture();
      try {
        f.driver.probe(f.session, "probe");
        if (action === "hidden") page.show(true); else f.driver.dispose();
        expect(f.timers.size).toBe(0);
        f.calls[0]!.resolve({}); await settle();
        expect(f.warmed()).toBe(0); expect(f.failures).toHaveLength(0);
        expect(f.events).toEqual(["checking"]);
      } finally { f.cleanup(); }
    });
  }
});


test("a checking listener reentering recovery shares the already-owned probe", async () => {
  const f = driverFixture();
  let reentered = false;
  const emit = f.host.emit;
  f.host.emit = event => {
    emit(event);
    if (!reentered && event.type === "checking") {
      reentered = true;
      f.driver.probe(f.session, "path");
    }
  };
  try {
    f.driver.probe(f.session, "probe");
    expect(f.calls).toHaveLength(1);
    f.calls[0]!.resolve({}); await settle();
    expect(f.events).toEqual(["checking", "connected"]);
  } finally { f.driver.dispose(); }
});

describe("network-change probe", () => {
  test("a healthy connection answers a path probe without being replaced", async () => {
    const f = driverFixture();
    f.driver.probe(f.session, "path");
    f.calls[0]!.resolve({});
    await settle();
    expect(f.events).toEqual(["checking", "connected"]);
    expect(f.failures).toHaveLength(0);
    f.driver.dispose();
  });

  test("a failed path probe suspends the connection for a fresh reconnect", async () => {
    const f = driverFixture();
    f.driver.probe(f.session, "path");
    f.calls[0]!.reject(new ProtocolError("timeout", "no answer"));
    await settle();
    expect(f.events).toEqual(["checking"]);
    expect(f.failures).toHaveLength(1);
    expect(f.failures[0]!.diagnostics?.reason).toBe("path_probe_failed");
    f.driver.dispose();
  });
});
