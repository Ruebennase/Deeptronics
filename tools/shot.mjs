// A screenshot of the running app: node tools/shot.mjs URL FILE [JS to run first] [ms to wait]
import { open, ev, shot, sleep, settled, errors } from './chrome.mjs';
const [, , url, file, js, ms] = process.argv;
await open(url);
if (js) { const r = await ev(js); if (r !== undefined) console.log(JSON.stringify(r)); await sleep(300); await settled(); }
await sleep(+ms || 800);
await shot(file);
for (const e of errors) console.log('ERROR', e);
process.exit(0);
