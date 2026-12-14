import { afterEach, beforeEach, describe, expect, test } from "bun:test";
import { resetBoardTestDOM } from "../../../../test-support/dom";
import { renderReact, unmountReact } from "../../../../test-support/react-harness";
import { appRoot } from "../../../app/dom-root";
import { setLang } from "../../../lib/i18n";
import { NO_OPERATION_CAPABILITIES } from "../../../lib/operations";
import type { LiveSession, PairResult } from "../../../lib/protocol/client";
import { setPhase } from "../../connection/connection-store";
import { attachLiveSession, setCredential } from "../../computers/catalog-store";
import { applyCapabilities, clearCapabilities } from "../../operations/capabilities-store";
import { selectPane } from "../session-store";
import { VoiceButton } from "./voice-button";

type Env = { secure: boolean; getUserMedia: boolean; recorder: boolean; capability: boolean };
const full: Env = { secure: true, getUserMedia: true, recorder: true, capability: true };

const win = (): Record<string, unknown> => window as unknown as Record<string, unknown>;
const nav = (): Record<string, unknown> => navigator as unknown as Record<string, unknown>;
let saved: { secure: unknown; media: unknown; recorder: unknown };

function setEnv(env: Env): void {
  Object.defineProperty(window, "isSecureContext", { value: env.secure, configurable: true });
  Object.defineProperty(navigator, "mediaDevices", {
    value: env.getUserMedia ? { getUserMedia: async () => ({ getTracks: () => [] }) } : {},
    configurable: true,
  });
  win().MediaRecorder = env.recorder ? class {} : undefined;
  applyCapabilities({ ...NO_OPERATION_CAPABILITIES, transcribe_audio: env.capability }, []);
}

function voiceButton(): HTMLButtonElement | null {
  return appRoot().querySelector<HTMLButtonElement>(".voice-btn");
}

beforeEach(async () => {
  await resetBoardTestDOM();
  setLang("en");
  saved = { secure: win().isSecureContext, media: nav().mediaDevices, recorder: win().MediaRecorder };
  setPhase("live");
  selectPane("p1");
  setCredential({ daemonId: "d_voice" } as PairResult);
  attachLiveSession({ isConnected: () => true, isChecking: () => false } as unknown as LiveSession);
});

afterEach(() => {
  unmountReact();
  attachLiveSession(null);
  setCredential(null);
  clearCapabilities();
  Object.defineProperty(window, "isSecureContext", { value: saved.secure, configurable: true });
  Object.defineProperty(navigator, "mediaDevices", { value: saved.media, configurable: true });
  win().MediaRecorder = saved.recorder;
});

describe("voice button visibility", () => {
  test("shown when secure, supported and advertised", () => {
    setEnv(full);
    renderReact(<VoiceButton />);
    expect(voiceButton() === null).toBe(false);
  });

  // covers: A1
  test.each([
    ["insecure context", { ...full, secure: false }],
    ["no getUserMedia", { ...full, getUserMedia: false }],
    ["no MediaRecorder", { ...full, recorder: false }],
    ["transcribe_audio not advertised", { ...full, capability: false }],
  ] as const)("hidden: %s", (_name, env) => {
    setEnv(env);
    renderReact(<VoiceButton />);
    expect(voiceButton() === null).toBe(true);
  });
});
