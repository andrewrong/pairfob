/**
 * Bilingual copy for voice input. Follows the active app language and falls
 * back to English for a missing key.
 */
import { lang } from "../../../lib/i18n";

const en = {
  "voice.start": "Voice input",
  "voice.stop": "Stop recording",
  "voice.cancel": "Cancel",
  "voice.transcribing": "Transcribing…",
  "voice.busy": "Transcription is busy, try again shortly",
  "voice.unavailable": "Transcription is unavailable",
  "voice.failed": "Transcription failed, try again",
  "voice.micDenied": "Microphone access was denied. Allow it in the browser settings to use voice input",
  "voice.draftFull": "The text would not fit in the input box and was not inserted",
  "voice.empty": "Nothing was heard, try again",
};

const zh: Record<keyof typeof en, string> = {
  "voice.start": "语音输入",
  "voice.stop": "停止录音",
  "voice.cancel": "取消",
  "voice.transcribing": "转写中…",
  "voice.busy": "转写服务正忙，请稍后再试",
  "voice.unavailable": "转写服务不可用",
  "voice.failed": "转写失败，请重试",
  "voice.micDenied": "麦克风权限被拒绝，请在浏览器设置中允许后再使用语音输入",
  "voice.draftFull": "输入框放不下这段文字，未插入",
  "voice.empty": "没有听清，请再说一次",
};

export type VoiceCopyKey = keyof typeof en;

export function voiceT(key: VoiceCopyKey): string {
  return (lang() === "zh" ? zh[key] : en[key]) ?? en[key];
}
