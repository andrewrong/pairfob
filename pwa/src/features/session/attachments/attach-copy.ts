import { lang } from "../../../lib/i18n";

const copy = {
  zh: { pick: "添加图片", remove: "移除", retry: "重试", preparing: "处理中", failed: "失败", label: "待上传的图片" },
  en: { pick: "Add images", remove: "Remove", retry: "Retry", preparing: "Preparing", failed: "Failed", label: "Images being uploaded" },
} as const;

export type AttachKey = keyof (typeof copy)["zh"];

export function attachT(key: AttachKey): string {
  return copy[lang()][key];
}
