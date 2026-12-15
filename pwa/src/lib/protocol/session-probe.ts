import { ProtocolError } from "./errors.ts";
import { pageHidden } from "./page-activity.ts";
import { SessionTransport } from "./session-transport.ts";
import type { ReconnectReason, SessionEvent } from "./session-types.ts";

/** Health Ping on an established path. */
export const HEALTH_PING_MS = 3_000;
/** Bound old-path recovery, not the subsequent handshake. Keep a prepared
 * socket younger than the relay's 5s unauthenticated HELLO grace. */
export const FOREGROUND_RECOVERY_MS = 4_000;
export const RELAY_WARMUP_DELAY_MS = 500;

export type ProbeHost = {
  getTransport(): SessionTransport | null;
  prepareRelay(): void;
  cancelPreparedRelay(): void;
  emit(event: SessionEvent): void;
};

/** Foreground health probe: verifies the live WebSocket path with one encrypted Ping. */
export class SessionProbe {
  private hidden = pageHidden();
  private activityVersion = 0;
  private probeAttempt: { transport: SessionTransport; cancel(): void } | null = null;

  constructor(private readonly host: ProbeHost) {}

  dispose(): void {
    this.activityVersion++;
    this.probeAttempt?.cancel();
    this.probeAttempt = null;
  }

  setPageHidden(hidden: boolean): void {
    if (this.hidden === hidden) return;
    this.hidden = hidden;
    this.activityVersion++;
    this.probeAttempt?.cancel();
    this.probeAttempt = null;
  }

  probe(transport: SessionTransport, reason: ReconnectReason): void {
    if (this.hidden || pageHidden() || this.probeAttempt?.transport === transport) return;
    const version = this.activityVersion;
    let expired = false;
    const current = () => !expired && this.activityVersion === version && !this.hidden && !pageHidden() && this.host.getTransport() === transport;
    const warmup = globalThis.setTimeout(() => {
      if (current()) this.host.prepareRelay();
    }, RELAY_WARMUP_DELAY_MS);
    const deadline = globalThis.setTimeout(() => {
      if (current()) {
        expired = true;
        transport.diagnose("probe_failed", { reason: "recovery_budget_exhausted", code: "timeout" });
        transport.suspend(new ProtocolError("timeout", "前台恢复超时，正在重新连接", { reason: "recovery_budget_exhausted" }));
      }
      cancel();
    }, FOREGROUND_RECOVERY_MS);
    const cancel = () => {
      expired = true;
      clearTimeout(warmup);
      clearTimeout(deadline);
      if (this.probeAttempt === attempt) this.probeAttempt = null;
    };
    const attempt = { transport, cancel };
    this.probeAttempt = attempt;
    // Publish ownership before notifying UI listeners, which may request another probe.
    this.host.emit({ type: "checking" });
    if (!current()) { cancel(); return; }
    transport.diagnose("probe_start", { reason });
    void this.runProbe(transport, reason, current).finally(cancel);
  }

  private async runProbe(transport: SessionTransport, reason: ReconnectReason, current: () => boolean): Promise<void> {
    if (!current()) return;
    try {
      await transport.rpc("Ping", { t_ms: Date.now() }, HEALTH_PING_MS);
      if (!current()) return;
      this.host.cancelPreparedRelay();
      transport.diagnose("probe_success", { reason });
      this.host.emit({ type: "connected" });
    } catch (error) {
      if (current()) {
        const failure = error instanceof ProtocolError ? error : new ProtocolError("disconnected", "前台探测失败");
        const cause = reason === "path" ? "path_probe_failed" : "foreground_probe_failed";
        transport.diagnose("probe_failed", { reason: cause, code: failure.code });
        transport.suspend(new ProtocolError(failure.code, failure.message, { reason: cause, ...failure.diagnostics }));
      }
    }
  }
}
