import { connectionDiagnostics } from "./connection-diagnostics";
import { afterEach, beforeEach, describe, expect, test } from "bun:test";
import { Direction, DIR_C, DIR_S } from "./aead.ts";
import { decode, Typ, type Frame } from "./envelope.ts";
import { ProtocolError } from "./errors.ts";
import type { FrameChannel, FrameChannelKind } from "./frame-channel.ts";
import { heartbeatPayload } from "./frame-socket.ts";
import { SessionTransport } from "./session-transport.ts";
import { trackMutationDelivery } from "./session-ws.ts";

class MockChannel implements FrameChannel {
  readonly kind: FrameChannelKind;
  sent: Frame[] = [];
  closed: { code?: number; reason?: string } | null = null;
  failNext: ProtocolError | null = null;
  failFwd: ProtocolError | null = null;
  handler: ((frame: Frame) => void) | null = null;
  private readonly closeHandlers = new Set<(error: ProtocolError) => void>();

  constructor(kind: FrameChannelKind = "relay") {
    this.kind = kind;
  }

  send(frame: Frame): void {
    if (this.closed) throw new ProtocolError("disconnected", "连接已断开");
    if (this.failNext) {
      const error = this.failNext;
      this.failNext = null;
      throw error;
    }
    if (frame.typ === Typ.FWD && this.failFwd) {
      const error = this.failFwd;
      this.failFwd = null;
      throw error;
    }
    this.sent.push(frame);
  }

  close(code?: number, reason?: string): void {
    if (this.closed) return;
    this.closed = { code, reason };
    for (const handler of this.closeHandlers) handler(new ProtocolError("disconnected", "连接已断开"));
  }

  next(): Promise<Frame> {
    return Promise.reject(new ProtocolError("disconnected", "unused"));
  }

  use(handler: (frame: Frame) => void): void {
    this.handler = handler;
  }

  onClose(handler: (error: ProtocolError) => void): () => void {
    this.closeHandlers.add(handler);
    return () => this.closeHandlers.delete(handler);
  }

  deliver(frame: Frame): void {
    this.handler?.(frame);
  }

  fwd(): Frame[] {
    return this.sent.filter((frame) => frame.typ === Typ.FWD);
  }
}

function keys(): { c2s: Direction; s2c: Direction; route: Uint8Array } {
  const key = new Uint8Array(32).fill(7);
  return {
    c2s: new Direction(key, DIR_C),
    s2c: new Direction(key, DIR_S),
    route: new Uint8Array(16).fill(3),
  };
}

function openTransport(channel: MockChannel, c2s: Direction, s2c: Direction, route: Uint8Array): SessionTransport {
  return new SessionTransport(channel, route, c2s, s2c, () => {});
}

describe("SessionTransport post-seal send failure", () => {
  test("capacity rejection fails the epoch and does not send after the buffer drains", async () => {
    const { c2s, s2c, route } = keys();
    const channel = new MockChannel();
    const transport = openTransport(channel, c2s, s2c, route);
    const disconnects: string[] = [];
    transport.onDisconnect((error) => disconnects.push(error.code));
    channel.failFwd = new ProtocolError("backpressure", "发送队列已满");

    const error = await transport.rpc("Snapshot", {}).catch((caught) => caught);
    expect(error).toBeInstanceOf(ProtocolError);
    expect((error as ProtocolError).code).toBe("backpressure");
    expect(c2s.seq).toBe(1n);
    expect(channel.fwd()).toEqual([]);
    expect(channel.closed).toEqual({ code: 1011, reason: "send failed" });
    expect(disconnects).toEqual(["disconnected"]);

    channel.failFwd = null;
    const drained = await transport.rpc("Ping", { t_ms: 1 }).catch((caught) => caught);
    expect(drained).toBeInstanceOf(ProtocolError);
    expect((drained as ProtocolError).code).toBe("disconnected");
    expect(c2s.seq).toBe(1n);
    expect(channel.fwd()).toEqual([]);
    transport.close();
  });

  test("a sealed-but-unsent mutation stays not-sent; an already-sent mutation becomes unknown_outcome", async () => {
    const { c2s, s2c, route } = keys();
    const channel = new MockChannel();
    const transport = openTransport(channel, c2s, s2c, route);

    const first = trackMutationDelivery((markSent) => transport.rpc("SendText", { pane_id: "w0:p1", text: "x" }, 8_000, markSent));
    expect(channel.fwd()).toHaveLength(1);
    expect(c2s.seq).toBe(1n);

    channel.failFwd = new ProtocolError("backpressure", "发送队列已满");
    const second = await trackMutationDelivery((markSent) => transport.rpc("SendText", { pane_id: "w0:p1", text: "y" }, 8_000, markSent)).catch((caught) => caught);
    expect(second).toBeInstanceOf(ProtocolError);
    expect((second as ProtocolError).code).toBe("backpressure");

    const firstError = await first.catch((caught) => caught);
    expect(firstError).toBeInstanceOf(ProtocolError);
    expect((firstError as ProtocolError).code).toBe("unknown_outcome");
    expect(channel.fwd()).toHaveLength(1);
    transport.close();
  });

  test("sendResponse failure after seal fails the epoch instead of staying on a gapped sequence", async () => {
    const { c2s, s2c, route } = keys();
    const inbound = new Direction(new Uint8Array(32).fill(7), DIR_S);
    const channel = new MockChannel();
    const transport = openTransport(channel, c2s, s2c, route);
    const disconnects: string[] = [];
    transport.onDisconnect((error) => disconnects.push(error.code));

    const ping = inbound.seal(route, new TextEncoder().encode(JSON.stringify({
      v: 1, id: "ping_1", op: "Ping", params: { t_ms: 7 },
    })));
    channel.failFwd = new ProtocolError("backpressure", "发送队列已满");
    channel.deliver({ version: 1, typ: Typ.FWD, flags: 0, routeId: route, payload: ping });

    expect(c2s.seq).toBe(1n);
    expect(channel.fwd()).toEqual([]);
    expect(channel.closed).toEqual({ code: 1011, reason: "send failed" });
    expect(disconnects).toEqual(["disconnected"]);
    const later = await transport.rpc("Ping", { t_ms: 1 }).catch((caught) => caught);
    expect((later as ProtocolError).code).toBe("disconnected");
    expect(c2s.seq).toBe(1n);
    transport.close();
  });

  test("relay send failure after seal also closes the epoch", async () => {
    const { c2s, s2c, route } = keys();
    const channel = new MockChannel();
    const transport = openTransport(channel, c2s, s2c, route);
    channel.failFwd = new ProtocolError("disconnected", "连接已断开");
    const error = await transport.rpc("Snapshot", {}).catch((caught) => caught);
    expect((error as ProtocolError).code).toBe("disconnected");
    expect(channel.closed?.code).toBe(1011);
    expect(c2s.seq).toBe(1n);
    transport.close();
  });
});

describe("heartbeat payload helper still matches the transport", () => {
  // The opening heartbeat is suppressed on a hidden page, and page visibility is
  // ambient: a Happy DOM suite that ran earlier can leave `visibilityState`
  // "hidden" on the shared realm. Pin it here so this protocol assertion depends
  // on the transport, not on whichever test file happened to run last.
  const globals = globalThis as unknown as Record<string, unknown>;
  let restoreVisibility = () => {};
  beforeEach(() => {
    const doc = globals.document as Document | undefined;
    if (!doc) {
      restoreVisibility = () => {};
      return;
    }
    const previous = Object.getOwnPropertyDescriptor(doc, "visibilityState");
    Object.defineProperty(doc, "visibilityState", { value: "visible", configurable: true });
    restoreVisibility = () => {
      if (previous) Object.defineProperty(doc, "visibilityState", previous);
      else delete (doc as unknown as Record<string, unknown>).visibilityState;
    };
  });
  afterEach(() => restoreVisibility());

  test("constructor emits an envelope PING, not an AEAD FWD", () => {
    const { c2s, s2c, route } = keys();
    const channel = new MockChannel();
    const transport = openTransport(channel, c2s, s2c, route);
    expect(channel.sent[0]?.typ).toBe(Typ.PING);
    expect([...channel.sent[0]!.payload]).toEqual([...heartbeatPayload(1n)]);
    expect(c2s.seq).toBe(0n);
    transport.close();
  });
});

test("disconnect evidence retains pending count and route before cleanup", async () => {
  const channel = new MockChannel();
  const { c2s, s2c } = keys();
  const route = new Uint8Array(16).fill(42);
  const transport = openTransport(channel, c2s, s2c, route);
  const pending = transport.rpc("Ping", {});
  const result = pending.catch((error) => error);
  await Promise.resolve();
  transport.suspend(new ProtocolError("timeout", "private error text", { reason: "foreground_probe_failed" }));
  await result;
  const record = connectionDiagnostics().filter((record) => record.route_id === "2a".repeat(16) && record.event === "disconnect").at(-1)!;
  expect(record.pending_rpcs).toBe(1);
  expect(record.reason).toBe("foreground_probe_failed");
  expect(record.code).toBe("timeout");
  expect(JSON.stringify(record)).not.toContain("private");
  transport.close();
  expect(connectionDiagnostics().filter((record) => record.route_id === "2a".repeat(16) && record.event === "disconnect")).toHaveLength(1);
});
