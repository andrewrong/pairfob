import { advance, closePage, dials, failNextDial, fire, hidePage, openPage, pageText, phaseName, showPage } from "../../test-support/page-harness";
import { afterEach, describe, expect, test } from "bun:test";

afterEach(closePage);

/** A visible page whose first dial fails, leaving the automatic retry running. */
async function unreachablePage(): Promise<void> {
  await failNextDial("daemon_offline", () => openPage("visible", "bound"));
}

describe("page dialing follows visibility", () => {
  // covers: A1
  test("hidden page never dials on open or network recovery", async () => {
    await openPage("hidden");
    await fire("window", "offline");
    await fire("window", "online");
    await fire("window", "pageshow");
    await advance(60_000);
    expect(dials()).toBe(0);
    expect(pageText()).not.toContain("不在线");
  });

  // covers: A1
  test("hidden page never dials from the automatic retry", async () => {
    await unreachablePage();
    await hidePage();
    await advance(60_000);
    expect(dials()).toBe(1);
  });

  // covers: A2
  test("dials once when shown after a deferred open", async () => {
    await openPage("hidden");
    expect(dials()).toBe(0);
    await showPage();
    await advance(60_000);
    expect(dials()).toBe(1);
    expect(await phaseName()).toBe("live");
  });

  // covers: A2
  test("dials once when shown after a deferred retry", async () => {
    await unreachablePage();
    await hidePage();
    await advance(20_000);
    expect(dials()).toBe(1);
    await showPage();
    expect(dials()).toBe(2);
    expect(await phaseName()).toBe("live");
  });
});
