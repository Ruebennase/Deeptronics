// How parts look: engineering units, the colours of voltage, the
// schematic symbols, and what each part shows and lets you do.
//
// Loaded before app.js; it uses app.js' helpers (h, send, nodeById …) only
// once the page runs.
'use strict';

// ------------------------------------------------- numbers with units

const PREFIX = { f: 1e-15, p: 1e-12, n: 1e-9, u: 1e-6, 'µ': 1e-6, 'μ': 1e-6, m: 1e-3, R: 1, k: 1e3, K: 1e3, M: 1e6, G: 1e9, T: 1e12 };
const STEPS = [['T', 1e12], ['G', 1e9], ['M', 1e6], ['k', 1e3], ['', 1], ['m', 1e-3], ['µ', 1e-6], ['n', 1e-9], ['p', 1e-12], ['f', 1e-15]];
const strip0 = s => s.includes('.') && !s.includes('e') ? s.replace(/\.?0+$/, '') : s;
// eng: 4700, 'Ω' → "4.7 kΩ". Units that take no prefix (hours, plain
// numbers) are written as they are.
function eng(v, unit = '', digits = 4) {
  if (v == null || !Number.isFinite(v)) return '–';
  if (unit === '' || unit === 'h') return strip0(v.toPrecision(Math.max(digits, 6))) + (unit && ' ' + unit);
  if (v === 0) return '0 ' + unit;
  const a = Math.abs(v), [p, f] = STEPS.find(s => a >= s[1] * 0.99995) || STEPS[STEPS.length - 1];
  return strip0((v / f).toPrecision(digits)) + ' ' + p + unit;
}
// live: for readings that change all the time: always 3 digits, tiny
// values are 0 (a solver's dust, not a measurement).
function live(v, unit, dust = 1e-6) {
  if (v == null || !Number.isFinite(v)) return '–';
  if (Math.abs(v) < dust) return '0 ' + unit;
  const a = Math.abs(v), [p, f] = STEPS.find(s => a >= s[1] * 0.9995) || STEPS[STEPS.length - 1];
  return (v / f).toPrecision(3) + ' ' + p + unit;
}
// parseEng reads what people write: 4700, 4.7k, 4k7, "100 nF", 1e-6,
// 2,2u. NaN if it isn't a number.
function parseEng(text) {
  const m = String(text).trim().replace('−', '-').replace(',', '.').match(/^([+-]?(?:\d+\.?\d*|\.\d+)(?:e[+-]?\d+)?)\s*(meg|[fpnuµμmRkKMGT])?(\d+)?/);
  if (!m) return NaN;
  const [, num, p, tail] = m, f = p === 'meg' ? 1e6 : p ? PREFIX[p] : 1;
  return tail && p ? parseFloat(num + (num.includes('.') ? '' : '.') + tail) * f : parseFloat(num) * f;
}
// (values that count, or say how much of something: never a prefix)
const showVal = p => eng(p.value, p.unit || '');
const hex = (v, bits) => (v >>> 0).toString(16).toUpperCase().padStart(Math.ceil((bits || 1) / 4), '0');

// ------------------------------------------------ the colour of volts
//
// 0 V is slate, plus warms up to orange, minus cools to blue: the higher,
// the brighter. Full colour is the highest voltage in the circuit now
// (vref, falling slowly, so colours don't jump).

let vref = 5;
const mix = (a, b, t) => `rgb(${a.map((x, i) => Math.round(x + (b[i] - x) * t)).join(',')})`;
const COLD = [86, 156, 255], ZERO = [84, 98, 116], WARM = [255, 158, 52], HOT = [255, 224, 130];
function voltColor(v) {
  const t = Math.max(-1, Math.min(1, v / vref));
  if (t < 0) return mix(ZERO, COLD, Math.sqrt(-t));
  return t < 0.7 ? mix(ZERO, WARM, t / 0.7) : mix(WARM, HOT, (t - 0.7) / 0.3 * 0.6);
}

// -------------------------------------------------------- the symbols
//
// Each: its box [w, h], where its pins are in it ({pin: [x, y]}), and the
// drawing. Leads run from the card's edge to the pin's place, coloured by
// the voltage on them. Lines in the IEC style (a resistor is a box), the
// gates in the older shapes, which show at a glance what they do.

const two = (svg, a = 'a', b = 'b', w = 64, h = 34) => ({ w, h, pins: { [a]: [12, h / 2], [b]: [w - 12, h / 2] }, svg });
const coil = (x, y, n, up) => { let d = `M${x},${y}`; for (let i = 0; i < n; i++) d += ` a5,5 0 0 ${up ? 1 : 0} 10,0`; return d; };
const vcoil = (x, y, n, right) => { let d = `M${x},${y}`; for (let i = 0; i < n; i++) d += ` a5,5 0 0 ${right ? 1 : 0} 0,10`; return d; };
const WAVES = ['M-8,0 q4,-11 8,0 t8,0', 'M-8,5 V-5 H0 V5 H8 V-5', 'M-8,0 l4,-5 8,10 4,-5', 'M-8,5 L0,-5 V5 L8,-5 V5', 'M-8,5 H-3 V-5 H-1 V5 H5 V-5 H7 V5'];
const chosen = (n, name) => Math.round(n.inputs.find(p => p.name === name)?.value ?? 0);
const LED_COLORS = ['#ff4545', '#ffc53a', '#45e06a', '#4d8dff', '#f4f6ff'];

// The colour rings of a real resistor (IEC 60062): two digits, how many
// zeros, and the tolerance; three digits for values two can't write, as
// on 1 % resistors. A colour per digit, 0 to 9; gold and silver divide.
const RINGS = [['black', '#17130f'], ['brown', '#7d4420'], ['red', '#d42a22'], ['orange', '#f07d1a'], ['yellow', '#f5d327'], ['green', '#2f9a48'], ['blue', '#2f62d0'], ['violet', '#8c45b8'], ['grey', '#858a90'], ['white', '#fbfbf8']];
const RING10 = { '-1': ['gold', '#b98a25'], '-2': ['silver', '#b4bbc4'], '-3': ['pink', '#f49ac0'] };
// ringsOf: { rings: [[colour name, colour, meaning]], ohms (what the rings
// say), exact }. Null for values no rings can write.
function ringsOf(ohms) {
  if (!(ohms > 0)) return null;
  const [m, e] = ohms.toExponential(2).split('e'), three = m.replace('.', ''), n = three.endsWith('0') ? 2 : 3;
  const digits = three.slice(0, n), exp = +e - (n - 1), times = RINGS[exp] || RING10[exp];
  if (!times) return null;
  const said = parseFloat(m + 'e' + e);
  return {
    rings: [...[...digits].map(d => [...RINGS[d], d]), [...times, '× ' + (exp < 0 ? strip0((10 ** exp).toFixed(3)) : eng(10 ** exp, '').trim())], n === 2 ? [...RING10[-1], '± 5 %'] : [...RINGS[1], '± 1 %']],
    sum: digits + ' × ' + (exp < 0 ? strip0((10 ** exp).toFixed(3)) : (10 ** exp).toLocaleString('en').replaceAll(',', ' ')), ohms: said, exact: Math.abs(said / ohms - 1) < 1e-6,
  };
}
let ringsOn = localStorage.getItem('deeptronics.rings') !== '0';
// paintRings puts the rings on a resistor's drawing (or takes them off):
// only colours change, the box keeps its size, so no card moves.
function paintRings(n, box) {
  const g = box?.querySelector('.rings');
  if (!g) return;
  const r = ringsOn ? ringsOf(val(n, 'ohms')) : null;
  box.classList.toggle('ringed', !!r);
  // (the last ring, the tolerance, stands apart: that end is read last)
  g.innerHTML = !r ? '' : r.rings.map((c, i) => `<rect x="${i === r.rings.length - 1 ? 43 : 18.5 + i * (r.rings.length === 5 ? 5.5 : 7)}" y="10.9" width="3.4" height="12.2" style="fill:${c[1]}"/>`).join('');
  if (r) box.dataset.tip = r.rings.map(c => `${c[0]} ${c[2]}`).join(' · ') + ` → ${r.sum} = ${r.ohms < 1 ? strip0(r.ohms.toFixed(5)) + ' Ω = ' : ''}${eng(r.ohms, 'Ω')}` + (r.exact ? '' : ' (the nearest that rings can write)');
  else delete box.dataset.tip;
}

// A gate with any number of inputs: its height follows them.
function gateSym(n) {
  const ins = n.inputs.filter(p => p.kind === 'pin'), k = ins.length, h = Math.max(38, k * 18 + 4), m = h / 2, w = 64;
  const t = n.type, inv = ['not', 'nand', 'nor', 'xnor'].includes(t), pins = {};
  const curved = ['or', 'nor', 'xor', 'xnor'].includes(t);
  ins.forEach((p, i) => { const y = m + (i - (k - 1) / 2) * 18; pins[p.name] = [curved ? 12 + 7 * (1 - Math.pow((y - m) / m, 2)) : t === 'tristate' && p.name === 'en' ? 30 : 12, y]; });
  let body;
  const top = 3, bot = h - 3, end = inv ? 48 : 54;
  if (t === 'and' || t === 'nand') body = `<path class="fill" d="M12,${top} H30 A${end - 30},${m - 3} 0 0 1 30,${bot} H12 Z"/>`;
  else if (curved) body = `<path class="fill" d="M12,${top} H22 Q42,${top} ${end},${m} Q42,${bot} 22,${bot} H12 Q26,${m} 12,${top} Z"/>` + (t[0] === 'x' ? `<path d="M7,${top} Q21,${m} 7,${bot}"/>` : '');
  else body = `<path class="fill" d="M12,${top} L${end},${m} L12,${bot} Z"/>`;
  if (inv) body += `<circle class="fill" cx="51" cy="${m}" r="3"/>`;
  if (t === 'tristate') { pins.a = [12, m]; pins.en = [30, h - 5]; body += `<path d="M30,${h - 5} V${m + (bot - m) * 0.55}"/>`; }
  pins.y = [54, m];
  return { w, h, pins, svg: body };
}

const TRI = '<path class="fill" d="M24,9 L40,17 L24,25 Z"/>';
const SYMBOLS = {
  battery: two('<path d="M12,17 H28 M36,17 H52"/><path class="thick" d="M28,11 V23"/><path d="M36,5 V29"/><path class="thin" d="M44,7 h6 M47,4 v6"/>', '-', '+'),
  supply: { w: 40, h: 30, pins: { '+': [22, 20] }, svg: '<path d="M22,20 V8 M15,14 L22,6 L29,14"/>' },
  ground: { w: 36, h: 28, pins: { '0V': [18, 9] }, svg: '<path d="M18,9 V15 M8,15 H28 M12,19.5 H24 M16,24 H20"/>' },
  generator: n => two(`<circle class="fill" cx="32" cy="19" r="15"/><path class="hot" transform="translate(32 19)" d="${WAVES[chosen(n, 'wave')] || WAVES[0]}"/><path d="M12,19 H17 M47,19 H52"/>`, '-', '+', 64, 38),
  current: two('<circle class="fill" cx="32" cy="17" r="13"/><path d="M12,17 H19 M45,17 H52 M24,17 H39 M34,12 L39,17 L34,22"/>', '-', '+'),
  resistor: two('<rect class="fill" x="15" y="10" width="34" height="14"/><g class="rings"></g><path d="M12,17 H15 M49,17 H52"/>'),
  pot: { w: 70, h: 50, pins: { a: [12, 32], tap: [58, 9], b: [58, 32] }, svg: '<rect class="fill" x="17" y="25" width="34" height="14"/><path d="M12,32 H17 M51,32 H58"/><path class="wiper" d="M58,9 H34 V24 M30,18 L34,24 L38,18"/>' },
  capacitor: two('<path d="M12,17 H29 M35,17 H52"/><path class="thick" d="M29,5 V29 M35,5 V29"/>'),
  inductor: two(`<path d="${coil(12, 19, 4, true)}"/>`, 'a', 'b'),
  transformer: { w: 70, h: 56, pins: { p1: [12, 8], p2: [12, 48], s1: [58, 8], s2: [58, 48] },
    svg: `<path d="M12,8 H25 ${vcoil(25, 8, 4, true).replace('M', 'M')} H12 M58,8 H45 ${vcoil(45, 8, 4, false)} H58"/><path d="M33,8 V48 M37,8 V48"/><circle class="ink" cx="21" cy="12" r="1.6"/><circle class="ink" cx="49" cy="12" r="1.6"/>` },
  crystal: { ...two('<path d="M12,20 H22 M42,20 H52"/><path class="thick" d="M22,9 V31 M42,9 V31"/><rect class="fill quartz" x="26" y="6" width="12" height="28"/>', 'a', 'b', 64, 40) },
  lamp: two('<circle class="glow" cx="32" cy="17" r="13"/><circle class="bulb fill" cx="32" cy="17" r="13"/><path d="M12,17 H19 M45,17 H52 M23,8 L41,26 M41,8 L23,26"/>'),
  switch: n => ({ ...two(`<circle class="ink" cx="20" cy="22" r="2.5"/><circle class="ink" cx="44" cy="22" r="2.5"/><path d="M12,22 H20 M44,22 H52"/><path class="lever" d="M20,22 L${chosen(n, 'closed') ? '44,22' : '42,8'}"/>`), pins: { a: [12, 22], b: [52, 22] } }),
  button: n => { const d = chosen(n, 'pressed') ? 4 : 0; return { ...two(`<circle class="ink" cx="20" cy="24" r="2.5"/><circle class="ink" cx="44" cy="24" r="2.5"/><path d="M12,24 H20 M44,24 H52"/><path class="lever" d="M18,${16 + d + (d ? 3 : 0)} H46 M32,${16 + d} V${6 + d} M26,${6 + d} H38"/>`), pins: { a: [12, 24], b: [52, 24] } }; },
  changeover: n => ({ w: 64, h: 40, pins: { com: [12, 20], up: [52, 8], down: [52, 32] },
    svg: `<circle class="ink" cx="20" cy="20" r="2.5"/><circle class="ink" cx="44" cy="8" r="2.5"/><circle class="ink" cx="44" cy="32" r="2.5"/><path d="M12,20 H20 M44,8 H52 M44,32 H52"/><path class="lever" d="M20,20 L44,${chosen(n, 'to') ? 8 : 32}"/>` }),
  relay: { w: 80, h: 66, pins: { c1: [12, 8], c2: [12, 32], com: [12, 54], on: [68, 42], off: [68, 60] },
    svg: '<rect class="fill" x="22" y="10" width="26" height="20"/><path d="M12,8 H35 V10 M12,32 H35 V30 M22,30 L48,10 M12,54 H26 M58,42 H68 M58,60 H68"/><path class="thin" stroke-dasharray="3 3" d="M42,30 V50"/><path class="lever" d="M26,54 L58,60"/>' },
  diode: two(TRI + '<path d="M12,17 H24 M40,17 H52 M40,8 V26"/>', 'a', 'k'),
  led: n => two(`<circle class="glow" cx="32" cy="21" r="17" style="fill:${LED_COLORS[chosen(n, 'colour')]}"/><path class="fill tri" d="M24,13 L40,21 L24,29 Z"/><path d="M12,21 H24 M40,21 H52 M40,12 V30"/><path class="thin" d="M34,9 l6,-6 m-4,0 h4 v4 M41,11 l6,-6 m-4,0 h4 v4"/>`, 'a', 'k', 64, 38),
  zener: two(TRI + '<path d="M12,17 H24 M40,17 H52 M35,5 L40,8 V26 L45,29"/>', 'a', 'k'),
  npn: { w: 62, h: 54, pins: { b: [12, 27], c: [50, 8], e: [50, 46] }, svg: '<circle class="fill" cx="31" cy="27" r="19"/><path d="M12,27 H24 M24,21 L40,11 V8 H50 M24,33 L40,43 V46 H50"/><path class="thick" d="M24,16 V38"/><path class="ink" d="M39.5,42.7 l-7,-1.2 3.4,-5 z"/>' },
  pnp: { w: 62, h: 54, pins: { b: [12, 27], c: [50, 8], e: [50, 46] }, svg: '<circle class="fill" cx="31" cy="27" r="19"/><path d="M12,27 H24 M24,21 L40,11 V8 H50 M24,33 L40,43 V46 H50"/><path class="thick" d="M24,16 V38"/><path class="ink" d="M26,34.2 l7,1.2 -3.4,5 z"/>' },
  nmos: { w: 62, h: 54, pins: { g: [12, 27], d: [50, 8], s: [50, 46] }, svg: '<circle class="fill" cx="31" cy="27" r="19"/><path d="M12,27 H22 M22,17 V37 M27,17 H40 V8 H50 M27,37 H40 V46 H50 M27,27 H40 V37"/><path class="thick" d="M27,13 V21 M27,23 V31 M27,33 V41"/><path class="ink" d="M28.5,27 l6,-3.4 v6.8 z"/>' },
  pmos: { w: 62, h: 54, pins: { g: [12, 27], d: [50, 8], s: [50, 46] }, svg: '<circle class="fill" cx="31" cy="27" r="19"/><path d="M12,27 H22 M22,17 V37 M27,17 H40 V8 H50 M27,37 H40 V46 H50 M27,27 H40 V37"/><path class="thick" d="M27,13 V21 M27,23 V31 M27,33 V41"/><path class="ink" d="M36,27 l-6,-3.4 v6.8 z"/>' },
  opamp: { w: 70, h: 52, pins: { '+': [12, 14], '-': [12, 38], out: [58, 26] }, svg: '<path class="fill" d="M12,2 L58,26 L12,50 Z"/><path class="thin" d="M16,14 h7 M19.5,10.5 v7 M16,38 h7"/>' },
  multiplier: { w: 70, h: 52, pins: { X: [12, 14], Y: [12, 38], out: [58, 26] }, svg: '<rect class="fill" x="16" y="4" width="38" height="44" rx="3"/><path d="M12,14 H16 M12,38 H16 M54,26 H58"/><path class="hot" d="M28,19 L42,33 M42,19 L28,33"/>' },
  analogswitch: { w: 64, h: 44, pins: { a: [12, 14], on: [12, 36], b: [52, 14] }, svg: '<circle class="ink" cx="20" cy="14" r="2.5"/><circle class="ink" cx="44" cy="14" r="2.5"/><path d="M12,14 H20 M44,14 H52 M12,36 H31"/><path class="thin" stroke-dasharray="3 3" d="M31,36 V10"/><path class="lever" d="M20,14 L42,4"/>' },
  comparator: { w: 70, h: 52, pins: { '+': [12, 14], '-': [12, 38], out: [58, 26] }, svg: '<path class="fill" d="M12,2 L58,26 L12,50 Z"/><path class="thin" d="M16,14 h7 M19.5,10.5 v7 M16,38 h7"/><path class="hot" d="M29,31 h5 v-10 h5"/>' },
  speaker: two('<path class="fill" d="M24,14 H31 L43,5 V37 L31,28 H24 Z"/><path d="M12,21 H24 M43,21 H52"/><path class="waves" d="M47,14 q4,7 0,14"/>', 'a', 'b', 64, 42),
  pullup: { w: 40, h: 40, pins: { y: [18, 34] }, svg: '<path d="M18,34 V30 M10,4 H26 M18,4 V10"/><rect class="fill" x="13" y="10" width="10" height="20"/>' },
  pulldown: { w: 40, h: 44, pins: { y: [18, 6] }, svg: '<path d="M18,6 V10 M18,30 V34 M10,34 H26 M13,38 H23 M16,42 H20"/><rect class="fill" x="13" y="10" width="10" height="20"/>' },
};
for (const t of ['not', 'and', 'or', 'nand', 'nor', 'xor', 'xnor', 'buffer', 'tristate']) SYMBOLS[t] = gateSym;
const symbolOf = n => { const s = SYMBOLS[n.type]; return typeof s === 'function' ? s(n) : s || null; };

// What a chip without a symbol shows in its middle.
const CHIP_MARK = { timer555: '555', srlatch: 'SR', dlatch: 'D latch', dff: 'D ▷', tff: 'T ▷', jkff: 'JK ▷', mux: 'MUX', decoder: 'DEC', adder: 'Σ', compare: 'a ? b', alu: 'ALU', sevendecoder: 'BCD → 7', split: '⟨', join: '⟩' };

// ----------------------------------------- which values are on the card
//
// The ones you change all the time are always there; the rest (a gate's
// delay, a resistor's power rating) wait under "more".
const ALWAYS = {
  battery: ['volts'], supply: ['volts'], generator: ['wave', 'hertz', 'volts'], current: ['amps'], resistor: ['ohms'], pot: ['ohms'],
  capacitor: ['farads'], inductor: ['henries'], transformer: ['ratio'], crystal: ['hertz'], lamp: ['volts', 'watts'], led: ['colour'], zener: ['volts'],
  clock: ['hertz'], scope: ['time/div'], xyscope: ['glow', 'draw'], analogswitch: ['closed'], counter: ['bits'], register: ['bits'], shift: ['bits'], adder: ['bits'], alu: ['bits'], compare: ['bits'],
  input: ['bits'], hexdisplay: ['bits'], split: ['bits', 'each'], join: ['bits', 'each'], decoder: ['bits'], mux: ['inputs', 'bits'], ram: ['addr', 'bits'], rom: ['addr', 'bits', 'language'], video: ['side'],
};
// Values the part's own drawing controls (click the switch, turn the knob).
const DRAWN = { pot: ['position'], switch: ['closed'], button: ['pressed'], changeover: ['to'], key: ['pressed'], clock: ['run'], input: ['value'], gamepad: ['value'], speaker: ['volume'] };
// valueRows: a card's rows of values and choices: [{ val | choice, more }].
function valueRows(n) {
  if (n.type === 'cluster' || n.type === 'note' || n.type === 'cin' || n.type === 'cout') return { rows: [], more: 0 };
  const always = ALWAYS[n.type] || [], drawn = DRAWN[n.type] || [];
  const all = [];
  for (const p of n.inputs) if (p.kind === 'value' && !drawn.includes(p.name)) all.push({ name: p.name, val: p });
  if (n.type !== 'junction') for (const c of catalog.find(t => t.name === n.type)?.choices || []) all.push({ name: c.name, choice: c });
  const first = all.filter(r => always.includes(r.name)), rest = all.filter(r => !always.includes(r.name));
  const open = groupOpen(n.id, 'more');
  return { rows: open ? [...first, ...rest] : first, more: rest.length };
}

// ------------------------------------------------ what each part shows
//
// widgets[ui]: size(n) → [w, h] of the part's middle (between its pin
// columns), mid(n, el) draws it, view(el, x, v, n) brings it up to date
// (x: the part's own view; v: { v: volts per pin, i: amps into each }).
// body(n, el) and bodyH: something more under the pins.

const S = (cls, w, h, inner, extra = '') => { const t = document.createElement('template'); t.innerHTML = `<svg xmlns="http://www.w3.org/2000/svg" class="${cls}" width="${w}" height="${h}" viewBox="0 0 ${w} ${h}" ${extra}>${inner}</svg>`; return t.content.firstChild; };
const setP = (id, name, v) => setParam(id, name, v);
const val = (n, name) => n.inputs.find(p => p.name === name)?.value ?? 0;
// hold: a control pressed as long as the pointer (or a key on it) is down.
function holdable(el, set) {
  let on = false;
  const go = v => { if (on !== v) { on = v; set(v ? 1 : 0); } };
  el.addEventListener('pointerdown', e => { if (e.button) return; e.stopPropagation(); e.preventDefault(); el.setPointerCapture?.(e.pointerId); go(true); });
  for (const t of ['pointerup', 'pointercancel', 'lostpointercapture']) el.addEventListener(t, () => go(false));
}
const clickable = (el, act) => { el.addEventListener('pointerdown', e => { if (!e.button) { e.stopPropagation(); e.preventDefault(); act(e); } }); el.classList.add('press'); };

// The reading under an analog part: the voltage across it and the current
// through it. A value that swings faster than you can read (AC) is shown
// as its height, with "~".
const swings = new Map(); // node → recent values
function steady(id, k, v, unit, dust) {
  const key = id + k, now = performance.now();
  let s = swings.get(key);
  if (!s) swings.set(key, s = []);
  s.push([now, v]);
  while (s.length > 2 && now - s[0][0] > 700) s.shift();
  let lo = Infinity, hi = -Infinity;
  for (const [, x] of s) { lo = Math.min(lo, x); hi = Math.max(hi, x); }
  let turns = 0, dir = 0;
  for (let i = 1; i < s.length; i++) { const d = Math.sign(s[i][1] - s[i - 1][1]); if (d && dir && d !== dir) turns++; if (d) dir = d; }
  if (turns >= 3 && hi - lo > 0.05 * Math.max(Math.abs(lo), Math.abs(hi)) && hi - lo > dust * 3) return '~' + live(Math.max(Math.abs(lo), Math.abs(hi)), unit, dust);
  return live(v, unit, dust);
}
const across = (n, v) => [steady(n.id, 'v', v.v[0] - v.v[1], 'V', 1e-5), steady(n.id, 'i', v.i?.[0] ?? NaN, 'A', 1e-10)];
const source = (n, v) => [steady(n.id, 'v', v.v[1] - v.v[0], 'V', 1e-5), steady(n.id, 'i', v.i?.[0] ?? NaN, 'A', 1e-10)];
const READING = {
  battery: source, generator: source, current: source, resistor: across, capacitor: across, inductor: across, lamp: across, diode: across, led: across, zener: across, crystal: across,
  supply: (n, v) => ['', steady(n.id, 'i', -(v.i?.[0] ?? NaN), 'A', 1e-10)],
  npn: (n, v) => ['Ic ' + steady(n.id, 'i', v.i?.[1], 'A', 1e-10), 'Ib ' + steady(n.id, 'b', v.i?.[0], 'A', 1e-10)],
  pnp: (n, v) => ['Ic ' + steady(n.id, 'i', v.i?.[1], 'A', 1e-10), 'Ib ' + steady(n.id, 'b', v.i?.[0], 'A', 1e-10)],
  nmos: (n, v) => ['Id ' + steady(n.id, 'i', v.i?.[1], 'A', 1e-10), 'Vgs ' + steady(n.id, 'v', v.v[0] - v.v[2], 'V', 1e-5)],
  pmos: (n, v) => ['Id ' + steady(n.id, 'i', v.i?.[1], 'A', 1e-10), 'Vgs ' + steady(n.id, 'v', v.v[0] - v.v[2], 'V', 1e-5)],
  multiplier: (n, v) => ['out ' + steady(n.id, 'o', v.v[2], 'V', 1e-5), ''],
  opamp: (n, v) => ['out ' + steady(n.id, 'o', v.v[2], 'V', 1e-5), ''],
  pot: (n, v) => ['tap ' + steady(n.id, 'o', v.v[1], 'V', 1e-5), ''],
};
const READ_H = 15;

// The symbol, its leads out to the card's edges, and its reading.
const symbolWidget = {
  size(n) {
    const s = symbolOf(n);
    if (!s) return [Math.max(34, textW(CHIP_MARK[n.type] || '', '600 13px') + 10), 0];
    return [READING[n.type] ? Math.max(s.w, n.type.includes('mos') ? 146 : 122) : s.w, s.h + (READING[n.type] ? READ_H : 0)];
  },
  mid(n, el) {
    const s = symbolOf(n);
    if (!s) { el.append(h('div', { class: 'chipmark' }, CHIP_MARK[n.type] || '')); return; }
    const box = S('sym sym-' + n.type, s.w, s.h, s.svg);
    box.style.left = `calc(50% - ${s.w / 2}px)`;
    if (n.type === 'resistor') { box.dataset.help = 'node'; box.dataset.helpType = 'resistor'; paintRings(n, box); }
    el.append(box);
    if (READING[n.type]) el.append(h('div', { class: 'reading' }, h('span', { class: 'r0' }), h('span', { class: 'r1' })));
  },
  view(el, x, v, n) {
    const f = READING[n.type], r = el.querySelector('.reading');
    if (f && r && v.v && performance.now() - (r.__t || 0) > 160) { r.__t = performance.now(); const [a, b] = f(n, v); setText(r.children[0], a); setText(r.children[1], b); }
  },
};
// more: the symbol, with something added.
const withSymbol = extra => ({ ...symbolWidget, ...extra,
  mid(n, el) { symbolWidget.mid(n, el); extra.mid?.(n, el); },
  view(el, x, v, n) { symbolWidget.view(el, x, v, n); extra.view?.(el, x, v, n); } });

const slider = (n, name) => h('input', { type: 'range', min: 0, max: 1, step: 0.001, value: val(n, name), class: 'knob', 'data-param': name, 'data-help': 'in:' + name,
  onpointerdown: e => e.stopPropagation(), oninput: e => sendParam(n.id, name, +e.target.value) });
const moveSlider = (n, el, name, v) => { const s = el.querySelector(`.knob[data-param="${name}"]`); if (s && document.activeElement !== s) s.value = v; };
// redraw: parts whose drawing shows a value (a switch's lever).
function redrawMid(n, el) {
  const mid = el.querySelector('.mid') || el.querySelector('.facemid');
  if (mid) { mid.replaceChildren(); widgets[n.ui].mid(n, mid); }
}

const digitText = v => (v >>> 0).toLocaleString('en').replaceAll(',', ' ');
const bitLamps = bits => h('div', { class: 'lamps' }, ...Array.from({ length: bits }, (_, i) => h('i', { 'data-b': bits - 1 - i, class: (bits - 1 - i) % 4 === 0 ? 'nib' : '' })));
const setLamps = (el, v) => { for (const i of el.querySelectorAll('.lamps i')) i.classList.toggle('on', !!((v >>> +i.dataset.b) & 1)); };
const bitsOf = n => +(n.settings?.bits || (n.inputs[0]?.bits || 1));
// lampsW: 8 px a lamp, 3 more after each group of four.
const lampsW = b => b * 9 + Math.floor((b - 1) / 4) * 4;

const SEG = { a: 'M9,5 H27 L24,9 H12 Z', b: 'M28,6 V25 L24,22 V10 Z', c: 'M28,29 V48 L24,44 V32 Z', d: 'M9,49 H27 L24,45 H12 Z', e: 'M8,29 V48 L12,44 V32 Z', f: 'M8,6 V25 L12,22 V10 Z', g: 'M10,27 L13,24.5 H23 L26,27 L23,29.5 H13 Z' };

const SCOPE = { w: 270, h: 150 };
const TRACE = ['#ffd257', '#5bd1ff', '#ff86c8', '#8dff9a'];

// The X-Y scope's trail, by part: a view brings only the newest points, and
// the card may be built anew at any time, so the longer trail is kept here.
const XY = { w: 232, div: 8, keep: 20000 };
const xyTrails = new Map(); // id → { run, seq, p: [x, y, t, joined …], ax: [axis, axis] }
function xyTake(n, x) {
  let s = xyTrails.get(n.id);
  if (!s || s.run !== x.run || x.seq < s.seq || x.now < s.now) xyTrails.set(n.id, s = { run: x.run, seq: 0, p: [], ax: [{}, {}] });
  const m = x.p.length / 3, fresh = Math.min(m, x.seq - s.seq), gap = x.seq - s.seq > m;
  for (let k = m - fresh; k < m; k++) s.p.push([x.p[3 * k], x.p[3 * k + 1], x.now - x.p[3 * k + 2], !(gap && k === m - fresh)]);
  s.seq = x.seq; s.now = x.now;
  const old = x.now - val(n, 'glow');
  let k = Math.max(0, s.p.length - XY.keep);
  while (k < s.p.length && s.p[k][2] < old) k++;
  if (k) s.p.splice(0, k);
  return s;
}
// xyAxis: 8 divisions of 1, 2, 2.5 (±10 V) or 5; changed only when the picture leaves it
// or has been much smaller for a while, so it doesn't pump.
function xyAxis(a, lo, hi) {
  const nice = v => { const e = Math.pow(10, Math.floor(Math.log10(v))); return e * [1, 2, 2.5, 5, 10].find(k => k * e >= v * 0.999); };
  const span = Math.max(hi - lo, 1e-6), t = performance.now();
  if (a.div && lo >= a.lo && hi <= a.lo + XY.div * a.div && span * 3.2 > XY.div * a.div) { a.t = t; return; }
  if (a.div && lo >= a.lo && hi <= a.lo + XY.div * a.div && t - a.t < 1500) return;
  let div = nice(span * 1.04 / XY.div);
  for (;; div = nice(div * 1.01)) { a.lo = (Math.round((lo + hi) / 2 / div) - XY.div / 2) * div; if (a.lo <= lo && a.lo + XY.div * div >= hi) break; }
  a.div = div; a.t = t;
}
function xyDraw(el, s, n, x) {
  const c = el.querySelector('canvas');
  if (!c) return;
  // As fine as it is large on the screen (deep zoom), in a few sizes.
  if (!c.__t || performance.now() - c.__t > 400) {
    c.__t = performance.now();
    const px = c.getBoundingClientRect().width * devicePixelRatio, w = [232, 464, 928, 1856].find(q => q >= px * 0.9) || 1856;
    if (c.width !== w) c.width = c.height = w;
  }
  const g = c.getContext('2d'), W = c.width, u = W / XY.w, dots = val(n, 'draw') >= 0.5, glow = val(n, 'glow');
  const lo = dots && s.p.length ? [Infinity, Infinity] : [...x.at], hi = dots && s.p.length ? [-Infinity, -Infinity] : [...x.at];
  for (const p of s.p) for (const i of [0, 1]) { if (p[i] < lo[i]) lo[i] = p[i]; if (p[i] > hi[i]) hi[i] = p[i]; }
  s.ax.forEach((a, i) => xyAxis(a, lo[i], hi[i]));
  const at = i => { const { lo, div } = s.ax[i], k = W / (XY.div * div); return i ? v => W - (v - lo) * k : v => (v - lo) * k; }, X = at(0), Y = at(1);
  g.clearRect(0, 0, W, W);
  g.lineWidth = u;
  g.strokeStyle = '#17262c'; g.beginPath();
  for (let i = 1; i < XY.div; i++) { const q = W * i / XY.div; g.moveTo(q, 0); g.lineTo(q, W); g.moveTo(0, q); g.lineTo(W, q); }
  g.stroke();
  g.strokeStyle = '#35505a'; g.beginPath(); g.moveTo(X(0), 0); g.lineTo(X(0), W); g.moveTo(0, Y(0)); g.lineTo(W, Y(0)); g.stroke();
  // The trail in ten steps of age, the oldest first and faintest.
  g.lineJoin = 'round'; g.lineWidth = 1.3 * u; g.strokeStyle = g.fillStyle = '#7dffb0';
  const P = s.p, r = 0.9 * u, stepOf = p => Math.max(0, Math.min(9, Math.floor((1 - (s.now - p[2]) / glow) * 10)));
  for (let k = 0; k < P.length;) {
    const q = stepOf(P[k]);
    g.globalAlpha = (dots ? 0.35 : 0.12) + (dots ? 0.6 : 0.8) * (q / 9) ** 1.5;
    g.beginPath();
    if (!dots) { const j = k && P[k][3] ? P[k - 1] : P[k]; g.moveTo(X(j[0]), Y(j[1])); }
    for (; k < P.length && stepOf(P[k]) === q; k++) {
      const a = X(P[k][0]), b = Y(P[k][1]);
      if (dots) g.rect(a - r, b - r, 2 * r, 2 * r); else if (P[k][3]) g.lineTo(a, b); else g.moveTo(a, b);
    }
    if (dots) g.fill(); else g.stroke();
  }
  g.globalAlpha = 1; g.fillStyle = '#eafff2';
  const spot = dots ? P[P.length - 1] : x.at;
  if (!dots && P.length) { g.strokeStyle = '#7dffb0'; g.beginPath(); g.moveTo(X(P[P.length - 1][0]), Y(P[P.length - 1][1])); g.lineTo(X(x.at[0]), Y(x.at[1])); g.stroke(); }
  if (spot) { g.beginPath(); g.arc(X(spot[0]), Y(spot[1]), 2.4 * u, 0, 7); g.fill(); }
  setText(el.querySelector('.r0'), `→ ${eng(s.ax[0].div, 'V')}/div`);
  setText(el.querySelector('.r1'), `↑ ${eng(s.ax[1].div, 'V')}/div`);
}

const widgets = {
  symbol: symbolWidget,
  crystal: withSymbol({
    view(el, x) { // (the bending, enormously exaggerated: in truth some millionths of a millimetre)
      const q = el.querySelector('.quartz');
      if (q) q.setAttribute('transform', `translate(32 20) skewY(${(Math.max(-1, Math.min(1, x.bend || 0)) * 16).toFixed(1)}) translate(-32 -20)`);
    },
  }),
  lamp: withSymbol({ view(el, x) { const g = el.querySelector('.glow'); if (g) g.style.opacity = Math.min(1, x.lit || 0); } }),
  led: withSymbol({
    view(el, x) { // (the eye sees light on a logarithmic scale: 10 µA is a glimmer, 20 mA bright)
      const g = el.querySelector('.glow'), ma = x.ma || 0;
      const b = ma > 0.005 ? Math.max(0, Math.min(1, (Math.log10(ma) + 2.3) / 3.6)) : 0;
      if (g) g.style.opacity = b;
      const t = el.querySelector('.tri');
      if (t) { t.style.fill = b > 0.05 ? g.style.fill : ''; t.style.fillOpacity = b > 0.05 ? b : ''; }
    },
  }),
  pot: withSymbol({ bodyH: 20, body: (n, el) => el.append(slider(n, 'position')), param: (n, el, name, v) => { if (name === 'position') moveSlider(n, el, name, v); } }),
  speaker: withSymbol({ bodyH: 20, body: (n, el) => el.append(h('div', { class: 'volrow' }, h('span', { class: 'dim' }, '🔈'), slider(n, 'volume'))),
    param: (n, el, name, v) => { if (name === 'volume') moveSlider(n, el, name, v); },
    view(el, x) { const w = el.querySelector('.waves'); if (w) w.style.opacity = Math.min(1, (x.vpp || 0) * 2); } }),
  switch: withSymbol({
    mid(n, el) { const name = n.type === 'switch' ? 'closed' : 'to'; el.dataset.help = 'in:' + name; clickable(el.querySelector('.sym'), () => setP(n.id, name, val(nodeById(n.id), name) >= 0.5 ? 0 : 1)); },
    param: (n, el) => redrawMid(n, el),
  }),
  push: {
    size: n => n.type === 'button' ? [122, 34] : [54, 40],
    mid(n, el) {
      if (n.type === 'button') symbolWidget.mid(n, el);
      else el.append(h('div', { class: 'cap' + (val(n, 'pressed') ? ' on' : '') }));
      const b = el.querySelector('.sym, .cap');
      b.dataset.help = 'in:pressed';
      b.classList.add('press');
      holdable(b, v => setP(n.id, 'pressed', v));
    },
    // (only its drawing changes: rebuilding it would lose the pointer it holds)
    param(n, el) {
      el.querySelector('.cap')?.classList.toggle('on', val(n, 'pressed') >= 0.5);
      const l = el.querySelector('.sym .lever');
      if (l) { const t = document.createElement('template'); t.innerHTML = `<svg>${symbolOf(n).svg}</svg>`; l.setAttribute('d', t.content.querySelector('.lever').getAttribute('d')); }
    },
    view() {},
  },
  watch: {
    size: () => [150, 168],
    mid(n, el) {
      const ticks = Array.from({ length: 60 }, (_, i) => `<path class="${i % 5 ? 'tick' : 'tick big'}" d="M75,${i % 5 ? 9 : 8} V${i % 5 ? 12 : 17}" transform="rotate(${i * 6} 75 75)"/>`).join('');
      el.append(S('watchface', 150, 150, `<circle class="rim" cx="75" cy="75" r="72"/><circle class="dial" cx="75" cy="75" r="67"/>${ticks}<text x="75" y="48">DEEPTRONICS</text><text x="75" y="112" class="q">QUARTZ</text>
        <path class="hand hour" d="M75,84 V40"/><path class="hand min" d="M75,86 V20"/><path class="hand sec" d="M75,92 V16"/><circle class="hub" cx="75" cy="75" r="3.5"/>`),
        h('div', { class: 'reading' }, h('span', { class: 'r0' }), h('span', { class: 'r1' })));
      el.querySelector('svg').dataset.help = 'node';
    },
    view(el, x, v, n) {
      if (x.secs === undefined) return;
      const s = x.secs, turn = (c, d) => el.querySelector(c).setAttribute('transform', `rotate(${d.toFixed(2)} 75 75)`);
      turn('.sec', (s % 60) * 6); turn('.min', (s % 3600) / 10); turn('.hour', s / 120);
      const r = el.querySelector('.reading');
      const p = k => String(Math.floor(k)).padStart(2, '0');
      setText(r.children[0], `${p(s / 3600)}:${p(s % 3600 / 60)}:${p(s % 60)}`);
      setText(r.children[1], `${x.steps} steps`);
    },
  },
  volt: { size: () => [132, 62], mid: (n, el) => meterFace(n, el, 'V'), view: (el, x) => meterView(el, x, 'V') },
  amp: { size: () => [132, 62], mid: (n, el) => meterFace(n, el, 'A'), view: (el, x) => meterView(el, x, 'A') },
  scope: {
    size: () => [SCOPE.w, SCOPE.h + 30],
    mid(n, el) {
      const { w, h: H } = SCOPE;
      let grid = '';
      for (let i = 1; i < 10; i++) grid += `M${w * i / 10},0 V${H} `;
      for (let i = 1; i < 6; i++) grid += `M0,${H * i / 6} H${w} `;
      el.append(S('scope', w, H, `<path class="grid" d="${grid}"/><path class="zero" d=""/>${TRACE.map((c, i) => `<path class="trace t${i}" style="stroke:${c};fill:${c}"/>`).join('')}`),
        h('div', { class: 'scinfo' }, h('span', { class: 'r0' }), h('span', { class: 'r1' }), h('span', { class: 'r2' })));
      el.querySelector('svg').dataset.help = 'node';
    },
    view(el, x) {
      const { w, h: H } = SCOPE, ch = x.ch || [];
      // One scale for all channels, in steps of 1, 2, 5; it only follows
      // the picture when it must, so it doesn't pump.
      let lo = 0, hi = 0;
      for (const c of ch) for (const y of c?.p || []) { if (y < lo) lo = y; if (y > hi) hi = y; }
      const st = el.__sc ||= { lo: 0, hi: 1, t: 0 };
      const span = Math.max(hi - lo, 1e-6), nice = v => { const e = Math.pow(10, Math.floor(Math.log10(v))); return e * [1, 2, 5, 10].find(k => k * e >= v * 0.999); };
      const div = nice(span * 1.08 / 6), l0 = Math.floor(lo / div + 1e-6) * div;
      const fits = lo >= st.lo - 1e-9 && hi <= st.hi + 1e-9 && (st.hi - st.lo) < span * 3;
      if (fits) st.t = performance.now();
      if (!st.div || (!fits && (lo < st.lo || hi > st.hi || performance.now() - st.t > 700))) { st.div = div; st.lo = l0; st.hi = l0 + 6 * div; if (st.hi < hi) { st.div = nice(div * 1.01); st.lo = Math.floor(lo / st.div + 1e-6) * st.div; st.hi = st.lo + 6 * st.div; } }
      const Y = v => (H - (v - st.lo) / (st.hi - st.lo) * H).toFixed(1);
      ch.forEach((c, i) => {
        const p = el.querySelector('.trace.t' + i);
        if (!p) return;
        if (!c) { p.setAttribute('d', ''); return; }
        const a = c.p, n = a.length / 2, dx = w / SCOPE_COLS;
        // The band from the lowest to the highest value of each column.
        let up = '', down = '';
        for (let k = 0; k < n; k++) { const px = ((c.skip + k + 0.5) * dx).toFixed(1); up += (k ? 'L' : 'M') + px + ',' + Y(a[2 * k + 1]); down = 'L' + px + ',' + Y(a[2 * k]) + down; }
        p.setAttribute('d', n ? up + down + 'Z' : '');
      });
      el.querySelector('.zero').setAttribute('d', `M0,${Y(0)} H${w}`);
      const t = nodeById(el.closest('[data-id]')?.dataset.id), s = t ? val(t, 'time/div') : 0;
      setText(el.querySelector('.scinfo .r0'), `${eng(st.div, 'V')}/div · ${eng(s, 's')}/div`);
      setText(el.querySelector('.scinfo .r1'), x.freq ? live(x.freq, 'Hz') : '');
      setText(el.querySelector('.scinfo .r2'), `A: ${live(x.min || 0, 'V', 1e-4)} … ${live(x.max || 0, 'V', 1e-4)}`);
    },
  },
  xyscope: {
    size: () => [XY.w, XY.w + 32],
    mid(n, el) {
      const c = h('canvas', { class: 'xyscope', 'data-help': 'node', style: `width:${XY.w}px;height:${XY.w}px` });
      el.append(c, h('div', { class: 'scinfo' }, h('span', { class: 'r0' }), h('span', { class: 'r1' })));
    },
    view(el, x, v, n) { if (!x.p) return; const s = xyTake(n, x); /* (just loaded: a view of the part that had this id before) */ xyDraw(el, s, n, x); },
  },
  clock: {
    size: () => [96, 44],
    mid(n, el) {
      el.append(S('clockw press', 96, 30, '<path class="hot wave" d="M6,24 H18 V6 H34 V24 H50 V6 H66 V24 H82 V6 H90"/>'), h('div', { class: 'clst' }));
      const b = el.querySelector('svg');
      b.dataset.help = 'in:run';
      clickable(b, () => setP(n.id, 'run', val(nodeById(n.id), 'run') >= 0.5 ? 0 : 1));
      this.param(n, el);
    },
    param(n, el) { const on = val(n, 'run') >= 0.5; el.querySelector('.clockw').classList.toggle('off', !on); setText(el.querySelector('.clst'), on ? '⏸ click to stop' : '▶ click to run'); },
    view() {},
  },
  bits: {
    size: n => { const b = bitsOf(n); return b === 1 ? [48, 40] : [Math.max(96, Math.min(b, 8) * 20 + 2), Math.ceil(b / 8) * 24 + 26]; },
    mid(n, el) {
      const b = bitsOf(n);
      const flip = i => { const v = val(nodeById(n.id), 'value') >>> 0; setP(n.id, 'value', (v ^ (1 << i)) >>> 0); };
      if (b === 1) { const x = h('div', { class: 'bigbit', 'data-help': 'in:value' }); clickable(x, () => flip(0)); el.append(x); }
      else {
        el.append(h('div', { class: 'bitrow', 'data-help': 'in:value' }, ...Array.from({ length: b }, (_, k) => { const i = b - 1 - k, x = h('b', { 'data-b': i }); clickable(x, () => flip(i)); return x; })),
          h('input', { class: 'numin', 'data-help': 'in:value', onpointerdown: e => e.stopPropagation(), onkeydown: e => { if (e.key === 'Enter') e.target.blur(); },
            onchange: e => { const t = e.target.value.trim().replace(/^\$/, '0x'), v = Number(t); if (Number.isFinite(v)) setP(n.id, 'value', Math.max(0, Math.min(Math.pow(2, b) - 1, Math.round(v)))); else this.param(nodeById(n.id), el); } }));
      }
      this.param(n, el);
    },
    param(n, el) {
      const v = val(n, 'value') >>> 0;
      const one = el.querySelector('.bigbit');
      if (one) { setText(one, String(v & 1)); one.classList.toggle('on', !!(v & 1)); return; }
      for (const x of el.querySelectorAll('.bitrow b')) { const on = (v >>> +x.dataset.b) & 1; setText(x, String(on)); x.classList.toggle('on', !!on); }
      const i = el.querySelector('.numin');
      if (i && document.activeElement !== i) i.value = `${digitText(v)}  =  $${hex(v, bitsOf(n))}`;
    },
    view() {},
  },
  number: {
    size: n => [Math.max(60, lampsW(bitsOf(n)) + 8, bitsOf(n) / 4 * 17 + 14), 58],
    mid(n, el) { el.append(h('div', { class: 'numdisp', 'data-help': 'node' }, h('div', { class: 'hexv' }), bitLamps(bitsOf(n)), h('div', { class: 'decv' }))); },
    view(el, x) {
      if (x.v === undefined) return;
      setText(el.querySelector('.hexv'), x.open ? '–' : x.bits === 1 ? String(x.v) : hex(x.v, x.bits));
      setText(el.querySelector('.decv'), x.open ? 'not driven' : x.bits === 1 ? (x.v ? 'high' : 'low') : digitText(x.v));
      setLamps(el, x.open ? 0 : x.v);
    },
  },
  seven: {
    size: () => [84, 126],
    mid(n, el) { el.append(S('seven', 84, 126, `<g transform="translate(-2 1) scale(2.3)">${Object.entries(SEG).map(([k, d]) => `<path class="s${k}" d="${d}"/>`).join('')}</g>`)); el.firstChild.dataset.help = 'node'; },
    view(el, x) { 'abcdefg'.split('').forEach((c, i) => el.querySelector('.s' + c).classList.toggle('on', !!((x.v >> i) & 1))); },
  },
  holds: {
    size: n => [Math.max(64, lampsW(bitsOf(n)) + 8), 44],
    mid(n, el) { el.append(h('div', { class: 'numdisp', 'data-help': 'node' }, h('div', { class: 'hexv' }), bitLamps(bitsOf(n)))); },
    view(el, x) { if (x.v === undefined) return; setText(el.querySelector('.hexv'), x.bits === 1 ? String(x.v) : hex(x.v, x.bits)); setLamps(el, x.v); },
  },
  aluop: { size: () => [92, 60],
    mid(n, el) { el.append(S('sym alu', 92, 60, '<path class="fill" d="M14,2 H40 L46,12 L52,2 H78 L66,58 H26 Z"/>', 'style="left:calc(50% - 46px)"'), h('div', { class: 'aluop', 'data-help': 'node' })); },
    view(el, x) { setText(el.querySelector('.aluop'), x.text || ''); } },
  memory: {
    size: n => [Math.max(150, 40 + (bitsOf(n) > 8 ? 4 : 8) * (Math.ceil(bitsOf(n) / 4) * 7.3 + 6)), 92],
    mid(n, el) { el.append(h('div', { class: 'memw', 'data-help': 'node' })); },
    bodyH: n => n.type === 'rom' ? 24 : -1,
    body(n, el) { if (n.type === 'rom') el.append(h('button', { class: 'progbtn', 'data-help': 'node', onclick: () => editProgram(n.id) }, '✎ Edit contents…')); },
    view(el, x) {
      if (!x.w) return;
      const per = x.bits > 8 ? 4 : 8, box = el.querySelector('.memw'), rows = Math.min(6, Math.ceil(x.w.length / per));
      const key = [x.at, x.last, x.wrote, ...x.w].join();
      if (box.__k === key) return;
      box.__k = key;
      box.replaceChildren(...Array.from({ length: rows }, (_, r) => h('div', {}, h('span', { class: 'ma' }, hex(x.at + r * per, 16)),
        ...Array.from(x.w.slice(r * per, r * per + per), (v, i) => h('span', { class: x.at + r * per + i === x.last ? (x.wrote ? 'mw' : 'mr') : '' }, hex(v, x.bits))))));
    },
  },
  cpu: {
    size: () => [190, 200],
    mid(n, el) {
      el.append(h('div', { class: 'cpuw', 'data-help': 'node' }, h('div', { class: 'cpuop' }), h('div', { class: 'cpur' }, ...[['PC', 'pc'], ['A', 'a'], ['X', 'x'], ['Y', 'y'], ['S', 's']].map(([t, c]) => h('span', {}, h('i', {}, t), h('b', { class: 'c' + c })))),
        h('div', { class: 'cpuf' }, ...'nv-bdizc'.split('').map(c => h('i', { class: c === '-' ? 'none' : '' }, c.toUpperCase()))), h('div', { class: 'cpuc dim' })));
    },
    view(el, x) {
      if (x.pc === undefined) return;
      const s = (c, t) => setText(el.querySelector(c), t);
      s('.cpc', hex(x.pc, 16)); s('.ca', hex(x.a, 8)); s('.cx', hex(x.x, 8)); s('.cy', hex(x.y, 8)); s('.cs', hex(x.s, 8));
      s('.cpuop', x.reset ? 'RESET' : x.op); s('.cpuc', digitText(x.cycles) + ' cycles');
      [...el.querySelectorAll('.cpuf i')].forEach((f, i) => f.classList.toggle('on', (x.p || '')[i] >= 'A' && (x.p || '')[i] <= 'Z'));
    },
  },
  terminal: {
    size: () => [300, 176],
    mid(n, el) {
      const t = h('pre', { class: 'term', tabindex: '0', 'data-help': 'node', onpointerdown: e => { e.stopPropagation(); e.currentTarget.focus(); },
        onkeydown: e => {
          if (e.metaKey || e.ctrlKey || e.altKey) return;
          const code = e.key.length === 1 ? e.key.charCodeAt(0) : { Enter: 13, Backspace: 8, Escape: 27, Tab: 9 }[e.key];
          if (!code || code > 127) return;
          e.preventDefault(); e.stopPropagation();
          send({ op: 'event', node: n.id, name: 'key', args: { code } });
        } });
      el.append(t);
    },
    view(el, x) { const lines = []; for (const l of (x.text || '').split('\n')) { let r = l; do { lines.push(r.slice(0, 40)); r = r.slice(40); } while (r); } setText(el.querySelector('.term'), lines.slice(-12).join('\n') + '▂'); },
  },
  video: {
    size: n => ({ picture: [392, 294], tv: [376, 282] })[n.type] || [256, 256],
    mid(n, el) {
      const c = h('canvas', { class: 'video', tabindex: '0', 'data-help': 'node' });
      // (one clicks the screen, not the keyboard or the pad: their keys work here too)
      const of = t => graph.nodes.find(q => q.type === t)?.id;
      typeKeys(c, () => of('keyboard'));
      padKeys(c, () => of('keyboard') ? null : of('gamepad'));
      el.append(c);
    },
    view(el, x) {
      const c = el.querySelector('canvas');
      if (!x.pix || !c || (c.__pix === x.pix && !x.beam)) return;
      c.__pix = x.pix;
      if (c.width !== x.w || c.height !== x.h) { c.width = x.w; c.height = x.h; }
      const g = c.getContext('2d'), im = g.createImageData(x.w, x.h), d = new Uint32Array(im.data.buffer), pal = PIXEL[x.pal || 0];
      for (let i = 0; i < d.length; i++) { const k = x.pix.charCodeAt(i); d[i] = pal[k < 58 ? k - 48 : k - 87]; }
      g.putImageData(im, 0, 0);
      // the beam, where it is now
      if (x.beam && simNow?.speed < 0.02) { g.fillStyle = '#eaffea'; g.fillRect(x.beam[0] - 1, x.beam[1] - 1, 3, 3); }
    },
  },
  keys: {
    size: () => [150, 44],
    mid(n, el) {
      const p = h('div', { class: 'pad keysw', tabindex: '0', 'data-help': 'node' }, h('b', { class: 'keycap' }, '⌨'), h('span', {}, 'click, then type'));
      typeKeys(p, () => n.id);
      el.append(p);
    },
    view(el, x) {
      const c = x.last || 0;
      setText(el.querySelector('.keycap'), c ? ({ 13: '⏎', 8: '←', 27: 'esc', 32: '␣' })[c] || (c < 32 ? '^' + String.fromCharCode(c + 64) : String.fromCharCode(c)) : '⌨');
      setText(el.querySelector('.keysw span'), x.left ? `${x.left} to go` : 'click, then type');
    },
  },
  pad: {
    size: () => [176, 84],
    mid(n, el) {
      const p = h('div', { class: 'pad', tabindex: '0', 'data-help': 'in:value' });
      PAD.forEach(([, text, x, y, w], i) => {
        const b = h('b', { 'data-b': i, style: `left:${x}px;top:${y}px;width:${w}px` }, text);
        holdable(b, v => { p.focus({ preventScroll: true }); padHold(n.id, i, v); });
        b.classList.add('press');
        p.append(b);
      });
      padKeys(p, () => n.id);
      el.append(p);
      this.param(n, el);
    },
    param(n, el) { const v = val(n, 'value'); for (const b of el.querySelectorAll('.pad b')) b.classList.toggle('on', !!((v >> +b.dataset.b) & 1)); },
    view() {},
  },
  dot: { size: () => [10, 0], mid() {}, view() {} },
  netname: {
    size: n => [Math.max(56, Math.ceil(textW(n.settings?.name || 'A', '600 13px')) + 26), 24],
    mid(n, el) {
      el.append(h('input', { class: 'netname', 'data-help': 'node', value: n.settings?.name || '', spellcheck: 'false', onpointerdown: e => e.stopPropagation(),
        onkeydown: e => { if (e.key === 'Enter') e.target.blur(); }, onchange: e => { actOn(n.id); send({ op: 'configure', node: n.id, settings: { name: e.target.value.trim() } }); } }));
    },
    view() {},
  },
};

// The screen's sixteen colours are the Commodore 64's (as in many 6502
// tutorials), as the canvas wants them: alpha, blue, green, red.
// Then the coarse colours of the Apple II, and the green tube.
const PIXEL = ['000000 ffffff 880000 aaffee cc44cc 00cc55 0000aa eeee77 dd8855 664400 ff7777 333333 777777 aaff66 0088ff bbbbbb',
  '000000 d0255c 3a34c8 cf45f2 0a7341 8a8a8a 2a9bf0 aab6ff 6b5310 f07320 9c9c9c ff9cc8 2fd036 e0d860 78f5c4 ffffff',
  '04140a 0a2412 10341a 184422 20542a 286432 30743a 388442 40944a 48a452 50b45a 58c462 60d46a 64e070 66f078 6cff80']
  .map(p => p.split(' ').map(c => (0xff000000 | parseInt(c.slice(4) + c.slice(2, 4) + c.slice(0, 2), 16)) >>> 0));
// The game pad: per bit its key on the keyboard (by place, so W and S are
// where they belong on any layout), its name and place on the card.
const PAD = [['KeyW', 'W', 8, 8, 24], ['KeyS', 'S', 8, 32, 24], ['ArrowUp', '▲', 118, 8, 24], ['ArrowDown', '▼', 118, 32, 24],
  ['ArrowLeft', '◀', 92, 32, 24], ['ArrowRight', '▶', 144, 32, 24], ['Space', 'space', 8, 58, 78], ['Enter', 'Enter', 92, 58, 76]];
const padHeld = new Map(); // pad → its keys held (the engine's echo comes too late for two at once)
function padHold(id, bit, on) {
  const was = padHeld.get(id) || 0, v = on ? was | 1 << bit : was & ~(1 << bit);
  if (v === was) return;
  padHeld.set(id, v);
  setP(id, 'value', v);
}
// Typing: every key at once, a pasted text as fast as the computer reads.
function typeKeys(el, idOf) {
  const code = e => {
    if (e.ctrlKey && /^[a-z]$/i.test(e.key)) return e.key.toUpperCase().charCodeAt(0) - 64;
    if (e.metaKey || e.ctrlKey || e.altKey) return 0;
    return e.key.length === 1 ? e.key.toUpperCase().charCodeAt(0) : { Enter: 13, Backspace: 8, ArrowLeft: 8, ArrowRight: 21, Escape: 27, Tab: 9 }[e.key] || 0;
  };
  const put = (name, c) => send({ op: 'event', node: idOf(), name, args: { code: c } });
  el.addEventListener('keydown', e => {
    if ((e.metaKey || e.ctrlKey) && e.key === 'v') { e.stopPropagation(); return; } // (paste, below; not cards onto the canvas)
    const c = idOf() && code(e);
    if (!c || c > 95) return;
    e.preventDefault(); e.stopPropagation();
    put('key', c);
  });
  el.addEventListener('paste', e => {
    if (!idOf()) return;
    e.preventDefault(); e.stopPropagation();
    for (const ch of e.clipboardData.getData('text').replace(/\r\n?/g, '\n').toUpperCase()) { const c = ch === '\n' ? 13 : ch.charCodeAt(0); if (c < 96 && (c >= 32 || c === 13)) put('text', c); }
  });
  el.addEventListener('pointerdown', e => { if (!e.button) { e.stopPropagation(); el.focus({ preventScroll: true }); } });
}
function padKeys(el, idOf) {
  const go = (e, on) => {
    const bit = PAD.findIndex(k => k[0] === e.code), id = idOf();
    if (bit < 0 || !id || e.metaKey || e.ctrlKey || e.altKey) return;
    e.preventDefault(); e.stopPropagation();
    padHold(id, bit, on);
  };
  el.addEventListener('pointerdown', e => { if (!e.button) { e.stopPropagation(); el.focus({ preventScroll: true }); } });
  el.addEventListener('keydown', e => go(e, true));
  el.addEventListener('keyup', e => go(e, false));
  // (a key let go elsewhere would stay down for ever)
  el.addEventListener('blur', () => { const id = idOf(); if (id) for (let i = 0; i < 8; i++) padHold(id, i, false); });
}

// The meters: a needle would lie about changing scales, so digits, with
// what the value did lately below.
function meterFace(n, el, unit) {
  el.append(h('div', { class: 'meterw ' + (unit === 'V' ? 'mv' : 'ma'), 'data-help': 'node' }, h('div', { class: 'mbig' }, '–'), h('div', { class: 'msub' }), h('div', { class: 'msub m2' })));
}
function meterView(el, x, unit) {
  if (x.mean === undefined) return;
  const dust = unit === 'V' ? 1e-6 : 1e-11;
  // AC around zero: the effective value says more than the mean (which is 0).
  const ac = x.max - x.min > 0.02 * Math.max(Math.abs(x.max), Math.abs(x.min)) && x.max - x.min > dust * 10;
  const big = ac && Math.abs(x.mean) < 0.1 * (x.max - x.min) ? live(x.rms, unit, dust) + ' ~' : live(x.mean, unit, dust);
  setText(el.querySelector('.mbig'), big);
  const [a, b] = el.querySelectorAll('.msub');
  setText(a, ac ? `${live(x.min, unit, dust)} … ${live(x.max, unit, dust)}` : 'steady');
  setText(b, x.freq ? live(x.freq, 'Hz') : '');
}
const SCOPE_COLS = 250;

// A ROM's contents in a box of its own over the canvas (a program is too
// long for a card). ⌘Enter or "Put in" keeps it, Esc leaves it.
let progEd = null;
function editProgram(id) {
  const n = nodeById(id);
  if (!n) return;
  progEd?.remove();
  const asm = n.settings?.language === '6502';
  const ta = h('textarea', { spellcheck: 'false' });
  ta.value = n.settings?.text || '';
  const close = () => { progEd?.remove(); progEd = null; };
  const put = () => { send({ op: 'configure', node: id, settings: { text: ta.value } }); };
  const msg = h('div', { class: 'progerr' });
  progEd = h('div', { id: 'progEdit', 'data-id': id }, h('div', { class: 'proghead' }, h('b', {}, n.label || n.title), h('span', { class: 'dim' }, asm ? '6502 assembly: labels, .org, .byte, .text …' : 'numbers in hex, one word after another; ; starts a comment')),
    ta, msg, h('div', { class: 'progbtns' }, h('button', { class: 'primary', onclick: put }, 'Put in (⌘Enter)'), h('button', { onclick: close }, 'Close')));
  ta.addEventListener('keydown', e => {
    e.stopPropagation();
    if (e.key === 'Escape') close();
    if (e.key === 'Enter' && (e.metaKey || e.ctrlKey)) { e.preventDefault(); put(); }
    if (e.key === 'Tab') { e.preventDefault(); ta.setRangeText('  ', ta.selectionStart, ta.selectionEnd, 'end'); }
  });
  document.body.append(progEd);
  ta.focus();
}
