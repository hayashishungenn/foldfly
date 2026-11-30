import {describe, it, expect, vi} from 'vitest';
import {readFileSync} from 'node:fs';
import {en} from '../src/i18n/en';
import {enUi} from '../src/i18n/en-ui';
import {enMain} from '../src/i18n/en-main';
import {zh} from '../src/i18n/zh';
import {t, getLanguage, setLanguage, toggleLanguage, dictionary, LANG_STORAGE_KEY} from '../src/i18n/index';

const placeholders = (text: string): string[] =>
  [...text.matchAll(/\{(\w+)\}/g)].map(m => m[1]).sort();

describe('Phase 07 G6a 国际化', () => {
  it('中英文字典键集合完全一致', () => {
    expect(Object.keys(en).length).toBeGreaterThan(50);
    expect(Object.keys(en).sort()).toEqual(Object.keys(zh).sort());
  });

  it('英文文案非空、无未翻译中文、占位符一致', () => {
    for (const [key, value] of Object.entries(en)) {
      expect(value.trim(), key).not.toBe('');
      expect(/[一-鿿]/.test(value), key).toBe(false);
      expect(placeholders(value), key).toEqual(placeholders(key));
    }
  });

  it('目标 UI 源码中没有未包裹的用户可见中文字面量', () => {
    const paths = ['src/main.ts', 'src/ui/templates.ts', 'src/ui/workshop.ts', 'src/ui/flight-view.ts', 'src/render/fold2d.ts', 'src/render/flight2d.ts'];
    for (const path of paths) {
      const lines = readFileSync(new URL(`../${path}`, import.meta.url), 'utf8').split('\n');
      lines.forEach((line, index) => {
        const trimmed = line.trim();
        if (trimmed.startsWith('//') || trimmed.startsWith('*') || trimmed.startsWith('/*')) return;
        const code = line.replace(/\/\*.*?\*\//g, '').replace(/\/\/.*/, '');
        // 数据层中文原文(已登记 en-data)经 t() 消费,键本身就出现在源码中,不再特殊跳过。
        const literals = [...code.matchAll(/'([^'\n]*[一-鿿][^'\n]*)'/g)].map(m => m[1]);
        if (!literals.length) return;
        const context = lines.slice(Math.max(0, index - 1), index + 2).join('');
        for (const literal of literals) {
          if (literal in en) continue; // 已登记的数据文案键
          expect(context, `${path}:${index + 1} ${literal}`).toMatch(/\bt\(/);
        }
      });
    }
  });

  it('每个静态 UI 登记键都在目标 UI 源码中实际调用', () => {
    const source = ['src/main.ts', 'src/ui/templates.ts', 'src/ui/workshop.ts', 'src/ui/flight-view.ts', 'src/render/fold2d.ts', 'src/render/flight2d.ts']
      .map(path => readFileSync(new URL(`../${path}`, import.meta.url), 'utf8').replace(/\s+/g, ''))
      .join('');
    for (const [moduleName, table] of [['en-ui', enUi], ['en-main', enMain]] as const) {
      for (const key of Object.keys(table)) {
        const normalized = key.replace(/\s+/g, '');
        expect(source.includes(`t('${normalized}'`) || source.includes('t(`' + normalized + '`'), `${moduleName}:${key}`).toBe(true);
      }
    }
  });

  it('默认中文，切换英文后插值生效，切回后逐字还原', () => {
    setLanguage('zh');
    const key = Object.keys(en).find(candidate => /\{\w+\}/.test(candidate))!;
    expect(key).toBeTruthy();
    const names = [...key.matchAll(/\{(\w+)\}/g)].map(match => match[1]);
    const vars = Object.fromEntries(names.map(name => [name, 2]));
    const filled = (text: string) => text.replace(/\{(\w+)\}/g, (_, name: string) => String(vars[name]));
    expect(t(key, vars)).toBe(filled(key));
    if (en[key]) {
      setLanguage('en');
      expect(t(key, vars)).toBe(filled(en[key]));
    }
    setLanguage('zh');
    expect(getLanguage()).toBe('zh');
    expect(dictionary('zh')[key]).toBe(key);
  });

  it('切换写入 foldfly-lang-v1，重新加载后保持', async () => {
    const store = new Map<string, string>();
    vi.stubGlobal('localStorage', {
      getItem: (key: string) => store.get(key) ?? null,
      setItem: (key: string, value: string) => store.set(key, value),
    });
    vi.resetModules();
    const first = await import('../src/i18n/index');
    first.setLanguage('en');
    expect(store.get(LANG_STORAGE_KEY)).toBe('en');
    expect(first.getLanguage()).toBe('en');
    vi.resetModules();
    const reloaded = await import('../src/i18n/index');
    expect(reloaded.getLanguage()).toBe('en');
    reloaded.toggleLanguage();
    expect(reloaded.getLanguage()).toBe('zh');
    expect(store.get(LANG_STORAGE_KEY)).toBe('zh');
    vi.unstubAllGlobals();
  });
});
