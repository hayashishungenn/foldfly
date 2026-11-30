const fs = require('fs');
const path = require('path');
const root = 'D:/foldfly/src';
const files = [];
function walk(d) {
  for (const e of fs.readdirSync(d, {withFileTypes: true})) {
    const p = path.join(d, e.name);
    if (e.isDirectory()) walk(p);
    else if (e.name.endsWith('.ts')) files.push(p.replace(/\\/g, '/'));
  }
}
walk(root);
const rel = f => path.posix.relative('D:/foldfly', f);
const graph = {};
for (const f of files) {
  const text = fs.readFileSync(f, 'utf8');
  const specs = [...text.matchAll(/(?:from\s+|import\s*\()\s*["']([^"']+)["']/g)].map(m => m[1]);
  graph[rel(f)] = specs.map(s => {
    if (!s.startsWith('.')) return null;
    let r = path.posix.normalize(path.posix.join(path.posix.dirname(rel(f)), s));
    if (!r.endsWith('.ts')) r += '.ts';
    return fs.existsSync(path.posix.join('D:/foldfly', r)) ? r : null;
  }).filter(Boolean);
}
const cycles = [];
const state = {};
function dfs(n, stack) {
  state[n] = 1;
  stack.push(n);
  for (const m of graph[n] || []) {
    if (state[m] === 1) { cycles.push(stack.slice(stack.indexOf(m)).concat(m)); continue; }
    if (!state[m]) dfs(m, stack);
  }
  stack.pop();
  state[n] = 2;
}
for (const f of Object.keys(graph)) if (!state[f]) dfs(f, []);
console.log('TS files:', Object.keys(graph).length, 'cycles:', cycles.length);
for (const c of cycles) console.log(c.join(' -> '));
for (const f of ['src/fold/freestyle.ts','src/paper/papers.ts','src/paper/instance.ts','src/fold/engine.ts','src/fold/flight-check.ts','src/aero/extract.ts','src/paper/trim.ts','src/aero/integrator.ts','src/paper/material.ts']) {
  console.log(f, '=>', (graph[f] || []).join(', '));
}
