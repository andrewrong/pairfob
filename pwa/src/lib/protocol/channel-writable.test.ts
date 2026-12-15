import { describe, expect, test } from "bun:test";
import { CHANNEL_WRITE_BUDGET } from "./frame-channel.ts";
import { FrameSocket } from "./frame-socket.ts";

const sleep = (ms: number) => new Promise((resolve) => setTimeout(resolve, ms));

class FakeWS extends EventTarget {
  binaryType: BinaryType = "arraybuffer";
  readyState = WebSocket.OPEN;
  bufferedAmount: number | undefined = 0;
  sends = 0;
  send(): void { this.sends++; }
  close(): void {
    this.readyState = WebSocket.CLOSED;
    this.dispatchEvent(new Event("close"));
  }
}

describe("FrameSocket.waitWritable relay buffer budget", () => {
  test("waits on a real WebSocket bufferedAmount and releases via the bounded poll", async () => {
    const ws = new FakeWS();
    const link = new FrameSocket(ws as unknown as WebSocket);
    ws.bufferedAmount = CHANNEL_WRITE_BUDGET;
    let settled = false;
    const ready = link.waitWritable!(200).then(() => { settled = true; });
    await sleep(40);
    expect(settled).toBe(false);
    ws.bufferedAmount = 0;
    await ready;
    expect(ws.sends).toBe(0); // readiness never writes
  });

  test("an adapter without bufferedAmount stays compatible and resolves immediately", async () => {
    const ws = new FakeWS();
    ws.bufferedAmount = undefined;
    const link = new FrameSocket(ws as unknown as WebSocket);
    await link.waitWritable!(500);
  });

  test("close while waiting rejects", async () => {
    const ws = new FakeWS();
    const link = new FrameSocket(ws as unknown as WebSocket);
    ws.bufferedAmount = CHANNEL_WRITE_BUDGET;
    const ready = link.waitWritable!(200);
    link.close();
    const error = await ready.catch((caught) => caught);
    expect((error as { code?: string }).code).toBe("disconnected");
  });

  test("abort and timeout both settle the wait and clean up", async () => {
    const ws = new FakeWS();
    const link = new FrameSocket(ws as unknown as WebSocket);
    ws.bufferedAmount = CHANNEL_WRITE_BUDGET;
    const controller = new AbortController();
    const aborted = link.waitWritable!(200, controller.signal).catch((caught) => (caught as { code?: string }).code);
    controller.abort();
    expect(await aborted).toBe("aborted");

    const timedOut = link.waitWritable!(200, undefined, 25).catch((caught) => (caught as { code?: string }).code);
    expect(await timedOut).toBe("timeout");
  });
});
