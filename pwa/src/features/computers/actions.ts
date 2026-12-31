import {
  clearPairingFragment, dialDeferred, retryingUnreachable, setDialDeferred, setRetryingUnreachable,
} from "../connection/connection-store";
import {
  computers, credential, currentDaemonId, liveSession, setAddingComputer,
  setComputers, setCredential,
} from "./catalog-store";
import { phase, setPhase } from "../connection/connection-store";
import { setScreen } from "../../app/navigation-store";
import {
  clearPairErrorTarget, pairAbortHandle, setPairCodeDraft, setPairManualOpen,
} from "../pairing/form-store";
import { clearNotice, showStatus } from "../../app/notices-store";
import { batch, type DomainView } from "../../shared/model/domain-store";
import { bindSessionOwnerFromLive } from "../../features/session/bind-live";
import { commitView } from "../../app/host";
import { applyComposeDraft, bumpViewIncarnation, parkComposeView } from "../session/drafts/compose-drafts";
import { computerTitle } from "../../lib/computer-catalog";
import { deleteCredential } from "../../lib/credentials";
import { t } from "../../lib/i18n";
import { ProtocolError, type PairResult } from "../../lib/protocol/client";
import {
  closeComputerSession, establish, landAfterDisconnect, refreshFromSession, reloadComputers,
  startPolling, stopPolling,
} from "../connection/controller";
import { askConfirm } from "../../shared/ui/overlay/basic-dialogs";
import { retirePairingWork } from "../pairing/work";
import { advanceComputersFlow, computersFlowId } from "./work";

/**
 * Computer controller — the feature's one connected adapter.
 *
 * Reads go through the domains' action-time selectors (`phase`,
 * `currentScreen`, `liveSession`, `currentDaemonId`, `computers`) and writes
 * through their actions, batched so a multi-field change notifies once.
 * Navigation goes through the navigation domain (`goToScreen`/`setScreen`) and
 * the navigation port; leaving or returning to the open pane parks/reapplies
 * the session-owned compose draft. The catalog reload publishes the computers
 * domain itself (`reloadComputers` batches setComputers after its
 * generation/attempt/shouldApply guards), so a mounted picker updates from its
 * own subscription — no facade adapter.
 */

/** Abort and clear the add-computer handshake input without the failure-step rail. */
function abortPairingInput(): void {
  pairAbortHandle()?.abort();
  setPairCodeDraft("");
  setPairManualOpen(false);
  clearPairErrorTarget();
}

/**
 * Connect to a computer. A hidden page never dials: it keeps the connecting
 * frame and `resumeShownPage` dials when it is looked at, so a background page
 * cannot take the computer away from the page in use.
 */
export async function resumeComputer(pair: PairResult): Promise<void> {
  if (document.visibilityState !== "visible") {
    batch(() => {
      setCredential(pair);
      setRetryingUnreachable(false);
      setDialDeferred(true);
      setPhase("resuming");
    });
    commitView();
    return;
  }
  setDialDeferred(false);
  try {
    await establish(pair);
  } catch (error) {
    await landAfterDisconnect({
      daemonId: pair.daemonId,
      error: error instanceof ProtocolError ? error : new ProtocolError("disconnected", t("err.computerConnect")),
    });
  }
}

/** Retry from the failure page: it stays up (spinning) while the attempt runs. */
export function retryComputer(): void {
  const pair = credential() ?? computers()[0];
  if (!pair) return;
  setRetryingUnreachable(true);
  void resumeComputer(pair);
}

/**
 * The page is visible. Dial what hiding deferred; a page that `returned` from
 * the background to a failure page also retries at once, without a countdown.
 */
export function resumeShownPage(returned: boolean): void {
  if (dialDeferred()) {
    const pair = credential();
    if (pair) void resumeComputer(pair);
    return;
  }
  if (returned && phase() === "pick" && !retryingUnreachable()) retryComputer();
}

export function cancelAddComputer(): void {
  retirePairingWork();
  abortPairingInput();
  batch(() => {
    clearPairingFragment();
    setAddingComputer(false);
    clearNotice();
  });
  // Abort and notice publication can retire the session. Read the owner after
  // those side effects, not from a boolean captured before abort.
  if (liveSession() !== null) {
    batch(() => {
      setPhase("live");
      setScreen("home");
    });
    startPolling();
    void refreshFromSession();
    return;
  }
  batch(() => {
    setPhase(computers().length ? "pick" : "connect");
    setScreen("home");
  });
}

/**
 * After delete/reload, a forget must not land or toast if a later flow or
 * navigation intent owns the screen, or if a different computer is now
 * connected. Handle comparison alone cannot see Add: forget of the current
 * computer already cleared live/credential, so a new connect flow looks like
 * "no owner". The authorized deletion itself already happened and is not retried.
 */
export function forgetCompletionIsStale(input: {
  forgottenDaemonId: string;
  wasCurrent: boolean;
  ownerNow: string | null;
  sessionNow: object | null;
  sessionAtStart: object | null;
  flowAtStart: number;
  flowNow: number;
}): boolean {
  if (input.flowNow !== input.flowAtStart) return true;
  if (!input.wasCurrent) return false;
  if (input.ownerNow !== null && input.ownerNow !== input.forgottenDaemonId) return true;
  return input.sessionNow !== null && input.sessionNow !== input.sessionAtStart;
}

export async function forgetComputer(daemonId: string): Promise<void> {
  const pair = computers().find(item => item.daemonId === daemonId);
  const title = pair ? computerTitle(pair) : t("computers.this");
  if (!(await askConfirm({ title: t("confirm.forgetTitle"), subject: { name: title }, message: t("confirm.forgetEffect"),
    confirmLabel: t("forget") }))) {
    return;
  }
  const forgottenDaemonId = daemonId;
  const wasCurrent = currentDaemonId() === forgottenDaemonId;
  const sessionAtStart = liveSession();
  const flowAtStart = computersFlowId();
  closeComputerSession(forgottenDaemonId);
  if (wasCurrent) setCredential(null);
  await deleteCredential(forgottenDaemonId);
  // reloadComputers publishes the fresh catalog through the computers domain
  // (batched after its load-generation guard); the stale-owner guard below
  // suppresses this completion's landing/toast for a replacement owner.
  await reloadComputers();
  if (forgetCompletionIsStale({
    forgottenDaemonId,
    wasCurrent,
    ownerNow: currentDaemonId(),
    sessionNow: liveSession(),
    sessionAtStart,
    flowAtStart,
    flowNow: computersFlowId(),
  })) return;
  batch(() => {
    if (!computers().length) {
      setPhase("connect");
      setAddingComputer(false);
      setScreen("home");
    } else if (wasCurrent || phase() !== "live") {
      setPhase("pick");
      setScreen("home");
    }
    showStatus(t("computers.forgot"));
  });
}
