import type { SnapshotWire } from "./dashboard.ts";
import type { AgentCard } from "./ranking.ts";

export type LayoutRect = { x: number; y: number; width: number; height: number };

export type TabLayout = {
  workspaceId: string;
  tabId: string;
  zoomed: boolean;
  area: LayoutRect;
  focusedPaneId: string;
  panes: Array<{ paneId: string; focused: boolean; rect: LayoutRect }>;
};

/** Structural read view of a tab layout for pure consumers (terminal fit). */
export type TabLayoutView = {
  workspaceId: string;
  tabId: string;
  zoomed: boolean;
  area: LayoutRect;
  focusedPaneId: string;
  panes: ReadonlyArray<{ paneId: string; focused: boolean; rect: LayoutRect }>;
};

const RESOURCE_ID = /^[A-Za-z0-9._:-]{1,256}$/;

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function resourceId(value: unknown): string {
  return typeof value === "string" && RESOURCE_ID.test(value) ? value : "";
}

function rect(value: unknown): LayoutRect | null {
  if (!isRecord(value)) return null;
  const x = Number(value.x);
  const y = Number(value.y);
  const width = Number(value.width);
  const height = Number(value.height);
  if (![x, y, width, height].every((n) => Number.isFinite(n) && n >= 0)) return null;
  if (width <= 0 || height <= 0) return null;
  return { x, y, width, height };
}

export function parseSnapshotLayouts(snapshot: SnapshotWire | { layouts?: unknown }): TabLayout[] {
  const raw = (snapshot as { layouts?: unknown }).layouts;
  if (!Array.isArray(raw)) return [];
  const out: TabLayout[] = [];
  for (const item of raw) {
    if (!isRecord(item)) continue;
    const workspaceId = resourceId(item.workspace_id);
    const tabId = resourceId(item.tab_id);
    const area = rect(item.area);
    if (!workspaceId || !tabId || !area) continue;
    const panes: TabLayout["panes"] = [];
    if (Array.isArray(item.panes)) {
      for (const pane of item.panes) {
        if (!isRecord(pane)) continue;
        const paneId = resourceId(pane.pane_id);
        const paneRect = rect(pane.rect);
        if (!paneId || !paneRect) continue;
        panes.push({ paneId, focused: pane.focused === true, rect: paneRect });
      }
    }
    if (!panes.length) continue;
    out.push({
      workspaceId,
      tabId,
      zoomed: item.zoomed === true,
      area,
      focusedPaneId: resourceId(item.focused_pane_id),
      panes,
    });
  }
  return out;
}

export function layoutSignature(layouts: TabLayout[]): string {
  return JSON.stringify(
    layouts.map((layout) => [
      layout.workspaceId,
      layout.tabId,
      layout.zoomed,
      layout.focusedPaneId,
      layout.area,
      layout.panes.map((pane) => [pane.paneId, pane.focused, pane.rect]),
    ]),
  );
}

export function fallbackTabLayout(workspaceId: string, tabId: string, paneIds: string[]): TabLayout | null {
  if (!workspaceId || !tabId || !paneIds.length) return null;
  const area: LayoutRect = { x: 0, y: 0, width: 120, height: 40 };
  const width = Math.max(1, Math.floor(area.width / paneIds.length));
  const panes = paneIds.map((paneId, index) => {
    const x = index * width;
    const last = index === paneIds.length - 1;
    return {
      paneId,
      focused: index === 0,
      rect: { x, y: 0, width: last ? area.width - x : width, height: area.height },
    };
  });
  return { workspaceId, tabId, zoomed: false, area, focusedPaneId: paneIds[0] ?? "", panes };
}

export function layoutForTab(tabId: string, layouts: TabLayout[], agents: AgentCard[]): TabLayout | null {
  if (!tabId) return null;
  const found = layouts.find((item) => item.tabId === tabId);
  if (found) return found;
  const siblings = agents.filter((agent) => agent.tabId === tabId);
  if (!siblings.length) return null;
  return fallbackTabLayout(siblings[0].workspaceId || "", tabId, siblings.map((agent) => agent.paneId));
}

export function layoutForPane(paneId: string, layouts: TabLayout[], agents: AgentCard[]): TabLayout | null {
  if (!paneId) return null;
  const found = layouts.find((item) => item.panes.some((pane) => pane.paneId === paneId));
  if (found) return found;
  const agent = agents.find((item) => item.paneId === paneId);
  return agent?.tabId ? layoutForTab(agent.tabId, layouts, agents) : null;
}

/** Cell grid of one pane on the computer. Used so a phone open does not resize that split. */
export function paneCellGrid(
  paneId: string,
  layout: TabLayout | null,
  viewportRows?: number,
): { cols: number; rows: number } | null {
  if (!paneId || !layout) return null;
  const pane = layout.panes.find((item) => item.paneId === paneId);
  if (!pane) return null;
  const cols = Math.round(pane.rect.width);
  const rows = viewportRows && viewportRows >= 8 ? Math.round(viewportRows) : Math.round(pane.rect.height);
  if (!(cols > 0) || !(rows > 0)) return null;
  return { cols, rows };
}

/** Cell grid of one pane on the computer. Used so a phone open does not resize that split. */
export function panePtySize(
  paneId: string,
  layouts: readonly TabLayoutView[],
  agents: readonly AgentCard[],
): { cols: number; rows: number } | null {
  // The layout sources are frozen published snapshots; the pure lookup below
  // only reads them, so a readonly->mutable boundary cast is safe here (same
  // pattern the layout consumers already use). layoutForPane keeps the
  // tab-level fallback (fallbackTabLayout) so a split with no published layout
  // still sizes the PTY from the sibling pane grid instead of default 80 cols.
  return paneCellGrid(
    paneId,
    layoutForPane(paneId, layouts as TabLayout[], agents as AgentCard[]),
    agents.find((item) => item.paneId === paneId)?.viewportRows,
  );
}
