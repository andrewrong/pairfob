import { afterEach, beforeEach, describe, expect, test } from "bun:test";
import { act } from "react";
import { resetBoardTestDOM } from "../../test-support/dom";
import { commitTest, mountTestApp, unmountTestApp } from "../../test-support/react-harness";
import { appRoot } from "./dom-root";
import { batch } from "../shared/model/domain-store";
import { publishAllDomains } from "./domain-publication";
import { runtimeStore } from "../features/connection/runtime-store";
import { setLang, t } from "../lib/i18n";
import { setPhase, setNetworkOnline } from "../features/connection/connection-store";
import { setScreen } from "./navigation-store";
import { attachLiveSession } from "../features/computers/catalog-store";
import { replaceAgentsFromSnapshot, resetDashboard } from "../features/dashboard/catalog-store";
import { resetPaneView, setAgentChat, setFullTerminal } from "../features/session/session-store";
import { applyRuntimeIdentity } from "../features/connection/runtime-store";
import type { LiveSession } from "../lib/protocol/client";

/**
 * Stable App publication seam for the runtime domain.
 *
 * A plain typed write publishes to subscribers immediately and the next frame
 * applies it; a second commit with no new writes re-publishes nothing.
 */

function live(): LiveSession {
  return { isConnected: () => true } as LiveSession;
}

beforeEach(async () => {
  await resetBoardTestDOM();
  setLang("zh");
  batch(() => {
    setPhase("live");
    setScreen("home");
    resetPaneView();
    setAgentChat(false);
    setFullTerminal(false);
    setNetworkOnline(true);
    applyRuntimeIdentity({ herdHost: "", runtimeKind: "herdr" });
    attachLiveSession(live());
    resetDashboard();
    replaceAgentsFromSnapshot({ panes: [{ pane_id: "p1", workspace_id: "w1", tab_id: "t1", agent: "claude", agent_status: "idle", cwd: "/r" }] });
  });
  publishAllDomains();
  mountTestApp();
  commitTest();
});

afterEach(() => {
  unmountTestApp();
  // The fake live session must not outlive the suite: a later boot would see a live connection.
  attachLiveSession(null);
});

describe("stable App publication seam", () => {
  test("a typed runtime write publishes at once and the banner flushes on the next act", async () => {
    expect(appRoot().querySelector(".banner-off")).toBeNull();
    expect(runtimeStore.get().runtimeKind).toBe("herdr");

    // Named domain actions publish to subscribers immediately (there is no
    // legacy dirty-until-paint deferral); React applies it inside act.
    await act(async () => { applyRuntimeIdentity({ herdHost: "", runtimeKind: "offline" }); });
    expect(runtimeStore.get().runtimeKind).toBe("offline");
    expect(appRoot().querySelector(".banner-off")?.textContent).toBe(t("chrome.herdrOffBanner"));
  });

  test("a second commit without new writes does not re-publish the runtime store", async () => {
    let runtimeNotices = 0;
    const releaseRuntime = runtimeStore.subscribe(() => { runtimeNotices += 1; });
    const baselineRuntime = runtimeNotices;

    commitTest();

    expect(runtimeNotices).toBe(baselineRuntime);
    releaseRuntime();
  });
});
