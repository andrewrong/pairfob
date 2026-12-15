import { describe, expect, test } from "bun:test";
import {
  layoutForPane,
  layoutForTab,
  panePtySize,
  parseSnapshotLayouts,
} from "./layout.ts";
import type { AgentCard } from "./ranking.ts";

const agents: AgentCard[] = [
  {
    paneId: "w1:p1",
    tabId: "w1:t1",
    workspaceId: "w1",
    agent: "claude",
    status: "idle",
    workspaceLabel: "alpha",
    cwd: "/tmp/a",
  },
  {
    paneId: "w1:p2",
    tabId: "w1:t1",
    workspaceId: "w1",
    agent: "codex",
    status: "working",
    workspaceLabel: "alpha",
    cwd: "/tmp/a",
  },
];

describe("tab layout mapping", () => {
  test("parses herdr pane rects and drops malformed layouts", () => {
    const layouts = parseSnapshotLayouts({
      layouts: [
        {
          workspace_id: "w1",
          tab_id: "w1:t1",
          zoomed: false,
          focused_pane_id: "w1:p1",
          area: { x: 0, y: 0, width: 100, height: 40 },
          panes: [
            { pane_id: "w1:p1", focused: true, rect: { x: 0, y: 0, width: 60, height: 40 } },
            { pane_id: "w1:p2", focused: false, rect: { x: 60, y: 0, width: 40, height: 40 } },
          ],
        },
        { workspace_id: "nope", tab_id: "bad", area: { width: 0, height: 10 }, panes: [] },
      ],
    });
    expect(layouts).toHaveLength(1);
    expect(layouts[0].panes.map((pane) => pane.rect)).toEqual([
      { x: 0, y: 0, width: 60, height: 40 },
      { x: 60, y: 0, width: 40, height: 40 },
    ]);
  });

  test("falls back to equal columns when a tab has no layout", () => {
    const layout = layoutForTab("w1:t1", [], agents);
    expect(layout?.panes.map((pane) => pane.rect)).toEqual([
      { x: 0, y: 0, width: 60, height: 40 },
      { x: 60, y: 0, width: 60, height: 40 },
    ]);
  });

  test("pty grid sizes a no-layout split from the fallback sibling grid, not default 80 cols", () => {
    // Regression: panePtySize must keep the baseline layoutForTab ->
    // fallbackTabLayout path. A same-tab split with no published layout and a
    // recorded viewport rows sizes the PTY from the fallback equal-column grid
    // (120 cols / 2 panes) instead of falling through to default termCols(80).
    const fallback = panePtySize("w1:p1", [], [{ ...agents[0], viewportRows: 16 }, agents[1]]);
    expect(fallback).toEqual({ cols: 60, rows: 16 });
    expect(panePtySize("w1:p1", [], agents)).toEqual({ cols: 60, rows: 40 });
  });

  test("a split pane keeps its layout cell grid for a phone open", () => {
    const layouts = parseSnapshotLayouts({
      layouts: [
        {
          workspace_id: "w1",
          tab_id: "w1:t1",
          zoomed: false,
          focused_pane_id: "w1:p1",
          area: { x: 0, y: 0, width: 100, height: 40 },
          panes: [
            { pane_id: "w1:p1", focused: true, rect: { x: 0, y: 0, width: 52, height: 40 } },
            { pane_id: "w1:p2", focused: false, rect: { x: 52, y: 0, width: 48, height: 40 } },
          ],
        },
      ],
    });
    expect(layoutForPane("w1:p2", layouts, agents)?.tabId).toBe("w1:t1");
    expect(panePtySize("w1:p1", layouts, agents)).toEqual({ cols: 52, rows: 40 });
    expect(panePtySize("w1:p2", layouts, [{ ...agents[1], viewportRows: 24 }])).toEqual({ cols: 48, rows: 24 });
    expect(panePtySize("missing", layouts, agents)).toBeNull();
  });
});
