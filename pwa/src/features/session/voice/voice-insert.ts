import { fitOperationPrompt } from "../../../lib/operations";
import { composeDraft, setComposeDraft } from "../compose-store";
import { composeField } from "../guided/compose";

/**
 * Put `text` at the caret of the compose field (replacing a selection) and
 * let the field's own input handler pick the draft up. Never submits. Returns
 * false, changing nothing, when the result would exceed the prompt limit.
 */
export function insertAtCaret(text: string): boolean {
  const field = composeField();
  if (!field || !field.isConnected) {
    const base = composeDraft();
    const next = base + text;
    if (fitOperationPrompt(next).truncated) return false;
    setComposeDraft(next);
    return true;
  }
  const base = field.value;
  const start = field.selectionStart ?? base.length;
  const end = field.selectionEnd ?? start;
  const next = base.slice(0, start) + text + base.slice(end);
  if (fitOperationPrompt(next).truncated) return false;
  const caret = start + text.length;
  field.value = next;
  field.setSelectionRange(caret, caret);
  setComposeDraft(next);
  const EventCtor = field.ownerDocument.defaultView?.Event;
  if (EventCtor) field.dispatchEvent(new EventCtor("input", { bubbles: true }));
  field.focus({ preventScroll: true });
  return true;
}
