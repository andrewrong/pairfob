import type {
  LiveSession,
  PairResult,
  SessionEvent,
} from "../../lib/protocol/client";
import type { ReconnectReason } from "../../lib/protocol/session-types";

type SessionEntry = {
  deviceId: string;
  fingerprint: string;
  session: LiveSession;
  unsubscribe: (() => void) | null;
  activated: number;
  lastLatencyMs: number | null;
};

/** `signal` aborts an attempt nobody wants any more; the connector closes its socket. */
export type SessionConnector = (pair: PairResult, signal?: AbortSignal) => Promise<LiveSession>;
export type SessionListener = (daemonId: string, session: LiveSession, event: SessionEvent) => void;

export type ActivatedSession = {
  session: LiveSession;
  reused: boolean;
  lastLatencyMs: number | null;
};

/** A newer same-daemon activate() owns the slot; the older transport is closed. */
export class SupersededActivationError extends Error {
  constructor(daemonId: string) {
    super(`superseded activation for ${daemonId}`);
    this.name = "SupersededActivationError";
  }
}

/**
 * Page-local, lazily populated sessions. A full page load creates a fresh pool.
 *
 * A per-daemon activation epoch makes the *latest* activate() own the slot:
 * when two activations for one daemon overlap, the older one's transport is
 * closed instead of overwriting the newer entry. Different daemons activate
 * concurrently and never queue behind each other.
 */
export class ComputerSessions {
  private readonly entries = new Map<string, SessionEntry>();
  private activation = 0;
  private readonly epochs = new Map<string, number>();
  private readonly pending = new Map<string, AbortController>();

  constructor(private readonly maxEntries = 3) {
    if (!Number.isSafeInteger(maxEntries) || maxEntries < 1) throw new RangeError("maxEntries must be positive");
  }

  /** Close and void the attempt still connecting to this daemon, if any. */
  cancelPending(daemonId: string): void {
    const attempt = this.pending.get(daemonId);
    if (!attempt) return;
    this.pending.delete(daemonId);
    this.epochs.set(daemonId, (this.epochs.get(daemonId) ?? 0) + 1);
    attempt.abort();
  }

  async activate(pair: PairResult, connect: SessionConnector): Promise<ActivatedSession> {
    this.cancelPending(pair.daemonId);
    const epoch = (this.epochs.get(pair.daemonId) ?? 0) + 1;
    this.epochs.set(pair.daemonId, epoch);
    const existing = this.entries.get(pair.daemonId);
    if (existing && existing.deviceId === pair.deviceId && existing.fingerprint === pair.fp) {
      existing.activated = ++this.activation;
      return { session: existing.session, reused: true, lastLatencyMs: existing.lastLatencyMs };
    }
    if (existing) this.remove(pair.daemonId, existing.session);

    const attempt = new AbortController();
    this.pending.set(pair.daemonId, attempt);
    let session: LiveSession;
    try {
      session = await connect(pair, attempt.signal);
    } catch (error) {
      // A voided attempt's failure is nobody's news.
      if (attempt.signal.aborted) throw new SupersededActivationError(pair.daemonId);
      throw error;
    } finally {
      if (this.pending.get(pair.daemonId) === attempt) this.pending.delete(pair.daemonId);
    }
    if (this.epochs.get(pair.daemonId) !== epoch) {
      // A newer activation for this daemon owns the slot. Never insert the
      // superseded transport over it and never let it evict a current entry.
      session.close();
      throw new SupersededActivationError(pair.daemonId);
    }
    const entry: SessionEntry = {
      deviceId: pair.deviceId,
      fingerprint: pair.fp,
      session,
      unsubscribe: null,
      activated: ++this.activation,
      lastLatencyMs: null,
    };
    this.entries.set(pair.daemonId, entry);
    this.evictOverflow(pair.daemonId);
    return { session, reused: false, lastLatencyMs: null };
  }

  bind(daemonId: string, session: LiveSession, listen: SessionListener): boolean {
    const entry = this.entries.get(daemonId);
    if (!entry || entry.session !== session || entry.unsubscribe) return false;
    const unsubscribe = session.onEvent((event) => {
      if (event.type === "latency" && typeof event.rttMs === "number") {
        entry.lastLatencyMs = Math.max(0, Math.round(event.rttMs));
      } else if (event.type === "disconnected" || event.type === "reconnecting") {
        entry.lastLatencyMs = null;
      }
      listen(daemonId, session, event);
    });
    if (this.entries.get(daemonId) !== entry) {
      unsubscribe();
      return false;
    }
    entry.unsubscribe = unsubscribe;
    return true;
  }

  get(daemonId: string): LiveSession | null {
    return this.entries.get(daemonId)?.session ?? null;
  }

  has(daemonId: string, session: LiveSession): boolean {
    return this.entries.get(daemonId)?.session === session;
  }

  remove(daemonId: string, expected?: LiveSession): boolean {
    const entry = this.entries.get(daemonId);
    if (!entry || (expected && entry.session !== expected)) return false;
    this.entries.delete(daemonId);
    try {
      entry.unsubscribe?.();
    } finally {
      entry.session.close();
    }
    return true;
  }

  setNetworkAvailable(available: boolean): void {
    for (const entry of this.entries.values()) entry.session.setNetworkAvailable(available);
  }

  reconnectNow(reason: ReconnectReason = "probe"): void {
    for (const entry of this.entries.values()) entry.session.reconnectNow(reason);
  }

  private evictOverflow(protectedDaemonId: string): void {
    while (this.entries.size > this.maxEntries) {
      let oldest: [string, SessionEntry] | null = null;
      for (const candidate of this.entries) {
        if (candidate[0] === protectedDaemonId) continue;
        if (!oldest || candidate[1].activated < oldest[1].activated) oldest = candidate;
      }
      if (!oldest) return;
      this.remove(oldest[0], oldest[1].session);
    }
  }
}
