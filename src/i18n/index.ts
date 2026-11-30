import {en} from './en';
import {zh} from './zh';

export type Language = 'zh' | 'en';
export const LANG_STORAGE_KEY = 'foldfly-lang-v1';

let current: Language = 'zh';
try {
  const saved = typeof localStorage === 'undefined' ? null : localStorage.getItem(LANG_STORAGE_KEY);
  if (saved === 'en' || saved === 'zh') current = saved;
} catch {
  // 存储被禁用时静默降级为默认中文
}

const listeners = new Set<() => void>();

export function getLanguage(): Language {
  return current;
}

export function setLanguage(next: Language): void {
  if (next === current) return;
  current = next;
  try {
    localStorage.setItem(LANG_STORAGE_KEY, next);
  } catch {
    // 写入失败不影响当次会话
  }
  if (typeof document !== 'undefined') document.documentElement.lang = next;
  for (const listener of listeners) listener();
}

export function toggleLanguage(): void {
  setLanguage(current === 'zh' ? 'en' : 'zh');
}

export function onLanguageChange(listener: () => void): () => void {
  listeners.add(listener);
  return () => listeners.delete(listener);
}

export type TranslateVars = Record<string, string | number>;

/** 翻译文案;未登记键回退到中文源文案,不抛错、不产生空占位。 */
export function translate(key: string, vars?: TranslateVars): string {
  const table = current === 'en' ? en : zh;
  let text = table[key] ?? key;
  if (vars) text = text.replace(/\{(\w+)\}/g, (match, name: string) =>
    Object.prototype.hasOwnProperty.call(vars, name) ? String(vars[name]) : match);
  return text;
}

export const t = translate;

export function dictionary(language: Language): Record<string, string> {
  return language === 'en' ? en : zh;
}

/** 动态文案元数据:纯逻辑层给出 key+vars,UI 层在渲染时翻译。 */
export function tMeta(meta: {key: string; vars?: TranslateVars; varsAreKeys?: boolean} | undefined, fallback: string): string {
  if (!meta) return t(fallback);
  const vars = meta.varsAreKeys && meta.vars
    ? Object.fromEntries(Object.entries(meta.vars).map(([name, value]) => [name, t(String(value))]))
    : meta.vars;
  return t(meta.key, vars);
}

/** 动态文案:纯逻辑层给出 key+vars,UI 层在渲染时翻译。 */
export function tWith(key: string | undefined, fallback: string, vars?: TranslateVars): string {
  return key ? t(key, vars) : t(fallback);
}
