/**
 * One page instance, driven by its parent over IPC. Two of these are two pages of
 * one phone; the parent plays the computer's "newest connection wins" rule.
 */
import { advance, closePage, dials, fire, hidePage, kick, openPage, showPage } from "./page-harness";
import { test } from "bun:test";

export type PageCommand = "open-visible" | "open-hidden" | "hide" | "show" | "online" | "second" | "kick" | "close";
export type PageState = { dials: number; phase: string };

async function run(command: PageCommand): Promise<void> {
  if (command === "open-visible") await openPage("visible");
  else if (command === "open-hidden") await openPage("hidden");
  else if (command === "hide") await hidePage();
  else if (command === "show") await showPage();
  else if (command === "online") await fire("window", "online");
  else if (command === "second") await advance(1_000);
  else if (command === "kick") await kick();
}

test("page", async () => {
  const { phase } = await import("../src/features/connection/connection-store");
  await new Promise<void>((done) => {
    let queue = Promise.resolve();
    process.on("message", (command: PageCommand) => {
      queue = queue.then(async () => {
        if (command === "close") {
          await closePage();
          done();
          return;
        }
        await run(command);
        process.send!({ dials: dials(), phase: phase() } satisfies PageState);
      });
    });
    process.send!({ dials: 0, phase: "none" } satisfies PageState);
  });
}, 60_000);
