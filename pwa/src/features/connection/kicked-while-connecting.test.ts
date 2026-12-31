import { advance, closePage, dials, fire, kick, openPage, pageText, showPage } from "../../../test-support/page-harness";
import { SessionSocket, type HoldStage } from "../../../test-support/session-socket-fixture";
import { afterEach, describe, expect, test } from "bun:test";

afterEach(closePage);

/** Stopped on the taken-over page, and staying there. */
async function expectPaused(expectedDials: number): Promise<void> {
  SessionSocket.hold = "none";
  await advance(60_000);
  expect(dials()).toBe(expectedDials);
  expect(pageText()).toContain("已在另一个页面打开");
  expect(pageText()).not.toContain("按顺序排查");
}

const stages: HoldStage[] = ["bound", "hello", "established", "ping"];

describe("kicked while a connection is being made", () => {
  for (const stage of stages) {
    // covers: A5
    test(`a reconnect kicked while waiting at ${stage} stops, wake events included`, async () => {
      await openPage("visible");
      SessionSocket.hold = stage;
      SessionSocket.instances[0]!.finishClose();
      await advance(1_000);
      expect(dials()).toBe(2);
      await fire("window", "online");
      await showPage();
      await kick();
      await expectPaused(2);
    });
  }

  test("a first connection kicked while connecting stops", async () => {
    await openPage("visible", "bound");
    await kick();
    await expectPaused(1);
  });
});
