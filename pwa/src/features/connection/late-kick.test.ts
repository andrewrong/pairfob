import { advance, closePage, dials, hidePage, kick, openPage, pageText, phaseName, showPage } from "../../../test-support/page-harness";
import { SessionSocket } from "../../../test-support/session-socket-fixture";
import { afterEach, expect, test } from "bun:test";
import { act } from "react";

afterEach(closePage);

/** A live page that went to the background, where the computer's replies no longer reach it. */
async function frozenPage(): Promise<void> {
  await openPage("visible");
  expect(await phaseName()).toBe("live");
  await hidePage();
  SessionSocket.instances[0]!.stall("ping");
}

test("late kick after shown reconnects once", async () => {
  // covers: A1
  await frozenPage();
  await showPage();
  await kick();
  await advance(1_000);
  expect(dials()).toBe(2);
  expect(await phaseName()).toBe("live");
  expect(pageText()).not.toContain("已在另一个页面打开");
});

test("late kick after shown reconnects once, even behind a buffered reply to an older request", async () => {
  // covers: A1
  await openPage("visible");
  const socket = SessionSocket.instances[0]!;
  socket.stall("ping");
  const { liveSession } = await import("../computers/catalog-store");
  const older = liveSession()!.ping(1);
  await hidePage();
  await showPage();
  await act(async () => { socket.releaseOldest(); await older; });
  await kick();
  await advance(1_000);
  expect(dials()).toBe(2);
  expect(await phaseName()).toBe("live");
});

/** Stopped on the taken-over page, and staying there. */
async function expectParked(expectedDials: number): Promise<void> {
  await advance(60_000);
  expect(dials()).toBe(expectedDials);
  expect(pageText()).toContain("已在另一个页面打开");
}

test("kick on a live visible page stays parked after the return was confirmed", async () => {
  await openPage("visible");
  await hidePage();
  await showPage();
  await kick();
  await expectParked(1);
});

test("kick on a live visible page stays parked after the one late reconnect", async () => {
  await frozenPage();
  await showPage();
  await kick();
  await advance(1_000);
  expect(dials()).toBe(2);
  await kick();
  await expectParked(2);
});

test("kick on a live visible page stays parked after the switch-back reconnect", async () => {
  await openPage("visible");
  await hidePage();
  await kick();
  SessionSocket.hold = "ping";
  await showPage();
  expect(dials()).toBe(2);
  await kick();
  await expectParked(2);
});
