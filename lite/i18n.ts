// The page is written in Traditional Chinese. English comes from en.ts, by the Chinese text.
// Stands in for src/i18n here as well (see vite.config.ts), for the shared parts.
import { EN, EN_SHARED } from "./en";

export type Lang = "zh" | "en";
type TextArg = string | number | boolean | null | undefined;

const KEY = "homelab-lite-lang";

// The few texts of the shared parts that differ in Traditional Chinese. The rest reads the same.
const HANT: Record<string, string> = {
  "暂无采样": "正在累積資料",
  "网速，上方上传，下方下载，{0}": "網速，上方上傳，下方下載，{0}",
};

function initial(): Lang {
  try {
    const saved = localStorage.getItem(KEY);
    if (saved === "zh" || saved === "en") return saved;
  } catch {
    // Storage can be blocked. Then the browser's language decides every time.
  }
  return /^zh\b/i.test(navigator.languages?.[0] ?? navigator.language ?? "") ? "zh" : "en";
}

let lang: Lang = initial();

const fill = (text: string, args: TextArg[]) => text.replace(/\{(\d+)\}/g, (_, i: string) => String(args[Number(i)] ?? ""));

/** Text of this page, also of what the router program sends. Without a translation it stays Chinese. */
export function t(text: string, ...args: TextArg[]): string {
  const en = lang === "en" ? EN[text] : undefined;
  return fill(typeof en === "object" ? en[args[0] === 1 ? 0 : 1] : (en ?? text), args);
}

/** Text of the shared parts, which are written in Simplified Chinese. */
export const tr = (text: string, ...args: TextArg[]): string => fill((lang === "en" ? EN_SHARED : HANT)[text] ?? text, args);

export const currentLang = () => lang;
export const localeTag = () => (lang === "en" ? "en-GB" : "zh-TW");

export function applyLang(next: Lang = lang) {
  if (next !== lang) {
    lang = next;
    try {
      localStorage.setItem(KEY, next);
    } catch {
      // Not remembered, but it works until the page is closed.
    }
  }
  document.documentElement.lang = lang === "en" ? "en" : "zh-Hant-TW";
  document.title = t("HomeLab 精簡版");
}
