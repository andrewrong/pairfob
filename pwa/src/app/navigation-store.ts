import { nextTransition, transitionFor, type TransitionKind } from "./transition";
import { createDomain } from "../shared/model/domain-store";
import { composeTransaction } from "../shared/model/compose-transaction";

/**
 * Navigation domain: which page the application shows, and the transition the
 * next commit should animate. Screen selection is declarative — `app/App.tsx`
 * renders the page for the current screen — so a navigation is one typed action
 * here plus a paint, never a `root.render(screen)` call.
 */
export type Screen = "home" | "pane" | "workspace" | "settings";

export type NavigationRecord = {
  screen: Screen;
};

const navigationDomain = createDomain<NavigationRecord>("navigation", {
  screen: "home",
});
export const navigationStore = navigationDomain.store;
const { read, write, stage } = navigationDomain.controller;


export function currentScreen(): Screen {
  return read().screen;
}

export type NavigateOptions = {
  /** Explicit transition; defaults to the depth relation between the screens. */
  transition?: TransitionKind;
  /** Pane whose title/opening morphs during the transition, if any. */
  paneId?: string | null;
  /** Declare no transition even when the depth relation would infer one. */
  plain?: boolean;
};

/**
 * Move to a screen. The transition is declared here so the commit pipeline can
 * animate and measure it; callers do not queue transitions by hand.
 */
export function goToScreen(screen: Screen, options: NavigateOptions = {}): void {
  const from = read().screen;
  if (!options.plain) nextTransition(options.transition ?? transitionFor(from, screen), options.paneId);
  if (from === screen) return;
  composeTransaction([navigationStore], () => {
    stage((record) => {
      record.screen = screen;
    });
  });
}

/** Set the screen without declaring a transition (a poll or restore path). */
export function setScreen(screen: Screen): void {
  if (read().screen === screen) return;
  composeTransaction([navigationStore], () => {
    stage((record) => {
      record.screen = screen;
    });
  });
}

/** Leave the pane for the list it was opened from. */
export function leavePaneScreen(): void {
  composeTransaction([navigationStore], () => {
    stage((record) => {
      record.screen = "home";
    });
  });
}
