/**
 * 统一三维几何输出(Phase 03 / 3.11):渲染层与气动层消费同一份实际折叠几何。
 * 兼容两条既有来源:3D 折痕路径(massFaces3d)与水平翼根投影路径(viewFaces3d)。
 */
import type {FoldState, Sheet} from './engine';
import type {Point3} from './geometry3d';
import {signedArea, area as polygonArea, type Polygon} from './geometry';
import {traceTopology} from './topology';
import type {FoldStep} from './types';
import type {PaperPatch} from './topology';

export type Face3D = {
  vertices: Point3[];
  normal: {x: number; y: number; z: number};
  area: number;
  layer: number;
  sourcePatchId: string | null;
  kind: 'wing' | 'body' | 'folded';
};

export type FoldedGeometry3D = {
  faces: Face3D[];
  bbox: {min: Point3; max: Point3};
  /** 可直接送入 WebGL 的三角化顶点(每三个顶点一三角形) */
  triangles: number[];
  source: 'massFaces3d' | 'viewFaces3d';
};

function normalOf(face: readonly Point3[]): Face3D['normal'] {
  if (face.length < 3) return {x: 0, y: 1, z: 0};
  const u = {x: face[1].x - face[0].x, y: face[1].y - face[0].y, z: face[1].z - face[0].z};
  const v = {x: face[2].x - face[0].x, y: face[2].y - face[0].y, z: face[2].z - face[0].z};
  const n = {x: u.y * v.z - u.z * v.y, y: u.z * v.x - u.x * v.z, z: u.x * v.y - u.y * v.x};
  const len = Math.hypot(n.x, n.y, n.z);
  return len > 1e-12 ? {x: n.x / len, y: n.y / len, z: n.z / len} : {x: 0, y: 1, z: 0};
}

function polyArea3(face: readonly Point3[]): number {
  if (face.length < 3) return 0;
  let total = 0;
  for (let i = 1; i + 1 < face.length; i++) {
    const u = {x: face[i].x - face[0].x, y: face[i].y - face[0].y, z: face[i].z - face[0].z};
    const v = {x: face[i + 1].x - face[0].x, y: face[i + 1].y - face[0].y, z: face[i + 1].z - face[0].z};
    total += Math.hypot(u.y * v.z - u.z * v.y, u.z * v.x - u.x * v.z, u.x * v.y - u.y * v.x) / 2;
  }
  return total;
}

type Bounds = {x0: number; y0: number; x1: number; y1: number};

function bounds2(points: readonly {x: number; y: number}[]): Bounds {
  const b: Bounds = {x0: Infinity, y0: Infinity, x1: -Infinity, y1: -Infinity};
  for (const p of points) {
    b.x0 = Math.min(b.x0, p.x); b.y0 = Math.min(b.y0, p.y);
    b.x1 = Math.max(b.x1, p.x); b.y1 = Math.max(b.y1, p.y);
  }
  return b;
}

/** 面片→拓扑来源:按面积 + 投影包围盒(多边形/原始 sourceBox)匹配,允许多面片共享父 patch。 */
function matchPatches(faces3d: readonly Point3[][], patches: readonly PaperPatch[]): (PaperPatch | null)[] {
  if (!patches.length) return faces3d.map(() => null);
  const used = new Set<string>();
  const scoreFor = (face: Bounds, target: Bounds): number =>
    Math.abs(face.y0 - target.y0) * 10 + Math.abs(face.y1 - target.y1) * 10 +
    Math.abs((face.x1 - face.x0) - (target.x1 - target.x0)) + Math.abs(face.x0 - target.x0) * 0.1;
  return faces3d.map(face => {
    const a = polyArea3(face);
    const candidates = patches.filter(p => Math.abs(polygonArea(p.polygon) - a) <= Math.max(1e-12, a * 1e-6));
    const pool = candidates.length ? candidates : patches;
    const sorted = [...pool].sort((left, right) => {
      const fb = bounds2(face);
      const sl = Math.min(scoreFor(fb, bounds2(left.polygon)), scoreFor(fb, left.sourceBox));
      const sr = Math.min(scoreFor(fb, bounds2(right.polygon)), scoreFor(fb, right.sourceBox));
      return sl - sr || left.ancestry.length - right.ancestry.length;
    });
    const picked = sorted.find(p => !used.has(p.id)) ?? sorted[0];
    used.add(picked.id);
    return picked;
  });
}

/** 从折叠状态生成统一 3D 几何(纯函数)。 */
export function foldedGeometry3D(
  state: FoldState,
  sheet: Sheet,
  program?: readonly FoldStep[],
  topologyPatches?: PaperPatch[],
): FoldedGeometry3D {
  const source = state.viewFaces3d ? 'viewFaces3d' : 'massFaces3d';
  const faces3d = state.viewFaces3d ?? state.massFaces3d ?? [];
  const patches = topologyPatches ?? (program ? traceTopology(sheet, program, state.step).patches : []);
  const patchOfFace = matchPatches(faces3d, patches);
  const min = {x: Infinity, y: Infinity, z: Infinity};
  const max = {x: -Infinity, y: -Infinity, z: -Infinity};
  const triangles: number[] = [];
  const faces: Face3D[] = faces3d.map((face, i) => {
    for (const v of face) {
      min.x = Math.min(min.x, v.x); min.y = Math.min(min.y, v.y); min.z = Math.min(min.z, v.z);
      max.x = Math.max(max.x, v.x); max.y = Math.max(max.y, v.y); max.z = Math.max(max.z, v.z);
    }
    for (let k = 1; k + 1 < face.length; k++) {
      triangles.push(face[0].x, face[0].y, face[0].z, face[k].x, face[k].y, face[k].z, face[k + 1].x, face[k + 1].y, face[k + 1].z);
    }
    const wing = state.wingLayers ?? [];
    const body = state.bodySideLayers ?? [];
    const projected = face.map(v => ({x: v.x, y: v.y}));
    const isBody = body.some(p => signedArea(p) > 0 && projected.length === p.length);
    const isWing = wing.some(p => projected.length === p.length && p.every((v, j) => Math.abs(v.x - projected[j].x) < 1e-6 && Math.abs(v.y - projected[j].y) < 1e-6));
    return {
      vertices: face.map(v => ({...v})),
      normal: normalOf(face),
      area: polyArea3(face),
      layer: patchOfFace[i]?.layer ?? 0,
      sourcePatchId: patchOfFace[i]?.id ?? null,
      kind: isBody ? 'body' : isWing ? 'wing' : 'folded',
    };
  });
  return {
    faces,
    bbox: faces.length ? {min, max} : {min: {x: 0, y: 0, z: 0}, max: {x: 0, y: 0, z: 0}},
    triangles,
    source,
  };
}
