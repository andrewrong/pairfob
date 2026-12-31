/**
 * A page shown again may only now receive a `kicked` sent while it was away.
 * Until the computer answers a request sent since the page was shown, or the
 * page dials again, such a kick earns that computer one automatic reconnect.
 */
let period = 0;
let returned = false;
const settled = new Set<string>();

export function pageReturned(): void {
  period += 1;
  returned = true;
  settled.clear();
}

export function pageLeft(): void {
  period += 1;
  returned = false;
}

/** A dial since the return is that computer's automatic reconnect. */
export function noteDial(daemonId: string): void {
  settled.add(daemonId);
}

/** Call when a request is sent; call the result when the computer answers it. */
export function trackReply(daemonId: string): () => void {
  const sentIn = period;
  return () => {
    if (sentIn === period) settled.add(daemonId);
  };
}

/** Whether this `kicked` dates from the background; true at most once per return. */
export function takeLateKick(daemonId: string): boolean {
  if (!returned || settled.has(daemonId)) return false;
  settled.add(daemonId);
  return true;
}
