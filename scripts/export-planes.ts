/**
 * G5 数据资产导出器(TS/v6 基线,一次性)。
 * 用法:npx vite-node scripts/export-planes.ts
 * 产物:data/planes/<id>.steps.json、data/planes/index.json、data/i18n/{zh,en}.json
 *
 * 所有内容直接取自 TS 运行时对象,不手工维护条目;JSON.stringify 的键序即源码键序。
 */
import {createHash} from 'node:crypto';
import fs from 'node:fs';
import path from 'node:path';
import {planes} from '../src/fold/planes';
import {programSignature} from '../src/game/share';
import {en} from '../src/i18n/en';
import {zh} from '../src/i18n/zh';

const root = process.cwd();
const sha256 = (buf: Buffer): string => createHash('sha256').update(buf).digest('hex');

function writeJson(rel: string, value: unknown): {rel: string; bytes: number; sha256: string} {
  const text = JSON.stringify(value);
  const buf = Buffer.from(text, 'utf8');
  const file = path.join(root, rel);
  fs.mkdirSync(path.dirname(file), {recursive: true});
  fs.writeFileSync(file, buf);
  return {rel, bytes: buf.length, sha256: sha256(buf)};
}

// Object.keys(planes) 即机型 id 的规范顺序;与 G1 夹具 signatures.json 同源。
const ids = Object.keys(planes) as (keyof typeof planes)[];
const records: {
  id: string;
  name: string;
  stepCount: number;
  programSignature: string;
  stepsFile: string;
  fixtureSha256: string;
}[] = [];

for (const id of ids) {
  const plane = planes[id];
  const stepsFile = `${id}.steps.json`;
  const out = writeJson(`data/planes/${stepsFile}`, plane.steps);
  records.push({
    id,
    name: plane.name,
    stepCount: plane.steps.length,
    programSignature: programSignature(plane.steps as any),
    stepsFile,
    fixtureSha256: out.sha256,
  });
}

writeJson('data/planes/index.json', {
  version: 1,
  source: 'src/fold/planes/*.ts',
  planeIds: ids,
  planes: records,
});

// zh 字典为 en 键的 identity 映射(en 为 enUi/enMain/enData 的合并),逐字导出源码对象。
const zhOut = writeJson('data/i18n/zh.json', zh);
const enOut = writeJson('data/i18n/en.json', en);

console.log(`export-planes: OK (${ids.length} planes, ${records.reduce((n, p) => n + p.stepCount, 0)} steps, ` +
  `i18n zh/en ${Object.keys(zh).length}/${Object.keys(en).length} keys)`);
console.log(`  data/planes/index.json sha256=${sha256(fs.readFileSync(path.join(root, 'data/planes/index.json')))}`);
console.log(`  data/i18n/zh.json ${zhOut.bytes}B sha256=${zhOut.sha256}`);
console.log(`  data/i18n/en.json ${enOut.bytes}B sha256=${enOut.sha256}`);
