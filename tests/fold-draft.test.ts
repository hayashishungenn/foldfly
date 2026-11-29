import {describe, expect, it} from 'vitest';
import {
  createWorkshopHistory, decodeWorkshopDraft, encodeWorkshopDraft, snapshotAdjustments,
  snapshotAt, snapshotQuality, type WorkshopDraft,
} from '../src/game/fold-draft';
import {pushHistory, redoHistory, undoHistory} from '../src/fold/interact';
import {planes} from '../src/fold/planes';

const offset = {ax: 0.01, ay: 0, bx: 0.01, by: 0};
const snap = {step: 2, subOp: 1, edits: {'2:0': {score: 0.8, offset}}};
const draft: WorkshopDraft = {
  paper: 'letter',
  gsm: 100,
  grade: 'laser',
  plane: 'dart',
  angle: 20,
  speed: 15,
  challenge: 'distance',
  manualMode: true,
  history: pushHistory(createWorkshopHistory(), snap),
};

describe('折纸草稿', () => {
  it('恢复纸张、子操作、手折偏差和重做历史', () => {
    const history = undoHistory(draft.history);
    const restored = decodeWorkshopDraft(encodeWorkshopDraft({...draft, history}));
    expect(restored).toMatchObject({...draft, history});
    expect(redoHistory(restored!.history).cursor).toEqual(snap);
    expect(snapshotQuality(planes.dart.steps, snap)).toBeLessThan(1);
  });

  it('退回上一步移除未来折痕，重做恢复原偏差，改折后清除重做历史', () => {
    const earlier = snapshotAt(snap, {step: 2, subOp: 0});
    expect(snapshotAdjustments(earlier)).toEqual({});
    const rewind = pushHistory(draft.history, earlier);
    expect(snapshotAdjustments(undoHistory(rewind).cursor)).toEqual({'2:0': offset});
    const perfect = snapshotAt(earlier, {step: 3, subOp: 0});
    const forked = pushHistory(undoHistory(draft.history), perfect);
    expect(forked.redoStack).toEqual([]);
    expect(snapshotQuality(planes.dart.steps, forked.cursor)).toBe(1);
  });

  it('拒绝不兼容的折序、非法子操作与折痕数据', () => {
    const invalidDrafts = [
      {...draft, manualMode: 1},
      {...draft, history: {...draft.history, cursor: {...snap, subOp: 2}}},
      {...draft, history: {...draft.history, cursor: {...snap, edits: {'3:0': {score: 0.8}}}}},
      {...draft, history: {...draft.history, cursor: {...snap, edits: {'2:0': {score: 0.8, offset: {...offset, ax: 0.1}}}}}},
      {...draft, history: {...draft.history, redoStack: [{...snap, step: 999}]}},
    ] as WorkshopDraft[];
    for (const invalid of invalidDrafts) expect(decodeWorkshopDraft(encodeWorkshopDraft(invalid))).toBeNull();
    const outdated = {...JSON.parse(encodeWorkshopDraft(draft)), signature: 'outdated'};
    expect(decodeWorkshopDraft(JSON.stringify(outdated))).toBeNull();
    expect(decodeWorkshopDraft('{"version":')).toBeNull();
  });
});
