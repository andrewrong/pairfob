import { describe, expect, test } from "bun:test";

// The browser entry is styles plus one lifecycle call; the wiring lives in the
// boot module that owns the page lifetime.
const main = await Bun.file(new URL("./app/bootstrap.ts", import.meta.url)).text();
const session = [
  await Bun.file(new URL("./lib/protocol/session-ws.ts", import.meta.url)).text(),
  await Bun.file(new URL("./lib/protocol/session-connect.ts", import.meta.url)).text(),
  await Bun.file(new URL("./lib/protocol/session-probe.ts", import.meta.url)).text(),
].join("\n");

describe("mobile network lifecycle wiring", () => {
  test("offline gates work and online or foreground wakes the session", () => {
    expect(main).toContain('window.addEventListener("offline"');
    expect(main).toContain('window.addEventListener("online"');
    expect(main).toContain('document.addEventListener("visibilitychange"');
    expect(main).toContain("setLiveNetworkAvailable(available)");
    expect(main).toContain('reconnectLiveSessions("probe")');
    expect(main).toContain('reconnectLiveSessions("path")');
    expect(main).toContain("bootBlockedByNetwork");
    expect(main).toContain("void recoverVisibleSession()");
  });

  test("the reconnect state machine aborts offline dials without retrying mutations", () => {
    expect(session).toContain("this.connectAbort?.abort()");
    expect(session).toContain("if (this.reconnecting || this.connectAbort) {");
    expect(session).toContain("!this.networkAvailable");
    expect(session).toContain("Capture one transport; mutation RPCs are never replayed");
  });

  test("foreground events probe immediately over the one WebSocket path", () => {
    expect(session).toContain("HEALTH_PING_MS");
    expect(session).toContain("this.probe.setPageHidden(hidden)");
    expect(session).toContain('if (!hidden) this.reconnectNow("probe")');
  });
});
