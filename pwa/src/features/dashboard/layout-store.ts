import type { SnapshotWire } from "../../lib/dashboard";
import { layoutSignature, parseSnapshotLayouts, type TabLayout, type TabLayoutView } from "../../lib/layout";
import { createDomain, detach } from "../../shared/model/domain-store";

/**
 * Tab layout domain: the daemon's pane rectangles per tab, folded from each
 * snapshot. The session pane menu draws them and terminal fit sizing reads
 * them; nothing else owns this projection.
 */
export type LayoutRecord = {
  layouts: TabLayout[];
  lastLayoutSig: string;
};

const layoutDomain = createDomain<LayoutRecord>("layout", { layouts: [], lastLayoutSig: "" });
export const layoutStore = layoutDomain.store;
const { read, write } = layoutDomain.controller;

/** Fold a fresh daemon snapshot into the layouts. */
export function projectSnapshot(snapshot: SnapshotWire): void {
  write((record) => {
    record.layouts = parseSnapshotLayouts(snapshot);
    record.lastLayoutSig = layoutSignature(record.layouts);
  });
}

/**
 * The tab layouts, detached for action-time consumers (terminal fit sizing). A
 * caller gets a view it can hold and read, never the domain's own array.
 */
export function tabLayouts(): readonly TabLayoutView[] {
  return detach(read().layouts);
}

/** Drop the layouts when the daemon session goes away. */
export function resetLayouts(): void {
  write((record) => {
    record.layouts = [];
    record.lastLayoutSig = "";
  });
}
