export const TERM_MODE_OPTIONS = ["auto", "guided", "full", "agent"] as const;

export type TermMode = (typeof TERM_MODE_OPTIONS)[number];
export type ActiveTermMode = Exclude<TermMode, "auto">;

export type TermModeContext = {
  fullTerminalAvailable: boolean;
  phone: boolean;
  agentAvailable: boolean;
};

export function parseTermMode(raw: string | null | undefined, fallback: TermMode = "auto"): TermMode {
  return TERM_MODE_OPTIONS.includes(raw as TermMode) ? raw as TermMode : fallback;
}

/** Resolve the persisted preference once when a pane opens; explicit choices always win. */
export function resolveTermMode(preference: TermMode, context: TermModeContext): ActiveTermMode {
  if (preference !== "auto") return preference;
  if (context.phone) return context.agentAvailable ? "agent" : "guided";
  return context.fullTerminalAvailable ? "full" : "guided";
}
