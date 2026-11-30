import {enUi} from './en-ui';
import {enMain} from './en-main';
import {enData} from './en-data';

/** 完整英文界面字典:分模块书写,合并后供 t() 查询。 */
export const en: Record<string, string> = {...enUi, ...enMain, ...enData};
