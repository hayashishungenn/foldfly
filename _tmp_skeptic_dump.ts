import {writeFileSync} from 'node:fs';
import {replay} from './src/fold/engine';
import {papers} from './src/paper/papers';
import {planes} from './src/fold/planes';
import {extract} from './src/aero/extract';
const st = replay(papers[0], planes.suzanne.steps.length, planes.suzanne.steps);
const a = extract(st, 100);
writeFileSync('C:/Users/Hayas/AppData/Local/Temp/foldfly-skeptic/aero.json', JSON.stringify(a));
console.log('aero keys', Object.keys(a).length, 'ar', a.aspectRatio, 'mass', a.mass);
