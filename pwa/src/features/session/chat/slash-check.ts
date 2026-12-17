import { liveSession } from "../../computers/catalog-store";
import type { LiveSession } from "../../../lib/protocol/session-types";
import { applyTrace, chatSnapshot, type PromptProgress, type SlashState } from "./trace-store";

const SLASH_CHECK_DELAY_MS = 1500;
const INPUT_TAIL_LINES = 8;
const PROMPT_EDGE = /^[\s>❯›$│|]+|[\s│|]+$/g;

export function isSlashPrompt(text: string): boolean {
  return text.trimStart().startsWith("/");
}

/** True when one of the last screen lines is an input line still holding the prompt text. */
export function slashTextInInput(screen: string, text: string): boolean {
  const want = text.trim();
  if (!want) return false;
  const lines = screen.split("\n").filter((line) => line.trim() !== "").slice(-INPUT_TAIL_LINES);
  return lines.some((line) => {
    const body = line.replace(PROMPT_EDGE, "");
    return body === want || body.endsWith(want);
  });
}

const sleep = (ms: number) => new Promise<void>((resolve) => setTimeout(resolve, ms));

function setSlash(progress: Readonly<PromptProgress>, slash: SlashState | undefined): void {
  const current = chatSnapshot().promptProgress;
  if (!current || current.startedAt !== progress.startedAt || current.owner !== progress.owner) return;
  applyTrace({ promptProgress: { ...current, slash } });
}

/** Reads the pane once after a slash prompt was accepted; plain prompts are not read. */
export async function startSlashCheck(
  session: LiveSession, paneId: string, text: string, progress: Readonly<PromptProgress>,
  wait: (ms: number) => Promise<void> = sleep,
): Promise<void> {
  if (!isSlashPrompt(text)) return;
  await wait(SLASH_CHECK_DELAY_MS);
  try {
    const read = await session.paneRead(paneId, 40, "text");
    setSlash(progress, slashTextInInput(read.text, text) ? "stuck" : "sent");
  } catch {
    setSlash(progress, "unreadable");
  }
}

/** The owner's explicit tap: one Enter, never automatic. */
export async function pressSlashEnter(paneId: string): Promise<void> {
  const session = liveSession();
  const progress = chatSnapshot().promptProgress;
  if (!session || !progress || progress.slash !== "stuck") return;
  setSlash(progress, undefined);
  try {
    await session.sendKeys(paneId, ["enter"], { intent: "pad" });
  } catch {
    setSlash(progress, "unreadable");
  }
}
