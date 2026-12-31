import { afterEach, expect, test } from "bun:test";
import type { PageCommand, PageState } from "../../../test-support/two-page-isolated.test";

const script = new URL("../../../test-support/two-page-isolated.test.ts", import.meta.url).pathname;
const running: Array<{ kill(): void }> = [];
afterEach(() => { for (const child of running.splice(0)) child.kill(); });

/** A page instance in its own process, with its own stores, timers and visibility. */
async function startPage() {
  const replies: Array<(state: PageState) => void> = [];
  const next = () => new Promise<PageState>((resolve) => replies.push(resolve));
  const ready = next();
  const child = Bun.spawn(["bun", "test", script], {
    stdout: "ignore",
    stderr: "ignore",
    ipc: (state: PageState) => replies.shift()?.(state),
  });
  running.push(child);
  const page = {
    state: await ready,
    async send(command: PageCommand): Promise<void> {
      const reply = next();
      child.send(command);
      page.state = await reply;
    },
  };
  return page;
}

type Page = Awaited<ReturnType<typeof startPage>>;

/** Run one command; a new connection makes the computer drop the other page's. */
async function step(page: Page, other: Page, command: PageCommand): Promise<void> {
  const before = page.state.dials;
  await page.send(command);
  if (page.state.dials > before && other.state.dials > 0) await step(other, page, "kick");
}

async function idleMinute(shown: Page, background: Page): Promise<void> {
  for (let second = 0; second < 60; second++) {
    await step(background, shown, "second");
    await step(shown, background, "second");
    if (second === 30) {
      await step(background, shown, "online");
      await step(shown, background, "online");
    }
  }
}

// covers: A6
test("a page opened in the background never takes the computer from the visible page", async () => {
  const [shown, background] = [await startPage(), await startPage()];
  await step(shown, background, "open-visible");
  await step(background, shown, "open-hidden");
  await idleMinute(shown, background);
  expect(shown.state).toEqual({ dials: 1, phase: "live" });
  expect(background.state.dials).toBe(0);
}, 30_000);

// covers: A6
test("a page left in the background stays away after the visible page takes over", async () => {
  const [shown, background] = [await startPage(), await startPage()];
  await step(background, shown, "open-visible");
  await step(background, shown, "hide");
  await step(shown, background, "open-visible");
  await idleMinute(shown, background);
  expect(shown.state).toEqual({ dials: 1, phase: "live" });
  expect(background.state.dials).toBe(1);
}, 30_000);
