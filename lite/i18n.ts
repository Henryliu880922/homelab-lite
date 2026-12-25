// Stands in for src/i18n here (see vite.config.ts). The few texts of the shared parts that
// differ in Traditional Chinese are listed, the rest reads the same.
type TextArg = string | number | boolean | null | undefined;

const HANT: Record<string, string> = {
  "暂无采样": "正在累積資料",
  "网速，上方上传，下方下载，{0}": "網速，上方上傳，下方下載，{0}",
};
export const tr = (text: string, ...args: TextArg[]): string => (HANT[text] ?? text).replace(/\{(\d+)\}/g, (_, i: string) => String(args[Number(i)] ?? ""));
export const localeTag = () => "zh-TW";
export const currentLang = () => "zh" as const;
