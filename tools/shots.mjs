// Pictures of several saved circuits: node tools/shots.mjs URL DIR name name …
import { open, ev, shot, sleep, settled, waitFor, errors } from './chrome.mjs';
const [, , url, dir, ...names] = process.argv;
await open(url);
for (const n of names) {
  const t = Date.now();
  await ev(`patchName = ''; send({ op: 'load', name: ${JSON.stringify(n)} })`);
  await waitFor(`patchName === ${JSON.stringify(n)}`, 'loaded ' + n, 15000);
  await sleep(300); await settled(20000);
  await ev('fitView()'); await sleep(900);
  await shot(`${dir}/${n}.png`);
  console.log(n, Date.now() - t, 'ms', await ev(`JSON.stringify([graph.nodes.length, simNow?.ratio, (window.__viewErrors || []).slice(0, 3), window.__layoutMs?.at(-1)])`));
}
for (const e of errors.slice(0, 5)) console.log('ERROR', e);
process.exit(0);
