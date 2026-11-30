import {enMain} from './en-main';
import {enUi} from './en-ui';

/** 完整英文界面字典:分模块书写,合并后供 t() 查询。 */
export const en: Record<string, string> = {...enUi, ...enMain};
