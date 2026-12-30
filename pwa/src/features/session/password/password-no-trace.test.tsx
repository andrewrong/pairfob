import { afterEach, expect, test } from "bun:test";
import {
  flush, openPasswordPage, press, recordingSession, setupGuidedPane, teardownPane, typePassword,
} from "../../../../test-support/password-sheet";
import { visibleNotice } from "../../../app/notices-store";
import { connectionDiagnostics } from "../../../lib/protocol/connection-diagnostics";
import { ProtocolError } from "../../../lib/protocol/errors";
import { composeDraft } from "../compose-store";
import { currentComposeDraftScope } from "../drafts/compose-drafts";
import { readStoredDraft } from "../drafts/state-drafts";
import { composeViewSnapshot } from "../guided/compose";

afterEach(teardownPane);

const SECRET = "invented-demo-7Q";

const storage = (store: Storage) => Array.from({ length: store.length }, (_, index) => {
  const key = store.key(index)!;
  return `${key}=${store.getItem(key)}`;
}).join("\n");

function everythingKept(): string {
  return JSON.stringify({
    page: document.documentElement.outerHTML,
    fields: [...document.querySelectorAll<HTMLInputElement>("input, textarea")].map((node) => node.value),
    draft: composeDraft(),
    stored: readStoredDraft(currentComposeDraftScope()!),
    bubble: composeViewSnapshot(),
    local: storage(localStorage),
    session: storage(sessionStorage),
    diagnostics: connectionDiagnostics(),
    notice: visibleNotice(),
  });
}

const outcomes: Array<[string, () => Promise<unknown>]> = [
  ["is sent", () => Promise.resolve({})],
  ["fails", () => Promise.reject(new ProtocolError("pane_not_found", SECRET))],
  ["ends in doubt", () => Promise.reject(new ProtocolError("unknown_outcome", SECRET))],
];

for (const [name, reply] of outcomes) {
  // A5. Passes as written: the page never put the text anywhere but its own field.
  test(`nothing keeps the text after the send ${name}`, async () => {
    const { session } = recordingSession({ sendText: reply });
    await setupGuidedPane(session);
    openPasswordPage();
    typePassword(SECRET);
    await press("发送");
    await flush();

    expect(everythingKept()).not.toContain(SECRET);
  });
}
