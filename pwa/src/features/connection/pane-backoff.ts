/**
 * Consecutive unchanged pane reads of the open pane, feeding the poll backoff.
 * Any change, user action, poke, pane/screen switch or foreground return clears it.
 */
let unchanged = 0;
let owner = "";

/** Count tied to the open pane + screen; a different owner starts from zero. */
export function unchangedPaneReads(key: string): number {
  if (key !== owner) {
    owner = key;
    unchanged = 0;
  }
  return unchanged;
}

export function notePaneRead(changed: boolean, key: string): void {
  unchangedPaneReads(key);
  unchanged = changed ? 0 : unchanged + 1;
}

export function resetPaneBackoff(): void {
  unchanged = 0;
}

type SendSurface = {
  sendKeys?: (...args: never[]) => unknown;
  sendText?: (...args: never[]) => unknown;
  promptAgent?: (...args: never[]) => unknown;
};

/** Local sends reset the backoff so the screen reaction is read promptly. */
export function watchUserSends(session: object, onSend: () => void = resetPaneBackoff): void {
  const target = session as SendSurface;
  for (const name of ["sendKeys", "sendText", "promptAgent"] as const) {
    const original = target[name];
    if (typeof original !== "function") continue;
    target[name] = ((...args: never[]) => {
      onSend();
      return original.apply(session, args);
    }) as never;
  }
}
