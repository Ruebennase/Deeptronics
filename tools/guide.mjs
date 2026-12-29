// The pictures of the guide (docs/guide): node tools/guide.mjs URL FOLDER [name|name …]
// Start Deeptronics for it with copies of circuits/ and parts/, as for uitest.mjs.
import { writeFileSync } from 'node:fs';
import { open, ev, sleep, settled, waitFor, cdp, mouse, center, key, errors } from './chrome.mjs';
const [, , url, dir, only] = process.argv;

const W = 1280, H = 800;
await cdp('Emulation.setDeviceMetricsOverride', { width: W, height: H, deviceScaleFactor: 1.5, mobile: false });
await open(url);

// ids: parts by id, label or type → their ids.
const ids = async names => ev(`${JSON.stringify(names)}.map(x => (graph.nodes.find(n => n.id === x) || graph.nodes.find(n => n.label === x) || graph.nodes.find(n => n.type === x) || (() => { throw new Error('no ' + x); })()).id)`);
const id = async name => (await ids([name]))[0];
const load = async (name, speed) => {
  await ev(`patchName = ''; send({ op: 'load', name: '${name}' })`);
  await waitFor(`patchName === '${name}'`, 'loaded ' + name, 15000); await sleep(300); await settled(20000);
  if (speed) await ev(`send({ op: 'sim', name: 'speed', num: ${speed} })`);
  await fit();
};
const fit = async () => { await ev('fitView()'); await sleep(700); };
const set = async (name, param, v) => ev(`setParam('${await id(name)}', '${param}', ${v})`);
const run = async s => { const t = await ev('simNow.t'); await waitFor(`simNow.t >= ${t + s}`, `${s} s more`, 280000); };
const rect = list => ev(`(() => { const r = ${JSON.stringify(list)}.map(i => nodeEl(i).getBoundingClientRect()); const x = Math.min(...r.map(q => q.left)), y = Math.min(...r.map(q => q.top)); return { x, y, width: Math.max(...r.map(q => q.right)) - x, height: Math.max(...r.map(q => q.bottom)) - y }; })()`);
// near: these parts fill the window.
const near = async (...names) => {
  const list = await ids(names);
  for (let i = 0; i < 2; i++) { const r = await rect(list); await ev(`glideTo(new DOMRect(${r.x}, ${r.y}, ${r.width}, ${r.height}))`); await sleep(500); }
  await sleep(500);
};
// clean: no selection, no tooltip.
const clean = async () => { await ev(`select(null); hideTip()`); await mouse('mouseMoved', 3, H - 60, { buttons: 0 }); await sleep(250); };
const snap = async (name, clip) => {
  const r = await cdp('Page.captureScreenshot', { format: 'webp', quality: 88, ...(clip ? { clip: { ...clip, scale: 1 } } : {}) });
  writeFileSync(`${dir}/${name}.webp`, Buffer.from(r.result.data, 'base64'));
};
const within = (r, p = 16) => { const x = Math.max(0, r.x - p), y = Math.max(37, r.y - p); return { x, y, width: Math.min(W, r.x + r.width + p) - x, height: Math.min(H - 38, r.y + r.height + p) - y }; };
const around = async (names, p) => within(await rect(await ids(names)), p);
const hover = async sel => { const c = await center(sel); await mouse('mouseMoved', c.x - 3, c.y, { buttons: 0 }); await mouse('mouseMoved', c.x, c.y, { buttons: 0 }); await sleep(1100); };
// all: the circuit from edge to edge.
const all = async () => around(await ev(`graph.nodes.filter(n => !n.parent && nodeEl(n.id)).map(n => n.id)`), 14);
const picture = async name => { await clean(); await snap(name, await all()); };
const canvas = async name => { await clean(); await snap(name, whole); };
const part = async (name, what) => { await near(what); await clean(); await sleep(900); await snap(name, await around([what])); };
const inside = async (name, what) => { await ev(`zoomToCard('${await id(what)}')`); await sleep(3000); await canvas(name); };
const whole = { x: 0, y: 37, width: W, height: H - 75 }; // the canvas

const pictures = {
  async window() { await load('default'); await set('switch', 'closed', 1); await sleep(900); await clean(); await snap('window'); },
  async finder() {
    await load('default'); 
    for (const n of [1, 2]) { await mouse('mousePressed', 620, 150, { clickCount: n }); await mouse('mouseReleased', 620, 150, { clickCount: n }); }
    await cdp('Input.insertText', { text: 'tr' }); await sleep(300);
    const r = await ev(`(() => { const r = finder.getBoundingClientRect(); return { x: r.left, y: r.top, width: r.width, height: r.height }; })()`);
    await snap('finder', within({ ...r, height: r.height + 60 }, 40)); await key('Escape', 'Escape');
  },
  async first() {
    await ev(`send({ op: 'clear' })`); await waitFor('!graph.nodes.length', 'an empty canvas');
    for (const [t, x] of [['battery', 0], ['resistor', 260], ['led', 520]]) { await ev(`send({ op: 'add', type: '${t}', x: ${x}, y: 0 })`); await waitFor(`graph.nodes.some(n => n.type === '${t}')`, t); await settled(); }
    await fit(); await ev(`glideTo(canvas.getBoundingClientRect(), 1)`); await picture('first-1-parts');
    const [b, r, l] = await ids(['battery', 'resistor', 'led']);
    for (const [f, o, t, i] of [[b, '+', r, 'a'], [r, 'b', l, 'a']]) await ev(`send({ op: 'connect', wire: { from: '${f}', out: '${o}', to: '${t}', in: '${i}' } })`);
    await ev(`send({ op: 'connect', wire: { from: '${l}', out: 'k', to: '${b}', in: '-' } })`);
    await sleep(1200); await settled(); await set('battery', 'volts', 9); await set('resistor', 'ohms', 470); await fit(); await sleep(900); await clean(); await snap('first-2-wired', await around(['battery', 'resistor', 'led'], 70));
  },
  async legend() {
    await load('default'); await set('switch', 'closed', 1); await ev('showLegend(true)'); await sleep(900);
    const r = await ev(`(() => { const r = $('#legend').getBoundingClientRect(); return { x: r.left, y: r.top, width: r.width, height: r.height }; })()`);
    await snap('legend', within(r, 0)); await ev('showLegend(false)');
  },
  async resistor() { await load('default'); await set('switch', 'closed', 1); await near('resistor', 'led'); await sleep(500); await canvas('resistor'); },
  async tooltip() {
    await load('default'); await set('switch', 'closed', 1); await near('switch', 'resistor', 'led'); await ev(`view.y -= 150; applyView()`); await clean();
    await hover(`.node[data-id="${await id('led')}"] .title`); await ev(`tipState.shift = true; renderTip()`); await sleep(200);
    await snap('tooltip', whole); await ev(`tipState.shift = false; hideTip()`);
  },
  async check() {
    await load('default'); await set('switch', 'closed', 1); await set('resistor', 'ohms', 47); await sleep(700);
    await ev(`$('#checkBtn').click()`); await sleep(900); await canvas('check');
  },
  async capacitor() { await load('a2_capacitor'); await set('fill / empty', 'to', 0); await sleep(3800); await set('fill / empty', 'to', 1); await sleep(2300); await set('fill / empty', 'to', 0); await sleep(1500); await picture('capacitor'); },
  async amplifier() { await load('a5_amplifier'); await sleep(1500); await picture('amplifier'); },
  async scope() { await load('a5_amplifier'); await part('scope', 'scope'); },
  async lissajous() { await load('a9_two_waves_one_picture'); await sleep(1500); await part('lissajous', 'xyscope'); },
  async chaos() { await load('c1_chaos'); await sleep(9000); await part('chaos', 'xyscope'); },
  async scrolls() { await load('c2_three_scrolls'); await sleep(24000); await part('scrolls', 'xyscope'); },
  async inside() {
    await load('b4_dice'); await near('counter'); await canvas('inside-1-counter');
    let was = await id('counter'), n = 2;
    for (const [from, next] of [['counter', 'dff'], ['dff', 'nand'], ['nand', null]]) {
      await ev(`send({ op: 'lookinside', node: '${was}' })`);
      await waitFor(`graph.nodes.some(n => n.closed?.type === '${from}')`, from + ' opened'); await sleep(3000); await settled();
      const g = await ev(`graph.nodes.find(n => n.closed?.type === '${from}').id`);
      await inside(`inside-${n++}-${from === 'counter' ? 'flipflops' : from === 'dff' ? 'gates' : 'transistors'}`, g);
      if (next) was = await ev(`graph.nodes.find(n => n.parent === '${g}' && n.type === '${next}').id`);
    }
  },
  async watch() { await load('d2_quartz_watch'); await sleep(2500); await picture('watch'); await inside('watch-driver', 'motor driver'); },
  async alu() {
    await load('e2_alu_from_gates'); await sleep(800); await picture('alu');
    await ev(`zoomToCard('${await id('ALU from gates')}')`); await sleep(1500); await inside('alu-slice', 'bit 0');
  },
  async processor() { await load('e3_processor_from_parts'); await sleep(2500); await picture('processor'); },
  async computer() {
    await load('e5_computer_6502_video'); await sleep(4000); await near('video');
    const c = await ev(`(() => { const r = nodeEl('${await id('video')}').getBoundingClientRect(); return { x: r.left + r.width / 2, y: r.top + r.height / 2 }; })()`);
    await mouse('mousePressed', c.x, c.y); await mouse('mouseReleased', c.x, c.y);
    for (const [k, ms] of [['ArrowRight', 700], ['ArrowDown', 500], ['ArrowLeft', 900], ['ArrowUp', 800], ['ArrowRight', 400], ['ArrowDown', 1000]]) {
      await cdp('Input.dispatchKeyEvent', { type: 'keyDown', key: k, code: k }); await sleep(ms); await cdp('Input.dispatchKeyEvent', { type: 'keyUp', key: k, code: k });
    }
    await sleep(300); await snap('computer-screen', await around(['video']));
  },
  async chips() { await load('e7_picture_from_chips'); await sleep(9000); await part('chips-screen', 'tv'); },
  async radio() { await load('a8_radio'); await sleep(5000); await picture('radio'); },
  async spring() { await load('f1_analog_computer_spring'); await sleep(4000); await picture('spring'); },
  async lorenz() { await load('f2_analog_computer_lorenz'); await sleep(9000); await part('lorenz', 'xyscope'); },
  async hourglass() { await load('f3_hourglass_attractor'); await sleep(15000); await part('hourglass', 'xyscope'); },
  async synth() { await load('g1_synthesizer'); await sleep(2500); await picture('synthesizer'); },
  async tutor() {
    await load('default'); await set('switch', 'closed', 1); await ev(`aiTogglePanel(true); aiKeysShow(false)`); await fit(); await ev(`select({ kind: 'node', id: '${await id('resistor')}' })`); await sleep(900);
    await snap('tutor'); await ev('aiTogglePanel(false)');
  },
  async mandelbrot() { await load('f4_analog_mandelbrot_set'); await near('video'); await run(14); await part('mandelbrot', 'video'); },
};
let failed = 0;
for (const [name, f] of Object.entries(pictures)) {
  if (only && !only.split('|').includes(name)) continue;
  const t = Date.now();
  try { await f(); console.log('ok  ', name, Date.now() - t, 'ms'); } catch (err) { failed++; console.log('FAIL', name, String(err.message || err).split('\n')[0].slice(0, 300)); }
}
for (const e of errors.slice(0, 5)) console.log('ERROR', e);
process.exit(failed ? 1 : 0);
