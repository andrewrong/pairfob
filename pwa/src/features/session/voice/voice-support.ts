import { capabilityEnabled } from "../../operations/capabilities-store";
import { currentAttachmentScope } from "../attachments/attachments-context";

/**
 * The voice button exists only on a live pane of a computer that advertises
 * `transcribe_audio`, in a secure context whose browser can record. Anything
 * missing hides the button; it is never shown disabled.
 */
export function voiceSupported(): boolean {
  if (typeof window === "undefined") return false;
  if (window.isSecureContext !== true) return false;
  if (typeof navigator.mediaDevices?.getUserMedia !== "function") return false;
  if (typeof window.MediaRecorder !== "function") return false;
  return capabilityEnabled("transcribe_audio") && currentAttachmentScope() !== null;
}
