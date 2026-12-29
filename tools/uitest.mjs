// Browser test: uses Deeptronics as a person does (mouse and keyboard in
// headless Chrome) and checks what the engine makes of it.
//
//   node tools/fakeai.mjs 8798 &
//   OPENAI_API_KEY=test DEEPTRONICS_OPENAI_BASE_URL=http://localhost:8798 DEEPTRONICS_ANTHROPIC_BASE_URL=http://localhost:8798 \
//     go run ./cmd/deeptronics -noaudio -addr localhost:8799 -patches /tmp/dt-c -parts /tmp/dt-p
//   node tools/uitest.mjs http://localhost:8799 [folder for pictures]
//
// (/tmp/dt-c: a copy of circuits/; the test writes into it.)
import { sleep, ev, waitFor, mouse, settled, center, look, drag, key, errors, open, shot, cdp } from './chrome.mjs';
const [, , url, pics] = process.argv;
let failed = 0;
const only = process.env.ONLY;
const step = async (name, f) => {
  if (only && !only.split('|').some(o => name.includes(o))) return;
  const t = Date.now();
  try { await f(); console.log('ok  ', name, Date.now() - t, 'ms'); }
  catch (err) { failed++; console.log('FAIL', name, '\n    ', (t => t.length > 500 ? t.slice(0, 150) + ' … ' + t.slice(-330) : t)(String(err.message || err).replace(/\s+/g, ' '))); if (pics) await shot(`${pics}/fail-${failed}.png`);
    if (process.env.STATE) console.log(await ev(`JSON.stringify([graph.nodes.map(n => [n.id, n.type, n.x | 0, n.y | 0]).slice(0, 8), [...built], nodesEl.children.length, nodesEl.innerText.slice(0, 200), view, base, layingOut, __layoutMs.slice(-3)])`)); }
};
const eq = (a, b, what) => { if (JSON.stringify(a) !== JSON.stringify(b)) throw new Error(`${what}: ${JSON.stringify(a)}, want ${JSON.stringify(b)}`); };
const type = text => cdp('Input.insertText', { text });
const node = id => `.node[data-id="${id}"]`;
const pin = (id, dir, p) => `${node(id)} .port.${dir}[data-port="${p}"] .dot`;
const byType = t => ev(`graph.nodes.filter(n => n.type === '${t}').map(n => n.id)`);
const click = async sel => { const c = await center(sel); await mouse('mouseMoved', c.x, c.y, { buttons: 0 }); await mouse('mousePressed', c.x, c.y); await mouse('mouseReleased', c.x, c.y); };
// answer types into the page's own question (null: only the button) and presses its button.
const answer = async (text, button = '.primary') => {
  await waitFor(`document.querySelector('.ask[open]')`, 'the question');
  const said = await ev(`document.querySelector('.ask p').innerText`);
  if (text !== null) { await ev(`document.querySelector('.ask input').select()`); await type(text); }
  await ev(`document.querySelector('.ask').old = true`);
  if (button) await click('.ask ' + button); else for (const t of ['keyDown', 'keyUp']) await cdp('Input.dispatchKeyEvent', { type: t, key: 'Enter', code: 'Enter', windowsVirtualKeyCode: 13, ...(t === 'keyDown' ? { text: '\r' } : {}) }); // (a form wants the character)
  await waitFor(`!document.querySelector('.ask')?.old`, 'the question goes');
  return said;
};
const dbl = async (x, y) => { for (const n of [1, 2]) { await mouse('mousePressed', x, y, { clickCount: n }); await mouse('mouseReleased', x, y, { clickCount: n }); } };
const add = async (what, t, x, y) => { // through the finder
  const had = await byType(t);
  await dbl(x, y);
  await waitFor(`!finder.hidden`, 'the finder');
  await type(what); await sleep(60); await key('Enter', 'Enter');
  await waitFor(`graph.nodes.filter(n => n.type === '${t}').length === ${had.length + 1}`, `a ${t} from "${what}"`);
  await settled();
  return (await byType(t)).find(id => !had.includes(id));
};
const wire = async (a, b) => {
  const n = await ev('graph.wires.length');
  const from = await center(a), to = await center(b), again = await center(a);
  await drag(again, to.x === undefined ? from : await center(b));
  await waitFor(`graph.wires.length > ${n}`, `a wire ${a} to ${b}`);
  await settled();
};
const load = async name => {
  await ev(`patchName = ''; send({ op: 'load', name: '${name}' })`);
  await waitFor(`patchName === '${name}'`, 'loaded ' + name); await sleep(200); await settled(15000); await ev('fitView()'); await sleep(200);
};

await open(url);
let bat, r, led;
await step('build a circuit by hand', async () => {
  await ev(`send({ op: 'clear' })`); await waitFor('graph.nodes.length === 0', 'an empty canvas'); await sleep(200);
  bat = await add('battery', 'battery', 300, 300);
  r = await add('resistor', 'resistor', 650, 300);
  led = await add('led', 'led', 1000, 300);
  await wire(pin(bat, 'out', '+'), pin(r, 'in', 'a'));
  await wire(pin(r, 'out', 'b'), pin(led, 'in', 'a'));
});
await step('two pins on the same side join', async () => {
  await wire(pin(led, 'out', 'k'), pin(bat, 'in', '-'));
  const sw = await add('switch', 'switch', 700, 600);
  await wire(pin(sw, 'in', 'a'), pin(r, 'in', 'a')); // both on the left
  eq(await ev(`graph.wires.some(w => w.from === '${bat}' && w.to === '${sw}')`), true, 'joined at the battery, which needs no junction');
  const s2 = await add('switch', 'switch', 700, 150);
  await wire(pin(s2, 'in', 'a'), pin(sw, 'in', 'a'));
  const s3 = await add('switch', 'switch', 300, 650), s4 = await add('switch', 'switch', 600, 650);
  await wire(pin(s3, 'in', 'a'), pin(s4, 'in', 'a')); // two free ones
  eq((await byType('junction')).length, 1, 'junctions');
  for (const s of [s2, s3, s4]) await ev(`send({ op: 'remove', node: '${s}' })`);
  await click(node(sw) + ' .title'); await key('Delete', 'Delete');
  await waitFor(`!nodeById('${sw}')`, 'the switch gone');
});
await step('a junction is one dot; alone it stands out and goes with Tidy up', async () => {
  for (const id of await byType('junction')) await ev(`send({ op: 'remove', node: '${id}' })`); // (left by the step before)
  await waitFor(`!graph.nodes.some(n => n.type === 'junction')`, 'none'); await settled();
  const had = [];
  // (below the others, in view: what is far outside isn't drawn)
  await ev(`(() => { const l = nodeById('${led}'); send({ op: 'add', type: 'junction', x: l.x, y: l.y + 250 }); fitView(); })()`);
  await sleep(200); await ev('fitView()');
  await waitFor(`graph.nodes.filter(n => n.type === 'junction').length === ${had.length + 1}`, 'a junction');
  const j = (await byType('junction')).find(id => !had.includes(id));
  await waitFor(`document.querySelector('${pin(j, 'out', 'b')}')`, 'it is drawn'); await settled();
  const at = d => ev(`(() => { const r = document.querySelector('${pin(j, 'DIR', 'PIN')}'.replace('DIR', '${d}').replace('PIN', '${d === 'in' ? 'a' : 'b'}')).getBoundingClientRect(); return [Math.round(r.x + r.width / 2), Math.round(r.y + r.height / 2)]; })()`);
  eq(await at('in'), await at('out'), 'both pins in one place');
  eq(await ev(`nodeEl('${j}').classList.contains('lone')`), true, 'it stands out');
  const n = await ev('graph.nodes.length');
  await ev(`document.activeElement.blur()`); await key(' ', 'Space'); await settled();
  await waitFor(`!nodeById('${j}') && graph.nodes.length === ${n - 1}`, 'gone after Space');
  await sleep(200); await ev('undoRedo(false)');
  await waitFor(`!!nodeById('${j}')`, 'back with undo');
  await settled(); await ev(`send({ op: 'remove', node: '${j}' })`); await waitFor(`!nodeById('${j}')`, 'removed');
});
await step('live values: the LED takes its current', async () => {
  await waitFor(`(() => { const t = nodeEl('${r}').innerText; return /mA/.test(t); })()`, 'mA under the resistor');
});
await step('type a value as 4k7, scrub it, and refuse nonsense', async () => {
  const v = `${node(r)} input.val`;
  const put = async t => { await click(v); await ev(`document.activeElement.select()`); await type(t); await key('Enter', 'Enter'); await sleep(120); };
  const ohms = () => ev(`nodeById('${r}').inputs.find(p => p.name === 'ohms').value`);
  await put('4k7'); eq(Math.round(await ohms()), 4700, 'ohms');
  await put('rubbish'); eq(Math.round(await ohms()), 4700, 'ohms after nonsense');
  const c = await center(v); await drag(c, { x: c.x, y: c.y - 60 }); await sleep(150);
  const up = await ohms(); if (!(up > 20000 && up < 100000)) throw new Error('dragged up a decade: ' + up);
});
await step('the colour rings follow the value, and can be off', async () => {
  const say = v => ev(`(() => { const r = ringsOf(${v}); return r && r.rings.map(c => c[0]).join(' ') + (r.exact ? '' : ' ~'); })()`);
  for (const [v, want] of [[4700, 'yellow violet red gold'], [330, 'orange orange brown gold'], [10, 'brown black black gold'], [1e6, 'brown black green gold'], [2.2, 'red red gold gold'], [0.47, 'yellow violet silver gold'],
    [0.1, 'brown black silver gold'], [1e9, 'brown black grey gold'], [4990, 'yellow white white brown brown'], [0.123, 'brown red orange pink brown'], [1234, 'brown red orange brown brown ~'], [999.9, 'brown black red gold ~']]) eq(await say(v), want, v + ' Ω');
  const drawn = () => ev(`nodeEl('${r}').querySelectorAll('.rings rect').length + ' ' + nodeEl('${r}').querySelector('.sym-resistor').dataset.tip`);
  const set = async t => { await click(`${node(r)} input.val`); await ev(`document.activeElement.select()`); await type(t); await key('Enter', 'Enter'); }, was = await ev(`val(nodeById('${r}'), 'ohms')`);
  await set('4k7'); await waitFor(`/yellow 4 · violet 7 · red × 100 · gold ± 5 % → 47 × 100 = 4.7 kΩ/.test(nodeEl('${r}').querySelector('.sym-resistor').dataset.tip)`, 'the rings of 4.7 kΩ');
  const size = await ev(`nodeEl('${r}').offsetWidth + 'x' + nodeEl('${r}').offsetHeight`);
  await click('#ringsBtn'); eq(await drawn(), '0 undefined', 'rings when off');
  eq(await ev(`nodeEl('${r}').offsetWidth + 'x' + nodeEl('${r}').offsetHeight`), size, 'size of the card');
  await click('#ringsBtn'); eq((await drawn())[0], '4', 'rings when on again');
  await set(String(was)); await sleep(150);
});
await step('undo and redo', async () => {
  const n = await ev('graph.nodes.length');
  await ev(`document.activeElement.blur()`);
  await click('#undoBtn'); await sleep(200); await click('#undoBtn'); await sleep(200);
  const v = await ev(`nodeById('${r}').inputs.find(p => p.name === 'ohms').value`);
  if (Math.round(v) === 47000) throw new Error('nothing undone');
  await click('#redoBtn'); await click('#redoBtn'); await sleep(200);
  eq(await ev('graph.nodes.length'), n, 'parts after redo');
});
await step('Check finds the LED the wrong way round', async () => {
  await load('default');
  await click('#checkBtn'); await waitFor(`!!$('#faults')`, 'the list');
  eq(/Nothing wrong/.test(await ev(`$('#faults').innerText`)), true, 'default circuit is fine');
  const l = (await byType('led'))[0], w = await ev(`graph.wires.filter(w => w.from === '${l}' || w.to === '${l}')`);
  if (!w.length) throw new Error('no wires at the LED');
  await ev(`send({ op: 'remove', node: '${l}' })`); await sleep(200); await settled();
  await click('#checkBtn'); await waitFor(`$('#faults') && !/Nothing/.test($('#faults').innerText)`, 'faults found');
  await ev(`$('#faults').remove()`);
});
await step('click the switch: the LED lights', async () => {
  await load('default');
  const s = (await byType('switch'))[0], l = (await byType('led'))[0];
  const c = await ev(`(() => { const r = nodeEl('${s}').getBoundingClientRect(); return { x: r.left + r.width / 2, y: r.top + r.height * 0.7 }; })()`);
  await mouse('mouseMoved', c.x, c.y, { buttons: 0 }); await mouse('mousePressed', c.x, c.y); await mouse('mouseReleased', c.x, c.y);
  await waitFor(`/1[45]\\.\\d* mA/.test(nodeEl('${l}').innerText)`, '15 mA in the LED');
  if (pics) await shot(`${pics}/lit.png`);
});
await step('point at a wire: its volts', async () => {
  const p = await ev(`(() => { const p = [...document.querySelectorAll('#wires path')].map(p => [p, p.getTotalLength()]).sort((a, b) => b[1] - a[1])[0][0], q = p.getPointAtLength(p.getTotalLength() / 2), m = p.getScreenCTM(); return { x: q.x * m.a + m.e, y: q.y * m.d + m.f }; })()`);
  await mouse('mouseMoved', p.x + 1, p.y, { buttons: 0 }); await mouse('mouseMoved', p.x, p.y, { buttons: 0 }); await sleep(150);
  eq(await ev(`!!document.querySelector('#probe') && !document.querySelector('#probe').hidden && / m?V/.test(document.querySelector('#probe').innerText)`), true, 'a readout');
});
await step('the legend of the wires', async () => {
  await ev(`if (legend) showLegend(false)`);
  await click('#legendBtn'); await waitFor(`!!$('#legend')`, 'the legend');
  eq(await ev(`$('#legend').querySelectorAll('.row').length`), await ev('LEGEND.length'), 'rows');
  eq(await ev(`$('#legend .volts span:last-child').textContent === '+' + eng(vref, 'V', 2)`), true, 'the volts of now');
  const c = await center('#legend'), at = await ev(`[graph.nodes.length, ...world.style.transform.match(/-?[\\d.]+/g).map(x => (+x).toFixed(2))].join(' ')`); // (center may pan)
  await dbl(c.x, c.y); await sleep(150);
  eq(await ev(`[graph.nodes.length, ...world.style.transform.match(/-?[\\d.]+/g).map(x => (+x).toFixed(2))].join(' ')`), at, 'the canvas below stays put');
  eq(await ev('finder.hidden'), true, 'no finder');
  if (pics) await shot(`${pics}/legend.png`);
  await click('#legend .fhead button'); eq(await ev(`!!$('#legend')`), false, 'closed');
});
await step('pause, step, speed', async () => {
  await load('d1_counter_00_to_99');
  await ev(`document.activeElement.blur()`); await key('p', 'KeyP'); await sleep(250);
  const t0 = await ev(`$('#simTime').textContent`); await sleep(250);
  eq(await ev(`$('#simTime').textContent`), t0, 'time while paused');
  await key('.', 'Period'); await key('.', 'Period'); await key('.', 'Period'); await sleep(250);
  if (await ev(`$('#simTime').textContent`) === t0) throw new Error('step did nothing');
  await key('p', 'KeyP'); await sleep(300);
  if (await ev(`$('#playBtn').innerText`).then(t => /Run/.test(t))) throw new Error('still paused');
});
await step('group, name it, dive in, come out, ungroup', async () => {
  await load('default');
  const l = (await byType('led'))[0], x = (await byType('resistor'))[0];
  await ev(`send({ op: 'group', nodes: ['${l}', '${x}'] })`);
  await waitFor(`graph.nodes.some(n => n.type === 'cluster')`, 'a group'); await settled();
  const g = (await byType('cluster'))[0];
  const s = (await byType('switch'))[0]; await ev(`setParam('${s}', 'closed', 1)`); await sleep(300);
  eq(await ev(`[implicitPorts.get('${g}').in.length, implicitPorts.get('${g}').out.length].join()`), '1,2', 'its pins');
  const c = await center(node(g) + ' .title');
  if (pics) await shot(`${pics}/group.png`);
  await dbl(c.x, c.y + 60); await sleep(900); await settled();
  if (pics) await shot(`${pics}/inside.png`);
  await waitFor(`/mA/.test(nodeEl('${l}')?.innerText || '')`, 'live values inside');
  await ev(`send({ op: 'ungroup', node: '${g}' })`); await waitFor(`!nodeById('${g}')`, 'ungrouped');
});
await step('look inside a counter, a flip-flop, a gate; close again', async () => {
  await load('b4_dice');
  const menu = async (id, what) => {
    await ev(`openCardMenu('${id}', nodeEl('${id}').getBoundingClientRect())`); await sleep(100);
    const c = await ev(`(() => { const r = [...document.querySelectorAll('#cmenu .cmitem')].find(x => x.innerText.trim() === '${what}')?.getBoundingClientRect(); return r && { x: r.left + 20, y: r.top + r.height / 2 }; })()`);
    if (!c) throw new Error('no "' + what + '" in the menu');
    await mouse('mouseMoved', c.x, c.y, { buttons: 0 }); await mouse('mousePressed', c.x, c.y); await mouse('mouseReleased', c.x, c.y);
  };
  const wires = await ev('graph.wires.length');
  let was = (await byType('counter'))[0], top;
  for (const [from, next] of [['counter', 'dff'], ['dff', 'nand'], ['nand', 'nmos']]) {
    await menu(was, 'Look inside');
    await waitFor(`graph.nodes.some(n => n.closed?.type === '${from}')`, from + ' opened');
    const g = await ev(`graph.nodes.find(n => n.closed?.type === '${from}').id`); top ||= g;
    await sleep(1200); await settled();
    if (pics) await shot(`${pics}/inside-${from}.png`);
    was = await ev(`graph.nodes.find(n => n.parent === '${g}' && n.type === '${next}')?.id`);
    if (!was) throw new Error('no ' + next + ' in the ' + from);
    const wide = `(nodeEl('${was}')?.getBoundingClientRect().width || 0)`;
    await waitFor(wide + ' > 20', 'the view inside', 6000).catch(() => {}); await sleep(400); await settled();
    const r = await ev(wide);
    if (!(r > 20)) throw new Error(`the ${next} is ${r} px wide: the view did not go in`);
  }
  await ev('fitView()'); await sleep(500); await settled();
  await menu(top, 'Close again');
  await waitFor(`graph.nodes.some(n => n.type === 'counter') && !graph.nodes.some(n => n.closed)`, 'closed');
  eq(await ev('graph.wires.length'), wires, 'wires after closing');
  await ev(`document.activeElement.blur()`); await click('#undoBtn');
  await waitFor(`graph.nodes.some(n => n.closed?.type === 'nand')`, 'opened again by undo');
});
await step('the watch runs on its real quartz, which opens into coil and capacitors', async () => {
  await load('d2_quartz_watch');
  const id = l => `graph.nodes.find(n => n.label === '${l}').id`;
  await ev(`setParam(${id('real quartz')}, 'closed', 1)`);
  await ev(`send({ op: 'lookinside', node: ${id('quartz')} })`);
  await waitFor(`['mass', 'stiffness', 'friction', 'the plates'].every(l => graph.nodes.some(n => n.label === l))`, 'the inside of the quartz');
  await waitFor(`/%|slow/.test($('#simSlow').innerText)`, 'the header says that it is slow', 8000);
  await ev(`send({ op: 'closeagain', node: graph.nodes.find(n => n.label === 'mass').parent })`);
  await waitFor(`graph.nodes.some(n => n.type === 'crystal')`, 'closed again');
});
await step('more, menus, bits', async () => {
  await load('b4_dice');
  const c = (await byType('counter'))[0];
  await click(`${node(c)} .more`); await sleep(150); await settled();
  eq(await ev(`/less/.test(nodeEl('${c}').innerText)`), true, 'all values shown');
  const i = await ev(`graph.nodes.find(n => n.label === 'zero').id`);
  await ev(`(() => { const s = nodeEl('${i}').querySelector('select'); s.value = '4'; s.dispatchEvent(new Event('change')); })()`);
  await waitFor(`nodeEl('${i}').querySelector('.port.out').dataset.kind !== 'pin'`, 'a wider pin');
});
await step('type on the 6502, change its program', async () => {
  await load('e4_computer_6502');
  const t = (await byType('terminal'))[0], rom = (await byType('rom'))[0];
  await waitFor(`/97/.test(nodeEl('${t}').innerText)`, 'the primes', 8000);
  await click(`${node(t)} .term`); for (const k of 'HEY') { await key(k, 'Key' + k); await sleep(60); }
  await waitFor(`/>HEY/.test(nodeEl('${t}').innerText)`, 'the echo');
  await click(`${node(rom)} .progbtn`); await waitFor(`!!$('#progEdit')`, 'the editor');
  await ev(`(() => { const a = $('#progEdit textarea'); a.value = a.value.replace('HELLO!', 'SERVUS!'); })()`);
  await click('#progEdit .primary'); await sleep(100); await click('#restartBtn');
  await waitFor(`/SERVUS!/.test(nodeEl('${t}').innerText)`, 'the new greeting', 5000);
  await ev(`(() => { $('#progEdit textarea').value = 'LDA #1\\n FOO 3'; $('#progEdit .primary').click(); })()`);
  await waitFor(`/FOO/i.test($('#progEdit .progerr').textContent)`, 'the mistake is shown');
  if (pics) await shot(`${pics}/editor.png`);
  await ev(`progEd?.remove(); progEd = null`);
});
await step('play on the 6502 with video RAM', async () => {
  await load('e5_computer_6502_video');
  const v = (await byType('video'))[0], pad = (await byType('gamepad'))[0];
  // where a colour (red, green, blue) is on the screen
  const find = (r, g, b) => ev(`(() => { const c = nodeEl('${v}').querySelector('canvas'), d = c.getContext('2d').getImageData(0, 0, c.width, c.height).data, at = [];
    for (let i = 0; i < d.length; i += 4) if (d[i] === ${r} && d[i + 1] === ${g} && d[i + 2] === ${b}) at.push([i / 4 % c.width, i / 4 / c.width | 0]); return at; })()`);
  await sleep(700);
  eq((await find(0, 0x88, 255)).length, 252, 'the frame');
  eq(await find(255, 255, 255), [[32, 50]], 'the pen');
  const ball = await find(0xee, 0xee, 0x77); await sleep(300);
  if (JSON.stringify(ball) === JSON.stringify(await find(0xee, 0xee, 0x77))) throw new Error('the ball stands still');
  await click(`${node(v)} canvas`);
  const hold = (type, k) => cdp('Input.dispatchKeyEvent', { type, key: k, code: k });
  await hold('keyDown', 'ArrowUp'); await hold('keyDown', 'ArrowRight'); await sleep(300);
  eq(await ev(`[...nodeEl('${pad}').querySelectorAll('.pad b.on')].map(b => +b.dataset.b)`), [2, 5], 'two keys held');
  await hold('keyUp', 'ArrowUp'); await sleep(200); await hold('keyUp', 'ArrowRight'); await sleep(200);
  const [x, y] = (await find(255, 255, 255))[0];
  if (x < 38 || y > 47 || x - 32 <= 50 - y) throw new Error(`the pen is at ${x}, ${y}`);
  eq(await ev(`nodeById('${pad}').inputs.find(p => p.name === 'value').value`), 0, 'all keys let go');
  await hold('keyDown', 'ArrowLeft'); await sleep(100); await ev(`document.activeElement.blur()`); await sleep(150);
  eq(await ev(`nodeById('${pad}').inputs.find(p => p.name === 'value').value`), 0, 'keys let go when the screen loses them'); await hold('keyUp', 'ArrowLeft');
  if (pics) await shot(`${pics}/video.png`);
});
await step('type on the home computer of 1977, and the picture from chips', async () => {
  await load('e6_home_computer_1977');
  const v = (await byType('picture'))[0], kb = (await byType('keyboard'))[0];
  const lines = `(nodeEl('${v}').querySelector('canvas'))`;
  // how many dots are of a colour
  const count = (r, g, b) => ev(`(() => { const c = ${lines}, d = c.getContext('2d').getImageData(0, 0, c.width, c.height).data; let n = 0;
    for (let i = 0; i < d.length; i += 4) if (d[i] === ${r} && d[i + 1] === ${g} && d[i + 2] === ${b}) n++; return n; })()`);
  await waitFor(`${lines}.width === 280`, 'the picture'); await sleep(2500);
  const before = await count(255, 255, 255); if (before < 600) throw new Error(`the greeting has ${before} dots`);
  await click(`${node(v)} canvas`);
  for (const [k, c] of [['?', 'Slash'], ['7', 'Digit7'], ['Enter', 'Enter']]) { await key(k, c); await sleep(120); }
  await sleep(500); if (await count(255, 255, 255) <= before) throw new Error('nothing typed');
  if (pics) await shot(`${pics}/e6.png`);
  const nodes = await ev('graph.nodes.length');
  await ev(`(() => { const t = new DataTransfer(); t.setData('text', 'gr:color=9\\r\\nfor i=0 to 39:plot i,i:next\\n'); document.activeElement.dispatchEvent(new ClipboardEvent('paste', { clipboardData: t, bubbles: true, cancelable: true })); })()`);
  await waitFor(`/PLOT|⏎/.test(nodeEl('${kb}').innerText) && !/to go/.test(nodeEl('${kb}').innerText)`, 'the paste is typed', 15000); await sleep(2500);
  eq(await count(0xf0, 0x73, 0x20), 40 * 28, 'forty orange blocks');
  eq(await ev('graph.nodes.length'), nodes, 'no cards pasted');
  if (pics) await shot(`${pics}/e6gr.png`);
  await load('e7_picture_from_chips');
  const tv = (await byType('tv'))[0];
  await waitFor(`(() => { const c = nodeEl('${tv}').querySelector('canvas'); if (c.width !== 376) return false; const d = c.getContext('2d').getImageData(0, 0, 376, 240).data; let n = 0; for (let i = 1; i < d.length; i += 4) if (d[i] > 200) n++; return n > 2000; })()`, 'the text on the television', 15000);
  if (pics) await shot(`${pics}/e7.png`);
});
await step('the tutor builds', async () => {
  await ev(`send({ op: 'clear' })`); await waitFor('graph.nodes.length === 0', 'an empty canvas');
  if (!await ev(`$('#ai').offsetWidth`)) await click('#aiBtn'); await sleep(200);
  await ev(`$('#aiText').value = 'an LED please'`); await ev(`$('#aiSend').click()`);
  await waitFor(`graph.nodes.length >= 4 && /Built it/.test($('#aiLog').innerText)`, 'the circuit', 6000);
  await settled(); await sleep(300); if (pics) await shot(`${pics}/tutor.png`);
  await waitFor(`/mA/.test(nodesEl.innerText)`, 'current flows');
  await click('#aiBtn');
});
await step('save and load', async () => {
  await ev(`send({ op: 'save', name: 'uitest' })`); await sleep(200); await load('d2_quartz_watch'); await load('uitest');
  eq((await byType('led')).length, 1, 'LEDs');
});
await step('the tutor knows the place, points and offers a circuit', async () => {
  await load('d2_quartz_watch');
  if (!await ev(`$('#ai').offsetWidth`)) await click('#aiBtn');
  const say = async (text, done, what) => { await ev(`$('#aiText').value = ${JSON.stringify(text)}`); await ev(`$('#aiSend').click()`); await waitFor(done, what, 6000); await waitFor('!ai.busy', 'the tutor is done', 6000); };
  const last = `[...document.querySelectorAll('.aimsg.assistant')].at(-1).innerText`;
  // a flip-flop two groups deep: from the top level it can't be seen
  const id = await ev(`graph.nodes.find(n => n.type === 'tff' && nodeById(n.parent)?.parent).id`), group = await ev(`nodeById('${id}').parent`);
  await say('point at ' + id, `pointed.has('${id}')`, 'it points');
  await waitFor(`nodeEl('${id}')?.classList.contains('pointed') && nodeEl('${id}').getBoundingClientRect().width >= 60`, 'the part in view, lit', 6000);
  await sleep(600); if (pics) await shot(`${pics}/tutor-points.png`);
  eq(await ev('groupInView()'), group, 'the group in view');
  await ev(`select({ kind: 'node', id: '${id}' })`); await sleep(400);
  const about = await ev(`$('#aiAbout').innerText`); if (!/^about: .+, in .+/.test(about)) throw new Error('the line says: ' + about);
  await say('echo', `/selected: ${id} /.test(${last})`, 'the selection is told');
  if (!await ev(`${last}.includes('zoomed into the group: ${group} ')`)) throw new Error('told: ' + await ev(last));
  // a wire
  await ev(`select({ kind: 'wire', wire: graph.wires[0] })`);
  await say('echo', `/selected wire: /.test(${last})`, 'the wire is told');
  // from deep inside to another place: out, and in again
  const top = await ev(`graph.nodes.find(n => !n.parent && n.type !== 'cluster' && n.type !== 'note').id`);
  await say('point at ' + top, `pointed.has('${top}')`, 'it points');
  await waitFor(`nodeEl('${top}')?.getBoundingClientRect().width >= 60`, 'the part at the top level in view', 6000);
  await say('offer a1_first_light', `document.querySelector('.aioffer')`, 'the button');
  eq(await ev('patchName'), 'd2_quartz_watch', 'still open');
  await ev(`document.querySelector('.aioffer').click()`); await answer(null); await waitFor(`patchName === 'a1_first_light'`, 'it opens');
  await settled();
  await say('echo', `/get_patch again/.test(${last})`, 'the change is told');
  await click('#aiBtn');
});
await step('the synthesizer keeps up, and can be played', async () => {
  await load('g1_synthesizer'); await sleep(1500);
  eq(await ev(`/%/.test($('#simSlow').innerText)`), false, 'slower than real time');
  await ev(`setParam(graph.nodes.find(n => n.label === 'you play').id, 'value', 1)`);
  await sleep(2500);
  const loud = () => ev(`wireNow.v[graph.wires.findIndex(w => w.from === graph.nodes.find(n => n.label === 'envelope').id && w.out === 'loudness')]`);
  const before = await loud();
  const keys = node((await byType('keyboard'))[0]) + ' [tabindex]';
  await waitFor(`document.querySelector('${keys}')`, 'the keyboard is drawn'); await click(keys);
  await key('g', 'KeyG');
  await waitFor(`wireNow.v[graph.wires.findIndex(w => w.from === graph.nodes.find(n => n.label === 'envelope').id && w.out === 'loudness')] > ${before} + 3`, 'a note is struck');
  if (pics) await shot(`${pics}/synth.png`);
});
await step('the X-Y scope draws, as a line and in dots', async () => {
  await load('c1_chaos');
  const x = (await byType('xyscope'))[0];
  // how many of 8 × 8 fields have a bright trace in them
  const lit = () => ev(`(() => { const c = nodeEl('${x}').querySelector('canvas'), W = c.width, d = c.getContext('2d').getImageData(0, 0, W, W).data, f = new Set();
    for (let i = 0; i < W * W; i++) if (d[4 * i + 1] > 140 && d[4 * i + 3] > 100) f.add((i % W * 8 / W | 0) + 8 * (i / W / W * 8 | 0)); return f.size; })()`);
  await ev(`send({ op: 'set', node: '${x}', param: 'glow', value: 0.05 })`);
  await sleep(2500); const n = await lit(); if (n < 12) throw new Error('a trace in only ' + n + ' of 64 fields');
  if (pics) await shot(`${pics}/chaos.png`);
  await ev(`send({ op: 'set', node: '${x}', param: 'draw', value: 1 })`); await sleep(400);
  const few = await lit(); if (few > n / 2) throw new Error('dots without a clock at Z: still ' + few + ' fields lit');
});
await step('the header fits, whatever the window and the texts', async () => {
  await load('a8_radio'); // (its loudspeaker brings the sound meter)
  for (const w of [1900, 1500, 1440, 1280, 1180]) {
    await cdp('Emulation.setDeviceMetricsOverride', { width: w, height: 800, deviceScaleFactor: 1, mobile: false });
    for (const name of ['', 'not saved yet']) {
      await ev(`$('#patchName').textContent = '${name}'`); await sleep(120);
      eq(await ev(`(() => { const r = [...header.querySelectorAll('button, select, input')].filter(e => e.offsetParent).map(e => e.getBoundingClientRect());
        return r.every((q, i) => q.right <= innerWidth && (!i || q.left >= r[i - 1].right - 1)); })()`), true, `${w} px, "${name}"`);
    }
  }
  await cdp('Emulation.setDeviceMetricsOverride', { width: 1440, height: 800, deviceScaleFactor: 1, mobile: false }); await sleep(120);
  for (const slow of ['', '83 %']) eq(await ev(`($('#simSlow').textContent = '${slow}', fitHeader(), $('.logo').offsetWidth > 0)`), true, `the logo stays, "${slow}"`);
  await cdp('Emulation.clearDeviceMetricsOverride');
});
await step('an API key: entered in the panel, checked, kept nowhere', async () => {
  if (await ev(`$('#ai').hidden`)) await click('#aiBtn');
  await click('#aiKeysBtn'); await waitFor(`!$('#aiKeys').hidden`, 'the keys');
  const enter = async k => { await click('[data-key=openai]'); await type(k); await key('Enter', 'Enter'); };
  await enter('sk-wrong-1'); await waitFor(`/doesn't accept/.test($('#aiKeySays').innerText)`, 'a wrong key is refused');
  eq(await ev(`$('[data-key=openai]').value`), '', 'the field is empty');
  await click('[data-key=anthropic]'); await type('sk-ant-browsertest-half');
  await ev(`aiLog.append(h('div', { class: 'aimsg user', id: 'stays' }, 'a question'))`);
  await enter('sk-browsertest-1'); await waitFor(`/works/.test($('#aiKeySays').innerText)`, 'a good key is taken');
  eq(await ev(`[$('[data-key=anthropic]').value, !!$('#stays')]`), ['sk-ant-browsertest-half', true], 'the other field and the chat stay');
  if (pics) await shot(`${pics}/keys.png`);
  await cdp('Page.reload'); await sleep(1500); await waitFor(`typeof ai !== 'undefined' && ai.keys?.list.find(k => k.id === 'openai').from === 'typed'`, 'known after a reload', 6000);
  eq(await ev(`[JSON.stringify({ ...localStorage }), JSON.stringify({ ...sessionStorage }), document.cookie, document.documentElement.outerHTML, JSON.stringify(ai), JSON.stringify(window.__msgs || [])].some(s => s.includes('browsertest') || s.includes('sk-wrong'))`), false, 'a key in the browser');
  await ev(`$('#aiKeys').hidden && $('#aiKeysBtn').click()`);
  await ev(`[...document.querySelectorAll('#aiKeys button')].find(b => b.innerText === 'Forget').click()`);
  await waitFor(`ai.keys.list.find(k => k.id === 'openai').from === 'env'`, 'forgotten');
  await click('#aiBtn');
});
await step('Claude: shows what it does and for how long, and says when it was cut off', async () => {
  if (await ev(`$('#ai').hidden`)) await click('#aiBtn');
  await ev(`$('#aiKeys').hidden && $('#aiKeysBtn').click()`); await waitFor(`!$('#aiKeys').hidden`, 'the keys');
  await click('[data-key=anthropic]'); await type('sk-ant-test'); await key('Enter', 'Enter');
  await waitFor(`aiProvider() === 'anthropic' && $('#aiModels').children.length === 4`, 'Claude and its models');
  await click('#aiKeysBtn');
  const model = await ev(`$('#aiModel').value`);
  await click('#aiModel'); eq(await ev(`[$('#aiModel').value, $('#aiModel').placeholder]`), ['', model], 'all models are offered');
  await click('#aiText'); eq(await ev(`$('#aiModel').value`), model, 'the model stays if none is chosen');
  await click('#aiModel'); await type('claude-haiku-5-5'); await click('#aiText'); eq(await ev(`localStorage.getItem('deeptronics.aiModel.anthropic')`), 'claude-haiku-5-5', 'another model');
  const before = await ev('graph.nodes.length');
  await type('something long'); await click('#aiSend');
  await waitFor(`/^thinking… · [34] s$/.test($('.aithinking')?.textContent)`, 'thinking, with the time', 6000);
  await waitFor(`/^preparing the circuit… \\d[\\d,]+ characters · \\d s$/.test($('.aithinking')?.textContent)`, 'what it prepares', 6000);
  if (pics) await shot(`${pics}/claude.png`);
  await waitFor(`!ai.busy && /cut off/.test([...document.querySelectorAll('.aimsg.error')].at(-1)?.innerText)`, 'the reason', 6000);
  eq(await ev(`[...document.querySelectorAll('.aiusage')].at(-1).innerText`), '1 step · 31,000 tokens read, 97 % of them cached · 200 written', 'what it took');
  eq(await ev(`/become long/.test([...document.querySelectorAll('.aimsg.info')].at(-1)?.innerText)`), true, 'the warning');
  if (pics) await shot(`${pics}/usage.png`);
  eq(await ev('graph.nodes.length'), before, 'nothing half built');
  await click('#aiText'); await type('go on'); await click('#aiSend');
  await waitFor(`!ai.busy && /Yes\\. Yes/.test([...document.querySelectorAll('.aimsg.assistant')].at(-1)?.innerText)`, 'it goes on', 9000);
  eq(await ev(`document.querySelectorAll('.aimsg.info').length`), 0, 'warned once');
  await ev(`$('#aiKeys').hidden && $('#aiKeysBtn').click()`);
  await ev(`[...document.querySelectorAll('#aiKeys button')].find(b => b.innerText === 'Forget').click()`);
  await waitFor(`aiProvider() === 'openai'`, 'back to the other'); await click('#aiBtn');
});
await step('save: any name a file can have, shown as it is; files dropped in appear', async () => {
  await load('default');
  // (A browser may answer its own dialogs with "cancelled", unseen: ours must not need them.)
  await ev(`window.prompt = () => null; window.confirm = () => false`);
  for (const name of ['analog Mandelbrot 2.0', 'Apfelmännchen', 'with_underline']) {
    await click('#saveBtn'); await answer(name, name === 'with_underline' ? '' : '.primary'); // (that one with Enter)
    await waitFor(`patchName === ${JSON.stringify(name)} && $('#patchList').selectedOptions[0].text === ${JSON.stringify(name)}`, name + ' in the list');
    eq(await ev(`$('#toast').innerText.includes(${JSON.stringify(name + '.json')})`), true, 'says where it is');
  }
  // A name that can't be: asked again. One that is there: replaced only if you say so.
  await click('#saveBtn'); await answer('a/b');
  eq(/Not saved/.test(await answer('default')), true, 'says why not');
  eq(/already/.test(await answer(null, 'button[type=button]')), true, 'asks before it replaces');
  await answer(null, 'button[type=button]');
  eq(await ev(`[patchName, !!document.querySelector('.ask')].join()`), 'with_underline,false', 'cancelled');
  // The keys of the canvas rest meanwhile: Backspace deletes no part.
  await ev(`select({ kind: 'node', id: graph.nodes[0].id })`); const parts = await ev('graph.nodes.length');
  await click('#loadBtn'); await waitFor(`document.querySelector('.ask[open]')`, 'the question'); await key('Backspace', 'Backspace'); await sleep(200);
  await answer(null, 'button[type=button]'); eq(await ev('graph.nodes.length'), parts, 'parts');
  // No answer, or a refusal, is said.
  await ev(`notSaved('the disk is full')`); eq(await answer(null), 'Not saved: the disk is full', 'the reason');
});
await step('no JavaScript errors', async () => { eq([...errors, ...await ev('window.__viewErrors || []')].slice(0, 3), [], 'errors'); });
console.log(failed ? failed + ' failed' : 'all passed');
process.exit(failed ? 1 : 0);
