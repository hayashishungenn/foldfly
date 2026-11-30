/** TS side of the G2 cross-language numeric probe; mirrors cmd/tools/numprobe. */
import fs from 'node:fs';

type Row = {op: string; a: number; b: number; result: number};
const rows: Row[] = [];
for (let i = 0; i < 256; i++) {
  const x = -3 + i * 0.025;
  const y = 0.5 + (i % 17) * 0.125;
  const base = 1.05 + (i % 23) * 0.07;
  const exp = -2 + (i % 7) * 0.5;
  rows.push({op: 'pow', a: base, b: exp, result: Math.pow(base, exp)});
  rows.push({op: 'tanh', a: x, b: 0, result: Math.tanh(x)});
  rows.push({op: 'hypot', a: x, b: y, result: Math.hypot(x, y)});
}
const target = process.argv[2] ?? 'tests/golden/g2-numeric/js.jsonl';
fs.mkdirSync(target.replace(/[^\\/]+$/, ''), {recursive: true});
fs.writeFileSync(target, rows.map((r) => JSON.stringify(r)).join('\n') + '\n');
console.log(`numprobe(js): ${rows.length} rows -> ${target}`);
