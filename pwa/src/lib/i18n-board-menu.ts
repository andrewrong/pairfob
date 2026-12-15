export const zhBoardMenu = {
  "boardMenu.targetGone": "此 Pane 已不可用，请刷新画板。",
  "boardMenu.offline": "正在重新连接，暂时无法操作",
  "boardMenu.busy": "正在更新，请稍候…",
  "boardMenu.noNeighbor": "此方向没有可交换的 Pane",
  "boardMenu.unavailable": "当前布局无法执行此操作",
};

export const enBoardMenu: Record<keyof typeof zhBoardMenu, string> = {
  "boardMenu.targetGone": "This pane is no longer available. Refresh the board.",
  "boardMenu.offline": "Reconnecting — actions temporarily unavailable",
  "boardMenu.busy": "Updating, please wait…",
  "boardMenu.noNeighbor": "No pane to swap in this direction",
  "boardMenu.unavailable": "This action is unavailable in the current layout",
};
