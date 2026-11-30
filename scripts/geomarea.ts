/** G3: TS reference areas/centroids for geomunion golden rings. */
import fs from 'node:fs';
import path from 'node:path';
import {area, centroid, signedArea} from '../src/fold/geometry';

type Ring = [number, number][];
const dir = path.resolve('tests/golden/v6');
const cases = JSON.parse(fs.readFileSync(path.join(dir, 'geomunion', 'cases.json'), 'utf8'));
function polyArea(rings: Ring[]): number {
  if (!rings.length) return 0;
  const outer = rings[0].slice(0, -1).map(([x, y]) => ({x, y}));
  let a = signedArea(outer);
  for (const hole of rings.slice(1)) a -= area(hole.slice(0, -1).map(([x, y]) => ({x, y})));
  return a;
}
const rows = cases.map((entry: any) => {
  const shape: Ring[][] = entry.outputs ?? entry.shape ?? [];
  const signed = shape.map(polyArea);
  const total = signed.reduce((s: number, v: number) => s + v, 0);
  const cx = shape.reduce((s: number, poly: Ring[], i: number) => {
    if (!poly.length) return s;
    const c = centroid(poly[0].slice(0, -1).map(([x, y]) => ({x, y})));
    return s + c.x * signed[i];
  }, 0) / (total || 1);
  const cy = shape.reduce((s: number, poly: Ring[], i: number) => {
    if (!poly.length) return s;
    const c = centroid(poly[0].slice(0, -1).map(([x, y]) => ({x, y})));
    return s + c.y * signed[i];
  }, 0) / (total || 1);
  return {case: entry.case, signedAreas: signed, area: Math.abs(total), centroid: {x: cx, y: cy}};
});
const out = path.resolve('tests/golden/g3-geometry');
fs.mkdirSync(out, {recursive: true});
fs.writeFileSync(path.join(out, 'areas.json'), JSON.stringify(rows, null, 2) + '\n');
console.log(`geomarea: ${rows.length} cases -> tests/golden/g3-geometry/areas.json`);
