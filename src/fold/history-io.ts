/** 折叠会话序列化(Phase 03 / 3.13):确定性、版本化、可恢复。 */
import {createFoldHistory, stepOperations, type FoldCursor, type FoldHistory} from './interact';
import type {FoldStep} from './types';

export const FOLD_SESSION_VERSION = 1;

export type FoldSession = {
  version: typeof FOLD_SESSION_VERSION;
  cursor: FoldCursor;
  undoStack: FoldCursor[];
  redoStack: FoldCursor[];
};

export function encodeFoldSession(history: FoldHistory): string {
  return JSON.stringify({version: FOLD_SESSION_VERSION, ...history});
}

/** 位置合法性:不约束栈顺序(时间轴跳转允许回写旧游标),只保证游标可重放。 */
function validPosition(c: unknown, target?: readonly FoldStep[] | number): c is FoldCursor {
  if (!c || typeof c !== 'object') return false;
  const {step, subOp} = c as FoldCursor;
  if (!Number.isSafeInteger(step) || step < 0 || !Number.isSafeInteger(subOp) || subOp < 0) return false;
  if (typeof target === 'number') return step <= target;
  if (!target) return true;
  if (step > target.length) return false;
  if (step === target.length) return subOp === 0;
  return subOp < stepOperations(target[step]).length;
}

/** 折叠会话统一不变量:cursor 与两个历史栈的所有游标都必须可重放。 */
export function validateFoldHistory<Cursor extends FoldCursor>(history: FoldHistory<Cursor>, target?: readonly FoldStep[] | number): boolean {
  return [history.cursor, ...history.undoStack, ...history.redoStack].every(c => validPosition(c, target));
}

export function decodeFoldSession(raw: string | null, programOrLength?: readonly FoldStep[] | number): FoldHistory | null {
  try {
    if (!raw || raw.length > 100000) return null;
    const data = JSON.parse(raw) as Partial<FoldSession>;
    if (data.version !== FOLD_SESSION_VERSION) return null;
    if (!data.cursor || !Array.isArray(data.undoStack) || !Array.isArray(data.redoStack)) return null;
    const history: FoldHistory = {cursor: data.cursor, undoStack: data.undoStack, redoStack: data.redoStack};
    if (!validateFoldHistory(history, programOrLength)) return null;
    return {cursor: {...history.cursor}, undoStack: history.undoStack.map(c => ({...c})), redoStack: history.redoStack.map(c => ({...c}))};
  } catch {
    return null;
  }
}

export {createFoldHistory};
