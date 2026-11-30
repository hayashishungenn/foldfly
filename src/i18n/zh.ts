import {en} from './en';

/** 源语言字典:中文即键,因此 identity 映射天然与英文键集合一致。 */
export const zh: Record<string, string> = Object.fromEntries(Object.keys(en).map(key => [key, key]));
