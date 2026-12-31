import { advance, clickButton, closePage, dials, openPage, pageText, phaseName, settle } from "../../../test-support/page-harness";
import { SessionSocket } from "../../../test-support/session-socket-fixture";
import { afterEach, describe, expect, test } from "bun:test";
import { act } from "react";

afterEach(closePage);

/** A first connection slow enough to offer "reconnect", then a second one started by hand. */
async function redialedSlowPage(): Promise<SessionSocket> {
  await openPage("visible", "established");
  await advance(9_000);
  const old = SessionSocket.instances[0]!;
  expect(old.closeCalls).toBe(0);
  return old;
}

async function deliverLate(deliver: () => void): Promise<void> {
  await act(async () => { deliver(); });
  await settle();
}

const lateResults: Array<[string, (old: SessionSocket) => void]> = [
  ["success", (old) => old.releaseLate()],
  ["failure", (old) => old.reject("daemon_offline")],
  ["kicked", (old) => old.reject("kicked")],
  ["close", (old) => old.finishClose()],
];

describe("reconnect by hand while a connection is still being made", () => {
  test("closes the old attempt before dialing again", async () => {
    // covers: A3
    const old = await redialedSlowPage();
    SessionSocket.hold = "none";
    await clickButton("重新连接");
    expect(old.closeCalls).toBeGreaterThan(0);
    expect(dials()).toBe(2);
    expect(SessionSocket.instances[1]!.openAtBirth).toBe(0);
    expect(await phaseName()).toBe("live");
  });

  for (const [name, deliver] of lateResults) {
    test(`ignores a late ${name} from the old attempt`, async () => {
      // covers: A3
      const old = await redialedSlowPage();
      await clickButton("重新连接");
      expect(old.closeCalls).toBeGreaterThan(0);
      await deliverLate(() => deliver(old));
      expect(await phaseName()).toBe("resuming");
      expect(pageText()).not.toContain("已在另一个页面打开");
      expect(pageText()).not.toContain("按顺序排查");
      expect(dials()).toBe(2);
      await deliverLate(() => SessionSocket.instances[1]!.releaseLate());
      expect(await phaseName()).toBe("live");
      expect(SessionSocket.instances[1]!.closeCalls).toBe(0);
    });
  }

  test("retrying from the computer menu also closes the attempt in flight", async () => {
    // covers: A3
    await openPage("visible", "established");
    const { retryComputer } = await import("../computers/actions");
    await act(async () => { retryComputer(); });
    await settle();
    expect(dials()).toBe(2);
    expect(SessionSocket.instances[1]!.openAtBirth).toBe(0);
  });
});
