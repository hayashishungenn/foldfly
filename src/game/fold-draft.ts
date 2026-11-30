import {normalizeOffset, type CreaseOffset, type FoldAdjustments} from '../fold/adjustments';
import {FOLD_ENGINE_VERSION} from '../fold/engine';
import {validateFoldHistory} from '../fold/history-io';
import {programFoldQuality, stepOperations, type FoldCursor, type FoldHistory} from '../fold/interact';
import {planes, type PlaneId} from '../fold/planes';
import type {FoldStep} from '../fold/types';
import {weights, papers, type Paper} from '../paper/papers';
import {isPaperGradeId, type PaperGradeId} from '../paper/material';
import {foldSignature} from './share';
import type {Challenge} from './challenge';

export const foldDraftKey = 'foldfly-workshop-draft-v1';
const HISTORY_LIMIT = 32;

export type FoldEdit = Readonly<{score: number; offset?: CreaseOffset}>;
type FoldEdits = Readonly<Record<string, FoldEdit>>;
export type WorkshopSnapshot = FoldCursor & {edits: FoldEdits};
export type WorkshopHistory = FoldHistory<WorkshopSnapshot>;

export type WorkshopDraft = {
  paper: Paper['id'];
  gsm: (typeof weights)[number];
  grade: PaperGradeId;
  plane: PlaneId;
  angle: number;
  speed: number;
  challenge: Challenge;
  manualMode: boolean;
  history: WorkshopHistory;
};

const foldKey = ({step, subOp}: FoldCursor) => `${step}:${subOp}`;

export function createWorkshopHistory(): WorkshopHistory {
  return {cursor: {step: 0, subOp: 0, edits: {}}, undoStack: [], redoStack: []};
}

function isBefore(position: FoldCursor, cursor: FoldCursor): boolean {
  return position.step < cursor.step || (position.step === cursor.step && position.subOp < cursor.subOp);
}

/** Earlier states retain only folds that have already been committed at the destination. */
export function snapshotAt(previous: WorkshopSnapshot, next: FoldCursor, edit?: FoldEdit): WorkshopSnapshot {
  if (isBefore(previous, next)) {
    const edits = edit ? {...previous.edits, [foldKey(previous)]: edit} : previous.edits;
    return {...next, edits};
  }
  const edits = Object.fromEntries(Object.entries(previous.edits).filter(([key]) => {
    const [step, subOp] = key.split(':').map(Number);
    return isBefore({step, subOp}, next);
  }));
  return {...next, edits};
}

export function snapshotAdjustments(snapshot: WorkshopSnapshot): FoldAdjustments {
  return Object.fromEntries(Object.entries(snapshot.edits).flatMap(([key, edit]) => edit.offset ? [[key, edit.offset]] : []));
}

export function snapshotQuality(program: readonly FoldStep[], snapshot: WorkshopSnapshot): number {
  return programFoldQuality(program, new Map(Object.entries(snapshot.edits).map(([key, edit]) => [key, edit.score])));
}

export function encodeWorkshopDraft(draft: WorkshopDraft): string {
  const {cursor, undoStack, redoStack} = draft.history;
  return JSON.stringify({
    ...draft,
    version: 1,
    engineVersion: FOLD_ENGINE_VERSION,
    signature: foldSignature(draft.plane),
    history: {cursor, undoStack: undoStack.slice(-HISTORY_LIMIT), redoStack: redoStack.slice(-HISTORY_LIMIT)},
  });
}

function validPosition({step, subOp}: FoldCursor, program: readonly FoldStep[]): boolean {
  if (!Number.isSafeInteger(step) || step < 0 || step > program.length || !Number.isSafeInteger(subOp) || subOp < 0) return false;
  return step === program.length ? subOp === 0 : subOp < stepOperations(program[step]).length;
}

function validSnapshot(value: unknown, program: readonly FoldStep[]): value is WorkshopSnapshot {
  if (!value || typeof value !== 'object') return false;
  const snapshot = value as WorkshopSnapshot;
  if (!validPosition(snapshot, program) || !snapshot.edits || typeof snapshot.edits !== 'object' || Array.isArray(snapshot.edits)) return false;
  return Object.entries(snapshot.edits).every(([key, edit]) => {
    if (!/^\d+:\d+$/.test(key)) return false;
    const [step, subOp] = key.split(':').map(Number);
    if (key !== foldKey({step, subOp}) || !validPosition({step, subOp}, program) || !isBefore({step, subOp}, snapshot)) return false;
    if (program[step].unfold || stepOperations(program[step])[subOp].flip) return false;
    return !!edit && typeof edit === 'object' && Number.isFinite(edit.score) && edit.score >= 0 && edit.score <= 1 &&
      (edit.offset === undefined || !!edit.offset && normalizeOffset(edit.offset) !== null);
  });
}

export function decodeWorkshopDraft(raw: string | null): WorkshopDraft | null {
  if (!raw || raw.length > 250_000) return null;
  try {
    const draft = JSON.parse(raw) as WorkshopDraft & {version?: number; engineVersion?: number; signature?: string};
    if (!draft || draft.version !== 1 || draft.engineVersion !== FOLD_ENGINE_VERSION ||
        typeof draft.plane !== 'string' || !Object.hasOwn(planes, draft.plane) || draft.signature !== foldSignature(draft.plane)) return null;
    if (!papers.some(paper => paper.id === draft.paper) || !weights.includes(draft.gsm) || !isPaperGradeId(draft.grade) ||
        typeof draft.manualMode !== 'boolean' || (draft.challenge !== 'distance' && draft.challenge !== 'duration') ||
        !Number.isFinite(draft.angle) || draft.angle < 0 || draft.angle > 75 ||
        !Number.isFinite(draft.speed) || draft.speed < 6 || draft.speed > 28) return null;
    const program = planes[draft.plane].steps;
    const history = draft.history;
    if (!history || !Array.isArray(history.undoStack) || !Array.isArray(history.redoStack) ||
        history.undoStack.length > HISTORY_LIMIT || history.redoStack.length > HISTORY_LIMIT ||
        ![history.cursor, ...history.undoStack, ...history.redoStack].every(item => validSnapshot(item, program)) ||
        !validateFoldHistory(history, program)) return null;
    return draft;
  } catch {
    return null;
  }
}
