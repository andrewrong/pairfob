import { t } from "../../../lib/i18n";
import type { TabLayoutView } from "../../../lib/layout";
import type { LayoutDirection } from "../../../lib/operations";

export type LayoutAction = { kind: "resize" | "swap"; direction: LayoutDirection };
export type PaneMenuModel = {
  layout: TabLayoutView | null;
  paneId: string;
  disabledReason: string;
};

/** Candidate rectangles, not a promise about the daemon's neighbor selection. */
export function directionalPanes(layout: TabLayoutView | null, paneId: string, direction: LayoutDirection): string[] {
  const pane = layout?.panes.find(pane => pane.paneId === paneId);
  if (!pane || !layout || layout.zoomed) return [];
  const a = pane.rect;
  return layout.panes.filter(other => {
    if (other.paneId === paneId) return false;
    const b = other.rect;
    const verticalOverlap = Math.min(a.y + a.height, b.y + b.height) > Math.max(a.y, b.y);
    const horizontalOverlap = Math.min(a.x + a.width, b.x + b.width) > Math.max(a.x, b.x);
    switch (direction) {
      case "left": return verticalOverlap && b.x + b.width <= a.x;
      case "right": return verticalOverlap && b.x >= a.x + a.width;
      case "up": return horizontalOverlap && b.y + b.height <= a.y;
      case "down": return horizontalOverlap && b.y >= a.y + a.height;
    }
  }).map(pane => pane.paneId);
}

export function layoutActionReason(model: PaneMenuModel, action: LayoutAction): string {
  if (model.disabledReason) return model.disabledReason;
  const layout = model.layout;
  if (!layout || layout.zoomed || layout.panes.length < 2) return t("boardMenu.unavailable");
  if (action.kind === "swap") return directionalPanes(layout, model.paneId, action.direction).length ? "" : t("boardMenu.noNeighbor");
  const pane = layout.panes.find(pane => pane.paneId === model.paneId);
  const horizontal = action.direction === "left" || action.direction === "right";
  return pane && (horizontal ? pane.rect.width < layout.area.width : pane.rect.height < layout.area.height)
    ? "" : t("boardMenu.unavailable");
}
