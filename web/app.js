// Deeptronics browser UI: a canvas of parts and wires.
//
// The browser never simulates. It draws the circuit the engine sends,
// and sends commands back ("add this node", "connect these ports"). The
// engine applies them and broadcasts the new state to every open tab.
'use strict';

// ------------------------------------------------------------- state

let ws = null;
let catalog = [];                    // node types for the add-node finder
let appHelp = null;                  // explanations for the header and panels (help.md, "## app")
let graph = { nodes: [], wires: [] }; // as last sent by the engine
let patches = [], patchName = '';
let selected = null;                 // {kind:'node', id}, {kind:'nodes', ids} or {kind:'wire', wire}
let clusters = [];                   // saved clusters (the library)
let path = [];                       // clusters opened, outermost first; [] = the top level
const savedViews = {};               // pan and zoom per level, so going in and out returns to where you were
const view = { x: 40, y: 30, k: 1 }; // canvas pan (px) and zoom
let lastClips = 0, clipUntil = 0;

const $ = sel => document.querySelector(sel);
const canvas = $('#canvas'), world = $('#world'), nodesEl = $('#nodes'), wiresEl = $('#wires');
// The wire being drawn (dragged, or waiting on the pointer): a layer of
// its own above the cards, so it's never hidden behind one.
const dragWireEl = $('#dragwire');

// h builds a DOM element: h('div', {class: 'x', onclick: f}, child, 'text')
function h(tag, attrs, ...kids) {
  const el = document.createElement(tag);
  for (const [k, v] of Object.entries(attrs || {})) {
    if (v == null || v === false) continue;
    if (k.startsWith('on')) el.addEventListener(k.slice(2), v);
    else el.setAttribute(k, v);
  }
  for (const kid of kids.flat()) {
    if (kid != null) el.append(kid instanceof Node ? kid : String(kid));
  }
  return el;
}

// Indices over the engine's last state (graph is only ever replaced
// whole, in setGraph): a node by id, and each frame's nodes (its
// children; '' the top level), so nothing scans every node per node.
let byId = new Map(), kidsOf = new Map();
function indexGraph() {
  byId = new Map(graph.nodes.map(n => [n.id, n]));
  kidsOf = new Map();
  for (const n of graph.nodes) {
    const f = n.parent || '';
    if (!kidsOf.has(f)) kidsOf.set(f, []);
    kidsOf.get(f).push(n);
  }
}
function nodeById(id) { return byId.get(id); }
const kids = fid => kidsOf.get(fid) || [];
// wireOff: a wire that carries nothing (a port it ends at is switched off).
const wireOff = w => !!graph.off?.some(x => sameWire(x, w));

// The cluster being edited ('' = the top level). Only its nodes are shown.
const cur = () => path[path.length - 1] || '';
// base: the group whose contents are the canvas' top layer (see "the
// drawing's base"); '' the top level. Layout and the patch never see it.
let base = '';
const selIds = () => selected?.kind === 'node' ? [selected.id] : selected?.kind === 'nodes' ? selected.ids : [];

// --------------------------------------------------------- connection

// A browse window: this window shows a saved patch read-only, a
// copy of its own (the URL's ?browse=name), while the live patch plays
// on in the engine and in other windows. Looking stays (pan, zoom,
// groups, fold and unfold, opaque, moving cards, Space, tips, ⌘C): on
// the copy only, nothing is sent. Every edit, sound, time and the AI are
// off; live displays stay empty. "Back to live" returns.
const BROWSE = new URLSearchParams(location.search).get('browse') || '';
let browseToast = -Infinity;
// browseLocal: what a message from the page does in a browse window:
// true sends it (only asking for the patch), otherwise it is applied to
// the copy (a view change) or refused.
function browseLocal(msg) {
  if (msg.op === 'peek') return true;
  if (['move', 'movemany', 'watch'].includes(msg.op)) return false; // (positions: already on the copy)
  const n = msg.node && nodeById(msg.node);
  if (msg.op === 'fold' && n) {
    for (const m of msg.moves || []) { const q = nodeById(m.node); if (q) { q.x = m.x; q.y = m.y; } }
    if (!!n.unfolded !== !!msg.value) { n.unfolded = !!msg.value; setGraph(graph); }
    return false;
  }
  if (msg.op === 'configure' && n && Object.keys(msg.settings || {}).join() === 'opaque') {
    n.settings = { ...n.settings, opaque: msg.settings.opaque };
    setGraph(graph);
    return false;
  }
  if (performance.now() - browseToast > 2500) toast(`Read-only: you are browsing "${BROWSE}". "Back to live" to edit (⌘C copies, ⌘V pastes in the live window).`);
  browseToast = performance.now();
  return false;
}

function connect() {
  ws = new WebSocket(`ws://${location.host}/ws`);
  ws.onopen = () => { $('#conn').textContent = 'connected'; $('#conn').className = 'conn ok'; };
  ws.onclose = () => {
    $('#conn').textContent = 'engine not running – retrying…';
    $('#conn').className = 'conn';
    setTimeout(connect, 1000);
  };
  ws.onmessage = e => handle(JSON.parse(e.data));
}

function send(msg) {
  if (!(ws && ws.readyState === WebSocket.OPEN)) return;
  if (BROWSE && !browseLocal(msg)) { (window.__browseHeld ||= []).push(msg.op); return; }
  ws.send(JSON.stringify(msg));
  const t = performance.now();
  const sent = (node, x, y) => { const was = enginePos.get(node); if (was) sentMoves.set(node, { from: was, x, y, t }); };
  if (msg.op === 'move') sent(msg.node, msg.x, msg.y);
  for (const m of msg.moves || []) sent(m.node, m.x, m.y);
  if (msg.op === 'fold' && enginePos.has(msg.node)) sentFolds.set(msg.node, { from: enginePos.get(msg.node).unfolded, value: !!msg.value, t });
}

// sentMoves: positions sent to the engine and not yet seen in its state.
// A state that left before them (the reply to an earlier edit) still
// shows where the engine had the node (from) and would put it back for a
// moment: then the position sent counts. The engine's state showing the
// position sent, or any other (its own change), ends that; so do 2 s.
// enginePos: where the engine's last state had each node.
// sentFolds: the same for folding (a state from before would fold it back).
const sentMoves = new Map(), enginePos = new Map(), sentFolds = new Map();
function keepSentMoves(state) {
  const now = performance.now();
  enginePos.clear();
  for (const n of state.nodes) {
    enginePos.set(n.id, { x: n.x, y: n.y, parent: n.parent || '', unfolded: !!n.unfolded });
    const f = sentFolds.get(n.id);
    if (f && !!n.unfolded === f.from && f.value !== f.from && now - f.t < 2000) n.unfolded = f.value;
    else sentFolds.delete(n.id);
    const m = sentMoves.get(n.id);
    if (!m) continue;
    const stale = n.x === m.from.x && n.y === m.from.y && (n.parent || '') === m.from.parent && now - m.t < 2000;
    if (stale && (n.x !== m.x || n.y !== m.y)) { n.x = m.x; n.y = m.y; }
    else sentMoves.delete(n.id);
  }
  for (const id of sentMoves.keys()) if (!enginePos.has(id)) sentMoves.delete(id);
}

// Slider moves fire far more often than the screen refreshes; send at most
// one value per parameter per animation frame.
const pendingParams = new Map();
function sendParam(node, param, value) {
  if (pendingParams.size === 0) {
    requestAnimationFrame(() => {
      for (const [key, v] of pendingParams) {
        const [n, p] = key.split('\u0000');
        send({ op: 'set', node: n, param: p, value: v });
      }
      pendingParams.clear();
    });
  }
  pendingParams.set(node + '\u0000' + param, value);
}

function handle(m) {
  // A browse window shows its own copy: nothing live reaches it.
  if (BROWSE && ['state', 'param', 'view', 'loaded', 'added', 'duplicated', 'saved', 'ai', 'ai_talk', 'ai_heard', 'ai_models', 'ai_info', 'ai_key'].includes(m.type)) return;
  if (m.type !== 'view') (window.__msgs ||= []).push(Math.round(performance.now()) + ' ' + m.type + (m.msg ? ': ' + m.msg : '') + (m.type === 'state' ? ' ' + m.state.nodes.length : ''));
  if (window.__msgs?.length > 40) window.__msgs.shift();
  switch (m.type) {
    case 'hello':
      window.__hellos = (window.__hellos || 0) + 1; // connections so far (the tests watch for reconnects)
      catalog = m.catalog; patches = m.patches || []; patchName = m.patch || '';
      clusters = m.clusters || [];
      renderPatchControls();
      if (BROWSE) send({ op: 'peek', name: BROWSE }); // (its state: the reply)
      else setGraph(m.state);
      lastWatch = null; // a new connection watches everything until told
      seenView.clear();
      queueDetail();
      appHelp = m.appHelp || null;
      aiHello(m.ai);
      talkHello(!!m.speech);
      break;
    case 'ai_talk': talkState(m.on ? 'listening' : 'transcribing'); break;
    case 'ai_heard': talkHeard(m.text); break;
    case 'ai': aiMessage(m); break;
    case 'ai_models': aiModels(m); break;
    case 'ai_info': aiKeysChanged(m.ai); talkHello(!!m.speech); break;
    case 'ai_key': aiKeySaved(m); break;
    case 'state': setGraph(m.state); break;
    case 'faults': showFaults(m.faults || []); break;
    case 'undo': showUndo(m); break; // (a value changed: the step names, without a whole state)
    case 'peek': structKeys = null; path.length = 0; base = ''; setGraph(m.state); break; // (the browsed patch, laid out as when loaded)
    case 'param': onParam(m); break;
    case 'view': onView(m); break;
    case 'files':
      patches = m.patches || []; clusters = m.clusters || [];
      renderPatchControls();
      break;
    case 'added': select({ kind: 'node', id: m.node }); break;
    case 'opened': select({ kind: 'node', id: m.node }); goInto(m.node); break; // ("Look inside")
    case 'duplicated': if (m.nodes?.length) select(m.nodes.length === 1 ? { kind: 'node', id: m.nodes[0] } : { kind: 'nodes', ids: m.nodes }); break;
    case 'saved': clearTimeout(saveTimer); patchName = m.name; renderPatchControls(); toast(`Saved: ${m.path}`); break;
    case 'loaded':
      $('#faults')?.remove(); // (they were the other circuit's)
      goingTo++; handsOn = performance.now(); pointed.clear(); // (so was a part the view was on its way to: here its id is another part's)
      patchName = m.name; renderPatchControls();
      // A patch you load is laid out at once: the engine sent its state
      // before this reply, so it's drawn. Its widgets get their first
      // views first (their size can depend on them): every node is asked
      // for one, and the layout waits for the second view message after
      // that request (the first may have left before it arrived).
      if (m.name) { seenView.clear(); lastViews.clear(); lastWatch = null; queueDetail(); layoutAll(true); }
      break;
    case 'clustersaved': toast(`Saved "${m.name}" to your library: add it from the finder (double-click the canvas).`); break;
    case 'error':
      if (m.op === 'ai_talk') talkState('');
      if (m.op === 'ai_key') { aiKeySay(m.msg, true); break; }
      if (m.op === 'save') { notSaved(m.msg.replace(/^not saved: /, '')); break; }
      toast(m.msg);
      break;
  }
}

// ------------------------------------------------------------ render

function setGraph(state) {
  if (folding) { pendingState = state; return; } // after the fold's motion
  for (const n of state.nodes) { n.inputs ||= []; n.outputs ||= []; }
  // An undo or redo: the positions and folds it brings back count, not
  // those sent just before (keepSentMoves would put them back).
  const restored = state.restored !== lastRestored;
  if (restored) { sentMoves.clear(); sentFolds.clear(); lastRestored = state.restored; }
  keepSentMoves(state);
  showUndo(state);
  const wasEmpty = !graph.nodes.length;
  graph = state;
  indexGraph();
  while (path.length && nodeById(cur())?.type !== 'cluster') path.pop(); // the open cluster was removed
  // A selection survives as long as its nodes are drawn (at this level or
  // inside a group in it).
  const drawn = id => nodeById(id) && frameChain(id).includes(cur());
  if (selected?.kind === 'nodes') selected.ids = selected.ids.filter(drawn);
  if (selected?.kind === 'nodes' && !selected.ids.length) selected = null;
  if (selected?.kind === 'node' && !drawn(selected.id)) selected = null;
  if (selected?.kind === 'wire' && !graph.wires.some(w => sameWire(w, selected.wire))) selected = null;
  renderNodes();
  // What appears on the empty canvas (a circuit the tutor built) may lie where nobody looks: then the view goes there.
  if (wasEmpty && graph.nodes.length) whenLaidOut(() => {
    const r = canvas.getBoundingClientRect();
    const seen = graph.nodes.some(n => { const b = nodeEl(n.id)?.getBoundingClientRect(); return b && b.right > r.left && b.left < r.right && b.bottom > r.top && b.top < r.bottom; });
    if (!seen) fitView();
  });
  // Undone or redone: every level drawn is laid out again (the wires'
  // routes are the page's own; cards only moved would keep old ones).
  // Its positions belong to the restored patch (the engine's history).
  if (restored && structKeys) {
    dirtyFrames.add(cur());
    for (const n of graph.nodes) if (hasFrame(n) && inDrawing(n.id)) dirtyFrames.add(n.id);
    if (!arrangeTimer) arrangeTimer = setTimeout(runArrange, ARRANGE_MS);
  }
}

let lastRestored = 0;

// Undo and redo (the engine keeps the history, shared by every window
// and the copilot): ⌘Z / ⇧⌘Z, or the ↶ ↷ buttons, which name the step.
function showUndo(state) {
  for (const [sel, what, label, keys] of [['#undoBtn', 'Undo', state.undo, '⌘Z'], ['#redoBtn', 'Redo', state.redo, '⇧⌘Z']]) {
    const b = $(sel);
    b.disabled = !label;
    b.dataset.step = label || '';
    b.setAttribute('aria-label', label ? `${what}: ${label} (${keys})` : `Nothing to ${what.toLowerCase()}`);
    b.dataset.tip = label ? `${what}: ${label} (${keys})` : `Nothing to ${what.toLowerCase()}.`;
  }
}
// A layout still running (or due) belongs to the edit before: the undo
// waits for it, else the layout's positions would land after the undo
// and move the cards again.
const undoQueue = [];
let arrangeDue = 0; // layouts asked for on the next frame (after a drag)
function undoRedo(redo) {
  if (!undoQueue.length && !$(redo ? '#redoBtn' : '#undoBtn').dataset.step) return;
  undoQueue.push(redo);
  if (undoQueue.length === 1) flushUndo();
}
function flushUndo() {
  if (!undoQueue.length) return;
  if (layingOut || anim || arrangeTimer || arrangeDue || arrangeQueue.length || dirtyFrames.size || loadPending) { setTimeout(flushUndo, 30); return; }
  for (const redo of undoQueue.splice(0)) send({ op: redo ? 'redo' : 'undo' });
}

// lastViews: each node's latest view (and the widget it was for). A card
// rebuilt on the next engine state shows it at once: without it the card
// is drawn empty (narrower, shorter) until its next view, and the wires
// drawn meanwhile miss their dots.
const lastViews = new Map();

// Cards that change size (a view, a group opened, a text box growing)
// redraw the frames and wires on the next frame.
const resized = new ResizeObserver(() => {
  if (anim || resizeQueued) return;
  resizeQueued = true;
  requestAnimationFrame(() => { resizeQueued = false; if (!anim) { layoutFrames(); drawWires(); } });
});
let resizeQueued = false;

// edgeSig: the edge ports and wire pieces, to tell whether they changed.
const edgeSig = () => wireSegs.map(sg => sg.fid + ':' + sg.key).join(';') + '#' +
  [...implicitPorts].map(([g, ip]) => g + ':' + ['in', 'out'].map(d => ip[d].map(p => p.key + (p.named || '')).join(',')).join('/')).join(';');
function renderNodes() {
  // The pieces and edge ports depend on which cards are drawn (nodeEl),
  // so after building they are found again; if the old cards gave other
  // ones (a new patch, another group entered) the cards are built once
  // more with the right ones (their edge rows and widths depend on them).
  // (An opaque group's rows come from its edge ports: rows found with
  // other ones are dropped, rowCache.)
  baseStillThere();
  wireSegs = wireSegments();
  implicitPorts = findImplicitPorts();
  geoCache = new WeakMap();
  layoutFrames(); // (the frames from data, before building: which cards are wanted depends on them)
  cullRects = [cullRect(CULL.build)];
  for (let pass = 0; pass < 2; pass++) {
    const sig = edgeSig();
    built = new Set();
    nodesEl.replaceChildren(...kids(base).filter(n => !isPortNode(n) && wanted(n)).map(buildNode));
    wireSegs = wireSegments();
    implicitPorts = findImplicitPorts();
    if (edgeSig() === sig) break;
    geoCache = new WeakMap();
  }
  resized.disconnect();
  for (const el of nodesEl.querySelectorAll('.node')) {
    const n = nodeById(el.dataset.id), lv = lastViews.get(el.dataset.id);
    if (n && lv && lv.ui === n.ui) try { showView(el, n, lv.v); } catch (err) { console.warn('view', n.id, err); }
    resized.observe(el);
  }
  for (const f of nodesEl.querySelectorAll('.face')) {
    const n = nodeById(f.dataset.face), lv = lastViews.get(f.dataset.face);
    if (n && lv && lv.ui === n.ui) try { showView(f, n, lv.v); } catch (err) { console.warn('view', n.id, err); }
  }
  layoutFrames();
  drawWires();
  renderCrumbs();
  noteStructure();
  // (a junction without a wire stands out)
  for (const el of nodesEl.querySelectorAll('.node[data-type=junction]')) el.classList.toggle('lone', isLone(nodeById(el.dataset.id)));
}

// isLone: a junction nothing is wired to.
const isLone = n => n?.type === 'junction' && !graph.wires.some(w => w.from === n.id || w.to === n.id);

// The bar at the top left: the Group button while nodes are selected.
// (No path, no way "up": which level you are at is a matter of zoom.)
function renderCrumbs() {
  const ids = selIds();
  $('#crumbs').replaceChildren(...(ids.length ? [h('button', { class: 'groupbtn', 'data-help': 'ui:group', 'data-help-type': 'app', onclick: groupSelection },
    `Group ${ids.length} node${ids.length > 1 ? 's' : ''} (⌘G)`),
  h('button', { class: 'groupbtn', 'data-help': 'ui:frame', 'data-help-type': 'app', onclick: frameSelection }, 'Frame (⌥⌘G)')] : []));
}

function frameSelection() {
  const ids = selIds();
  if (ids.length) { actOn('new'); send({ op: 'frame', nodes: ids }); }
}

function groupSelection() {
  const ids = selIds();
  if (ids.length) { actOn('new'); send({ op: 'group', nodes: ids }); }
}

// Which input groups are unfolded, per node; remembered in this browser.
const openGroups = new Set(JSON.parse(localStorage.getItem('deeptronics.openGroups') || '[]'));
function groupOpen(id, g) { return openGroups.has(id + '/' + g); }
function toggleGroup(id, g) {
  geoCache = new WeakMap(); // (rows change)
  actOn(id);
  const k = id + '/' + g;
  openGroups.has(k) ? openGroups.delete(k) : openGroups.add(k);
  localStorage.setItem('deeptronics.openGroups', JSON.stringify([...openGroups]));
}

// ------------------------------------------------------------ culling
//
// Only cards that may be seen are built:
// a card whose box (from data, in root units) lies wholly outside the
// window grown by CULL.build windows on every side is not in the page,
// and neither is anything inside it. After a pan or zoom the cards are
// built again as soon as one within CULL.need windows of the window is
// missing, so a card is there before it comes into view. Everything
// else (layout, wires, frames, ports) works from data and doesn't care.
const CULL = { build: 1, need: 0.5, drop: 2 }; // (drop: a built card beyond it goes at once, even if nothing new is needed)
let built = new Set();     // the cards in the page
let cullRects = null;      // while building: a card meeting one of these is built
let cullForce = null;      // while building: these too (a glide's start and end)
window.__noCull = false;   // (the tests: build every card)
function cullRect(m, v = view) {
  const c = canvas.getBoundingClientRect();
  return { x0: (-m * c.width - v.x) / v.k, y0: (-m * c.height - v.y) / v.k, x1: ((1 + m) * c.width - v.x) / v.k, y1: ((1 + m) * c.height - v.y) / v.k };
}
// cardBox: card n's box in root units (null: its frame isn't known).
function cardBox(n) {
  const f = frameOf(n), p = toRoot(f, { x: n.x, y: n.y }), s = frameScale(f), sz = nodeSize(n);
  return p && Number.isFinite(s) ? { x0: p.x, y0: p.y, x1: p.x + s * sz.w, y1: p.y + s * sz.h } : null;
}
const meets = (a, b) => a.x0 <= b.x1 && a.x1 >= b.x0 && a.y0 <= b.y1 && a.y1 >= b.y0;
// keptCards: cards that stay built wherever they are: the one holding
// the focus (text being typed) and the groups around it.
const keptCards = () => { const id = document.activeElement?.closest?.('.node')?.dataset.id; return id ? new Set([id, ...frameChain(id)]) : null; };
// bigEnough: a card inside a group is built only while it's drawn at
// least HOLLOW of its size (below, ~4 px wide: a folded group's box
// stays empty, its wires too, however much is inside it). Hysteresis as
// the details'.
const HOLLOW = 0.02;
// hollow: is group fid drawn too small for its cards (none built)?
const hollow = fid => fid !== base && !above(view.k * frameScale(fid), HOLLOW, kids(fid).some(n => built.has(n.id)));
const bigEnough = n => frameOf(n) === base || above(view.k * frameScale(frameOf(n)), HOLLOW, built.has(n.id));
function wanted(n) {
  if (window.__noCull || !cullRects || cullForce?.has(n.id)) return true;
  if (keptCards()?.has(n.id)) return true;
  const b = cardBox(n);
  return !b || (bigEnough(n) && cullRects.some(r => meets(b, r)));
}
// checkCull (after the view changed): a card near the window missing,
// or a card built far off (CULL.drop windows)? Build again. Not while a card, a port or a band is dragged, nor while
// laying out (they keep references to cards; the layout builds anew
// when it ends). Panning, and a wire on its way (click, pan,
// click), hold only ids: they go on over the new cards.
// (A button held on anything but the canvas itself counts too: a card's
// corner being resized, a slider, a widget being drawn in.)
let cullQueued = false, buttonsDown = 0;
// (the buttons as every pointer event reports them: a release outside
// the window is caught up by the next move)
for (const t of ['pointerdown', 'pointerup', 'pointermove', 'pointercancel']) addEventListener(t, e => {
  const was = buttonsDown;
  buttonsDown = t === 'pointercancel' ? 0 : e.buttons || 0;
  if (was && !buttonsDown) queueDetail(); // (a check that waited for the release)
}, true);
const cullHeld = () => (drag ? drag.type !== 'pan' && drag.type !== 'wire' : buttonsDown > 0) || layingOut || anim;
function checkCull() {
  if (window.__noCull || cullHeld() || !structKeys) return;
  // A card in the window itself missing (the view jumped): built at once,
  // so whatever runs next finds it. Near the window, or one to drop:
  // built in the next frame (still before anything is painted).
  const seen = cullRect(0), r = cullRect(CULL.need), keep = cullRect(CULL.drop), kept = keptCards();
  let soon = false;
  for (const n of graph.nodes) {
    if (!inDrawing(n.id) || kept?.has(n.id)) continue;
    const b = cardBox(n);
    if (!b) continue; // (not under the base)
    if (!bigEnough(n)) { if (built.has(n.id)) soon = true; continue; }
    if (!built.has(n.id) && meets(b, seen)) { cullQueued = false; window.__cullBuilds = (window.__cullBuilds || 0) + 1; renderNodes(); return; }
    if (built.has(n.id) ? !meets(b, keep) : meets(b, r)) soon = true;
  }
  if (soon && !cullQueued) {
    cullQueued = true;
    requestAnimationFrame(() => { if (!cullQueued) return; cullQueued = false; if (!cullHeld()) { window.__cullBuilds = (window.__cullBuilds || 0) + 1; renderNodes(); } });
  }
}

// Dead wires (graph.dead, from the engine): wires in the patch that
// carry nothing because a port they name is gone (a cue renamed, a
// channel removed) or they don't fit. No route, so ELK never sees them:
// a short red stub at the end that is still there (the input, unless
// that's the missing one) shows each, and a click deletes it.
const deadEnd = d => (d.why === 'in' || (d.why === 'node' && nodeById(d.from))) ? [d.from, 'out', d.out] : [d.to, 'in', d.in];
const deadOf = id => (graph.dead || []).filter(d => deadEnd(d)[0] === id);
function deadWhy(d) {
  const nm = id => { const m = nodeById(id); return m ? (m.label || m.title || id) : id; };
  switch (d.why) {
    case 'out': return `From ${nm(d.from)} · “${d.out}”: a pin it no longer has.`;
    case 'in': return `To ${nm(d.to)} · “${d.in}”: a pin it no longer has.`;
    case 'node': return nodeById(d.from) ? `To ${d.to}: a part that is gone.` : `From ${d.from}: a part that is gone.`;
    case 'kind': return d.msg;
    default: return `From ${nm(d.from)} · ${d.out}: it can't pass through its group.`;
  }
}
// wireKind: "pin" or "pin8" …, from the pin it starts at; wireClass: the
// same as drawn (a bus is thicker).
const wireKind = w => { const p = nodeById(w.from)?.outputs.find(q => q.name === w.out); return p ? kindOfPort(p) : 'pin'; };
const wireClass = w => wireKind(w) === 'pin' ? 'pin' : 'pin bus';
function openDeadMenu(id, ds, at) {
  closeClusterMenu();
  cmenuEl = h('div', { id: 'cmenu', class: 'portmenu', 'data-help-type': 'app', style: `left:${Math.round(at.left)}px;top:${Math.round(at.bottom + 2)}px` },
    h('div', { class: 'cmnote dim' }, ds.length > 1 ? `${ds.length} dead wires` : 'dead wire (carries nothing)'),
    ...ds.map(d => h('div', { class: 'cmnote why' }, deadWhy(d))),
    h('div', { class: 'cmitem', 'data-help': 'ui:deadwire', onclick: () => { closeClusterMenu(); deleteDead(id, ds); } },
      h('span', {}, ds.length > 1 ? `Delete these ${ds.length} wires` : 'Delete this wire')));
  placeMenu(at);
}
function deleteDead(id, ds) {
  actOn(id);
  for (const d of ds) send({ op: 'disconnect', wire: { from: d.from, out: d.out, to: d.to, in: d.in } });
}
// wiredIns: a node's inputs with a wire, a dead one included (its stub
// needs the row): a folded group of inputs still shows these.
const wiredIns = id => new Set([...graph.wires.filter(w => w.to === id).map(w => w.in),
  ...(graph.dead || []).filter(d => { const e = deadEnd(d); return e[0] === id && e[1] === 'in'; }).map(d => d.in)]);
// addDeadStubs: on a built card, a stub on each port row with dead
// wires; if the row isn't there (a group's edge, say), a badge on the card.
function addDeadStubs(el, n) {
  const ds = deadOf(n.id);
  if (!ds.length) return;
  const byRow = new Map(), loose = [];
  for (const d of ds) {
    const [, dir, port] = deadEnd(d);
    const row = el.querySelector(`:scope > .ports .port.${dir}[data-port="${CSS.escape(port)}"]`);
    if (!row) { loose.push(d); continue; }
    if (!byRow.has(row)) byRow.set(row, []);
    byRow.get(row).push(d);
  }
  for (const [row, list] of byRow) {
    row.classList.add('dead'); // (shown even in a folded group of inputs: wiredIns)
    row.append(h('span', {
      class: 'deadstub', 'data-n': list.length > 1 ? list.length : null, 'data-help': 'ui:deadwire',
      title: list.map(deadWhy).join('\n') + '\nClick to delete.',
      onpointerdown: e => e.stopPropagation(),
      onclick: e => { e.stopPropagation(); openDeadMenu(n.id, list, e.currentTarget.getBoundingClientRect()); },
    }));
  }
  if (loose.length) el.append(h('span', {
    class: 'deadbadge', 'data-help': 'ui:deadwire', title: loose.map(deadWhy).join('\n') + '\nClick to delete.',
    onpointerdown: e => e.stopPropagation(),
    onclick: e => { e.stopPropagation(); openDeadMenu(n.id, loose, e.currentTarget.getBoundingClientRect()); },
  }, loose.length > 1 ? `✕ ${loose.length} dead wires` : '✕ dead wire'));
}

function buildNode(n) {
  built.add(n.id);
  const el = h('div', { class: 'node' + (selIds().includes(n.id) ? ' selected' : '') + (pointed.has(n.id) ? ' pointed' : ''), 'data-id': n.id, 'data-type': n.type });
  setLod(el, n); // (its level of detail from the start: a rebuilt card never shows a frame in full detail)
  // Inside a cluster, an input node's own input is fed from outside and an
  // output node's output leads outside: neither can be wired here.
  if (n.parent && n.type === 'cin') n = { ...n, inputs: [] };
  if (n.parent && n.type === 'cout') n = { ...n, outputs: [] };
  const n0 = n;
  if (isOpaque(n)) n = opaqueRows(n);
  else if (n.type === 'cluster') n = { ...n, inputs: [], outputs: [] }; // (its ports are rows on its edges)
  el.style.left = n.x + 'px';
  el.style.top = n.y + 'px';

  el.append(h('div', { class: 'title', 'data-help': 'node', title: 'Drag to move · double-click to rename' },
    hasFrame(n) && !isFrameCard(n) ? h('span', {
      class: 'foldbtn' + (n.unfolded ? ' open' : ''), 'data-help': 'ui:fold', title: n.unfolded ? 'Fold' : 'Unfold',
      onpointerdown: e => e.stopPropagation(), ondblclick: e => e.stopPropagation(),
      onclick: e => { e.stopPropagation(); toggleFold(n.id); },
    }, chevron()) : null,
    n.label || n.title, n.label ? h('span', { class: 'type' }, n.title) : null,
    h('span', {
      class: 'cmenu' + (n.type === 'cluster' ? '' : ' over'), title: 'Note, duplicate, rename…',
      ...(n.type === 'cluster' ? { 'data-help': 'ui:cmenu' } : { 'data-help': 'ui:cardmenu', 'data-help-type': 'app' }),
      onpointerdown: e => e.stopPropagation(), ondblclick: e => e.stopPropagation(),
      onclick: e => { e.stopPropagation(); openCardMenu(n.id, e.currentTarget.getBoundingClientRect()); },
    }, '⋯')));

  // The pins stand where the part's symbol has them (or in rows, for
  // chips), the part's drawing between them, its values below.
  const sz0 = nodeSize(n0), geo = sz0.geo;
  if (geo) {
    el.classList.toggle('bare', !geo.title);
    const area = h('div', { class: 'ports' });
    // The leads: from the card's edge to the symbol, coloured by voltage.
    if (geo.leads.length) {
      const svg = document.createElementNS(svgNS, 'svg');
      svg.setAttribute('class', 'leads');
      for (const l of geo.leads) { const p = svgPath(l.d, 'lead' + (l.bus ? ' bus' : '')); p.dataset.pin = l.k; svg.append(p); }
      area.append(svg);
    }
    for (const [dir, map, list] of [['in', geo.ins, n.inputs], ['out', geo.outs, n.outputs]]) for (const p of list) {
      const y = map.get(p.name);
      if (y === undefined) continue;
      const straight = p.implicit, name = h('span', { class: 'name' }, p.shown || p.name), dot = h('span', { class: 'dot' });
      const row = h('div', { class: `port ${dir} ${kindClass(p)}` + (straight ? ' straight' : '') + (p.off ? ' off' : '') + (geo.names ? '' : ' noname'), style: `top:${y - CARD.row / 2}px`,
        'data-port': p.name, 'data-kind': kindOfPort(p), 'data-help': straight ? 'ui:implicit' : dir + ':' + p.name }, ...(dir === 'in' ? [dot, name] : [name, dot]));
      area.append(row);
    }
    const w = widgets[n.ui];
    if (w?.mid && geo.mw) {
      const mid = h('div', { class: 'mid', 'data-help': 'node', style: `left:${geo.mx}px;top:${geo.my}px;width:${geo.mw}px;height:${geo.mh}px` });
      w.mid(n, mid);
      area.append(mid);
    }
    el.append(area);
    if (geo.vals.length || geo.more) el.append(h('div', { class: 'vals' }, ...geo.vals.map(r => valueRow(n, r)),
      geo.more ? h('div', { class: 'more', 'data-help': 'ui:more', 'data-help-type': 'app', onpointerdown: e => e.stopPropagation(), onclick: () => { toggleGroup(n.id, 'more'); renderNodes(); } },
        groupOpen(n.id, 'more') ? '▴ less' : `▾ ${geo.more} more`) : null));
    el.append(h('div', { class: 'warn', hidden: '' }));
  } else if (n.type === 'cluster') el.append(h('div', { class: 'ports' }));
  addDeadStubs(el, n);

  // A cluster's implicit ports: dots on its edges (placed by layoutFrames).
  // A cluster's edge ports: rows on its edges (placed by layoutFrames).
  // An implicit one is a bare dot; a declared one has its name (and an
  // unwired input its value box). Square: loose, round: fixed. Every
  // fixed row, named or not, shows the same grip beside its dot (outside
  // the card) while hovered: dragging it (or a name) moves the port in
  // the order; a loose one doesn't move (its menu fixes it). The dot
  // always draws a wire.
  const ip = !isOpaque(n) && implicitPorts.get(n.id);
  if (ip) {
    const name = id => { const m = nodeById(id); return m?.label || m?.title || id; };
    el.append(h('div', { class: 'iports' }, ...['in', 'out'].flatMap(dir => ip[dir].map(p => {
      const P = p.named && nodeById(p.named), shown = P && !anon(P);
      const tip = p.src ? `${name(p.src.from)}.${p.src.out} → ${[...p.wires].map(w => `${name(w.to)}.${w.in}`).join(', ')}` : `${p.key} (not wired inside)`;
      const parts = [h('span', { class: 'dot' })];
      if (shown) parts.push(h('span', { class: 'name', 'data-help': dir + ':' + p.key }, p.key)); // (what it does inside: clusterPort)
      if (dir === 'out') parts.reverse();
      if (pinned(P)) parts.push(h('span', { class: 'grip', 'data-help': 'ui:edgegrip' }, '⠿'));
      const off = P && n0[dir === 'in' ? 'inputs' : 'outputs'].find(q => q.name === p.key)?.off;
      return h('div', { class: `port ${dir} ${p.kind === 'blank' ? 'blank' : /\d/.test(p.kind) ? 'pin bus' : 'pin'} implicit` + (shown ? ' named' : '') + (pinned(P) ? ' pinned' : '') + (off ? ' off' : ''), 'data-port': p.key, 'data-kind': p.kind,
        'data-help': shown || P ? 'ui:edgeport' : 'ui:implicit', 'data-tip': tip }, ...parts);
    }))));
  }
  if (n.type === 'cluster') {
    el.classList.toggle('unfolded', !!n.unfolded); el.classList.toggle('opaque', isOpaque(n));
    el.classList.toggle('framecard', isFrameCard(n));
    if (isFrameCard(n)) el.style.setProperty('--tint', tintOf(n));
  }

  const body = h('div', { class: 'body' });
  widgets[n.ui]?.body?.(n, body);
  el.append(body);
  if (n0.note && n0.type !== 'note') el.append(h('div', { class: 'cardnote', 'data-help': 'ui:cardnote', 'data-help-type': 'app' }));
  sizeCard(el, n0); // (n0: its rows are found from the node again)
  return el;
}

// Widgets draw the body of UI nodes. build() runs when the graph is
// redrawn; param() when one value changes; view() ~30×/s with live data.
// setText changes an element's text only when it differs. Widgets refresh
// 30 times a second; rewriting a button's label each time replaces the
// text node under the pointer, and Safari then drops the click if it
// happens between press and release: buttons seemed to need several tries.
function setText(el, s) {
  if (el && el.textContent !== s) el.textContent = s;
}

// setLine: setText for a live status line (class "line": one line of
// fixed height that never changes the node's size, which layout depends
// on); the full text shows on hover when it doesn't fit.
function setLine(el, s) {
  setText(el, s);
  if (el && el.title !== s) el.title = s;
}

// The cards that aren't parts: groups, their pins, notes (the parts:
// parts.js). body() draws below the pins, view() brings live data.
const BUS_KINDS = ['pin', ...[2, 3, 4, 5, 6, 7, 8, 12, 16, 24, 32].map(b => 'pin' + b)];
Object.assign(widgets, {
  cluster: {
    body(n, body) {
      const inner = kids(n.id).filter(x => !isPortNode(x));
      const faces = facesStrip(n);
      if (isOpaque(n)) { if (faces) body.append(faces); return; } // (no miniature)
      // The contents as a miniature (a frame of their own, see layoutFrames).
      const wires = document.createElementNS(svgNS, 'svg');
      wires.setAttribute('class', 'miniwires');
      const cs = foldedBox(n);
      const grip = h('div', { class: 'minigrip', 'data-help': 'ui:resize' });
      grip.addEventListener('pointerdown', e => resizeCard(e, n.id));
      grip.addEventListener('dblclick', e => {
        e.stopPropagation();
        const m = nodeById(n.id);
        if (!m || (!m.cardw && !m.cardh)) return;
        m.cardw = m.cardh = 0;
        layoutFrames();
        actOn(n.id);
        send({ op: 'cardsize', node: n.id, w: 0, h: 0 });
      });
      body.append(h('div', { class: 'mini', 'data-help': isFrameCard(n) ? 'ui:framearea' : 'ui:mini', style: `width:${cs.w}px;height:${cs.h}px` },
        h('div', { class: 'miniframe' }, wires, ...inner.filter(wanted).map(buildNode)), isFrameCard(n) ? null : grip));
      if (faces) body.append(faces);
    },
  },

  cport: {
    body(n, body) {
      const kind = n.settings?.kind || ''; // ("": blank until its first wire decides: portKinds)
      body.append(h('div', { class: 'cportw' },
        h('select', { 'data-help': 'ui:kind', onchange: e => send({ op: 'configure', node: n.id, settings: { kind: e.target.value } }) },
          ['', ...BUS_KINDS].map(k => h('option', { value: k, selected: k === kind ? '' : null }, k === '' ? 'any' : k === 'pin' ? 'one wire' : k.slice(3) + ' wires'))),
        h('span', { class: 'dim' }, n.parent ? (n.type === 'cin' ? '← from outside' : '→ to outside') : 'only useful inside a group')));
    },
  },

  note: {
    body(n, body) {
      const lines = noteLines(n.note || 'Double-click to write.', NOTE.cardW - 2 * CARD.border - 16);
      body.append(h('div', { class: 'notecard' + (n.note ? '' : ' empty'), 'data-help': 'ui:text' }, ...lines.map(l => h('div', {}, l || '\u00a0'))));
    },
  },
});

function setParam(node, param, value) { send({ op: 'set', node, param, value }); }

// ---- Card sizes ----
// Every card's size comes from the node's data: its ports, its open
// input groups, a few structural settings and the lines of its text. The
// card is drawn at exactly that size, and the layout (ELK) is given the
// same numbers, so nothing a widget shows while playing (a counter
// passing 100, a status line) can move a card or a wire.
const CARD = {
  border: 1,    // around the card
  title: 25,    // title bar (13 px text, 4 px above and below)
  row: 18,      // one port row or group header
  gap: 3,       // between rows
  pad: 4,       // above and below the rows
  colGap: 14,   // between the inputs and the outputs
  bodyPad: 12,  // above (4) and below (8) a widget
  minW: 140,
  step: 10,     // widths go up in steps of 10 px: a name a letter longer rarely changes them
  titleMax: 260, // longer titles are cut with "…"
};
// Text widths in the page's fonts (text metrics only: the page's layout
// is never asked).
const textW = (() => {
  const ctx = document.createElement('canvas').getContext('2d'), cache = new Map();
  let family = null;
  return (text, font) => {
    family ??= getComputedStyle(document.body).fontFamily;
    const k = font + '\n' + text;
    let w = cache.get(k);
    if (w === undefined) { ctx.font = `${font} ${family}`; w = ctx.measureText(text).width; cache.set(k, w); }
    return w;
  };
})();
// A menu input's width: its longest choice (the chosen one can change
// without changing the card).
// Notes: wrapped into lines here (the same text widths the cards use),
// so the layout knows a note's height without asking the page; drawn
// line by line, never wrapped by the browser.
const NOTE = { font: '11px', line: 14, pad: 5, cardW: 240 };
const noteCache = new Map();
function noteLines(text, width) {
  const k = width + '\n' + text;
  let out = noteCache.get(k);
  if (out) return out;
  out = [];
  for (const para of text.split('\n')) {
    let line = '';
    for (const word of para.split(/(\s+)/)) {
      const next = line + word;
      if (!line || textW(next, NOTE.font) <= width) { line = next; continue; }
      out.push(line.trimEnd());
      line = word.trimStart();
    }
    // A word longer than the line: cut it.
    while (textW(line, NOTE.font) > width && line.length > 1) {
      let i = line.length - 1;
      while (i > 1 && textW(line.slice(0, i), NOTE.font) > width) i--;
      out.push(line.slice(0, i));
      line = line.slice(i);
    }
    out.push(line);
  }
  if (noteCache.size > 2000) noteCache.clear();
  noteCache.set(k, out);
  return out;
}
const noteHeight = lines => lines.length * NOTE.line + 2 * NOTE.pad;

// valueRow: one line under the pins: a value with its unit (typed as
// people write them: 4k7, 100n), a menu, or a choice that changes the
// part itself (how many bits).
function valueRow(n, r) {
  const label = h('span', { class: 'vn' }, r.choice?.label || r.name);
  if (r.choice) {
    const now = n.settings?.[r.name] ?? '';
    return h('div', { class: 'vrow', 'data-help': 'ui:' + r.name, 'data-help-type': CHOICE_HELP.has(r.name) ? 'common' : n.type }, label,
      h('select', { onchange: e => { actOn(n.id); send({ op: 'configure', node: n.id, settings: { [r.name]: e.target.value } }); } },
        r.choice.options.map(o => h('option', { value: o, selected: o === now ? '' : null }, o))));
  }
  const p = r.val;
  if (p.options?.length) return h('div', { class: 'vrow', 'data-help': 'in:' + p.name }, label,
    h('select', { class: 'opt', 'data-val': p.name, onchange: e => setParam(n.id, p.name, +e.target.value) }, p.options.map((o, k) => h('option', { value: k, selected: Math.round(p.value) === k ? '' : null }, o))));
  return h('div', { class: 'vrow', 'data-help': 'in:' + p.name }, label, h('input', {
    class: 'val', 'data-val': p.name, value: showVal(p), spellcheck: 'false',
    onchange: e => {
      const v = parseEng(e.target.value), q = nodeById(n.id)?.inputs.find(x => x.name === p.name) || p;
      if (Number.isNaN(v)) { toast(`"${e.target.value}" is no value: write it like 4700, 4.7k, 4k7 or 100n.`); e.target.value = showVal(q); return; }
      setParam(n.id, p.name, q.max > q.min ? Math.max(q.min, Math.min(q.max, v)) : v);
      e.target.value = eng(v, p.unit || '');
    },
    onkeydown: e => { if (e.key === 'Enter') e.target.blur(); },
  }));
}
const CHOICE_HELP = new Set(['bits', 'inputs', 'addr', 'each']);

// geometry: a part's card inside, from its data: where its pins are
// (heights in the pin area), the place of its drawing, its values. Pins a
// symbol names stand where the symbol has them; others in rows.
const VAL = { row: 21, w: 92, pad: 4 };
const BARE = new Set(['junction', 'ground', 'label']); // (no title bar: the drawing says it all)
let geoCache = new WeakMap();
function geometry(n0) {
  let g = geoCache.get(n0);
  if (g) return g;
  let n = n0;
  if (n.parent && n.type === 'cin') n = { ...n, inputs: [] };
  if (n.parent && n.type === 'cout') n = { ...n, outputs: [] };
  if (isOpaque(n)) n = opaqueRows(n);
  else if (n.type === 'cluster') n = { ...n, inputs: [], outputs: [] }; // (its ports are rows on its edges)
  const L = n.inputs.filter(p => p.kind !== 'value'), R = n.outputs;
  const w = widgets[n.ui], [mw, mh] = w?.size ? w.size(n) : [0, 0];
  const sym = n.ui === 'cluster' ? null : w?.mid && symbolOf(n);
  const nameW = p => Math.ceil(textW(p.shown || p.name, '11px')) + 12;
  const names = n.ui !== 'dot' && (!sym || L.length + R.length > 2 && !/^(not|and|or|nand|nor|xor|xnor)$/.test(n.type));
  const lw = names ? Math.max(0, ...L.map(nameW)) : 0, rw = names ? Math.max(0, ...R.map(nameW)) : 0;
  const rowsH = k => k * CARD.row + Math.max(0, k - 1) * CARD.gap;
  const bare = BARE.has(n.type), title = bare ? 0 : CARD.title;
  const pad = n.type === 'junction' ? 1 : CARD.pad;
  const H = Math.max(rowsH(Math.max(L.length, R.length)), mh, n.type === 'junction' ? 12 : 0);
  const { rows: vals, more } = valueRows(n);
  const label = r => textW(r.choice?.label || r.name, '11px');
  const valsW = Math.max(0, ...vals.map(r => 16 + label(r) + 8 + (r.choice ? 58 : r.val.options?.length ? Math.max(VAL.w - 20, 30 + Math.max(...r.val.options.map(o => textW(o, '11px')))) : VAL.w)));
  const ins = new Map(), outs = new Map();
  const my = pad + (H - mh) / 2;
  for (const [list, map] of [[L, ins], [R, outs]]) {
    const top = pad + (H - rowsH(list.length)) / 2;
    list.forEach((p, i) => map.set(p.name, sym?.pins[p.name] ? my + sym.pins[p.name][1] : top + i * (CARD.row + CARD.gap) + CARD.row / 2));
  }
  const valsH = vals.length * VAL.row + (more ? 15 : 0) + (vals.length || more ? VAL.pad : 0);
  // (a junction is one point: both pins in the middle of a card of 1 px)
  if (n.type === 'junction') for (const m of [ins, outs]) for (const k of m.keys()) m.set(k, 0.5 - CARD.border);
  g = { ins, outs, L, R, names, lw, rw, mw, mh, my, H: H + 2 * pad, title, vals, more, valsW, valsH, sym, leads: [], mx: 0 };
  geoCache.set(n0, g);
  return g;
}

// nodeSize: a card's size from its data; geo: a part's inside.
function nodeSize(n) {
  const g = geometry(n), group = n.type === 'cluster';
  if (n.type === 'junction') return { w: 1, h: 1, body: 0, portsH: 0, note: null, noteH: 0, geo: g };
  const portsH = n.type === 'note' ? 0 : g.H;
  let titleW = 16 + textW(n.label || n.title || n.type, '600 12px');
  if (n.label && group) titleW += 4 + textW(n.title || '', '12px');
  if (hasFrame(n)) titleW += 23; // the chevron
  if (group) titleW += 22; // the menu button
  let wW = 0, bodyH = -1;
  if (group) { const c = clusterBody(n); wW = c.w; bodyH = c.h; }
  else if (n.type === 'note') { wW = NOTE.cardW; bodyH = noteLines(n.note || 'Double-click to write.', NOTE.cardW - 2 * CARD.border - 16).length * NOTE.line; }
  else if (n.ui === 'cport') { wW = 140; bodyH = 57; }
  else { const b = widgets[n.ui]?.bodyH; bodyH = (typeof b === 'function' ? b(n) : b) ?? -1; }
  const side = Math.max(g.lw, g.rw);
  // (a symbol stands in the middle of its card, a chip's display between its columns)
  const midW = g.mw ? (g.sym ? g.mw + 2 * Math.max(0, side - 8) : g.lw + g.mw + g.rw + 8) : g.lw + g.rw + (g.lw && g.rw ? CARD.colGap : 0);
  const least = group ? CARD.minW : g.title ? 64 : 0;
  const inner = Math.max(least, g.title ? Math.min(CARD.titleMax, titleW) : 0, midW, g.valsW) + 2 * CARD.border;
  const w = Math.max(g.title ? Math.ceil(inner / CARD.step) * CARD.step : Math.ceil(inner), wW);
  // The drawing's place, now the width is known, and the leads to it.
  const W = w - 2 * CARD.border;
  g.mx = g.sym ? (W - g.mw) / 2 : g.lw + (W - g.lw - g.rw - g.mw) / 2;
  g.leads = [];
  let k = 0;
  if (g.sym) for (const [list, left] of [[g.L, true], [g.R, false]]) for (const p of list) {
    const q = g.sym.pins[p.name];
    if (q) { const x = W / 2 - g.sym.w / 2 + q[0], y = g.my + q[1]; g.leads.push({ k, bus: (p.bits || 1) > 1, d: left ? `M0,${y}H${x}` : `M${x},${y}H${W}` }); }
    k++;
  }
  const body = bodyH >= 0 ? bodyH + CARD.bodyPad : 0;
  // A note at the bottom, only when there is one (a Note card's text is its body).
  const note = n.note && n.type !== 'note' ? noteLines(n.note, w - 2 * CARD.border - 2 * NOTE.pad) : null;
  const noteH = note ? noteHeight(note) : 0;
  return { w, h: 2 * CARD.border + g.title + portsH + g.valsH + body + noteH, body, portsH, note, noteH, geo: group && !isOpaque(n) ? null : g };
}

// Where a pin's dot sits on its card, from data: left pins on the left
// edge, right ones on the right (dots half a pixel inside the card's
// edge); a cluster's edge ports where layoutFrames put them (implicitY).
const DOT_X = 0.5;
const implicitY = new Map(); // "cluster|dir|port" → y on the card
function portOffsetData(n, dir, name) {
  if (!n) return null;
  if (hasFrame(n)) {
    const y = implicitY.get(n.id + '|' + dir + '|' + name);
    return y === undefined ? null : { x: dir === 'in' ? DOT_X : nodeSize(n).w - DOT_X, y };
  }
  const g = geometry(n), y = (dir === 'in' ? g.ins : g.outs).get(name);
  if (y === undefined) return null;
  return { x: dir === 'in' ? DOT_X : nodeSize(n).w - DOT_X, y: CARD.border + g.title + y };
}

// A cluster's box on its card (from data): under the title, between the
// columns of its edge ports (edgeCols).
const clusterBoxAt = n => ({ x: CARD.border + edgeCols(n).l, y: CARD.border + CARD.title + nodeSize(n).portsH + 4 });

// edgeCols: how wide the columns beside the box are (l inputs, r
// outputs): a declared port's name (and an unwired input's value box)
// sits there, between its dot on the card's edge and the box; implicit
// ports are bare dots. h: how tall the box must be at least for every
// row to fit (every row 21 apart, as a card's ports: bare dots too).
const EDGE = { pad: 8, dotW: 14, nameFont: '11px', named: 21, dot: 21, stub: 3, nameIn: 10, nameOut: 11 };
// edgeRowW: how wide a declared port's row is, from the card's edge in:
// dot, name, an unwired input's value box.
const edgeRowW = (n, dir, key, P) => EDGE.dotW + textW(key, EDGE.nameFont) + 6;
function edgeCols(n) {
  let l = EDGE.pad, r = EDGE.pad, hl = 0, hr = 0;
  const ip = implicitPorts.get(n.id);
  for (const dir of ['in', 'out']) for (const p of ip?.[dir] || []) {
    const P = p.named && nodeById(p.named), shown = P && !anon(P);
    if (dir === 'in') hl += shown ? EDGE.named : EDGE.dot; else hr += shown ? EDGE.named : EDGE.dot;
    if (!shown) continue;
    const w = edgeRowW(n, dir, p.key, P);
    if (dir === 'in') l = Math.max(l, Math.ceil(w)); else r = Math.max(r, Math.ceil(w));
  }
  return { l, r, h: Math.max(hl, hr) + 18 };
}

// A cluster's body: its box (folded: the card size; unfolded: its
// contents, see layoutFrames) and the row of buttons under it.
const clusterBody = n => {
  const f = facesBox(n);
  if (isOpaque(n)) return f.h ? f : { w: 0, h: -1 }; // (no miniature: rows only, and its faces)
  const g = clusterBoxes.get(n.id) || foldedBox(n), c = edgeCols(n);
  return { w: Math.max(Math.ceil(g.w) + c.l + c.r + 2 * CARD.border, f.w), h: Math.ceil(g.h) + 6 + f.h }; // (the box's margin below)
};

// Show on card: a folded group's card shows the widgets of the nodes
// inside it switched to "Show on card" (Slider, Toggle …), below its
// miniature (an opaque one: below its rows), each under its node's name,
// working as the node's own (the same values, sent to the same node).
// Not on an open group: there the node itself is at hand. Which
// widgets, and a face's own height where it shows less than the card
// (a Slider: its bar and number, not its range settings).
const FACE_UIS = new Set(['switch', 'push', 'bits', 'pot', 'led', 'lamp', 'number', 'seven', 'volt', 'amp', 'scope', 'xyscope', 'watch', 'terminal', 'speaker', 'clock', 'video', 'pad', 'keys']);
const FACE = { head: 16, gap: 6 };
const facesOf = n => n.type === 'cluster' && !n.unfolded && !isFrameCard(n)
  ? kids(n.id).filter(x => x.oncard && FACE_UIS.has(x.ui)).sort((a, b) => a.y - b.y || a.x - b.x) : [];
// faceSize: [card width it needs, its height: name line + widget]
const faceSize = x => { const [w, h] = widgets[x.ui].size(x); return [w + 16, FACE.head + h + (widgets[x.ui].bodyH || 0)]; };
const facesBox = n => {
  const fs = facesOf(n).map(faceSize);
  return fs.length ? { w: Math.max(...fs.map(f => f[0])), h: fs.reduce((a, f) => a + f[1], 0) + FACE.gap * (fs.length - 1) } : { w: 0, h: 0 };
};
function facesStrip(n) {
  const fs = facesOf(n);
  if (!fs.length) return null;
  return h('div', { class: 'faces', style: `gap:${FACE.gap}px` }, ...fs.map(x => {
    const [, fh] = faceSize(x), wb = h('div', { class: 'facebody', style: `height:${fh - FACE.head}px` });
    const [mw, mh] = widgets[x.ui].size(x), mid = h('div', { class: 'facemid', style: `width:${mw}px;height:${mh}px` });
    widgets[x.ui].mid(x, mid);
    wb.append(mid);
    widgets[x.ui].body?.(x, wb);
    return h('div', { class: 'face', 'data-face': x.id, 'data-id': x.id, 'data-help': 'ui:face', style: `height:${fh}px` },
      h('div', { class: 'facehead' }, x.label || x.title), wb);
  }));
}
// faceEls: the faces of a node on group cards (to update with it).
const faceEls = id => nodesEl.querySelectorAll(`.face[data-face="${CSS.escape(id)}"]`);
const clusterBoxes = new Map(); // id → the box's present size (layoutFrames)

// sizeCard draws a card at its size.
function sizeCard(el, n, text) {
  const s = nodeSize(n, text);
  el.style.width = s.w + 'px';
  el.style.height = s.h + 'px';
  const note = el.querySelector(':scope > .cardnote');
  if (note && s.note && note.dataset.k !== s.note.join('\n')) {
    note.dataset.k = s.note.join('\n');
    note.style.height = s.noteH + 'px';
    note.replaceChildren(...s.note.map(l => h('div', {}, l || '\u00a0')));
  }
  const ports = el.querySelector(':scope > .ports'), body = el.querySelector(':scope > .body');
  if (ports) ports.style.height = s.portsH + 'px';
  if (body && s.body) body.style.height = s.body + 'px';
  return s;
}

function dbWidth(db) { return Math.max(0, Math.min(100, (db + 60) / 60 * 100)) + '%'; }

// showView brings a card (or a face on a group's card) up to date with
// what the engine measures: its drawing, the colours of its leads and
// pins, and a warning when something is wrong with it.
function showView(el, n, v) {
  if (!v) return;
  widgets[n.ui]?.view?.(el, v.x || {}, v, n);
  if (v.v) {
    for (const l of el.querySelectorAll(':scope > .ports > .leads > .lead')) if (!l.classList.contains('bus')) {
      const c = voltColor(v.v[+l.dataset.pin] || 0);
      if (l.__c !== c) l.style.stroke = l.__c = c;
    }
  }
  const w = el.querySelector(':scope > .warn');
  if (w) { w.hidden = !v.warn; setText(w, v.warn ? '⚠ ' + v.warn : ''); if (v.warn) w.dataset.tip = v.warn; el.classList.toggle('trouble', !!v.warn); }
  if (progEd?.dataset.id === n.id) setText(progEd.querySelector('.progerr'), v.warn || '');
}

function onParam(m) {
  const n = nodeById(m.node);
  if (!n) return;
  if (n.params && m.param in n.params) n.params[m.param] = m.value;
  const port = n.inputs.find(p => p.name === m.param && p.value !== undefined);
  if (!port) return;
  port.value = m.value;
  const el = nodesEl.querySelector(`.node[data-id="${m.node}"]`);
  const box = el?.querySelector(`:scope > .vals [data-val="${CSS.escape(m.param)}"]`);
  if (box && document.activeElement !== box) box.value = box.tagName === 'SELECT' ? String(Math.round(m.value)) : showVal(port);
  const w = widgets[n.ui];
  if (el && w?.param) w.param(n, el, m.param, m.value);
  else if (el && SYMBOLS[n.type] && port.options) redrawMid(n, el); // (a generator's wave, an LED's colour)
  if (n.type === 'resistor') for (const e of [el, ...faceEls(n.id)]) paintRings(n, e?.querySelector('.sym-resistor'));
  if (w?.param) for (const f of faceEls(n.id)) w.param(n, f, m.param, m.value);
}

function onView(m) {
  window.__viewIds = Object.keys(m.views || {}); // for the tests
  let first = false;
  for (const id of window.__viewIds) if (!seenView.has(id)) { seenView.add(id); first = true; }
  if (first) queueDetail(); // stop asking for those
  if (m.wires) { wireNow = m.wires; paintWires(); }
  for (const [id, v] of Object.entries(m.views || {})) {
    const n = nodeById(id);
    if (!n) continue;
    const el = nodesEl.querySelector(`.node[data-id="${id}"]`);
    lastViews.set(id, { ui: n.ui, v });
    try { if (el) showView(el, n, v); for (const f of faceEls(id)) showView(f, n, v); } catch (err) { (window.__viewErrors ||= []).push(n.type + ': ' + err); console.error('view ' + n.type + ': ' + err); }
  }
  if (m.sim) showSim(m.sim);
  showProbe();
  const toDb = pk => pk > 0 ? 20 * Math.log10(pk) : -90;
  $('#outBar').style.width = dbWidth(toDb(m.master.outPeak));
  if (m.master.clips > lastClips) clipUntil = performance.now() + 1000;
  lastClips = m.master.clips;
  $('#clip').style.visibility = performance.now() < clipUntil ? 'visible' : 'hidden';
  $('#sound').hidden = !graph.nodes.some(n => n.type === 'speaker');
  const e = m.engine;
  if (e) {
    $('#muted').hidden = !e.Muted;
    setText($('#mutedDevices'), e.Devices ? ` (now: ${e.Devices})` : '');
    $('#callmode').hidden = !(e.Input && e.InputRate > 0 && e.InputRate <= 16000);
    setText($('#callRate'), String(e.InputRate || ''));
  }
}

// ------------------------------------------------- time, and the wires live

// How fast simulated time runs: seconds of it per real second.
const SPEEDS = [[100, '100 × faster'], [10, '10 × faster'], [1, 'real time'], [0.1, '1/10 speed'], [0.01, '1/100 speed'], [1e-3, '1 ms per second'], [1e-4, '100 µs per second'], [1e-5, '10 µs per second'], [1e-6, '1 µs per second'], [1e-7, '100 ns per second'], [1e-8, '10 ns per second']];
let simNow = null, slowSince = 0;
function showSim(s) {
  simNow = s;
  const b = $('#playBtn');
  setText(b, s.paused ? '▶ Run' : '⏸ Pause');
  b.classList.toggle('on', !s.paused);
  $('#stepBtn').disabled = !s.paused;
  const sel = $('#speedSel');
  if (document.activeElement !== sel) {
    const key = String(+s.speed.toPrecision(3));
    if (sel.value !== key) {
      if (![...sel.options].some(o => o.value === key)) sel.append(h('option', { value: key }, s.speed >= 1 ? key + ' × faster' : live(s.speed, 's') + ' per second'));
      sel.value = key;
    }
  }
  const t = s.t;
  setText($('#simTime'), t >= 3600 ? `${Math.floor(t / 3600)}:${String(Math.floor(t / 60) % 60).padStart(2, '0')}:${String(Math.floor(t % 60)).padStart(2, '0')}` : t >= 10 ? t.toFixed(1) + ' s' : live(t, 's', 1e-12));
  // Too much to work out in time: say how fast it really goes.
  const slow = !s.paused && s.ratio > 0 && s.ratio < 0.85 * s.speed;
  if (!slow) slowSince = 0; else slowSince ||= performance.now();
  const say = s.failing ? 'no solution: check the circuit' : slow && performance.now() - slowSince > 1000 ? `${+(s.ratio / s.speed * 100).toPrecision(2)} %` : '';
  setText($('#simSlow'), say);
  $('#simSlow').classList.toggle('bad', !!s.failing);
  const vdd = $('#vddIn');
  if (document.activeElement !== vdd) { const x = eng(s.vdd, 'V'); if (vdd.value !== x) vdd.value = x; }
}
for (const [v, t] of SPEEDS) $('#speedSel').append(h('option', { value: String(v) }, t));
$('#speedSel').onchange = e => { send({ op: 'sim', name: 'speed', num: +e.target.value }); e.target.blur(); };
$('#playBtn').onclick = () => send({ op: 'sim', name: 'paused', num: simNow?.paused ? 0 : 1 });
$('#stepBtn').onclick = () => send({ op: 'simstep' });
$('#restartBtn').onclick = () => send({ op: 'restart' });
$('#checkBtn').onclick = () => send({ op: 'check' });
$('#vddIn').onchange = e => { const v = parseEng(e.target.value); if (v > 0) send({ op: 'sim', name: 'vdd', num: v }); e.target.blur(); };
$('#vddIn').onkeydown = e => { if (e.key === 'Enter') e.target.blur(); };

// Faults: what "Check" found, each one a click away from its part.
function showFaults(list) {
  $('#faults')?.remove();
  const box = h('div', { id: 'faults' }, h('div', { class: 'fhead' }, h('b', {}, list.length ? `${list.length} thing${list.length > 1 ? 's' : ''} to look at` : '✓ Nothing wrong found'), h('button', { onclick: () => box.remove() }, '✕')),
    ...list.map(f => h('div', { class: 'fault', onclick: () => { if (f.node && nodeById(f.node)) { select({ kind: 'node', id: f.node }); goToParts([f.node]); } } },
      f.node ? h('b', {}, (nodeById(f.node)?.label || nodeById(f.node)?.title || f.node) + (f.pin ? ' · ' + f.pin : '') + ' ') : null, f.text)));
  canvas.append(box);
  if (!list.length) setTimeout(() => box.remove(), 2500);
}
// goToParts brings parts of one group (or of the top level) into view, from
// anywhere: out if need be, then into group after group; no further than
// needed, and not at all if they can be read already.
let goingTo = 0;
async function goToParts(ids) {
  ids = ids.filter(nodeById);
  if (!ids.length) return;
  const mine = ++goingTo; // (a newer call takes over)
  const inWindow = id => {
    const r = nodeEl(id)?.getBoundingClientRect(), c = canvas.getBoundingClientRect();
    return r && r.width > 0 && r.left >= c.left && r.right <= c.right && r.top >= c.top && r.bottom <= c.bottom ? r : null;
  };
  const readable = () => ids.every(id => inWindow(id)?.width >= 70);
  const calm = async () => {
    for (let i = 0; i < 40; i++) { await new Promise(r => setTimeout(r, 50)); if (!zooming && !anim && !layingOut) break; }
    await new Promise(r => setTimeout(r, 200)); // (what came into view gets built)
  };
  if (readable()) return;
  const chain = frameChain(ids[0]).filter(f => f).reverse(); // from the outside in
  if (base && !chain.includes(base) || !nodeEl(ids[0]) && !chain.some(nodeEl)) { fitView(); await calm(); }
  for (const f of chain) {
    if (mine !== goingTo) return;
    if (readable()) return;
    if (chain.includes(base) && chain.indexOf(f) <= chain.indexOf(base)) continue; // (in there already)
    zoomToCard(f); await calm();
  }
  if (mine !== goingTo || readable()) return;
  if (ids.some(id => !nodeEl(id)) && !chain.length) { fitView(); await calm(); }
  const rs = ids.map(id => nodeEl(id)?.getBoundingClientRect()).filter(r => r?.width);
  if (!rs.length || mine !== goingTo || readable()) return;
  const x0 = Math.min(...rs.map(r => r.left)), x1 = Math.max(...rs.map(r => r.right)), y0 = Math.min(...rs.map(r => r.top)), y1 = Math.max(...rs.map(r => r.bottom));
  glideTo({ left: x0, top: y0, width: x1 - x0, height: y1 - y0 }, Math.max(1, 220 / Math.max(...rs.map(r => r.width))));
}
// pointAt: go to parts and let them light up for a while (the tutor points).
const pointed = new Set();
let pointTimer;
async function pointAt(ids) {
  const mark = () => { for (const el of nodesEl.querySelectorAll('.node')) el.classList.toggle('pointed', pointed.has(el.dataset.id)); };
  clearTimeout(pointTimer);
  pointed.clear(); for (const id of ids) pointed.add(id);
  mark();
  await goToParts(ids);
  mark();
  clearTimeout(pointTimer);
  pointTimer = setTimeout(() => { pointed.clear(); mark(); }, 8000);
}

// paintWires: every wire in the colour of its voltage (a bus in the
// colour of numbers), red where two outputs fight, dashed where nothing
// drives it; and dots that move with the current.
let wireNow = null, wireAt = new Map(), wireFor = null;
const wireKey = w => w.from + '|' + w.out + '|' + w.to + '|' + w.in;
const look = w => { const i = wireAt.get(wireKey(w)); return i === undefined || !wireNow || wireNow.v[i] === undefined ? null : { v: wireNow.v[i], a: wireNow.a[i], s: wireNow.s[i] }; };
let flowOn = localStorage.getItem('deeptronics.flow') !== '0';
let flowing = [];
function paintWires() {
  if (!wireNow || wireNow.v.length !== graph.wires.length) return; // (of another state: the next one fits)
  if (wireFor !== graph) { wireFor = graph; wireAt = new Map(graph.wires.map((w, i) => [wireKey(w), i])); }
  let top = 1;
  wireNow.v.forEach((v, i) => { if (!(wireNow.s[i] & 4) || Math.abs(v) <= 60 && !isBus(graph.wires[i])) top = Math.max(top, Math.abs(v)); });
  vref = top > vref ? top : vref + (top - vref) * 0.03;
  legendVolts();
  flowing = [];
  for (const svg of [wiresEl, ...nodesEl.querySelectorAll('.miniwires')]) for (const g of svg.children) {
    const w = g.__wire, x = w && look(w);
    if (!x) continue;
    const bus = isBus(w), c = x.s & 2 ? '' : bus ? '' : voltColor(x.v);
    const cls = (x.s & 2 ? 'fight' : '') + (x.s & 1 ? ' floating' : '');
    if (g.__c !== c) { g.__c = c; g.style.color = c; }
    if (g.__s !== cls) { g.__s = cls; g.classList.toggle('fight', !!(x.s & 2)); g.classList.toggle('floating', !!(x.s & 1)); }
    if (g.tagName !== 'g') continue;
    let a = 0;
    if (!bus) for (const q of g.__wires || [w]) a += look(q)?.a || 0;
    if (flowOn && Math.abs(a) > 2e-7) {
      if (!g.__flow) { g.__flow = svgPath(g.firstChild.getAttribute('d'), 'flow'); g.append(g.__flow); g.__ph = 0; }
      // (what you can tell apart is a ratio: ten times the current, one
      // step faster; the direction is the current's, plus to minus)
      g.__sp = Math.sign(a) * Math.min(75, 9 * Math.log10(Math.abs(a) / 1e-7));
      flowing.push(g);
    } else if (g.__flow) { g.__flow.remove(); g.__flow = null; }
  }
  if (flowing.length && !flowLoop) { flowLoop = true; flowT = performance.now(); requestAnimationFrame(moveDots); }
}
const isBus = w => wireKind(w) !== 'pin';
let flowLoop = false, flowT = 0;
function moveDots(t) {
  const dt = Math.min(0.1, (t - flowT) / 1000);
  flowT = t;
  if (!flowing.length || flowing.length > 500) { flowLoop = false; return; }
  if (!simNow?.paused) for (const g of flowing) if (g.__flow) { g.__ph = (g.__ph - g.__sp * dt) % 14; g.__flow.style.strokeDashoffset = g.__ph.toFixed(1); }
  requestAnimationFrame(moveDots);
}
$('#flowBtn').classList.toggle('on', flowOn);
$('#flowBtn').onclick = e => { flowOn = !flowOn; localStorage.setItem('deeptronics.flow', flowOn ? '1' : '0'); e.currentTarget.classList.toggle('on', flowOn); paintWires(); };

// The legend: what the wires' looks mean. The samples are drawn by the
// same styles as the real wires; the scale shows the volts of now.
const LEGEND = [
  ['bus', 'Thick, turquoise', 'a bus: several wires that carry a number'],
  ['flow', 'Moving dots', 'current, from plus to minus, as in every schematic. (The electrons move the other way.) One step faster is ten times as much'],
  ['floating', 'Dashed', 'nothing drives this wire'],
  ['fight', 'Red, flashing', 'two outputs fight: really a short circuit'],
  ['off', 'Faint, dotted', 'a pin is cut off, so it carries nothing'],
  ['dead', 'Red stub with ✕', 'a dead wire: its pin is gone, or the ends have different numbers of bits'],
];
function wireSample(kind) {
  const svg = document.createElementNS(svgNS, 'svg'), g = document.createElementNS(svgNS, 'g');
  svg.setAttribute('class', 'miniwires sample');
  g.setAttribute('class', 'wire ' + kind);
  g.append(svgPath(kind === 'dead' ? 'M4,8 H30 M36,4 l8,8 m0,-8 l-8,8' : 'M2,8 H46', kind === 'bus' ? 'bus' : ''));
  if (kind === 'flow') g.append(svgPath('M2,8 H46', 'flow'));
  if (kind === 'flow' || kind === 'floating' || kind === 'off') g.style.color = voltColor(vref * 0.7);
  svg.append(g);
  return svg;
}
let legend = null;
function showLegend(on) {
  localStorage.setItem('deeptronics.legend', on ? '1' : '0');
  $('#legendBtn').classList.toggle('on', on);
  legend?.remove(); legend = null;
  if (!on) return;
  const steps = Array.from({ length: 21 }, (_, i) => voltColor(vref * (i / 10 - 1)));
  legend = h('div', { id: 'legend' },
    h('div', { class: 'fhead' }, h('b', {}, 'What the wires show'), h('button', { onclick: () => showLegend(false) }, '✕')),
    h('div', { class: 'scale' }, h('div', { class: 'ramp', style: `background: linear-gradient(90deg, ${steps.join(',')})` }),
      h('div', { class: 'volts' }, h('span', {}), h('span', {}, '0 V'), h('span', {})),
      h('div', { class: 'dim' }, 'The colour is the voltage; full colour is the highest in this circuit now. Digital: 0 is grey, 1 is warm.')),
    ...LEGEND.map(([kind, looks, means]) => h('div', { class: 'row' }, wireSample(kind), h('span', {}, h('b', {}, looks + ':'), ' ' + means))),
    h('div', { class: 'dim foot' }, 'Point at a wire to read its values.'));
  // (the canvas below must not pan, zoom or add a part)
  for (const t of ['pointerdown', 'mousedown', 'dblclick', 'wheel', 'contextmenu']) legend.addEventListener(t, e => e.stopPropagation());
  canvas.append(legend);
  legendVolts();
}
function legendVolts() {
  if (!legend) return;
  const [low, , high] = legend.querySelectorAll('.volts span'), top = eng(vref, 'V', 2);
  setText(low, '−' + top); setText(high, '+' + top);
}
$('#legendBtn').onclick = e => { e.currentTarget.blur(); showLegend(!legend); };

// The colour rings on the resistors, on or off (remembered here, in the
// browser: a matter of taste, not part of the circuit).
$('#ringsBtn').classList.toggle('on', ringsOn);
$('#ringsBtn').onclick = e => {
  ringsOn = !ringsOn; localStorage.setItem('deeptronics.rings', ringsOn ? '1' : '0'); e.currentTarget.classList.toggle('on', ringsOn);
  for (const box of nodesEl.querySelectorAll('.sym-resistor')) paintRings(nodeById(box.closest('[data-id]').dataset.id), box);
};

// The probe: what the wire under the pointer carries.
const probe = h('div', { id: 'probe', hidden: '' });
document.body.append(probe);
let probeAt = null;
document.addEventListener('pointermove', e => { probeAt = { x: e.clientX, y: e.clientY }; if (!probe.hidden || hoverWires.length) showProbe(); });
function showProbe() {
  const w = !drag && hoverWires[0], x = w && look(w);
  probe.hidden = !x;
  if (!x) return;
  const bits = +wireKind(w).slice(3) || 1, parts = [];
  if (x.s & 2) parts.push('⚡ two outputs fight');
  if (x.s & 1) parts.push('nothing drives it');
  else if (bits > 1) parts.push(`$${hex(x.v, bits)} = ${digitText(x.v)}`, bits <= 16 ? (x.v >>> 0).toString(2).padStart(bits, '0') : '');
  else parts.push((x.s & 4 ? (x.v > (simNow?.vdd || 5) / 2 ? '1 · ' : '0 · ') : '') + live(x.v, 'V', 1e-6));
  let a = 0;
  for (const q of hoverWires) a += look(q)?.a || 0;
  if (bits === 1 && Math.abs(a) > 1e-12) parts.push(live(Math.abs(a), 'A', 1e-12));
  setText(probe, parts.filter(Boolean).join('   '));
  probe.style.left = Math.min(probeAt.x + 14, innerWidth - 260) + 'px';
  probe.style.top = (probeAt.y > innerHeight - 60 ? probeAt.y - 34 : probeAt.y + 16) + 'px';
}

// -------------------------------------------------------------- wires

// ------------------------------------------------ wires across groups
//
// A wire may join nodes in different groups: a doc wire runs straight
// from a node outside a cluster to one inside it. It is drawn in pieces, one per frame it passes through,
// meeting at the edges of the groups it crosses. Where it crosses, the
// group has an implicit port: one per source output (every wire from
// that output through this group shares it), on the left edge for wires
// coming in, the right edge for wires going out, at the height of its
// partner inside. Pieces that are the same in a frame are drawn once;
// the port shows how many wires go through it.

const IMPLICIT = '§'; // implicit port names start with it (never a real port's)
const implicitKey = w => IMPLICIT + w.from + '|' + w.out;
// A cluster's declared ports are its input and output nodes; they aren't
// drawn as cards inside it but as named rows on its edges (edge ports).
const isPortNode = n => !!n?.parent && (n.type === 'cin' || n.type === 'cout');
const portNameOf = n => n.label || (n.type === 'cin' ? 'in' : 'out');
const portNodes = (cid, dir) => kids(cid).filter(n => n.type === (dir === 'in' ? 'cin' : 'cout'));
const pinned = P => P?.settings?.pinned === '1';
// An opaque group is a plain card: its ports rows at the top, no
// miniature (switchable any time: nothing in it is hidden for good).
const isOpaque = n => n?.type === 'cluster' && n.settings?.opaque === '1';
const hasFrame = n => n?.type === 'cluster' && !isOpaque(n);
// A frame (graph.IsFrame): a group that only keeps nodes together for the
// eye. Always open and editable wherever its level is, no fold, no ports,
// a tint (TINTS; its title bar and a light wash behind its nodes).
const isFrameCard = n => n?.type === 'cluster' && n.settings?.frame === '1';
const TINTS = ['#8b93a1', '#5b8def', '#4fb36b', '#d9b13b', '#e0823d', '#d9534f', '#a46ee0', '#3cb4b4'];
const tintOf = n => TINTS[+(n.settings?.tint || 0)] || TINTS[0];
// opaqueRows: an opaque group's port rows: its declared ports (in their
// order), then a row per wire running straight in or out, named after
// the port inside (dim).
function opaqueRows(n) {
  const ip = implicitPorts.get(n.id), more = dir => (ip?.[dir] || []).filter(p => p.key.startsWith(IMPLICIT)).map(p => ({
    name: p.key, kind: p.kind, implicit: true,
    shown: dir === 'in' ? [...p.wires][0]?.in || 'in' : p.src?.out || 'out',
  }));
  return { ...n, inputs: [...n.inputs, ...more('in')], outputs: [...n.outputs, ...more('out')] };
}
const anon = P => P?.settings?.anon === '1'; // declared (to fix its place) but shown without a name
const endKey = e => (e.border !== undefined ? '[' + e.border : e.node) + '|' + e.port;
let wireSegs = [];             // every piece, see wireSegments
// borders: group → where its crossings were laid out (elkFrame's
// border: heights in its frame, and the columns' distance l/r from its
// nodes). View state, like routes: without it the ports follow their
// partners and the box has its plain padding.
let borders = new Map();
let implicitPorts = new Map(); // group → { in: [...], out: [...] }

// frameChain: the frames that contain node id, innermost first, ending
// with the top level "".
function frameChain(id) {
  const out = [];
  for (let n = nodeById(id), i = 0; n && i < 64; i++) {
    const f = frameOf(n);
    out.push(f);
    if (f === '') break;
    n = nodeById(f);
  }
  return out;
}

// inDrawing: node id is part of the drawing, from data (with culling
// its card may not be built: it's off screen): at the level you're at,
// or inside groups shown with their contents (not opaque), and not a
// group's port node (that's a row on the group's edge, not a card).
function inDrawing(id) {
  const n = nodeById(id);
  if (!n || isPortNode(n)) return false;
  for (let f = frameOf(n), i = 0; f !== cur() && i < 64; i++) {
    const g = nodeById(f);
    if (f === '' || !hasFrame(g)) return false;
    f = frameOf(g);
  }
  return true;
}

// wireSegments cuts every wire into the pieces drawn in each frame. A
// piece's ends are a node's port { node, dir, port } or a group's edge
// seen from inside { border: group, dir, port }. Wires that leave the
// level you're at aren't drawn.
function wireSegments() {
  const segs = [];
  for (const w of graph.wires) {
    const fn = nodeById(w.from), tn = nodeById(w.to);
    if (!fn || !tn) continue;
    // A wire from a cluster's input node starts on the cluster's edge
    // (seen from inside), one into an output node ends there.
    const fromEdge = isPortNode(fn) && fn.type === 'cin', toEdge = isPortNode(tn) && tn.type === 'cout';
    const ca = fromEdge ? [fn.parent, ...frameChain(fn.parent)] : frameChain(w.from);
    const cb = toEdge ? [tn.parent, ...frameChain(tn.parent)] : frameChain(w.to);
    if (!ca.includes(cur()) || !cb.includes(cur())) continue;
    const L = ca.find(f => cb.includes(f)), key = implicitKey(w);
    let a = fromEdge ? { border: fn.parent, dir: 'in', port: portNameOf(fn) } : { node: w.from, dir: 'out', port: w.out };
    for (const F of ca) {
      if (F === L) break;
      segs.push({ fid: F, w, a, b: { border: F, dir: 'out', port: key } });
      a = { node: F, dir: 'out', port: key };
    }
    let b = toEdge ? { border: tn.parent, dir: 'out', port: portNameOf(tn) } : { node: w.to, dir: 'in', port: w.in };
    for (const F of cb) {
      if (F === L) break;
      segs.push({ fid: F, w, a: { border: F, dir: 'in', port: key }, b });
      b = { node: F, dir: 'in', port: key };
    }
    segs.push({ fid: L, w, a, b });
  }
  const merged = new Map();
  for (const sg of segs) {
    sg.key = endKey(sg.a) + '>' + endKey(sg.b);
    const m = merged.get(sg.key);
    if (m) m.wires.push(sg.w);
    else merged.set(sg.key, { ...sg, wires: [sg.w] });
  }
  return [...merged.values()];
}

// findImplicitPorts lists each group's edge ports: its implicit ports
// (wires crossing its edge directly), from the pieces, with the wires
// through each and its partners inside (to place it); and its declared
// ports (input and output nodes), named, wired or not. key: the port's
// name on the card (an implicit one's starts with IMPLICIT).
function findImplicitPorts() {
  const m = new Map();
  const get = (g, dir, key, kind, src) => {
    if (!m.has(g)) m.set(g, { in: [], out: [] });
    const list = m.get(g)[dir];
    let p = list.find(q => q.key === key);
    if (!p) list.push(p = { key, dir, wires: new Set(), inner: [], outer: [], kind, src });
    return p;
  };
  const kindOf = wireKind;
  for (const G of graph.nodes) {
    if (!hasFrame(G) || !inDrawing(G.id)) continue;
    for (const dir of ['in', 'out']) for (const P of portNodes(G.id, dir)) {
      const p = get(G.id, dir, portNameOf(P), P.settings?.kind || 'blank', null); // (no kind yet: its first wire decides)
      p.named = P.id;
    }
  }
  for (const sg of wireSegs) {
    for (const [e, other] of [[sg.a, sg.b], [sg.b, sg.a]]) {
      if (e.border !== undefined) { const p = get(e.border, e.dir, e.port, kindOf(sg.w), sg.w); p.inner.push(other); sg.wires.forEach(w => p.wires.add(w)); }
      else if (e.port.startsWith(IMPLICIT)) { const p = get(e.node, e.dir, e.port, kindOf(sg.w), sg.w); p.outer.push(other); sg.wires.forEach(w => p.wires.add(w)); }
    }
  }
  return m;
}
// The declared port node behind an edge port (or null: implicit).
const edgePortNode = (cid, dir, key) => key.startsWith(IMPLICIT) ? null : portNodes(cid, dir).find(P => portNameOf(P) === key) || null;

// ------------------------------------------------------------- frames
//
// A frame is the coordinate system of one group's contents.
// The level you're at is the root frame,
// in world (unzoomed canvas) units. A cluster card shows its contents as
// a miniature: a frame of its own, sitting in the card at offset d from
// the card's top-left (in the parent frame's units), at scale s:
//
//   p_parent = card + d + s · p_inner
//
// Node positions are stored in their own frame (n.x, n.y). Everything
// that needs a position elsewhere goes through toRoot / fromRoot, so the
// numbers never depend on how the browser happens to scale the drawing.
const frames = new Map(); // cluster id → { parent, d: {x, y}, s }
const groupG = new Map(); // cluster id → its box and fit as last placed ({ w, h, s, tx, ty })
const frameOf = n => n?.parent || '';

function toRoot(fid, p) {
  while (fid !== base) {
    const f = frames.get(fid), card = nodeById(fid);
    if (!f || !card) return null;
    p = { x: card.x + f.d.x + f.s * p.x, y: card.y + f.d.y + f.s * p.y };
    fid = f.parent;
  }
  return p;
}

function fromRoot(fid, p) {
  const chain = [];
  for (let id = fid; id !== base;) {
    const f = frames.get(id);
    if (!f) return null;
    chain.push([id, f]);
    id = f.parent;
  }
  for (let i = chain.length - 1; i >= 0; i--) {
    const [id, f] = chain[i], card = nodeById(id);
    p = { x: (p.x - card.x - f.d.x) / f.s, y: (p.y - card.y - f.d.y) / f.s };
  }
  return p;
}

// frameScale: how big one unit of frame fid is in root units.
function frameScale(fid) {
  let s = 1;
  for (let id = fid; id !== base;) {
    const f = frames.get(id);
    if (!f) return NaN;
    s *= f.s;
    id = f.parent;
  }
  return s;
}
// toTop: as toRoot, to the top level whatever the base (layout works
// there: what it moves must not depend on which group is drawn as base).
function toTop(fid, p) {
  while (fid !== '') {
    const f = frames.get(fid), card = nodeById(fid);
    if (!f || !card) return null;
    p = { x: card.x + f.d.x + f.s * p.x, y: card.y + f.d.y + f.s * p.y };
    fid = f.parent;
  }
  return p;
}
const topPos = id => { const n = nodeById(id); return n && toTop(frameOf(n), { x: n.x, y: n.y }); };
// topToBase: a point of the top level in the base's units (for what
// lies outside the base, off screen: only its direction matters).
function topToBase(p) {
  const o = toTop(base, { x: 0, y: 0 });
  let s = 1;
  for (let id = base; id !== '';) { const f = frames.get(id); if (!f) return null; s *= f.s; id = f.parent; }
  if (!o) return null;
  return { x: (p.x - o.x) / s, y: (p.y - o.y) / s };
}

// Root (world) ↔ canvas pixels.
const toScreen = p => ({ x: view.x + view.k * p.x, y: view.y + view.k * p.y });
const fromScreen = p => ({ x: (p.x - view.x) / view.k, y: (p.y - view.y) / view.k });

const nodeEl = id => nodesEl.querySelector(`.node[data-id="${CSS.escape(id)}"]`);

// localPortPos: a port's dot in its node's frame.
function localPortPos(nodeId, dir, name) {
  const n = nodeById(nodeId);
  if (!n || !inDrawing(nodeId)) return null; // (not part of the drawing)
  const off = portOffsetData(n, dir, name);
  return off && { x: n.x + off.x, y: n.y + off.y };
}

// Position of a port's dot, in world (root frame: the base's) coordinates.
function portPos(nodeId, dir, name) {
  const p = localPortPos(nodeId, dir, name);
  return p && toRoot(frameOf(nodeById(nodeId)), p);
}

// The miniature in a cluster card: its contents scaled to fit the box,
// centred, never enlarged. MINI is the box (the card's default size).
const MINI = { w: 240, h: 150, pad: 10, minW: 120, minH: 80 };
// A folded card's miniature: its own size if sized by hand.
const cardSize = n => ({ w: n?.cardw || MINI.w, h: n?.cardh || MINI.h });
// foldedBox: the miniature's size, at least as tall as its edge rows need.
const foldedBox = n => { const c = cardSize(n); return { w: c.w, h: Math.max(c.h, edgeCols(n).h) }; };

// Level of detail by a node's size on
// screen, e = view.k × the scales of the frames it's in:
//   below box   a plain box (no text: too small to read)
//   below live  everything drawn, widgets keep their last picture
//   from live   live: the engine sends its views (the watch set)
// Editing inside a folded card goes by the card's cover of the window
// (EDIT), what a card takes by its own size (ACT). Each switch has
// hysteresis: on at its threshold, off only below HYST × it, so zooming
// about near one doesn't make it flicker.
// DETAIL: a card's size on screen (1 = its own size) from which it is
// drawn in full (below: a plain box in its colours), and live (its
// values come from the engine).
const DETAIL = { box: 0.08, live: 0.3 };
// EDIT: a folded group becomes editable when its card covers `in` of the
// window's width or height (wherever it is: half off screen counts too),
// and stays so down to `out` (in at 78 %, out at 60 %
// of that zoom). Inside, small cards take fewer edits (ACT).
const EDIT = { in: 0.78, out: 0.78 * 0.6 };
// (the groups editable now, by id: a card built anew keeps its state)
const editing = new Set();
// ACT: a card's size on screen from which you can draw wires from and to
// its pins (a pin is 11 px: from ~4 px), and type into its fields (you
// can tell there's a letter: 11 px text at ~2.4 px). Moving, selecting,
// deleting and grouping work wherever the group is editable.
const ACT = { wire: 0.36, type: 0.22 };
// cover: how much of the window card n covers (width or height), from
// its data, on screen or not.
function cover(n) {
  const c = canvas.getBoundingClientRect(), sz = nodeSize(n), k = view.k * frameScale(frameOf(n));
  return Math.max(sz.w * k / Math.max(1, c.width), sz.h * k / Math.max(1, c.height));
}
const HYST = 0.85;
const above = (e, t, was) => e >= (was ? t * HYST : t);
// setLod gives a card its level of detail (DETAIL, ACT) for the present
// view. lodWas: each card's last levels, by id, so the hysteresis holds
// when a card is built again (culling, a new base: often while zooming).
const lodWas = new Map();
function setLod(el, n) {
  const e = view.k * frameScale(frameOf(n)), was = lodWas.get(n.id) || {};
  const box = !above(e, DETAIL.box, !was.box);
  const still = !box && !above(e, DETAIL.live, !was.box && !was.still);
  const nowire = !above(e, ACT.wire, !was.nowire), notype = !above(e, ACT.type, !was.notype);
  el.classList.toggle('lod-box', box);
  el.classList.toggle('lod-still', still);
  el.classList.toggle('nowire', nowire);
  el.classList.toggle('notype', notype);
  const l = { box, still, nowire, notype };
  lodWas.set(n.id, l);
  return l;
}
let lastWatch = null, detailQueued = false;
// seen: nodes whose view has arrived at least once. A node is watched
// until then, live or not, so every widget has a first picture (and its
// size, which layout depends on).
const seenView = new Set();

// editableFrame: can you edit inside frame fid? The level you're at
// always; a folded card when it shows the cue (updateDetail decides,
// with hysteresis), so what you can do is what you see.
const editableFrame = fid => fid === base || !!nodeEl(fid)?.querySelector(':scope > .body > .mini')?.classList.contains('editable');

// queueDetail updates the detail levels once, before the next paint.
function queueDetail() {
  if (detailQueued) return;
  detailQueued = true;
  requestAnimationFrame(() => { detailQueued = false; updateDetail(); });
}

// updateDetail marks every node with its level and tells the engine
// which nodes are live: big enough and at least partly on screen.
function updateDetail() {
  if (updateBase()) drawTempWire(); // (held back while a button was down, or a layout ran)
  checkCull(); // (after a drag or a layout the view may show cards not built)
  const cr = canvas.getBoundingClientRect(), live = [];
  for (const el of nodesEl.querySelectorAll('.node')) {
    const n = nodeById(el.dataset.id);
    if (!n) continue;
    const { box, still } = setLod(el, n);
    if (box || still) continue;
    const r = el.getBoundingClientRect();
    if (r.right < cr.left || r.left > cr.right || r.bottom < cr.top || r.top > cr.bottom) continue;
    live.push(n.id);
  }
  // Editable groups: a card covering enough of the window (EDIT) takes
  // clicks, drags and wiring inside (and shows it: grid + accent).
  const drawn = new Set();
  for (const box of nodesEl.querySelectorAll('.mini')) {
    const id = box.closest('.node').dataset.id, n = nodeById(id);
    // (A frame or an open group is editable wherever its level is: its
    // contents are drawn at the level's size. Outer boxes come first in
    // the page, so its level's state is already decided.)
    const level = isFrameCard(n) || n.unfolded;
    const on = !anim && (level ? editableFrame(n.parent || '') : cover(n) >= (editing.has(id) ? EDIT.out : EDIT.in));
    if (!anim && !level) { if (on) editing.add(id); else editing.delete(id); } // (a glide keeps it)
    drawn.add(id);
    box.classList.toggle('editable', on);
  }
  for (const id of editing) if (!drawn.has(id)) editing.delete(id); // (a group not drawn starts over)
  for (const id of lodWas.keys()) if (!built.has(id)) lodWas.delete(id); // (likewise a card not built)
  // A face on a live card: its node's values too (the node itself may be
  // too small in the miniature to be live).
  for (const f of nodesEl.querySelectorAll('.face')) {
    if (live.includes(f.closest('.node').dataset.id) && !live.includes(f.dataset.face)) live.push(f.dataset.face);
  }
  live.sort();
  const asked = [...live, ...graph.nodes.filter(n => !seenView.has(n.id) && !live.includes(n.id)).map(n => n.id)];
  const key = asked.join(' ');
  if (key !== lastWatch && ws?.readyState === 1) {
    lastWatch = key;
    send({ op: 'watch', nodes: asked });
  }
  window.__watch = live;
}

// frozen: boxes held still while nodes inside are dragged; refits: boxes
// gliding to their new fit afterwards ({ from, t0 }).
const frozen = new Map(), refits = new Map();
// measuring: a layout measures the end state (layoutFrames fits every
// box at once: no held or gliding fit).
let measuring = false;
const REFIT_MS = 200;
function refitLoop() {
  layoutFrames();
  drawWires();
  if (refits.size) requestAnimationFrame(refitLoop);
}

// resizeCard: dragging a folded card's corner grip sizes its miniature
// (the contents scale with it); the size is saved on release.
function resizeCard(e, id) {
  if (e.button !== 0) return;
  e.stopPropagation();
  e.preventDefault();
  const n = nodeById(id), grip = e.currentTarget;
  if (!n || n.unfolded) return;
  const c0 = cardSize(n), x0 = e.clientX, y0 = e.clientY;
  const sc = view.k * frameScale(frameOf(n));
  grip.setPointerCapture(e.pointerId);
  const move = ev => {
    n.cardw = Math.round(Math.max(MINI.minW, c0.w + (ev.clientX - x0) / sc));
    n.cardh = Math.round(Math.max(MINI.minH, c0.h + (ev.clientY - y0) / sc));
    layoutFrames();
    drawWires();
  };
  const up = () => {
    grip.removeEventListener('pointermove', move);
    grip.removeEventListener('pointerup', up);
    grip.removeEventListener('pointercancel', up);
    const s1 = cardSize(n);
    if (s1.w !== c0.w || s1.h !== c0.h) {
      actOn(id); // the layout that follows makes room, or closes the gap
      send({ op: 'cardsize', node: id, w: s1.w, h: s1.h });
    }
  };
  grip.addEventListener('pointermove', move);
  grip.addEventListener('pointerup', up);
  grip.addEventListener('pointercancel', up);
}

// layoutFrames places every cluster's contents: a folded card shows them
// scaled to fit its box (centred, never enlarged); an unfolded one at
// full size, its box as big as they need. Sizes go inner clusters first
// (an unfolded card is as big as what's inside it); then each frame's
// place, outer first (an inner frame sits in its parent's).
function layoutFrames() {
  queueDetail(); // sizes change: so may the detail levels (after this)
  frames.clear();
  implicitY.clear();
  // Every group in the drawing, innermost first, from data: a group whose
  // card isn't built (off screen) still has its frame, so whatever is
  // drawn can find its way into it (a wire to a node inside). The page
  // is only written to for the cards that are built.
  const depth = id => frameChain(id).length;
  const groups = graph.nodes.filter(n => hasFrame(n) && inDrawing(n.id)).sort((a, b) => depth(b.id) - depth(a.id) || (a.id < b.id ? -1 : 1));
  const boxOf = id => nodeEl(id)?.querySelector(':scope > .body > .mini') || null;
  const gs = new Map();
  for (const n of groups) {
    const id = n.id, box = boxOf(id);
    let x0 = Infinity, y0 = Infinity, x1 = -Infinity, y1 = -Infinity;
    for (const k of kids(id)) {
      if (isPortNode(k)) continue;
      const sz = nodeSize(k);
      x0 = Math.min(x0, k.x); y0 = Math.min(y0, k.y);
      x1 = Math.max(x1, k.x + sz.w); y1 = Math.max(y1, k.y + sz.h);
    }
    const empty = x0 === Infinity;
    if (empty) x0 = y0 = x1 = y1 = 0;
    // Folded, the box fits the nodes and the crossings on its edges (as
    // tall as elkFrame made them: their rows' heights once scaled down).
    const bd = borders.get(id);
    let fy0 = y0, fy1 = y1;
    if (bd && !empty) for (const y of [...bd.in.values(), ...bd.out.values()]) { fy0 = Math.min(fy0, y - (bd.half || 0)); fy1 = Math.max(fy1, y + (bd.half || 0)); }
    const bw = Math.max(1, x1 - x0), bh = Math.max(1, y1 - y0), fbh = Math.max(1, fy1 - fy0);
    // (and across, the lanes to the edge columns: the wires bend in
    // them, so inside the box; from the edge rows they run straight in)
    const fx0 = x0 - (bd && !empty ? bd.l : 0), fx1 = x1 + (bd && !empty ? bd.r : 0), fbw = Math.max(1, fx1 - fx0);
    const cs = foldedBox(n);
    const fs = Math.min(1, (cs.w - 2 * MINI.pad) / fbw, (cs.h - 2 * MINI.pad) / fbh);
    const folded = { w: cs.w, h: cs.h, s: fs, tx: (cs.w - fs * fbw) / 2 - fs * fx0, ty: (cs.h - fs * fbh) / 2 - fs * fy0 };
    const pl = Math.max(OPEN_PAD, bd?.l || 0), pr = Math.max(OPEN_PAD, bd?.r || 0);
    // Open, the box reaches every point the layout placed: the nodes and
    // the crossings on its edges (an edge port is kept 9 px inside the
    // box; a crossing ELK put above the top node would be pushed off its
    // route otherwise).
    const bys = bd ? [...bd.in.values(), ...bd.out.values()] : [];
    const oy0 = Math.min(y0, ...bys.map(y => y - 9 + OPEN_PAD)), oy1 = Math.max(y1, ...bys.map(y => y + 9 - OPEN_PAD));
    // (and tall enough for its edge rows: the extra goes below)
    const oh = Math.max(oy1 - oy0 + 2 * OPEN_PAD, edgeCols(n).h);
    const open = empty ? folded : { w: bw + pl + pr, h: oh, s: 1, tx: pl - x0, ty: OPEN_PAD - oy0 };
    // While it folds or unfolds, in between (u: 0 folded … 1 unfolded).
    const u = anim?.group === id ? anim.u : n.unfolded ? 1 : 0;
    const mix = (a, b) => a + (b - a) * u;
    let g = { w: mix(folded.w, open.w), h: mix(folded.h, open.h), s: mix(folded.s, open.s), tx: mix(folded.tx, open.tx), ty: mix(folded.ty, open.ty) };
    // While you drag nodes inside, the box holds still (its fit would
    // otherwise change under the pointer); afterwards it glides to fit.
    // (Measured for a layout, the box is where it ends: fitted.)
    if (measuring) {}
    else if (frozen.has(id)) g = frozen.get(id);
    else if (refits.has(id)) {
      const r = refits.get(id), t = Math.min(1, (performance.now() - r.t0) / REFIT_MS), e = ease(t), a = r.from;
      g = { w: a.w + (g.w - a.w) * e, h: a.h + (g.h - a.h) * e, s: a.s + (g.s - a.s) * e, tx: a.tx + (g.tx - a.tx) * e, ty: a.ty + (g.ty - a.ty) * e };
      if (t >= 1) refits.delete(id);
    }
    clusterBoxes.set(id, { w: g.w, h: g.h });
    gs.set(id, g);
    groupG.set(id, g);
    if (box) {
      box.style.width = g.w + 'px';
      box.style.height = g.h + 'px';
      // Beside it, the columns of its edge ports (the body's padding is 8 px).
      box.style.marginLeft = (edgeCols(n).l - 8) + 'px';
      box.classList.toggle('open', u > 0.5);
      sizeCard(box.closest('.node'), n); // the card around the box (inner cards first: this loop runs inside out)
      box.querySelector(':scope > .miniframe').style.transform = `translate(${g.tx}px, ${g.ty}px) scale(${g.s})`;
      // The edit cue's grid, at the contents' scale and origin (its dots
      // too: at a fixed size they'd grow with the card as you zoom in).
      box.style.setProperty('--gs', g.s);
      box.style.backgroundSize = `${24 * g.s}px ${24 * g.s}px`;
      box.style.backgroundPosition = `${g.tx}px ${g.ty}px`;
      box._g = g;
      box.closest('.node').classList.toggle('unfolded', g.s >= 1 && u > 0.5);
    }
  }
  for (const n of groups) {
    const id = n.id, g = gs.get(id);
    // Where the box sits in the card, in the parent frame's units (from
    // data: the page is never asked).
    const at = clusterBoxAt(n), top = at.y;
    frames.set(id, { parent: frameOf(n), s: g.s, top, bottom: top + g.h, left: at.x, right: at.x + g.w, d: { x: at.x + g.tx, y: top + g.ty } });
    linkOf.set(id, { parent: frameOf(n), s: g.s, ox: n.x + at.x + g.tx, oy: n.y + top + g.ty });
  }
  // Edge ports: a loose one at the height of its crossing as laid out
  // (else of its partner inside), a fixed one where it was put (its
  // node's y, in the box's units); clamped to the box, rows never
  // overlapping (21 apart, as a card's ports), the loose ones
  // making way for the fixed. Inner clusters first: a partner may be an
  // inner cluster's own edge port.
  for (const n of groups) {
    const id = n.id, card = nodeEl(id), f = frames.get(id), ip = implicitPorts.get(id);
    if (!ip) continue;
    for (const dir of ['in', 'out']) {
      const laidY = borders.get(id)?.[dir];
      const lo = f.top + 9, hi = f.bottom - 9, clamp = y => Math.max(lo, Math.min(hi, y));
      const rows = ip[dir].map(p => {
        const P = p.named && nodeById(p.named), fixed = pinned(P);
        let y = Infinity;
        if (fixed) y = f.d.y + f.s * P.y;
        else if (laidY?.has(p.key)) y = f.d.y + f.s * laidY.get(p.key);
        else for (const e of p.inner) {
          const q = e.border === undefined ? localPortPos(e.node, e.dir, e.port) : null;
          if (q) y = Math.min(y, f.d.y + f.s * q.y);
        }
        if (y === Infinity) y = f.top + 12;
        return { p, y: clamp(y), fixed, h: P && !anon(P) ? EDGE.named : EDGE.dot };
      }).sort((a, b) => a.y - b.y || (a.p.key < b.p.key ? -1 : 1));
      const gap = (a, b) => (a.h + b.h) / 2;
      // Laid out: the rows are where ELK put the edge's ports, already in
      // order (fixed first) and stacked (elkFrameAt).
      const laid = laidY && rows.every(r => laidY.has(r.p.key));
      if (laid) for (const r of rows) r.y = f.d.y + f.s * laidY.get(r.p.key);
      // Not yet: the fixed rows stacked from the top at the standard
      // spacing, in the order of their stored heights (only an order:
      // fixEdgePort); then the loose ones, all below the lowest fixed row
      // (fixed ports come first), each at its place or below the row
      // before.
      const fixed = laid ? [] : rows.filter(r => r.fixed), loose = laid ? [] : rows.filter(r => !r.fixed);
      fixed.forEach((r, i) => { r.y = i ? fixed[i - 1].y + gap(fixed[i - 1], r) : f.top + 1 + r.h / 2; });
      let prev = fixed.length ? fixed[fixed.length - 1] : null;
      for (const r of loose) {
        let y = prev ? Math.max(r.y, prev.y + gap(prev, r)) : r.y;
        for (let moved = true; moved;) {
          moved = false;
          for (const q of fixed) if (Math.abs(q.y - y) < gap(q, r)) { y = q.y + gap(q, r); moved = true; }
        }
        r.y = y;
        prev = r;
      }
      for (const { p, y } of rows) {
        // Whole pixels (the row is drawn there), unless laid out: then
        // exactly where ELK put it (a wire runs straight to it); its dot
        // is in the row's middle. (The row is placed inside the card's
        // border.)
        const top = laid ? y - CARD.row / 2 : Math.round(y - CARD.row / 2);
        implicitY.set(id + '|' + dir + '|' + p.key, top + CARD.row / 2);
        const row = card?.querySelector(`:scope > .iports > .port.${dir}[data-port="${CSS.escape(p.key)}"]`);
        if (row) row.style.top = (top - CARD.border) + 'px';
      }
    }
  }
}

// Wires are drawn as ELK routed them (horizontal and vertical runs with
// small rounded corners). A wire without a route yet (being dragged, or
// between a change and its layout) is a straight, dimmed line: clearly
// temporary.

// roundedPath turns a polyline into an SVG path with rounded corners.
// Each corner is cut back along the runs' real directions: a run that is
// almost straight (a step of a fraction of a pixel left out) stays almost
// straight. (By the signs of the directions alone, such a corner turned
// a full 45° and the wire wobbled.)
function roundedPath(pts, r = 7) {
  pts = pts.filter((p, i) => i === 0 || Math.hypot(p.x - pts[i - 1].x, p.y - pts[i - 1].y) > 0.5);
  let d = `M${pts[0].x},${pts[0].y}`;
  for (let i = 1; i < pts.length - 1; i++) {
    const p = pts[i], a = pts[i - 1], b = pts[i + 1];
    const la = Math.hypot(p.x - a.x, p.y - a.y), lb = Math.hypot(b.x - p.x, b.y - p.y);
    const k = Math.min(r, la / 2, lb / 2);
    const ux = (p.x - a.x) / la, uy = (p.y - a.y) / la, vx = (b.x - p.x) / lb, vy = (b.y - p.y) / lb;
    d += ` L${p.x - ux * k},${p.y - uy * k} Q${p.x},${p.y} ${p.x + vx * k},${p.y + vy * k}`;
  }
  const z = pts[pts.length - 1];
  return d + ` L${z.x},${z.y}`;
}

// ------------------------------------------------------------- layout

// Routes from the last layout, per wire: valid while both ends are still
// where the layout put them.
const routes = new Map();
const near = (p, q) => Math.abs(p.x - q.x) < 1.5 && Math.abs(p.y - q.y) < 1.5;

let elk = null;
let layingOut = false;

// tidy lays out the level being shown with ELK's "layered" algorithm:
// signal flows left to right in columns, crossings are kept few, wires
// run orthogonally around nodes. Port positions are measured from the
// page, so wires land exactly on the dots.
// The ELK options for a frame's layout (Space, fold, unfold).
const ELK_OPTIONS = {
  'elk.algorithm': 'layered',
  'elk.direction': 'RIGHT',
  'elk.edgeRouting': 'ORTHOGONAL',
  'elk.layered.spacing.nodeNodeBetweenLayers': '90',
  // Wires keep clear of nodes (beside a node and in the gaps between
  // columns) as they keep clear of each other, so a wire passing a
  // node never looks as if it touched its ports.
  'elk.spacing.edgeNode': '16',
  'elk.layered.spacing.edgeNodeBetweenLayers': '20',
  'elk.spacing.nodeNode': '36',
  'elk.spacing.edgeEdge': '12',
  'elk.layered.spacing.edgeEdgeBetweenLayers': '12',
  'elk.layered.nodePlacement.strategy': 'NETWORK_SIMPLEX',
  // Let ELK reorder nodes freely and search harder for an order with
  // few crossings (measured on real patches: fewer crossings, less
  // area; still well under a second).
  'elk.layered.considerModelOrder.strategy': 'NONE',
  'elk.layered.thoroughness': '40',
  'elk.layered.crossingMinimization.greedySwitch.type': 'TWO_SIDED',
};

// uprightOf: where a part belongs in its column when circuits are drawn as
// in books: plus on top, the P transistors under it, the N transistors,
// minus at the bottom (null: anywhere). Used inside groups.
function uprightOf(n) {
  if (n?.type === 'supply') return val(n, 'volts') < 0 ? 3000 : 0;
  return { pmos: 1000, nmos: 2000 }[n?.type] ?? null;
}

// dataSize: a node's size and where its port dots sit on it, for the
// layout: all from data (nodeSize, portOffsetData), exactly as drawn.
function dataSize(id) {
  const n = nodeById(id), r = geometry(n), ports = new Map();
  const add = (dir, name) => { const o = portOffsetData(n, dir, name); if (o) ports.set(dir + '|' + name, { ...o, side: dir === 'out' ? 'EAST' : 'WEST' }); };
  for (const name of r.ins.keys()) add('in', name);
  for (const name of r.outs.keys()) add('out', name);
  const ip = implicitPorts.get(id);
  if (ip) for (const dir of ['in', 'out']) for (const p of ip[dir]) add(dir, p.key);
  const sz = nodeSize(n);
  return { w: sz.w, h: sz.h, ports };
}

// The nodes drawn in frame fid.
const frameNodes = fid => kids(fid).filter(n => inDrawing(n.id)).map(n => n.id);

// elkFrame lays out the nodes of frame fid (sizes: id → dataSize) and
// returns their new positions and the wires' routes, in the frame's
// units, its top-left where the old one was. Inside a cluster its inputs
// form the first column and its outputs the last, each in their present
// order (which is the order of the cluster's ports).
const BORDER_H = EDGE.dot; // a crossing's pseudo node (elkFrame): as tall as its row
async function elkFrame(fid, sizes, { anchor = null, hint = null, folded = null } = {}) {
  elk ||= new ELK({ workerUrl: 'vendor/elk.bundled.js' }); // (in a thread of its own: a large circuit takes seconds, the page stays alive)
  // Folded, the group's contents are drawn scaled down (s < 1) but its
  // edge rows are not: a crossing is made as tall as its row ÷ s, so ELK
  // spaces the crossings as far apart as the rows will be, and every
  // wire's run to its row is one ELK planned (no jog added afterwards).
  // s comes out of the layout (the box fits what's in it), so the
  // layout is done again with the s it gave until s holds (≤ 4 times).
  // It always starts from 1, so the same patch always gets the same
  // layout (from the scale last shown, it could settle a little
  // differently: the rows slide with s).
  const G = nodeById(fid);
  if (folded === null) folded = fid !== cur() && !!G && !G.unfolded;
  let s = 1, r = null;
  const most = wireSegs.filter(sg => sg.fid === fid).length > 80 ? 2 : 4; // (a large one: good enough sooner)
  for (let i = 0; i < most; i++) {
    r = await elkFrameAt(fid, sizes, anchor, hint, s);
    if (!folded) break;
    const s2 = foldScale(G, r);
    if (Math.abs(s2 - s) <= 0.03 * s) break;
    s = s2;
  }
  return r;
}
// foldScale: the scale a folded group's contents get (layoutFrames' fs)
// for a layout r of elkFrameAt: the box fits its nodes, its crossings
// and the lanes to them.
function foldScale(G, r) {
  let x0 = Infinity, y0 = Infinity, x1 = -Infinity, y1 = -Infinity;
  for (const [id, p] of r.pos) { const sz = nodeSize(nodeById(id)); x0 = Math.min(x0, p.x); y0 = Math.min(y0, p.y); x1 = Math.max(x1, p.x + sz.w); y1 = Math.max(y1, p.y + sz.h); }
  if (x0 === Infinity) return 1;
  if (r.border) for (const d of ['in', 'out']) for (const y of r.border[d].values()) { y0 = Math.min(y0, y - r.border.half); y1 = Math.max(y1, y + r.border.half); }
  // (across, the lanes to the edge columns too: as layoutFrames)
  if (r.border) { x0 -= r.border.l; x1 += r.border.r; }
  const cs = foldedBox(G);
  return Math.min(1, (cs.w - 2 * MINI.pad) / Math.max(1, x1 - x0), (cs.h - 2 * MINI.pad) / Math.max(1, y1 - y0));
}
// elkLayout: ELK's answer for a graph, remembered. The same few blocks come
// again and again in a circuit (eight equal slices of an ALU, thirty half
// adders): the ids are numbered through first, so equal insides are equal
// questions, asked once.
const elkAnswers = new Map();
async function elkLayout(g) {
  const names = [], num = new Map(), id = x => { let k = num.get(x); if (k === undefined) { num.set(x, k = 'i' + names.length); names.push(x); } return k; };
  const q = { ...g, children: g.children.map(c => ({ ...c, id: id(c.id), ports: c.ports.map(p => { const { key, ...r } = p; return { ...r, id: id(p.id) }; }) })),
    edges: g.edges.map(e => ({ id: id(e.id), sources: e.sources.map(id), targets: e.targets.map(id) })) };
  const key = JSON.stringify(q);
  let a = elkAnswers.get(key);
  if (!a) {
    a = elk.layout(q).then(r => JSON.stringify({ children: r.children.map(c => ({ id: c.id, x: c.x, y: c.y, width: c.width, height: c.height })), edges: r.edges.map(e => ({ id: e.id, sections: e.sections })) }));
    if (elkAnswers.size > 300) elkAnswers.delete(elkAnswers.keys().next().value);
    elkAnswers.set(key, a);
    a.catch(() => elkAnswers.delete(key));
  }
  const back = x => names[+x.slice(1)], r = JSON.parse(await a);
  for (const x of [...r.children, ...r.edges]) x.id = back(x.id);
  return r;
}

async function elkFrameAt(fid, sizes, anchor, hint, scale) {
  const ids = frameNodes(fid), here = new Set(ids);
  // A group's edge, seen from inside, is a column of small nodes, one
  // per row (declared ports and wires crossing straight), before the
  // first (after the last) column of the group, so ELK routes the wires
  // to them like any other. Their order is set: the fixed ports first,
  // in their order, then the loose ones in the order a first pass with
  // free order found best (fewest crossings). ELK keeps that order
  // (semi-interactive crossing minimisation, from each row's
  // elk.position) but slides each row up or down to sit across from
  // where its wire goes, so wires run straight where there's room; rows
  // never come closer than their height (21 px, as a card's ports:
  // no spacing between them), so ELK routes to exactly where they
  // will be drawn. The group's box reaches out to that column, which
  // puts it on its border (layoutFrames).
  const RID = (dir, key) => `\u0001${dir}|${key}`;
  const sz = new Map(sizes);
  const sideKeys = { in: [], out: [] };
  const crossing = (dir, key) => { if (!sideKeys[dir].includes(key)) sideKeys[dir].push(key); };
  for (const sg of wireSegs) {
    if (sg.fid !== fid) continue;
    for (const [e, dir] of [[sg.a, 'in'], [sg.b, 'out']]) if (e.border === fid) crossing(dir, e.port);
  }
  if (fid !== cur()) for (const dir of ['in', 'out']) for (const P of portNodes(fid, dir)) crossing(dir, portNameOf(P));
  const rowH = (dir, key) => { const P = edgePortNode(fid, dir, key); return (P && !anon(P) ? EDGE.named : BORDER_H) / scale; };
  const isFixed = (dir, key) => pinned(edgePortNode(fid, dir, key));
  // side: the row nodes for one side, in this order (rank).
  const side = (dir, order) => order.forEach((key, rank) => {
    const h = rowH(dir, key);
    sz.set(RID(dir, key), { w: 2, h, border: dir, key, rank, fixed: isFixed(dir, key),
      ports: new Map([[dir === 'in' ? 'out|' + key : 'in|' + key, { x: dir === 'in' ? 2 : 0, y: h / 2, side: dir === 'in' ? 'EAST' : 'WEST' }]]) });
  });
  const fixedFirst = dir => sideKeys[dir].filter(k => isFixed(dir, k)).sort((a, b) => edgePortNode(fid, dir, a).y - edgePortNode(fid, dir, b).y || (a < b ? -1 : 1));
  const looseOf = dir => sideKeys[dir].filter(k => !isFixed(dir, k));
  for (const dir of ['in', 'out']) if (sideKeys[dir].length) side(dir, [...fixedFirst(dir), ...looseOf(dir)]);
  const end = e => e.border === fid ? RID(e.dir, e.port) : e.node;
  // The pieces between two nodes of this frame, as wires (from, out, to, in).
  const wires = wireSegs.filter(sg => sg.fid === fid && sz.has(end(sg.a)) && sz.has(end(sg.b)) &&
    sz.get(end(sg.a)).ports.has('out|' + sg.a.port) && sz.get(end(sg.b)).ports.has('in|' + sg.b.port))
    .map(sg => ({ from: end(sg.a), out: sg.a.port, to: end(sg.b), in: sg.b.port, key: sg.key }));
  const all = [...ids, ...[...sz.keys()].filter(k => !here.has(k))];
  // ELK routes wires that share a port as one bundle along one line.
  // That's right for wires from the same output (one signal, so a trunk
  // that branches, with dots at the splits), but wires into the same
  // input from different outputs must stay apart: each of those gets its
  // own port, placed on the same dot, and so its own lane.
  const ports = new Map(all.map(id => [id, []]));
  const made = new Set();
  const srcId = w => `s|${w.from}|${w.out}`;
  wires.forEach((w, i) => {
    for (const [node, key, id] of [[w.from, 'out|' + w.out, srcId(w)], [w.to, 'in|' + w.in, `e${i}t`]]) {
      if (made.has(id)) continue;
      made.add(id);
      const d = sz.get(node).ports.get(key);
      ports.get(node).push({ id, key, x: d.x, y: d.y, width: 0, height: 0, layoutOptions: { 'elk.port.side': d.side } });
    }
  });
  // (freeSides: the edge's rows in any order ELK likes, first pass)
  const childrenOf = freeSides => all.map(id => {
    // (a junction is a point: its wires leave on whichever side is best)
    const sz1 = sz.get(id), point = nodeById(id)?.type === 'junction', opts = { 'elk.portConstraints': point ? 'FREE' : 'FIXED_POS' };
    if (point) return { id, width: sz1.w, height: sz1.h, ports: ports.get(id).map(p => ({ id: p.id, width: 0, height: 0 })), layoutOptions: opts };
    if (sz1.border) {
      opts['elk.layered.layering.layerConstraint'] = sz1.border === 'in' ? 'FIRST_SEPARATE' : 'LAST_SEPARATE';
      // (rows as close as their heights: no spacing between them)
      opts['org.eclipse.elk.spacing.individual'] = 'org.eclipse.elk.spacing.nodeNode:0';
      // (its place in the order; the first pass leaves the loose ones free)
      if (!freeSides || sz1.fixed) opts['elk.position'] = `(0,${sz1.rank * 100})`;
      return { id, width: sz1.w, height: sz1.h, ports: ports.get(id), layoutOptions: opts };
    }
    const up = uprightOf(nodeById(id));
    if (up !== null) opts['elk.position'] = `(0,${up})`;
    return { id, width: sz1.w, height: sz1.h, ports: ports.get(id), layoutOptions: opts };
  });
  // A node just dropped: every node's present place tells ELK its column
  // and its order in the column (interactive layering and crossing
  // minimisation), so the dropped one lands where you let go.
  let options = ELK_OPTIONS;
  // ELK lays out unconnected parts each on its own and packs them side
  // by side; then a crossing's "last column" is only the last of its own
  // part (a toggle wired straight out of the group got its crossing
  // right beside it, and the run on to the box's edge went under the
  // nodes further right). With crossings, everything is one layering.
  // (The rows keep their order: see above.)
  // Searching long pays for the usual circuit; with hundreds of wires it
  // would take many seconds for little.
  if (wires.length > 60) options = { ...options, 'elk.layered.thoroughness': wires.length > 150 ? '3' : '10' };
  if (wires.length > 100) options = { ...options, 'elk.layered.nodePlacement.strategy': 'BRANDES_KOEPF' };
  if ([...sz.values()].some(v => v.border)) options = { ...options, 'elk.separateConnectedComponents': 'false', 'elk.layered.crossingMinimization.semiInteractive': 'true' };
  const interactive = hint && here.has(hint);
  if (interactive) options = { ...options, 'elk.layered.layering.strategy': 'INTERACTIVE', 'elk.layered.crossingMinimization.strategy': 'INTERACTIVE' };
  const layout = freeSides => {
    const children = childrenOf(freeSides);
    if (interactive) {
      const xs = ids.map(id => nodeById(id).x), xe = ids.map(id => nodeById(id).x + sz.get(id).w);
      // (the rows: in their order, from where the first one stood)
      const bd = borders.get(fid), top = {};
      for (const dir of ['in', 'out']) {
        const ys = sideKeys[dir].filter(k => bd?.[dir]?.has(k)).map(k => bd[dir].get(k));
        top[dir] = ys.length ? Math.min(...ys) : Math.min(...ids.map(id => nodeById(id).y));
      }
      for (const c of children) {
        const sd = sz.get(c.id), b = sd.border;
        if (!b) { c.x = nodeById(c.id).x; c.y = nodeById(c.id).y; continue; }
        c.x = b === 'in' ? Math.min(...xs) - 200 : Math.max(...xe) + 200;
        c.y = top[b] + sd.rank * 40;
      }
    }
    return elkLayout({
      id: 'root', layoutOptions: options, children,
      edges: wires.map((w, i) => ({ id: 'e' + i, sources: [srcId(w)], targets: [`e${i}t`] })),
    });
  };
  // First pass, only where it can matter (two or more loose rows on a
  // side): the loose rows' order with the fewest crossings.
  if (['in', 'out'].some(dir => looseOf(dir).length > 1)) {
    const r1 = await layout(true);
    for (const dir of ['in', 'out']) {
      if (looseOf(dir).length < 2) continue;
      const at = new Map(r1.children.filter(c => sz.get(c.id)?.border === dir).map(c => [sz.get(c.id).key, c.y]));
      const loose = looseOf(dir).sort((a, b) => (at.get(a) ?? Infinity) - (at.get(b) ?? Infinity));
      side(dir, [...fixedFirst(dir), ...loose]);
    }
  }
  const res = await layout(false);
  // ELK's result moved as a whole: the anchor keeps its top-left; with
  // none, the top-left of the laid-out nodes lands on that of the old
  // ones. (ELK pads the graph by 12 px; subtracting its own top-left
  // takes that out, or every layout would creep right and down.)
  const real = res.children.filter(c => here.has(c.id)), pts0 = res.children.filter(c => !here.has(c.id));
  const ac = anchor && real.find(c => c.id === anchor);
  const ox = ac ? nodeById(anchor).x - ac.x : Math.min(...ids.map(id => nodeById(id).x)) - Math.min(...real.map(c => c.x));
  const oy = ac ? nodeById(anchor).y - ac.y : Math.min(...ids.map(id => nodeById(id).y)) - Math.min(...real.map(c => c.y));
  const pos = new Map(real.map(c => [c.id, { x: Math.round(ox + c.x), y: Math.round(oy + c.y) }]));
  // The crossings: their heights, and how far their columns stand out
  // from the nodes (l left, r right), in the frame's units.
  const border = { in: new Map(), out: new Map(), l: 0, r: 0, half: 0 };
  const x0 = Math.min(...[...pos].map(([, p]) => p.x)), x1 = Math.max(...[...pos].map(([id, p]) => p.x + sizes.get(id).w));
  for (const c of pts0) {
    const b = sz.get(c.id);
    border[b.border].set(b.key, oy + c.y + b.h / 2);
    border.half = Math.max(border.half, b.h / 2);
    if (b.border === 'in') border.l = Math.max(border.l, x0 - (ox + c.x + 2));
    else border.r = Math.max(border.r, ox + c.x - x1);
  }
  for (const c of pts0) pos.set(c.id, null);
  // Each route ends exactly on its two dots: where the node now stands
  // (whole pixels) plus the dot's measured place on it. ELK's first and
  // last runs are horizontal; they only get a little longer or shorter
  // (the bend next to the end follows its height). A border crossing
  // has no dot: its end moves with the pseudo node's rounding.
  const dotAt = (id, key) => { const p = pos.get(id), d = here.has(id) && sizes.get(id)?.ports.get(key); return p && d ? { x: p.x + d.x, y: p.y + d.y } : null; };
  // A junction on a straight run stands exactly level with its partner
  // (rounded, it may be a pixel off: a kink in the wire).
  const levelled = new Set();
  res.edges.forEach((e, i) => {
    const sec = e.sections?.[0], w = wires[i];
    if (!sec || sec.bendPoints?.length) return;
    for (const [j, id, key] of [[w.from, w.to, 'in|' + w.in], [w.to, w.from, 'out|' + w.out]]) {
      const d = dotAt(id, key), p = pos.get(j);
      if (!p || !d || levelled.has(j) || nodeById(j)?.type !== 'junction') continue;
      levelled.add(j);
      p.y = d.y - 0.5;
      break;
    }
  });
  const shift = new Map(res.children.map(c => [c.id, pos.get(c.id) ? { x: pos.get(c.id).x - (ox + c.x), y: pos.get(c.id).y - (oy + c.y) } : { x: 0, y: 0 }]));
  const rts = new Map();
  res.edges.forEach((e, i) => {
    const sec = e.sections?.[0];
    if (!sec) return;
    const w = wires[i];
    const pts = [sec.startPoint, ...(sec.bendPoints || []), sec.endPoint].map(p => ({ x: ox + p.x, y: oy + p.y }));
    const z = pts.length - 1;
    const end = (k, id, key) => { const d = dotAt(id, key), s = shift.get(id); pts[k] = d || { x: pts[k].x + s.x, y: pts[k].y + s.y }; };
    end(0, w.from, 'out|' + w.out);
    end(z, w.to, 'in|' + w.in);
    if (pts.length > 2) { pts[1].y = pts[0].y; pts[z - 1].y = pts[z].y; }
    else if (Math.abs(pts[0].y - pts[1].y) >= 0.5 && [w.from, w.to].some(id => nodeById(id)?.type === 'junction')) {
      const x = (pts[0].x + pts[1].x) / 2; // (a straight run to a point: rounded, it may be a pixel off)
      pts.splice(1, 0, { x, y: pts[0].y }, { x, y: pts[1].y });
    }
    rts.set(w.key, pts);
  });
  // A junction all of whose wires come from one side stands where the first
  // of them turns off: else they share the last stretch to it, and the
  // currents there seem to run over each other.
  for (const [j, p] of pos) {
    if (nodeById(j)?.type !== 'junction') continue;
    const ends = wires.flatMap(w => { const r = rts.get(w.key); return !r ? [] : [...(w.from === j ? [{ r, e: 0, d: 1 }] : []), ...(w.to === j ? [{ r, e: r.length - 1, d: -1 }] : [])]; });
    const runs = ends.map(({ r, e, d }) => r[e + d].x - r[e].x), bent = runs.filter((_, i) => ends[i].r.length > 2);
    if (ends.length < 2 || !bent.length || !(runs.every(x => x > 0) || runs.every(x => x < 0))) continue;
    const by = bent.reduce((a, b) => Math.abs(b) < Math.abs(a) ? b : a);
    if (runs.some((x, i) => ends[i].r.length === 2 && Math.abs(x) < Math.abs(by) + 12)) continue; // (it would sit on a pin)
    p.x += by;
    for (const { r, e } of ends) r[e].x += by;
  }
  // A row ELK laid level with its partner (a straight run) stays level
  // after the nodes' rounding to whole pixels: it takes the dot's height,
  // and every route from it starts there.
  const level = new Map();
  wires.forEach(w => {
    const pts = rts.get(w.key);
    if (!pts || !pts.every(p => Math.abs(p.y - pts[0].y) < 1)) return;
    if (sz.get(w.from)?.border && !level.has(w.from)) level.set(w.from, pts[pts.length - 1].y);
    if (sz.get(w.to)?.border && !level.has(w.to)) level.set(w.to, pts[0].y);
  });
  for (const [id, y] of level) { const b = sz.get(id); border[b.border].set(b.key, y); }
  for (const w of wires) {
    const pts = rts.get(w.key), z = pts ? pts.length - 1 : 0;
    if (!pts) continue;
    if (level.has(w.from)) { pts[0].y = level.get(w.from); if (z > 1) pts[1].y = pts[0].y; }
    if (level.has(w.to)) { pts[z].y = level.get(w.to); if (z > 1) pts[z - 1].y = pts[z].y; }
    if (pts.every(p => Math.abs(p.y - pts[0].y) < 1)) for (const p of pts) p.y = pts[z].y;
  }
  for (const c of pts0) pos.delete(c.id);
  return { pos, routes: rts, wires, border: border.in.size || border.out.size ? border : null };
}

const measureFrame = fid => new Map(frameNodes(fid).map(id => [id, dataSize(id)]));

// ------------------------------------------------------------ arrange
//
// ELK is the only author of where nodes stand and how wires run
//. A layout runs after every
// structural change (nodes, wires, ports, a card's size, fold/unfold,
// loading), changes within 150 ms together, and on Space. The node you
// acted on keeps its exact place on screen: each level is laid out with
// it (or, a level up, the group it is in) as the anchor, and the level
// you're at is shifted as a whole so the node's top-left doesn't move.
// The camera stays put (but for fold and unfold). Everything glides to
// its new place together; the old wires fade out and the new routes
// fade in.

let anim = null;          // a layout in motion: { group, u } (group: the cluster folding, u: 0 folded … 1 unfolded)
let pendingState = null;  // the engine's state, held back while a layout runs
const unfoldViews = new Map(); // cluster → { before, after } views around its unfold
const EDGE_JOG = 8;      // where a wire steps to an edge dot off its crossing (routes)
const OPEN_PAD = 16;      // around an unfolded cluster's contents
const FOLD_MS = 300;      // the glide
const FADE_MS = 150;      // new routes fading in
const ARRANGE_MS = 150;   // changes this close together are laid out once
const ease = t => t < 0.5 ? 4 * t * t * t : 1 - Math.pow(-2 * t + 2, 3) / 2;
let folding = false;
let glide = null;         // while gliding: { laid: wire keys laid out again, old: their old routes, e: 0 … 1 }
let fadeIn = null;        // after a glide: { laid, e } (new routes appearing)
window.__layoutMs = [];   // how long each layout took (ELK and all), for the tests

// The node you acted on (a new node: 'new', the one that appears next),
// for the layout that follows.
let acted = null;
const actOn = id => { acted = { id, t: performance.now() }; };
const ACT_MS = 2000;

// rootPos: a node's top-left in the level you're at.
const rootPos = id => { const n = nodeById(id); return n && toRoot(frameOf(n), { x: n.x, y: n.y }); };

// nearestCentre: of the nodes in frame fid, the one nearest the middle
// of the screen (by its centre).
function nearestCentre(fid) {
  const r = canvas.getBoundingClientRect(), c = fromScreen({ x: r.width / 2, y: r.height / 2 });
  let best = null, bd = Infinity;
  for (const id of frameNodes(fid)) {
    const p = rootPos(id), sz = nodeSize(nodeById(id)), s = frameScale(fid);
    if (!p) continue;
    const d = Math.hypot(p.x + s * sz.w / 2 - c.x, p.y + s * sz.h / 2 - c.y);
    if (d < bd) { bd = d; best = id; }
  }
  return best;
}

// levelsUp: frame fid, then each level around it (each with the group it
// contains as anchor), as long as the group's size follows its contents
// (unfolded; all: to the top regardless, for Space).
function levelsUp(fid, anchor, all) {
  const out = [{ fid, anchor }];
  for (let f = fid; f !== cur();) {
    const g = nodeById(f);
    if (!g || (!all && !g.unfolded) || (!all && parked.has(f))) break;
    out.push({ fid: frameOf(g), anchor: f });
    f = frameOf(g);
  }
  return out;
}

// Space: the level you are at (the innermost group you have zoomed into
// far enough to edit, under the middle of the screen; at the top, the
// patch), anchored on the node nearest the middle, then every level
// around it.
function tidy() {
  const r = canvas.getBoundingClientRect();
  const t = document.elementFromPoint(r.left + r.width / 2, r.top + r.height / 2);
  let fid = canvas.contains(t) ? frameAt(t).fid : base;
  while (fid !== cur() && !frameNodes(fid).length) fid = frameOf(nodeById(fid));
  // Junctions without a wire go: moved, nobody would find them again.
  const inLevels = new Set(levelsUp(fid, null, true).map(l => l.fid));
  const drop = BROWSE ? [] : graph.nodes.filter(n => isLone(n) && inLevels.has(frameOf(n))).map(n => n.id);
  if (drop.length && !anim && !layingOut) {
    graph.nodes = graph.nodes.filter(n => !drop.includes(n.id));
    indexGraph();
    if (selIds().some(id => drop.includes(id))) selected = null;
    renderNodes();
  }
  const anchor = nearestCentre(fid);
  if (anchor) arrange({ levels: levelsUp(fid, anchor, true), keep: anchor, manual: true, step: 'tidy up', drop });
  else if (drop.length) send({ op: 'movemany', moves: [], nodes: drop, step: 'tidy up' });
}

// Structure, per frame: which nodes (and their sizes), which wires. A
// layout runs when it changes; positions and values don't count.
let structKeys = null, knownIds = new Set();
let dirtyFrames = new Set(), arrangeTimer = 0;
// parked: nodes just added without wires (a Scope, a Cluster …), by id,
// with their card's size. Adding one is no reason to lay out: it stays
// where you put it until you wire it, its card changes size (a group
// opened), or its level is laid out for another reason (which places it
// too). A parked group's own inside is still laid out; the levels around
// it are not.
const parked = new Map();
const sizeKey = n => { const sz = nodeSize(n); return `${sz.w}x${sz.h}${n.unfolded ? '+' : ''}${isOpaque(n) ? 'o' : ''}`; };
function structureKeys(noting = false) {
  const m = new Map();
  const add = (f, s) => m.set(f, (m.get(f) || '') + s + ';');
  const wired = new Set(graph.wires.flatMap(w => [w.from, w.to]));
  for (const n of graph.nodes) {
    if (!inDrawing(n.id)) continue;
    const k = sizeKey(n);
    if (wired.has(n.id)) parked.delete(n.id);
    else if (parked.has(n.id)) {
      if (parked.get(n.id) === k) continue;
      parked.delete(n.id); // (resized: laid out now)
    } else if (noting && structKeys && !knownIds.has(n.id) && (!n.parent || knownIds.has(n.parent))) {
      parked.set(n.id, k);
      continue;
    }
    add(frameOf(n), `${n.id}:${k}`);
  }
  // (a port in both: its group's card outside, its edge column inside,
  // where the fixed ports' order is laid out)
  for (const P of graph.nodes) if (isPortNode(P) && inDrawing(P.parent) && !parked.has(P.parent)) {
    const k = `${P.id}:${portNameOf(P)}${pinned(P) ? '@' + P.y : ''}${anon(P) ? '~' : ''}`;
    add(frameOf(nodeById(P.parent)), k);
    add(P.parent, k);
  }
  for (const sg of wireSegs) add(sg.fid, sg.key);
  return m;
}
function snapshotStructure() {
  for (const [id] of parked) { const n = nodeById(id); if (n) parked.set(id, sizeKey(n)); else parked.delete(id); } // (its inside laid out: new size)
  structKeys = structureKeys();
  knownIds = new Set(graph.nodes.map(n => n.id));
  knownFrames = new Map(graph.nodes.map(n => [n.id, frameOf(n)]));
}

// noteStructure (after each render): what changed since the last
// layout, laid out after ARRANGE_MS.
function noteStructure() {
  if (layingOut || anim || loadPending) return;
  if (!structKeys) { loadPending = true; requestAnimationFrame(() => layoutAll(true)); return; } // the first state
  const keys = structureKeys(true);
  for (const [f, k] of keys) if (structKeys.get(f) !== k) dirtyFrames.add(f);
  for (const f of structKeys.keys()) if (!keys.has(f)) { const g = nodeById(f); if (g) dirtyFrames.add(frameOf(g)); }
  if (dirtyFrames.size && !arrangeTimer) arrangeTimer = setTimeout(runArrange, ARRANGE_MS);
}

async function runArrange() {
  arrangeTimer = 0;
  if (layingOut || anim || loadPending) { if (dirtyFrames.size) arrangeTimer = setTimeout(runArrange, 50); return; }
  const drawn = f => f === cur() || (hasFrame(nodeById(f)) && inDrawing(f));
  const dirty = [...dirtyFrames].filter(drawn);
  dirtyFrames.clear();
  if (!dirty.length) { snapshotStructure(); return; }
  // The node acted on: the one you touched, or the node that is new.
  let keep = null;
  if (acted && performance.now() - acted.t < ACT_MS) {
    keep = acted.id === 'new' ? graph.nodes.find(n => !knownIds.has(n.id) && inDrawing(n.id))?.id : nodeById(acted.id) && inDrawing(acted.id) ? acted.id : null;
  }
  acted = null;
  // Innermost first; each level once, with the node acted on as its
  // anchor if it's there, else the group below it that was laid out,
  // else the node nearest the middle of the screen.
  const depth = f => f === cur() ? 0 : frameChain(f).length;
  dirty.sort((a, b) => depth(b) - depth(a) || (a < b ? -1 : 1));
  const keepChain = keep ? [keep, ...frameChain(keep)] : [];
  const levels = [], seen = new Set();
  for (const f of dirty) {
    if (seen.has(f)) continue;
    const i = keepChain.indexOf(f);
    const anchor = i > 0 ? keepChain[i - 1] : nearestCentre(f);
    for (const l of levelsUp(f, anchor, false)) {
      if (seen.has(l.fid)) continue;
      seen.add(l.fid);
      const j = keepChain.indexOf(l.fid);
      levels.push(j > 0 ? { fid: l.fid, anchor: keepChain[j - 1] } : l);
    }
  }
  levels.sort((a, b) => depth(b.fid) - depth(a.fid));
  keep ||= levels.find(l => l.anchor)?.anchor;
  await arrange({ levels, keep });
}

// layoutAll lays out every level of the patch from the inside out (each
// cluster's contents, folded or not, then the level you're at), without
// a glide: for a patch just loaded (and the first state). fit: then show
// the whole patch.
let loadPending = false;
async function layoutAll(fit = false) {
  loadPending = true;
  if (layingOut || anim) { requestAnimationFrame(() => layoutAll(fit)); return; }
  clearTimeout(arrangeTimer); arrangeTimer = 0; dirtyFrames.clear();
  loadPending = false;
  const depth = id => frameChain(id).length;
  const groups = graph.nodes.filter(n => hasFrame(n) && inDrawing(n.id))
    .map(n => n.id).sort((a, b) => depth(b) - depth(a) || (a < b ? -1 : 1));
  await arrange({ levels: [...groups, cur()].map(fid => ({ fid, anchor: null })), motion: false, manual: true }); // (a patch loaded: all of it placed)
  if (fit) fitView();
}

// fitView shows every card of the patch, centred, with a margin; never
// zoomed in past 100 % (a small patch stays at its normal size).
function fitView() {
  const was = base;
  toTopBase(false);
  const b = patchBox();
  if (!b) { if (was) renderNodes(); return; }
  const { x0, y0, x1, y1 } = b, c = canvas.getBoundingClientRect();
  const k = Math.max(zoomMin(), Math.min(1, fitScale(b, c)));
  view.k = k;
  view.x = c.width / 2 - k * (x0 + x1) / 2;
  view.y = c.height / 2 - k * (y0 + y1) / 2;
  if (was) renderNodes();
  applyView();
}

const toggleFold = id => {
  const G = nodeById(id);
  if (!hasFrame(G)) return;
  arrange({ fold: id, levels: levelsUp(frameOf(G), id, false), keep: id });
};

// arrange lays out the given levels (innermost first: { fid, anchor }),
// each measured with the levels below it in their end state, and moves
// everything there. keep: the node whose place on screen is kept. fold:
// the cluster to fold or unfold (its inside laid out too, unfolding).
// hint: a node just dropped (its place tells ELK its column and order).
// motion: false puts everything in place at once.
let arrangeQueue = []; // asked for while another layout ran: in turn
// wiredOut: some wire runs between n (or what's inside it) and the rest.
const within = (id, x) => { for (let m = nodeById(x); m; m = m.parent ? nodeById(m.parent) : null) if (m.id === id) return true; return false; };
const wiredOut = n => graph.wires.some(w => within(n.id, w.from) !== within(n.id, w.to));
// knownFrames: the level each node was in at the last layout.
let knownFrames = new Map();
async function arrange(req) {
  if (anim || layingOut) { arrangeQueue.push(req); return; }
  const { fold = null, hint = null, motion = true, manual = false, step = '', drop = [] } = req;
  let { keep = null } = req;
  let { levels } = req;
  if (!window.ELK) return;
  const G = fold ? nodeById(fold) : null;
  if (fold && !hasFrame(G)) return;
  levels = levels.filter(l => l.fid === cur() || nodeById(l.fid));
  if (!levels.length && !fold) return;
  // (A level laid out places its parked nodes too: they are parked no more.)
  const laidOut = new Set([...levels.map(l => l.fid), ...(fold ? [frameOf(G)] : [])]);
  for (const [id] of parked) { const n = nodeById(id); if (!n || laidOut.has(frameOf(n))) parked.delete(id); }
  layingOut = folding = true;
  window.__lastKeep = keep; // (the tests)
  const t0 = performance.now();
  let orig = null;
  const oldBorders = borders;
  try {
    const unfolding = fold ? !G.unfolded : false;
    // u: how open the folding card is (0 folded … 1 unfolded), start and end.
    const uEnd = unfolding ? 1 : 0, uStart = fold ? 1 - uEnd : 0;
    const newPos = new Map(), newRoutes = new Map(), laid = [], newBorders = new Map(borders), routeFrame = new Map();
    // Nodes without wires stay where they are: only a layout you
    // ask for (Space, Tidy up, loading a patch) moves them; one after an
    // edit or a fold places only what is wired. (A group without wires
    // between its inside and its level counts as one. A node that just
    // changed level, grouped or ungrouped, has no place there yet: it is
    // placed.) Put back as soon as their level is laid out, so the level
    // around is measured with them where they stay (a group's box fits
    // its contents).
    const stays = new Set();
    const stay = k => {
      const n = nodeById(k);
      if (manual || !n || isPortNode(n) || !orig.has(k) || wiredOut(n)) return false;
      if (knownFrames.has(k) && knownFrames.get(k) !== frameOf(n)) return false;
      stays.add(k);
      return true;
    };
    const take = (f, r) => {
      for (const [k, v] of r.pos) newPos.set(k, stay(k) ? orig.get(k) : v);
      for (const [k, v] of r.routes) { newRoutes.set(k, v); routeFrame.set(k, f); }
      laid.push(...r.wires);
      if (f !== '') { if (r.border) newBorders.set(f, r.border); else newBorders.delete(f); }
    };
    // In between, the crossings move from the old heights to the new.
    const blend = e => new Map([...new Set([...oldBorders.keys(), ...newBorders.keys()])].map(f => {
      const a = oldBorders.get(f), b = newBorders.get(f);
      if (!a || !b) return [f, e < 0.5 ? a : b];
      const mixM = (m, n) => new Map([...n].map(([k, y]) => [k, m.has(k) ? m.get(k) + (y - m.get(k)) * e : y]));
      return [f, { in: mixM(a.in, b.in), out: mixM(a.out, b.out), l: a.l + (b.l - a.l) * e, r: a.r + (b.r - a.r) * e, half: (a.half || 0) + ((b.half || 0) - (a.half || 0)) * e }];
    }).filter(([, v]) => v));
    orig = new Map(graph.nodes.map(n => [n.id, { x: n.x, y: n.y }]));
    const place = (k, p) => { const n = nodeById(k); n.x = p.x; n.y = p.y; const el = nodeEl(k); if (el) { el.style.left = p.x + 'px'; el.style.top = p.y + 'px'; } };
    // A state: positions, how open the folding card is, the crossings.
    const placeAll = (at, u, bd) => {
      for (const k of newPos.keys()) place(k, at.get(k));
      anim = { group: fold, u };
      borders = bd;
      layoutFrames();
    };
    // Each level is measured with what's below it in its end state
    // (contents placed, box open or folded, crossings placed), so ELK
    // sees each card exactly as it will be. The end state is only
    // measured, never shown: the start goes back before the layout is
    // awaited (the browser paints while waiting).
    // (Folding too: folded, its crossings are spaced for the scaled-down
    // box, see elkFrame.)
    if (fold) take(fold, await elkFrame(fold, measureFrame(fold), { folded: !unfolding }));
    for (let i = 0; i < levels.length; i++) {
      const { fid, anchor } = levels[i];
      measuring = true;
      placeAll(newPos, uEnd, newBorders);
      const sizes = measureFrame(fid);
      measuring = false;
      placeAll(orig, uStart, oldBorders);
      if (!sizes.size) continue;
      take(fid, await elkFrame(fid, sizes, { anchor, hint }));
      // A folded group whose dots moved on its card's edge (its inside
      // laid out anew): the level around it too, or the wires outside
      // keep routes to where the dots were (drawn straight). Anchored
      // on the group, in turn by depth (innermost first).
      const g = fid === cur() ? null : nodeById(fid), up = g && frameOf(g);
      if (!g || g.unfolded || levels.some(l => l.fid === up) || !wiredOut(g)) continue;
      // (In the end state: does every wire outside to it still end on
      // its route? The same test the drawing makes.)
      measuring = true;
      placeAll(newPos, uEnd, newBorders);
      const stale = wireLines(up).some(l => !l.routed && (l.fromId === g.id || l.toId === g.id));
      measuring = false;
      placeAll(orig, uStart, oldBorders);
      if (!stale) continue;
      const depthOf = f => f === cur() ? 0 : frameChain(f).length, d = depthOf(up);
      let j = i + 1;
      while (j < levels.length && depthOf(levels[j].fid) >= d) j++;
      levels.splice(j, 0, { fid: up, anchor: g.id });
      if (keep && within(g.id, keep)) keep = g.id; // (the group keeps its place on screen; inside, what was moved goes where the layout puts it)
      window.__dotsMoved = (window.__dotsMoved || 0) + 1; // (the tests)
    }
    for (const k of newPos.keys()) if (!nodeById(k)) newPos.delete(k); // (removed meanwhile)
    // The node acted on keeps its place on screen: the level you're at
    // moves as a whole (whole pixels) by however much it would drift.
    // (Inside a group a shift shows nowhere: the box fits its contents.)
    window.__stays = [...stays]; // (the tests)
    const top = levels[levels.length - 1]?.fid;
    let a0 = null; // the anchor's place in the level you're at, before
    if (keep && nodeById(keep) && top === cur()) {
      placeAll(newPos, uEnd, newBorders);
      const a1 = topPos(keep);
      placeAll(orig, uStart, oldBorders);
      a0 = topPos(keep);
      const dx = Math.round(a0.x - a1.x), dy = Math.round(a0.y - a1.y);
      if (dx || dy) {
        for (const [k, p] of newPos) if (frameOf(nodeById(k)) === top && !stays.has(k)) newPos.set(k, { x: p.x + dx, y: p.y + dy });
        for (const [k, pts] of newRoutes) if (routeFrame.get(k) === top) newRoutes.set(k, pts.map(p => ({ x: p.x + dx, y: p.y + dy })));
      }
    }
    const old = new Map([...newPos.keys()].map(k => [k, orig.get(k)]));
    // With a group as the base, the view is in its units: the anchor is
    // kept on screen by moving the view (whatever the levels around the
    // base do, which the top level's shift above takes care of in the
    // patch). (At the top level the shift does it, as ever.)
    const ks0 = base && keep && !G && rootPos(keep) ? toScreen(rootPos(keep)) : null;
    const holdAnchor = () => { const r = ks0 && rootPos(keep); if (r) { view.x = ks0.x - view.k * r.x; view.y = ks0.y - view.k * r.y; drawWorld(); } };
    if (!motion) {
      for (const [k, p] of newPos) place(k, p);
    } else {
      // The camera: still, except around a fold: unfolding
      // zooms out just enough to show the whole group, folding right
      // after goes back to the view before. S: the card's top-left on
      // screen, k: the zoom.
      const v0 = { ...view }, canvasR = canvas.getBoundingClientRect();
      const P = G ? frameOf(G) : null;
      let S0 = null, S1 = null, k1 = v0.k;
      if (G) {
        placeAll(newPos, uEnd, newBorders);
        const a1 = toRoot(P, { x: G.x, y: G.y }), gs = nodeSize(G), ps = frameScale(P);
        const W1 = gs.w * ps, H1 = gs.h * ps; // (its size at the end, in root units: from data)
        placeAll(old, uStart, oldBorders);
        const a0 = toRoot(P, { x: G.x, y: G.y });
        S0 = { x: v0.x + v0.k * a0.x, y: v0.y + v0.k * a0.y };
        S1 = { ...S0 };
        const back = unfoldViews.get(fold);
        const m = 24, cw = canvasR.width, ch = canvasR.height;
        if (!unfolding && back && back.base === base && Math.abs(view.x - back.after.x) < 0.5 && Math.abs(view.y - back.after.y) < 0.5 && Math.abs(view.k - back.after.k) < 1e-6) {
          k1 = back.before.k; S1 = { x: back.before.x + k1 * a1.x, y: back.before.y + k1 * a1.y };
        } else if (unfolding) {
          k1 = Math.max(ZOOM.min, Math.min(v0.k, (cw - 2 * m) / W1, (ch - 2 * m) / H1));
          if (S1.x + W1 * k1 > cw - m) S1.x = cw - m - W1 * k1;
          if (S1.y + H1 * k1 > ch - m) S1.y = ch - m - H1 * k1;
          S1.x = Math.max(S1.x, Math.min(m, S0.x)); S1.y = Math.max(S1.y, Math.min(m, S0.y));
        }
        unfoldViews.delete(fold);
      }
      // Every card seen at the start or the end of the glide (where the
      // camera is then, where the cards are then) is built for it.
      const v1 = G ? (() => { const a1 = (placeAll(newPos, uEnd, newBorders), toRoot(P, { x: G.x, y: G.y })); placeAll(old, uStart, oldBorders); return { k: k1, x: S1.x - k1 * a1.x, y: S1.y - k1 * a1.y }; })() : v0;
      const regions = [cullRect(CULL.build, v0), cullRect(CULL.build, v1)], seen = new Set();
      for (const [at, u, bd] of [[newPos, uEnd, newBorders], [old, uStart, oldBorders]]) {
        placeAll(at, u, bd);
        for (const n of graph.nodes) {
          if (!inDrawing(n.id)) continue;
          const b = cardBox(n);
          if (!b ? !base : regions.some(r => meets(b, r))) seen.add(n.id); // (with a group as base, no box: outside it)
        }
      }
      if ([...seen].some(id => !built.has(id))) { cullForce = seen; renderNodes(); cullForce = null; }
      // The wires laid out again fade out on their old routes while
      // everything moves (window.__foldFrame: the tests look at each frame).
      glide = { laid: new Set(laid.map(w => w.key)), old: new Map(laid.map(w => [w.key, routes.get(w.key)]).filter(([, v]) => v)), e: 0 };
      for (const w of laid) routes.delete(w.key);
      await new Promise(done => {
        const ts = performance.now();
        const frame = now => {
          try { // (whatever happens in a frame, the glide ends)
            const t = Math.max(0, Math.min(1, (now - ts) / FOLD_MS)), e = ease(t);
            for (const [k, p] of newPos) { const o = old.get(k); place(k, { x: o.x + (p.x - o.x) * e, y: o.y + (p.y - o.y) * e }); }
            anim = { group: fold, u: uStart + (uEnd - uStart) * e };
            borders = blend(e);
            layoutFrames();
            // Inside a group the anchor's place also depends on the box
            // around it (its fit: the leftmost node, the crossings), which
            // doesn't move in a straight line: the level you're at follows
            // it, so the anchor stays put in every frame.
            if (a0 && !G && frameOf(nodeById(keep)) !== cur()) {
              const r = topPos(keep), dx = a0.x - r.x, dy = a0.y - r.y;
              if (Math.abs(dx) > 1e-6 || Math.abs(dy) > 1e-6) {
                for (const k of newPos.keys()) { const n = nodeById(k); if (frameOf(n) === cur()) place(k, { x: n.x + dx, y: n.y + dy }); }
                layoutFrames();
              }
            }
            holdAnchor();
            if (G) {
              const k = v0.k * Math.pow(k1 / v0.k, e), S = { x: S0.x + (S1.x - S0.x) * e, y: S0.y + (S1.y - S0.y) * e };
              const a = toRoot(P, { x: G.x, y: G.y });
              view.k = k; view.x = S.x - k * a.x; view.y = S.y - k * a.y;
              applyView();
            }
            glide.e = e;
            drawWires();
            window.__foldFrame?.(t);
            if (t < 1) requestAnimationFrame(frame); else done();
          } catch (err) { done(); throw err; }
        };
        requestAnimationFrame(frame);
      });
      glide = null;
      if (G && unfolding) unfoldViews.set(fold, { before: v0, after: { ...view }, base });
    }
    // The end state, for real.
    for (const [k, p] of newPos) Object.assign(nodeById(k), p);
    if (G) G.unfolded = unfolding;
    for (const [k, v] of newRoutes) routes.set(k, v);
    borders = newBorders;
    anim = null;
    if (motion) fadeIn = { laid: new Set(laid.map(w => w.key)), e: 0, t0: performance.now() };
    renderNodes();
    holdAnchor();
    const moves = [...newPos].map(([node, p]) => ({ node, ...p }));
    if (fold) send({ op: 'fold', node: fold, value: unfolding ? 1 : 0, moves });
    else if (moves.length) send({ op: 'movemany', moves, ...(step ? { step } : {}), ...(drop.length ? { nodes: drop } : {}) }); // (step: a layout you asked for is an undo step of its own)
    window.__layoutMs.push(performance.now() - t0 - (motion ? FOLD_MS : 0));
    if (fadeIn) {
      const step = now => {
        if (!fadeIn) return;
        fadeIn.e = Math.min(1, (now - fadeIn.t0) / FADE_MS);
        if (fadeIn.e >= 1) fadeIn = null;
        drawWires();
        if (fadeIn) requestAnimationFrame(step);
      };
      requestAnimationFrame(step);
    }
  } catch (err) {
    anim = null; glide = null;
    borders = oldBorders;
    for (const [k, p] of orig || []) { const n = nodeById(k); if (n) { n.x = p.x; n.y = p.y; } }
    toast('Layout failed: ' + err.message);
    renderNodes();
  } finally {
    anim = null;
    layingOut = folding = false;
    snapshotStructure();
    if (pendingState) { const st = pendingState; pendingState = null; setGraph(st); }
    if (arrangeQueue.length) { const next = arrangeQueue.shift(); requestAnimationFrame(() => arrange(next)); }
  }
}

$('#unmuteBtn').onclick = e => { e.currentTarget.blur(); send({ op: 'unmute' }); };
// (A list you chose from lets the keyboard go: else Space opens it again.)
$('#patchList').addEventListener('change', e => e.target.blur());
$('#tidyBtn').onclick = e => { e.currentTarget.blur(); tidy(); };
$('#fitBtn').onclick = e => { e.currentTarget.blur(); fitView(); };
$('#undoBtn').onclick = e => { e.currentTarget.blur(); undoRedo(false); };
$('#redoBtn').onclick = e => { e.currentTarget.blur(); undoRedo(true); };

const svgNS = 'http://www.w3.org/2000/svg';
function svgPath(d, cls) {
  const p = document.createElementNS(svgNS, 'path');
  p.setAttribute('d', d);
  p.setAttribute('class', cls);
  return p;
}

function sameWire(a, b) { return a.from === b.from && a.out === b.out && a.to === b.to && a.in === b.in; }

// wireLines: the wires between nodes of frame fid (the level you're at,
// or a miniature), in that frame's units: each the route ELK planned in
// the last layout, as long as both ends are where the layout put them;
// otherwise a straight line from dot to dot (temporary: the next layout
// gives it a route). Routing is ELK's job alone.
function wireLines(fid = base) {
  const lines = [];
  if (fid === base) rects = nodeRects();
  for (const sg of wireSegs) {
    if (sg.fid !== fid) continue;
    const a = endPos(sg.a), b = endPos(sg.b);
    if (!a || !b) continue;
    const rt = routes.get(sg.key);
    let pts = [a, b], routed = false, fade = 1;
    // Laid out again: during the glide its old route fades out, then the
    // new one fades in.
    if (glide?.laid.has(sg.key)) {
      const o = glide.old.get(sg.key);
      if (!o) continue;
      lines.push({ w: sg.w, seg: sg, pts: o, a: o[0], b: o[o.length - 1], routed: true, ghost: true, fade: 1 - glide.e, fromId: sg.a.node ?? '', toId: sg.b.node ?? '' });
      continue;
    }
    if (fadeIn?.laid.has(sg.key)) fade = fadeIn.e;
    // A piece from a group's edge starts at a crossing ELK placed in a
    // column of its own beside the nodes; open, the box reaches it.
    // Folded, the box is fitted to the nodes, and the run from the edge
    // dot turns no further out than the box's edge.
    const open = fid !== '' && frames.get(fid)?.s >= 1;
    // Folded, the edge dots are spread out in the card's units, so a dot
    // may sit above or below its crossing: the route's first (last)
    // vertical run takes up the difference (a straight route gets one).
    // Open too: a row may sit off its crossing (fixed there, or making
    // way for one that is).
    const edgeOk = (e, p, q) => e.border !== undefined || near(p, q);
    const edge = sg.a.border !== undefined || sg.b.border !== undefined;
    // (A route of two points is a straight run: its ends must stay level.)
    if (rt && (rt.length >= 4 || (rt.length === 2 && (Math.abs(a.y - b.y) < 0.5 || !open || edge))) && edgeOk(sg.a, rt[0], a) && edgeOk(sg.b, rt[rt.length - 1], b)) {
      // The planned route, its ends put exactly on the dots (a dot may
      // have moved a little since: an implicit port follows its partner
      // inside), first and last runs kept horizontal.
      let src = rt;
      if (rt.length === 2 && Math.abs(a.y - b.y) >= 0.5) { const mx = (rt[0].x + rt[1].x) / 2; src = [rt[0], { x: mx, y: rt[0].y }, { x: mx, y: rt[1].y }, rt[1]]; }
      const z = src.length - 1;
      const mid = src.slice(1, -1).map(p => ({ ...p }));
      // A group's edge dot may sit higher or lower than the crossing ELK
      // planned (rows spread apart to stay readable, or fixed by hand).
      // Then the route stays as planned and steps to the dot in the gap
      // beside the box's edge (ELK keeps the crossings in a column of
      // their own, clear of the nodes). Moving the route's last run to
      // the dot's height instead could run it through a node.
      let head = [], tail = [];
      if (sg.a.border !== undefined && z > 1 && Math.abs(src[0].y - a.y) >= 0.5) {
        const xj = Math.max(a.x, src[0].x) + EDGE_JOG;
        head = [{ x: xj, y: a.y }, { x: xj, y: src[0].y }];
      } else if (z > 1) {
        mid[0].y = a.y;
        if (sg.a.border !== undefined && mid.length > 1) mid[0].x = mid[1].x = Math.max(mid[0].x, a.x);
      }
      if (sg.b.border !== undefined && z > 1 && Math.abs(src[z].y - b.y) >= 0.5) {
        const xj = Math.min(b.x, src[z].x) - EDGE_JOG;
        tail = [{ x: xj, y: src[z].y }, { x: xj, y: b.y }];
      } else if (z > 1) {
        const k = mid.length - 1;
        mid[k].y = b.y;
        if (sg.b.border !== undefined && k > 0) mid[k].x = mid[k - 1].x = Math.min(mid[k].x, b.x);
      }
      pts = [{ ...a }, ...head, ...mid, ...tail, { ...b }];
      routed = true;
    }
    // fromId/toId: the nodes the piece leaves and enters (a group, for
    // a piece outside it), "" for its own edge seen from inside.
    // routed: it follows its planned route (else a temporary straight
    // line). fade: how visible (gliding, fading in).
    const line = { w: sg.w, seg: sg, pts, a, b, routed, fade, fromId: sg.a.node ?? '', toId: sg.b.node ?? '' };
    tidyLine(line);
    lines.push(line);
  }
  return lines;
}

// endPos: where a piece ends, in its frame: a port's dot, or the dot of
// the group's implicit port seen from inside the group.
function endPos(e) {
  if (e.border === undefined) return localPortPos(e.node, e.dir, e.port);
  const p = localPortPos(e.border, e.dir, e.port), f = frames.get(e.border), g = nodeById(e.border);
  if (!p || !f || !g) return null;
  // A declared port's piece runs on past the box's edge, through the
  // column beside it, to just short of its row (name, value), so
  // you see which row it belongs to.
  const P = edgePortNode(e.border, e.dir, e.port), named = P && !anon(P);
  let x = p.x;
  if (named) {
    // (The name starts EDGE.nameIn from the card's left edge, ends
    // EDGE.nameOut from its right: dot, its overhang and the gap.)
    const tw = textW(e.port, EDGE.nameFont);
    if (e.dir === 'in') {
      x = g.x + Math.min(f.left, EDGE.nameIn + tw + EDGE.stub);
    } else x = g.x + Math.max(f.right, nodeSize(g).w - EDGE.nameOut - tw - EDGE.stub);
  }
  return { x: (x - g.x - f.d.x) / f.s, y: (p.y - g.y - f.d.y) / f.s };
}

// tidyLine drops repeated points and the middle of straight runs, so a
// straight stretch is one segment.
function tidyLine(line) {
  const out = [];
  for (const p of line.pts) {
    const q = out[out.length - 1], r = out[out.length - 2];
    if (q && Math.abs(p.x - q.x) < 0.5 && Math.abs(p.y - q.y) < 0.5) continue;
    if (r && ((Math.abs(r.x - q.x) < 0.5 && Math.abs(q.x - p.x) < 0.5) || (Math.abs(r.y - q.y) < 0.5 && Math.abs(q.y - p.y) < 0.5))) out.pop();
    out.push(p);
  }
  line.pts = out;
}

// ------------------------------------------- checks (used by the tests)

let rects = [];
function nodeRects() {
  return kids(base).filter(n => inDrawing(n.id)).map(n => {
    const sz = nodeSize(n);
    return { id: n.id, x0: n.x, y0: n.y, x1: n.x + sz.w, y1: n.y + sz.h };
  });
}

// hitsNode: does the segment p–q come into node r (grown by -m px)?
const hitsNode = (p, q, r, m = 1) => Math.max(p.x, q.x) > r.x0 + m && Math.min(p.x, q.x) < r.x1 - m &&
  Math.max(p.y, q.y) > r.y0 + m && Math.min(p.y, q.y) < r.y1 - m;

// clearOfNodes: does the wire keep clear of every node (by -margin px),
// apart from leaving its own output and entering its own input?
function clearOfNodes(pts, w, margin = 1) { // w: a line from wireLines
  for (let k = 0; k < pts.length - 1; k++) {
    for (const r of rects) {
      if ((k === 0 && r.id === w.fromId) || (k === pts.length - 2 && r.id === w.toId)) continue;
      if (hitsNode(pts[k], pts[k + 1], r, margin)) return false;
    }
  }
  return true;
}

function segsOf(line) {
  const out = [], n = line.pts.length - 1;
  for (let k = 0; k < n; k++) {
    const p = line.pts[k], q = line.pts[k + 1];
    const vert = Math.abs(p.x - q.x) < 0.5;
    out.push({ line, k, vert, at: vert ? p.x : p.y, lo: vert ? Math.min(p.y, q.y) : Math.min(p.x, q.x), hi: vert ? Math.max(p.y, q.y) : Math.max(p.x, q.x),
      first: k === 0, last: k === n - 1 });
  }
  return out;
}

// Two wires may share a stretch only if they come from the same output
// (one signal: a trunk that branches) or where they arrive at the same
// input (the last run).
function mayShare(s, t) {
  const v = s.line.w, u = t.line.w;
  return (v.from === u.from && v.out === u.out) || (s.last && t.last && v.to === u.to && v.in === u.in);
}
const clash = (s, t, gap) => s.line !== t.line && s.vert === t.vert && Math.abs(s.at - t.at) < gap &&
  Math.min(s.hi, t.hi) - Math.max(s.lo, t.lo) > 2 && !mayShare(s, t);

// wireOverlaps counts pairs of wires that run on top of each other where
// they shouldn't.
function wireOverlaps() {
  const segs = wireLines().flatMap(segsOf);
  let n = 0;
  for (let i = 0; i < segs.length; i++) for (let j = i + 1; j < segs.length; j++) if (clash(segs[i], segs[j], 3)) n++;
  return n;
}

// junctions finds where a trunk branches: points that wires from the
// same output pass through, heading in three or more directions. A dot
// marks each one, as in a circuit diagram.
function junctions(lines) {
  const key = p => `${Math.round(p.x)},${Math.round(p.y)}`;
  const dirs = new Map(); // point → set of directions leaving it, per output
  const dirTo = (p, q) => Math.abs(q.x - p.x) > Math.abs(q.y - p.y) ? (q.x > p.x ? 'R' : 'L') : (q.y > p.y ? 'D' : 'U');
  const bySrc = new Map();
  for (const l of lines) {
    const k = l.w.from + '|' + l.w.out;
    if (!bySrc.has(k)) bySrc.set(k, []);
    bySrc.get(k).push(l);
  }
  const out = [];
  for (const group of bySrc.values()) {
    if (group.length < 2) continue;
    dirs.clear();
    const verts = group.flatMap(l => l.pts.slice(1, -1));
    for (const v of verts) {
      const set = new Set();
      for (const l of group) for (let k = 0; k < l.pts.length - 1; k++) {
        const p = l.pts[k], q = l.pts[k + 1];
        const on = Math.abs(p.x - q.x) < 0.5 ? Math.abs(v.x - p.x) < 0.5 && v.y >= Math.min(p.y, q.y) - 0.5 && v.y <= Math.max(p.y, q.y) + 0.5
          : Math.abs(v.y - p.y) < 0.5 && v.x >= Math.min(p.x, q.x) - 0.5 && v.x <= Math.max(p.x, q.x) + 0.5;
        if (!on) continue;
        if (Math.hypot(p.x - v.x, p.y - v.y) > 0.5) set.add(dirTo(v, p));
        if (Math.hypot(q.x - v.x, q.y - v.y) > 0.5) set.add(dirTo(v, q));
      }
      if (set.size >= 3 && !dirs.has(key(v))) { dirs.set(key(v), true); out.push({ v, w: group[0].w }); }
    }
  }
  return out;
}

// The wires under the pointer (and the selected one) are drawn on top of
// all others and highlighted, the rest dimmed, and the dots they join
// light up: hovering is enough to see where a wire leads. Where several
// wires run on top of each other (a trunk from one output), all of them
// light up, so you see there are several.
let hoverWires = [];

function setHover(ws) {
  if (ws.length && drag) return; // not while dragging something
  if (ws.length === hoverWires.length && ws.every(w => hoverWires.some(h => sameWire(h, w)))) return;
  hoverWires = ws;
  showWireFocus();
}

// The wires the pointer is on: every wire whose hit area is under it, and
// of those the nearest line and all that lie exactly on it (a neighbour
// a few px away is a different wire, not one hidden underneath).
function wiresAt(e) {
  const gs = new Set();
  for (const el of document.elementsFromPoint(e.clientX, e.clientY)) {
    // (a wire inside a group's box: its pieces are in the box's frame)
    const mg = el.matches?.('.miniwires g.wire path.hit') && el.parentNode;
    if (mg?.__pts) { gs.add(mg); continue; }
    if (el.closest?.('.node, header, footer, #ai')) break; // a card or panel above the wires
    const g = el.matches?.('#wires g.wire path.hit') && el.parentNode;
    if (g?.__pts) gs.add(g);
  }
  const wiresOf = g => g.__wires || [g.__wire];
  const uniq = ws => ws.filter((w, i) => ws.findIndex(x => sameWire(x, w)) === i);
  if (gs.size < 2) return uniq([...gs].flatMap(wiresOf));
  const c = canvas.getBoundingClientRect(), p = fromScreen({ x: e.clientX - c.left, y: e.clientY - c.top });
  const ptsOf = g => g.__fid ? g.__pts.map(q => toRoot(g.__fid, q)) : g.__pts;
  const dist = pts => Math.min(...pts.slice(1).map((q, k) => {
    const a = pts[k], dx = q.x - a.x, dy = q.y - a.y, L = dx * dx + dy * dy;
    const t = L ? Math.max(0, Math.min(1, ((p.x - a.x) * dx + (p.y - a.y) * dy) / L)) : 0;
    return Math.hypot(p.x - a.x - t * dx, p.y - a.y - t * dy);
  }));
  const ds = [...gs].map(g => [g, dist(ptsOf(g))]), near = Math.min(...ds.map(d => d[1]));
  const out = [];
  for (const [g, d] of ds) if (d <= near + 0.75) out.push(...wiresOf(g));
  return uniq(out);
}

// Hover is followed from pointer movement rather than enter/leave events:
// bringing a wire to the front moves it in the page, and the browser then
// never reports the pointer leaving it.
document.addEventListener('pointermove', e => {
  setHover(e.target.closest?.('#wires g.wire, .miniwires g.wire') ? wiresAt(e) : []);
});

// A wire lights up whole: its pieces at every level drawn (on the
// canvas and inside groups' boxes), and the group edge dots it passes.
function showWireFocus() {
  // (a piece is lit when any wire it carries is)
  const hovered = g => (g.__wires || [g.__wire]).some(w => hoverWires.some(h => sameWire(h, w)));
  const focus = [selected?.kind === 'wire' ? selected.wire : null, ...hoverWires].filter(Boolean);
  const layers = [wiresEl, ...nodesEl.querySelectorAll('.miniwires')];
  const all = [];
  for (const svg of layers) for (const g of svg.querySelectorAll(':scope > g.wire')) {
    const on = focus.some(w => (g.__wires || [g.__wire]).some(x => sameWire(w, x)));
    g.classList.toggle('hover', hovered(g));
    if (on) svg.append(g); // to the front; the hovered ones end up last
    all.push(g);
  }
  if (hoverWires.length) {
    for (const svg of layers) {
      const gs = [...svg.querySelectorAll(':scope > g.wire')].filter(hovered);
      if (gs.length) svg.append(...gs);
    }
    hoverWires = hoverWires.filter(w => all.some(g => (g.__wires || [g.__wire]).some(x => sameWire(x, w))));
  }
  const on = focus.length > 0 && (hoverWires.length > 0 || selected?.kind === 'wire');
  for (const svg of layers) svg.classList.toggle('focus', on);
  for (const el of nodesEl.querySelectorAll('.port.lit')) el.classList.remove('lit');
  for (const w of focus) {
    for (const [id, dir, name] of [[w.from, 'out', w.out], [w.to, 'in', w.in]]) {
      nodesEl.querySelector(`.node[data-id="${id}"] .port.${dir}[data-port="${CSS.escape(name)}"]`)?.classList.add('lit');
    }
    // (the edge dots it crosses on its way)
    for (const [g, ip] of implicitPorts) for (const dir of ['in', 'out']) for (const p of ip[dir]) {
      if ([...p.wires].some(x => sameWire(x, w))) nodesEl.querySelector(`.node[data-id="${g}"] > .iports > .port.${dir}[data-port="${CSS.escape(p.key)}"]`)?.classList.add('lit');
    }
  }
}

let drawnLines = []; // the wires as last drawn (the tests look at these)
function drawWires() {
  const paths = [];
  const lines = drawnLines = wireLines();
  for (const { w, pts, seg, routed, fade, ghost } of lines) {
    const kind = wireClass(w);
    const isSel = selected?.kind === 'wire' && seg.wires.some(x => sameWire(selected.wire, x));
    const d = roundedPath(pts);
    const g = document.createElementNS(svgNS, 'g');
    g.setAttribute('class', 'wire' + (isSel ? ' selected' : '') + (routed ? '' : ' temp') + (ghost ? ' ghost' : '') + (seg.wires.every(wireOff) ? ' off' : ''));
    if (fade < 1) g.style.opacity = fade;
    g.__wire = w;
    g.__wires = seg.wires; // (all the wires this piece carries: one line for several, from one output)
    g.__seg = seg;
    g.__pts = pts;
    g.append(svgPath(d, kind + (isSel ? ' selected' : '')), svgPath(d, 'hit'));
    g.addEventListener('pointerdown', e => { e.stopPropagation(); select({ kind: 'wire', wire: w }); });
    paths.push(g);
  }
  for (const { v, w } of junctions(lines.filter(l => !l.ghost))) {
    const kind = wireClass(w);
    const c = document.createElementNS(svgNS, 'circle');
    c.setAttribute('cx', v.x); c.setAttribute('cy', v.y); c.setAttribute('r', 3.5);
    c.setAttribute('class', 'junction ' + kind);
    paths.push(c);
  }
  wiresEl.replaceChildren(...paths);
  dragWireEl.replaceChildren(...(drag?.type === 'wire' && drag.path ? [drag.path] : []));
  showWireFocus();
  drawMiniWires();
  paintWires();
}

// drawMiniWires draws each miniature's wires in its own frame (they
// scale with it); in an editable box they can be hovered and clicked.
function drawMiniWires() {
  for (const box of nodesEl.querySelectorAll('.mini')) {
    const fid = box.closest('.node').dataset.id;
    const svg = box.querySelector(':scope > .miniframe > .miniwires');
    // (A group drawn too small for its cards has none of their wires.)
    const lines = hollow(fid) ? [] : wireLines(fid);
    svg.replaceChildren(...lines.map(({ w, pts, seg, routed, fade, ghost }) => {
      const kind = wireClass(w);
      const isSel = selected?.kind === 'wire' && seg.wires.some(x => sameWire(selected.wire, x));
      const d = roundedPath(pts);
      const path = svgPath(d, kind + (isSel ? ' selected' : ''));
      path.__wire = w;
      path.__seg = seg;
      // A wide invisible stroke to click (in an editable box).
      const hit = svgPath(d, 'hit');
      hit.addEventListener('pointerdown', e => { e.stopPropagation(); select({ kind: 'wire', wire: w }); });
      const g = document.createElementNS(svgNS, 'g');
      g.setAttribute('class', 'wire' + (isSel ? ' selected' : '') + (routed ? '' : ' temp') + (ghost ? ' ghost' : '') + (seg.wires.every(wireOff) ? ' off' : ''));
      if (fade < 1) g.style.opacity = fade;
      g.__wire = w; g.__wires = seg.wires; g.__pts = pts; g.__fid = fid; // (hover: wiresAt)
      g.append(path, hit);
      return g;
    }), ...junctions(lines.filter(l => !l.ghost)).map(({ v, w }) => {
      const c = document.createElementNS(svgNS, 'circle');
      c.setAttribute('cx', v.x); c.setAttribute('cy', v.y); c.setAttribute('r', 3.5);
      c.setAttribute('class', 'junction ' + (wireClass(w)));
      return c;
    }));
  }
}

// --------------------------------------------------------- selection

function select(s) {
  selected = s;
  const ids = selIds();
  for (const el of nodesEl.querySelectorAll('.node')) {
    el.classList.toggle('selected', ids.includes(el.dataset.id));
  }
  drawWires();
  renderCrumbs();
}

// Shift-click: add a node to the selection or take it out.
function toggleSelect(id) {
  const ids = selIds();
  const next = ids.includes(id) ? ids.filter(x => x !== id) : [...ids, id];
  select(next.length === 0 ? null : next.length === 1 ? { kind: 'node', id: next[0] } : { kind: 'nodes', ids: next });
}

document.addEventListener('keydown', e => {
  if (e.target.closest('input, select, textarea')) return;
  if ((e.key === 'Delete' || e.key === 'Backspace') && selected) {
    e.preventDefault();
    if (selected.kind === 'wire') send({ op: 'disconnect', wire: selected.wire });
    else for (const id of selIds()) send({ op: 'remove', node: id });
    selected = null;
  }
  if (!e.metaKey && !e.ctrlKey && !e.altKey) {
    if (e.key === 'p' || e.key === 'P') $('#playBtn').click();
    if (e.key === '.' && simNow?.paused) send({ op: 'simstep' });
  }
  if (e.key === ' ' && !e.metaKey && !e.ctrlKey && !e.altKey && !e.repeat) {
    // Space: tidy up. (A focused button would also click on Space.)
    e.preventDefault();
    if (e.target.closest('button')) e.target.blur();
    tidy();
  }
  if ((e.metaKey || e.ctrlKey) && e.altKey && e.code === 'KeyG' && selIds().length) { e.preventDefault(); frameSelection(); } // ⌥⌘G
  else if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'g' && selIds().length) {
    e.preventDefault();
    // ⇧⌘G ungroups the selected groups; ⌘G groups the selection.
    if (e.shiftKey) { for (const id of selIds()) if (nodeById(id)?.type === 'cluster') send({ op: 'ungroup', node: id }); }
    else groupSelection();
  }
  if ((e.metaKey || e.ctrlKey) && e.key === '0') { e.preventDefault(); fitView(); } // ⌘0: the whole patch
  // ⌘Z undo, ⇧⌘Z (or ⌘Y) redo. (In a text field they stay the field's own.)
  if ((e.metaKey || e.ctrlKey) && !e.altKey && (e.code === 'KeyZ' || (e.code === 'KeyY' && !e.shiftKey))) { e.preventDefault(); undoRedo(e.code === 'KeyY' || e.shiftKey); }
  if ((e.metaKey || e.ctrlKey) && !e.shiftKey && (e.key === 'd' || e.key === 'D') && selIds().length) { e.preventDefault(); duplicate(selIds()); } // ⌘D
  if (e.key === 'Escape') { if (drag?.type === 'wire' && drag.sticky) endWire(); closeFinder(); select(null); } // lets a waiting wire go; clears the selection
});

// -------------------------------------------------- pointer handling

let drag = null; // what the pointer is doing: pan, node or wire

function toWorld(e) {
  const r = canvas.getBoundingClientRect();
  return { x: (e.clientX - r.left - view.x) / view.k, y: (e.clientY - r.top - view.y) / view.k };
}

// The frame a pointer on element t works in: the innermost editable
// group box around it, or the level you're at. onBack: t is that box's
// background (or the canvas'), not a node in it.
function frameAt(t) {
  const box = t?.closest?.('.mini.editable');
  const fid = box ? box.closest('.node').dataset.id : base;
  const node = t?.closest?.('.node');
  const onBack = box ? node === box.closest('.node') : !node;
  return { fid, onBack };
}

// repaintSoon: once the view has settled, every card is painted again
// (an invisible change: see #world.rp in style.css). A browser that kept
// part of the canvas as a picture while you zoomed (Safari does, for
// some elements) draws it sharp at the new size then; before, only a
// click into it did.
let repaintTimer = 0;
function repaintSoon() {
  clearTimeout(repaintTimer);
  repaintTimer = setTimeout(() => {
    const on = world.classList.toggle('rp');
    for (const mf of nodesEl.querySelectorAll('.miniframe')) {
      // (in the units of the card it's in: e is that card's scale on screen)
      const n = nodeById(mf.closest('.node')?.dataset.id), e = n && view.k * frameScale(frameOf(n));
      mf.style.translate = on && e > 0 ? `${0.001 / e}px 0` : '';
    }
  }, 150);
}

// ------------------------------------------------- the drawing's base
//
// Deep inside groups only one group's
// contents need drawing: the deepest group whose box covers the whole
// window (and a margin). Everything outside that box is off screen for
// sure. That group is the base: its contents are the canvas' top layer,
// the view and every position on screen are in its own units (small
// numbers at any depth: nothing gets slower or less exact the deeper you
// are), and nothing around it is built. Zoom out till its box no longer
// covers the window, and the group around it is the base again. A switch
// moves no pixel and changes nothing you can do (a wire waiting on the
// pointer goes on across switches). Layout and the patch work from the
// top level as ever (cur(), toTop).
const BASE = { in: 40, out: 10 }; // px past the window's edges: a group's box reaching this far becomes the base (in), stays it (out)
const linkOf = new Map(); // group → { parent, s, ox, oy }: p_parent = o + s · p (as last placed; kept when the group goes)
window.__rebases = 0;
// boxInOwn: a group's box in its own units.
function boxInOwn(id) {
  const f = frames.get(id);
  return f && { x0: (f.left - f.d.x) / f.s, x1: (f.right - f.d.x) / f.s, y0: (f.top - f.d.y) / f.s, y1: (f.bottom - f.d.y) / f.s };
}
// coversWindow: group id's box (v: the view in its units) reaches m px
// past every edge of the window.
function coversWindow(id, v, m) {
  const b = boxInOwn(id);
  if (!b) return false;
  const c = canvas.getBoundingClientRect();
  return v.x + v.k * b.x0 <= -m && v.x + v.k * b.x1 >= c.width + m && v.y + v.k * b.y0 <= -m && v.y + v.k * b.y1 >= c.height + m;
}
// The same view in a group's units (into) or its parent's (out of).
const viewInto = (v, l) => ({ k: v.k * l.s, x: v.x + v.k * l.ox, y: v.y + v.k * l.oy });
const viewOutOf = (v, l) => { const k = v.k / l.s; return { k, x: v.x - k * l.ox, y: v.y - k * l.oy }; };
const canBase = n => !!n && hasFrame(n) && !isOpaque(n) && inDrawing(n.id) && linkOf.has(n.id);
// updateBase (after the view changed): out while the base's box doesn't
// cover the window, in while a group's in it does. Not while something
// holds cards (as culling) or the view glides onto a card.
function updateBase() {
  if (window.__noBase || cullHeld() || zooming || !structKeys) return false;
  let b = base, v = { ...view };
  while (b && !coversWindow(b, v, BASE.out)) { const l = linkOf.get(b); v = viewOutOf(v, l); b = l.parent; }
  for (let deeper = true; deeper;) {
    deeper = false;
    for (const n of kids(b)) {
      if (!canBase(n)) continue;
      const vn = viewInto(v, linkOf.get(n.id));
      if (coversWindow(n.id, vn, BASE.in)) { b = n.id; v = vn; deeper = true; break; }
    }
  }
  if (b === base) return false;
  setBase(b, v);
  return true;
}
function setBase(b, v) {
  base = b;
  Object.assign(view, v);
  window.__rebases++;
  renderNodes();
  drawWorld();
}
// baseStillThere (before each build): a base removed, ungrouped or now
// inside an opaque group hands over to the group around it.
function baseStillThere() {
  while (base && !canBase(nodeById(base))) {
    const l = linkOf.get(base);
    if (!l) { base = ''; break; }
    Object.assign(view, viewOutOf(view, l));
    base = l.parent;
  }
}
// toTopBase: the top level as the base (to show the whole patch). build
// false: the caller sets a view of its own and builds (the view from deep
// down, in top-level units, would build every group on the way).
function toTopBase(build = true) {
  if (!base) return;
  let v = { ...view };
  for (let b = base; b;) { const l = linkOf.get(b); if (!l) break; v = viewOutOf(v, l); b = l.parent; }
  if (build) { setBase('', v); return; }
  base = '';
  Object.assign(view, v);
  window.__rebases++;
}

// The patch never gets lost: after any pan or zoom at least KEEP_PX of
// it (all of it, if smaller) stays inside the window, and zooming out
// stops at half the scale at which it all fits (zoomMin).
const KEEP_PX = 120, FIT_M = 40;
// patchBox: the cards at the level shown, in world units (null: none).
function patchBox() {
  const cards = nodeRects(); // (from data: cards off screen aren't built)
  if (!cards.length) return null;
  return {
    x0: Math.min(...cards.map(c => c.x0)), y0: Math.min(...cards.map(c => c.y0)),
    x1: Math.max(...cards.map(c => c.x1)), y1: Math.max(...cards.map(c => c.y1)),
  };
}
const fitScale = (b, c) => Math.min((c.width - 2 * FIT_M) / Math.max(1, b.x1 - b.x0), (c.height - 2 * FIT_M) / Math.max(1, b.y1 - b.y0));
function zoomMin() {
  if (base) return 0; // (the base covers the window: the patch is in view; zooming out leads back to the top)
  const b = patchBox();
  return b ? Math.min(0.5, fitScale(b, canvas.getBoundingClientRect()) / 2) : ZOOM.min;
}
function clampView() {
  const b = patchBox();
  if (!b) return;
  const c = canvas.getBoundingClientRect();
  for (const [lo, hi, size, key] of [[b.x0, b.x1, c.width, 'x'], [b.y0, b.y1, c.height, 'y']]) {
    const s0 = view[key] + view.k * lo, s1 = view[key] + view.k * hi;
    const keep = Math.min(KEEP_PX, (s1 - s0) / 2, size / 2);
    if (s1 < keep) view[key] += keep - s1;
    else if (s0 > size - keep) view[key] -= s0 - (size - keep);
  }
}

// ------------------------------------------------------------- walls
// Panning stays inside the grandparent of the group you zoomed to (its
// neighbours, and its parent's): that group's edge is kept WALL px
// outside the window, so whatever you see, and wherever you zoom in, is
// inside it (nobody remembers which way leads back
// from far out at a deep zoom). A hard stop, nothing drawn. The walls
// are set at the first pan after a zoom (the zoom is told by the scale
// in top-level units, which a change of base doesn't touch): zoom out
// to go further. With the top level as the wall the patch rule
// (clampView) holds.
const WALL = 40;
let wall = null; // { id, tk }: the wall group, the top-level scale it was set at
function topK() {
  let k = view.k;
  for (let b = base; b;) { const l = linkOf.get(b); if (!l) break; k /= l.s; b = l.parent; }
  return k;
}
function panWalls() {
  const tk = topK();
  if (!wall || Math.abs(tk / wall.tk - 1) > 1e-9) {
    const p = base ? linkOf.get(base)?.parent : '';
    wall = { id: p ? linkOf.get(p)?.parent || '' : '', tk };
  }
  if (!wall.id) return;
  // The view in the wall group's units (the base is in it).
  let v = { ...view }, b = base;
  for (; b && b !== wall.id;) { const l = linkOf.get(b); if (!l) return; v = viewOutOf(v, l); b = l.parent; }
  if (b !== wall.id) return;
  const bx = boxInOwn(wall.id), c = canvas.getBoundingClientRect();
  if (!bx) return;
  for (const [lo, hi, size, key] of [[bx.x0, bx.x1, c.width, 'x'], [bx.y0, bx.y1, c.height, 'y']]) {
    const s0 = v[key] + v.k * lo, s1 = v[key] + v.k * hi;
    if (s1 - s0 < size + 2 * WALL) continue; // (narrower than the window: no wall that way)
    if (s0 > -WALL) view[key] -= s0 + WALL;
    else if (s1 < size + WALL) view[key] += size + WALL - s1;
  }
}

function applyView() {
  if (!base) clampView(); // (a base covers the window: the patch can't be lost)
  updateBase();
  drawWorld();
  repaintSoon();
  queueDetail();
  checkCull();
  drawTempWire(); // (a wire being drawn stays on the pointer)
}

function drawWorld() {
  world.style.transform = `translate(${view.x}px, ${view.y}px) scale(${view.k})`;
  // Move the background grid along, so panning feels physical.
  const g = 24 * view.k;
  canvas.style.backgroundSize = `${g}px ${g}px`;
  canvas.style.backgroundPosition = `${view.x}px ${view.y}px`;
}

canvas.addEventListener('pointerdown', e => {
  if (e.button !== 0) return;
  const t = e.target;
  if (t.closest('#finder')) return;
  closeFinder();
  // A text field typed in before lets go of the keys: a card's title or
  // the canvas takes the click without moving the focus (preventDefault,
  // for dragging), and Delete would go on editing the field instead of
  // deleting the card selected now.
  const af = document.activeElement;
  if (af?.matches?.('input, textarea, select, [contenteditable]') && af !== t && !af.contains(t)) af.blur();
  // A wire waiting for its other end (click, then click): a matching dot
  // takes it, any other click lets it go.
  if (drag?.type === 'wire' && drag.sticky) {
    e.preventDefault();
    e.stopPropagation();
    const dot = wireTarget(e);
    if (dot) connectWireTo(dot);
    endWire();
    return;
  }

  // A group's edge dot: like any port's, it always draws a wire
  // (whichever way you drag, or click then click), to nodes outside or
  // inside (wiresBetween). A fixed one (round) moves along the edge by
  // its name, its grip or the dot with ⌥, to another place in the
  // order; a loose one (square) doesn't move: its right-click menu fixes
  // it (and lets a fixed one go again).
  const erow = t.closest('.iports > .port');
  if (erow && !t.classList.contains('val')) {
    const cid = erow.closest('.node').dataset.id, dir = erow.classList.contains('out') ? 'out' : 'in', key = erow.dataset.port;
    const P = edgePortNode(cid, dir, key);
    e.preventDefault();
    const fixed = pinned(P);
    if (t.closest('.dot') && !(e.altKey && fixed)) {
      drag = { type: 'wire', node: cid, port: key, dir, edge: true, kind: portKind(erow),
        path: tempWire(portKind(erow)), sx: e.clientX, sy: e.clientY };
      return;
    }
    if (!fixed) return; // (loose: fixed through its menu only)
    drag = { type: 'edgeport', cid, dir, key, P, row: erow, onDot: !!t.closest('.dot'), sx: e.clientX, sy: e.clientY, y0: implicitY.get(cid + '|' + dir + '|' + key), mode: null };
    return;
  }
  const dot = t.closest('.dot');
  if (dot && !dot.closest('.iports')) { // (an implicit port is not a port of its own)
    // Start a wire from this port.
    const port = dot.closest('.port'), nodeEl = dot.closest('.node');
    drag = {
      type: 'wire', node: nodeEl.dataset.id, port: port.dataset.port,
      dir: port.classList.contains('out') ? 'out' : 'in',
      edge: port.dataset.port.startsWith(IMPLICIT), // (an opaque group's row of a straight wire)
      kind: portKind(port),
      path: tempWire(portKind(port)), sx: e.clientX, sy: e.clientY,
    };
    e.preventDefault();
    return;
  }
  if (t.classList.contains('val')) {
    // Value box: drag up/down to change, or click to type.
    const nodeId = t.closest('.node').dataset.id, name = t.dataset.val;
    const port = nodeById(nodeId).inputs.find(p => p.name === name);
    drag = { type: 'scrub', box: t, node: nodeId, port, v0: port.value, sy: e.clientY, moved: false };
    e.preventDefault(); // no text selection while dragging
    return;
  }
  if (t.closest('input, select, button')) return; // let form controls work normally

  const at = frameAt(t);
  const nodeEl = at.onBack ? null : t.closest('.node');
  if (nodeEl) {
    const id = nodeEl.dataset.id, fid = frameOf(nodeById(id));
    // A selection stays within one group.
    const same = selIds().every(sid => frameOf(nodeById(sid)) === fid);
    if (e.shiftKey && same) { toggleSelect(id); e.preventDefault(); return; }
    // Dragging one of several selected nodes moves them all.
    if (!selIds().includes(id) || !same) select({ kind: 'node', id });
    if (t.closest('.title') || nodeEl.classList.contains('bare') || t.closest('.mid')) {
      const sc = view.k * frameScale(fid); // screen px per unit of its frame
      const items = selIds().map(sid => {
        const n = nodeById(sid);
        return { n, el: nodeEl.parentElement.querySelector(`:scope > .node[data-id="${sid}"]`), nx: n.x, ny: n.y };
      }).filter(it => it.el);
      // Inside a group its box holds still while you drag (see frozen).
      if (fid !== cur()) frozen.set(fid, groupG.get(fid));
      drag = { type: 'node', id, items, sx: e.clientX, sy: e.clientY, moved: false, fid, sc };
      e.preventDefault();
    }
    return;
  }
  if (e.shiftKey) {
    // Shift-drag on the background: select everything in the box (in the
    // group whose background it is).
    const p = toWorld(e);
    drag = { type: 'band', fid: at.fid, x0: p.x, y0: p.y, el: h('div', { id: 'band' }) };
    world.append(drag.el);
    e.preventDefault();
    return;
  }
  select(null);
  drag = { type: 'pan', sx: e.clientX, sy: e.clientY, lx: e.clientX, ly: e.clientY };
  canvas.classList.add('panning');
});

// The canvas never scrolls (style.css: overflow clip); a browser without
// clip may still scroll it to show a focused element: undo that.
for (const el of [canvas, document.scrollingElement || document.documentElement]) {
  el.addEventListener('scroll', () => { if (el.scrollLeft || el.scrollTop) { el.scrollLeft = 0; el.scrollTop = 0; } });
}

// The middle mouse button pans from anywhere, over nodes too (zoomed in,
// there may be no background left to grab). It takes the event first.
canvas.addEventListener('pointerdown', e => {
  // (A wire waiting for its other end stays on the pointer meanwhile.)
  const waiting = drag?.type === 'wire' && drag.sticky ? drag : null;
  if (e.button !== 1 || (drag && !waiting)) return;
  e.preventDefault();
  e.stopPropagation();
  closeFinder();
  drag = { type: 'pan', sx: e.clientX, sy: e.clientY, lx: e.clientX, ly: e.clientY, resume: waiting };
  canvas.classList.add('panning');
}, true);
canvas.addEventListener('mousedown', e => { if (e.button === 1) e.preventDefault(); }, true); // no autoscroll
canvas.addEventListener('auxclick', e => { if (e.button === 1) e.preventDefault(); }, true);

window.addEventListener('pointermove', e => {
  if (!drag) return;
  if (drag.type === 'pan') {
    if (drag.resume) drag.resume.at = { clientX: e.clientX, clientY: e.clientY };
    // By steps, not from the start: the base may change under a pan,
    // and with it the units of view.x/y (a start view would jump).
    view.x += e.clientX - drag.lx;
    view.y += e.clientY - drag.ly;
    drag.lx = e.clientX; drag.ly = e.clientY;
    panWalls();
    applyView();
  } else if (drag.type === 'node') {
    for (const it of drag.items) {
      it.n.x = it.nx + (e.clientX - drag.sx) / drag.sc;
      it.n.y = it.ny + (e.clientY - drag.sy) / drag.sc;
      it.el.style.left = it.n.x + 'px';
      it.el.style.top = it.n.y + 'px';
    }
    drag.moved = true;
    if (drag.fid !== cur()) layoutFrames(); // edge dots follow their partners
    drawWires();
    showDropTarget(drag.into = dropTarget(e));
  } else if (drag.type === 'edgeport') {
    const dx = e.clientX - drag.sx, dy = e.clientY - drag.sy;
    if (!drag.mode) {
      if (Math.hypot(dx, dy) < 4) return; // (a small slip moves nothing)
      drag.mode = 'move';
    }
    // Along the edge, within the box.
    const G = nodeById(drag.cid), f = frames.get(drag.cid), sc = view.k * frameScale(frameOf(G));
    if (!f || drag.y0 === undefined) return;
    drag.y = Math.max(f.top + 9, Math.min(f.bottom - 9, drag.y0 + dy / sc));
    implicitY.set(drag.cid + '|' + drag.dir + '|' + drag.key, drag.y);
    drag.row.style.top = (Math.round(drag.y - CARD.row / 2) - CARD.border) + 'px';
    drawWires();
  } else if (drag.type === 'band') {
    const p = toWorld(e);
    drag.x1 = p.x; drag.y1 = p.y;
    Object.assign(drag.el.style, {
      left: Math.min(drag.x0, p.x) + 'px', top: Math.min(drag.y0, p.y) + 'px',
      width: Math.abs(p.x - drag.x0) + 'px', height: Math.abs(p.y - drag.y0) + 'px',
    });
  } else if (drag.type === 'scrub') {
    const dy = drag.sy - e.clientY; // up = more
    if (!drag.moved && Math.abs(dy) < 3) return;
    drag.moved = true;
    const v = scrubValue(drag.port, drag.v0, dy * (e.shiftKey ? 0.1 : 1), e.shiftKey);
    drag.box.value = eng(v, drag.port.unit || '');
    sendParam(drag.node, drag.port.name, v);
  } else if (drag.type === 'wire') {
    if (!drag.moved && Math.hypot(e.clientX - drag.sx, e.clientY - drag.sy) > 4) drag.moved = true;
    drag.at = { clientX: e.clientX, clientY: e.clientY };
    drawTempWire();
    for (const d of nodesEl.querySelectorAll('.dot.target')) d.classList.remove('target');
    wireTarget(e)?.classList.add('target');
    edgePan(e);
  }
});

// The wire being drawn: a straight, temporary line from its port to the
// pointer (also when the view moves under a waiting wire), in its kind's
// colour, dashes flowing toward the pointer and an arrowhead there,
// pointing the way you drag. The same size on screen at any zoom: it is
// drawn over the canvas in screen pixels, outside the zoomed world.
function tempWire(kind) {
  const g = document.createElementNS(svgNS, 'g');
  g.setAttribute('class', 'tempwire ' + (kind || ''));
  g.append(svgPath('', 'line'), svgPath('', 'head'));
  return g;
}
function drawTempWire() {
  const w = drag?.type === 'wire' ? drag : drag?.resume;
  if (!w?.at) return;
  // (Its start may lie outside the base, where nothing is drawn: off
  // screen, the line comes in from its direction.)
  const lp = localPortPos(w.node, w.dir, w.port), n = nodeById(w.node);
  const p = portPos(w.node, w.dir, w.port) || (lp && (q => q && topToBase(q))(toTop(frameOf(n), lp)));
  if (!p) return;
  const c = canvas.getBoundingClientRect(), a = toScreen(p), b = { x: w.at.clientX - c.left, y: w.at.clientY - c.top };
  const [line, head] = w.path.children;
  const dx = b.x - a.x, dy = b.y - a.y, len = Math.hypot(dx, dy);
  // (the line stops at the arrowhead's back, so its end doesn't poke through)
  const L = 18, W = 8, ux = len ? dx / len : 1, uy = len ? dy / len : 0;
  const back = len > L ? { x: b.x - ux * L, y: b.y - uy * L } : a;
  line.setAttribute('d', `M${a.x},${a.y} L${back.x},${back.y}`);
  head.setAttribute('d', len > L ? `M${b.x},${b.y} L${back.x - uy * W},${back.y + ux * W} L${back.x + ux * 3},${back.y + uy * 3} L${back.x + uy * W},${back.y - ux * W} Z` : '');
  if (!w.path.isConnected) dragWireEl.append(w.path);
}

// connectWireTo: the wire being drawn ends on this dot.
function connectWireTo(dot) {
  const to = endOfDot(dot), wires = wiresBetween(drag, to), join = wires.length ? null : joinBetween(drag, to);
  if (join) { actOn(to.node); send(join); return; }
  if (!wires.length) return;
  actOn(wires[0].to);
  for (const wire of wires) send({ op: 'connect', wire });
}

// endWire: the wire being drawn is done (connected, dropped or let go).
function endWire() {
  if (drag?.type !== 'wire') return;
  drag.path.remove();
  for (const d of nodesEl.querySelectorAll('.dot.target')) d.classList.remove('target');
  canvas.classList.remove('wiring');
  drag = null;
}

// edgePan: drawing a wire near the window's edge moves the view that way
// (faster closer to the edge), so a far port comes into reach without
// letting go.
const EDGE_PAN = { margin: 40, speed: 14 };
let edgePanOn = false;
function edgePan(e) {
  const r = canvas.getBoundingClientRect(), m = EDGE_PAN.margin;
  const f = (v, lo, hi) => v < lo + m ? (lo + m - v) / m : v > hi - m ? -(v - (hi - m)) / m : 0;
  drag.pan = { x: f(e.clientX, r.left, r.right), y: f(e.clientY, r.top, r.bottom) };
  if (edgePanOn || (!drag.pan.x && !drag.pan.y)) return;
  edgePanOn = true;
  const tick = () => {
    const p = drag?.type === 'wire' ? drag.pan : null;
    if (!p || (!p.x && !p.y)) { edgePanOn = false; return; }
    view.x += Math.max(-1, Math.min(1, p.x)) * EDGE_PAN.speed;
    view.y += Math.max(-1, Math.min(1, p.y)) * EDGE_PAN.speed;
    applyView();
    requestAnimationFrame(tick);
  };
  requestAnimationFrame(tick);
}

// The fold chevron: a thin stroke, turned down when the group is open (CSS).
const chevron = () => {
  const svg = document.createElementNS(svgNS, 'svg');
  svg.setAttribute('viewBox', '0 0 10 10');
  const p = document.createElementNS(svgNS, 'path');
  p.setAttribute('d', 'M3.5 1.5 L7 5 L3.5 8.5');
  svg.append(p);
  return svg;
};

// A card's menu (its ⋯ button, or a right-click on it): note, rename,
// duplicate, delete; for a group also save to the library, ungroup,
// opaque. Outside the zoomable world, at screen size.
let cmenuEl = null;
function closeClusterMenu() { cmenuEl?.remove(); cmenuEl = null; }
const openClusterMenu = (id, at) => openCardMenu(id, at);
function openCardMenu(id, at) {
  closeClusterMenu();
  const n = nodeById(id);
  if (!n) return;
  const item = (label, key, help, act, app) => h('div', { class: 'cmitem', 'data-help': help, ...(app ? { 'data-help-type': 'app' } : {}), onclick: () => { closeClusterMenu(); act(); } },
    h('span', {}, label), key ? h('span', { class: 'dim' }, key) : null);
  const card = [
    item(n.note ? 'Edit note…' : 'Note…', '', 'ui:cardnote', () => editNote(id), true),
    item('Rename…', '', 'ui:rename', async () => {
      const label = await askText(`Name for this ${n.title} node (empty = default):`, n.label || '', 'Rename');
      if (label !== null) send({ op: 'label', node: id, label });
    }, true),
    ...(isPortNode(n) ? [] : [item('Duplicate', '⌘D', 'ui:duplicate', () => duplicate([id]), true)]),
    item('Delete', '⌫', 'ui:delete', () => send({ op: 'remove', node: id }), true),
    // (in a group: its widget on the group's folded card too)
    ...(n.parent && FACE_UIS.has(n.ui) && !isFrameCard(nodeById(n.parent)) ? [item((n.oncard ? '✓ ' : '') + 'Show on card', '', 'ui:oncard',
      () => { actOn(n.parent); send({ op: 'oncard', node: id, value: n.oncard ? 0 : 1 }); }, true)] : []),
  ];
  if (n.type !== 'cluster') {
    if (catalog.find(t => t.name === n.type)?.opens) card.push(h('div', { class: 'cmsep' }),
      item('Look inside', '', 'ui:lookinside', () => { actOn('new'); send({ op: 'lookinside', node: id }); }, true));
    cmenuEl = h('div', { id: 'cmenu', 'data-help-type': n.type, style: `left:${Math.round(at.left)}px;top:${Math.round(at.bottom + 2)}px` }, ...card);
    placeMenu(at);
    return;
  }
  const inside = graph.nodes.filter(x => x.parent === id && !isPortNode(x)).length;
  if (isFrameCard(n)) {
    const cur = +(n.settings?.tint || 0);
    cmenuEl = h('div', { id: 'cmenu', 'data-help-type': 'cluster', style: `left:${Math.round(at.left)}px;top:${Math.round(at.bottom + 2)}px` },
      ...card, h('div', { class: 'cmsep' }),
      h('div', { class: 'tints', 'data-help': 'ui:tint' }, ...TINTS.map((c, i) => h('span', {
        class: 'tint' + (i === cur ? ' on' : ''), style: `background:${c}`, title: i ? '' : 'Grey',
        onclick: () => { closeClusterMenu(); actOn(id); send({ op: 'configure', node: id, settings: { tint: String(i) } }); },
      }))),
      item('Make it a group', '', 'ui:togroup', () => { actOn(id); send({ op: 'configure', node: id, settings: { frame: '', tint: '' } }); }),
      item('Remove frame', '⇧⌘G', 'ui:unframe', () => send({ op: 'ungroup', node: id })),
      h('div', { class: 'cmnote dim' }, `${inside} node${inside === 1 ? '' : 's'} inside`));
    placeMenu(at);
    return;
  }
  cmenuEl = h('div', { id: 'cmenu', 'data-help-type': 'cluster', style: `left:${Math.round(at.left)}px;top:${Math.round(at.bottom + 2)}px` },
    ...card, h('div', { class: 'cmsep' }),
    ...(n.closed ? [item('Close again', '', 'ui:closeagain', () => { actOn('new'); send({ op: 'closeagain', node: id }); })] : []),
    item('Save to library…', '', 'ui:save', async () => {
      const name = await askText('Save to your library as (letters, digits, spaces, - and _):', n.label || 'Group', 'Save');
      if (name) send({ op: 'savecluster', node: id, name: name.trim() });
    }),
    item('Ungroup', '⇧⌘G', 'ui:ungroup', () => send({ op: 'ungroup', node: id })),
    item((isOpaque(n) ? '✓ ' : '') + 'Opaque', '', 'ui:opaque', () => setOpaque(id, !isOpaque(n))),
    item('Add input', '', 'ui:addport', () => addGroupPort(id, 'in')),
    item('Add output', '', 'ui:addport', () => addGroupPort(id, 'out')),
    h('div', { class: 'cmnote dim' }, `${inside} node${inside === 1 ? '' : 's'} inside`));
  placeMenu(at);
}
// addGroupPort: a new port on a group's edge, with no wire yet: named by the engine
// (in 2, out 3 …), blank (any wire fits it, its first one, outside or
// inside, decides its kind: the inside says what it means), fixed
// as the last fixed port of its side (its port node just below the
// fixed ones, as fixEdgePort orders them).
function addGroupPort(cid, dir) {
  const mine = portNodes(cid, dir), fixedYs = mine.filter(pinned).map(P => P.y);
  const inner = graph.nodes.filter(x => x.parent === cid && !isPortNode(x));
  const xs = mine.length ? mine.map(P => P.x) : inner.map(x => x.x);
  const x = Math.round(mine.length ? xs[0] : dir === 'in' ? Math.min(0, ...xs) - 200 : Math.max(0, ...xs) + 260);
  const y = Math.round(fixedYs.length ? Math.max(...fixedYs) + 40 : Math.min(0, ...mine.map(P => P.y), ...inner.map(x => x.y)) - 40);
  actOn(cid);
  send({ op: 'add', type: dir === 'in' ? 'cin' : 'cout', parent: cid, x, y, settings: { pinned: '1' } });
}

function placeMenu(at) {
  document.body.append(cmenuEl);
  // (kept on screen)
  const r = cmenuEl.getBoundingClientRect();
  if (r.right > innerWidth - 4) cmenuEl.style.left = Math.max(4, innerWidth - 4 - r.width) + 'px';
  if (r.bottom > innerHeight - 4) cmenuEl.style.top = Math.max(4, at.top - 2 - r.height) + 'px';
}
addEventListener('pointerdown', e => { if (cmenuEl && !e.target.closest('#cmenu')) closeClusterMenu(); }, true);
addEventListener('keydown', e => { if (e.key === 'Escape') closeClusterMenu(); });
canvas.addEventListener('contextmenu', e => {
  const prow = e.target.closest('.port');
  if (prow?.dataset.port && prow.closest('.node') && !e.target.closest('input, textarea, select')) {
    e.preventDefault();
    openPortMenu(prow, { left: e.clientX, top: e.clientY, bottom: e.clientY });
    return;
  }
  const card = e.target.closest('.node');
  if (!card || e.target.closest('input, textarea, select')) return;
  e.preventDefault();
  openCardMenu(card.dataset.id, { left: e.clientX, top: e.clientY, bottom: e.clientY });
});

// Ports (right-click one): connect it to any port that fits, delete its
// wires; a group's edge port also: fix it here or let the layout place
// it, name it, remove it (its wires go straight to the nodes inside).
const portKind = row => row.dataset.kind || 'pin';
// kindOfPort: "pin" for one wire, "pin8" for a bus of 8, "blank" for a
// group's pin without a kind yet (grey: any wire fits, the first decides).
const kindOfPort = p => p.blank ? 'blank' : (p.bits || 1) > 1 ? 'pin' + p.bits : 'pin';
const kindClass = p => p.blank ? 'blank' : (p.bits || 1) > 1 ? 'pin bus' : 'pin';
function openPortMenu(row, at) {
  closeClusterMenu();
  const id = row.closest('.node').dataset.id, dir = row.classList.contains('out') ? 'out' : 'in', key = row.dataset.port;
  const edge = !!row.closest('.iports');
  const P = edge ? edgePortNode(id, dir, key) : null;
  const on = w => dir === 'in' ? w.to === id && w.in === key : w.from === id && w.out === key;
  const wires = key.startsWith(IMPLICIT) ? [...(implicitPorts.get(id)?.[dir].find(q => q.key === key)?.wires || [])] : graph.wires.filter(on);
  const item = (label, help, act) => h('div', { class: 'cmitem', 'data-help': help, onclick: () => { closeClusterMenu(); act(); } }, h('span', {}, label));
  const items = [];
  items.push(item('Connect to…', 'ui:connectto', () => connectSearch({ node: id, dir, port: key, kind: portKind(row), edge: edge || key.startsWith(IMPLICIT) }, at)));
  if (wires.length) items.push(item(wires.length > 1 ? `Delete its ${wires.length} wires` : 'Delete its wire', 'ui:delwires', () => {
    actOn(id);
    for (const w of wires) send({ op: 'disconnect', wire: { from: w.from, out: w.out, to: w.to, in: w.in } });
  }));
  if (edge) {
    if (items.length) items.push(h('div', { class: 'cmsep' }));
    if (P && pinned(P)) items.push(item('Let the layout place it', 'ui:unfixport', () => unpinPort(id, P)));
    else items.push(item('Fix here', 'ui:fixport', () => fixEdgePort(id, dir, key, P, implicitY.get(id + '|' + dir + '|' + key))));
    items.push(item(P && !anon(P) ? 'Rename…' : 'Name…', 'ui:nameport', () => nameEdgePort(id, dir, key)));
    if (P) items.push(item('Remove port', 'ui:removeport', () => { actOn(id); send({ op: 'removeport', node: P.id }); }));
  }
  // Switch the port off (red, glowing: its wires stay but carry nothing)
  // or on again. Not a bare edge dot (no port node behind it).
  if (!key.startsWith(IMPLICIT) && (!edge || P)) {
    const off = row.classList.contains('off');
    if (items.length) items.push(h('div', { class: 'cmsep' }));
    items.push(item(off ? 'Switch on' : 'Switch off', 'ui:portoff', () => { actOn(id); send({ op: 'portoff', node: id, port: dir === 'out' ? 'out:' + key : key, value: off ? 0 : 1 }); }));
  }
  // Dead wires at this port (a port they name is gone): delete them.
  const dead = (graph.dead || []).filter(d => { const [i, dd, p] = deadEnd(d); return i === id && dd === dir && p === key; });
  if (dead.length) {
    if (items.length) items.push(h('div', { class: 'cmsep' }));
    items.push(item(dead.length > 1 ? `Delete ${dead.length} dead wires` : 'Delete dead wire', 'ui:deadwire', () => deleteDead(id, dead)));
  }
  if (!items.length) return;
  cmenuEl = h('div', { id: 'cmenu', class: 'portmenu', 'data-help-type': 'app', style: `left:${Math.round(at.left)}px;top:${Math.round(at.bottom + 2)}px` },
    h('div', { class: 'cmnote dim' }, `pin ${P ? portNameOf(P) : key}`), ...items);
  placeMenu(at);
}

// connectSearch: every port in the patch that a wire from `from` could
// reach (at any depth: a wire may go straight to a node in a group), as
// a list to type into: "Voice › Sine · freq". Enter (or a click) wires it.
function connectSearch(from, at) {
  document.querySelector('#connectTo')?.remove();
  const where = n => { const names = [n.label || n.title]; for (let q = n; q.parent && (q = nodeById(q.parent));) names.unshift(q.label || q.title); return names.join(' › '); };
  const cands = [];
  for (const n of graph.nodes) {
    if (n.id === from.node || isPortNode(n)) continue;
    // (a card's ports; from a group's edge, inside nodes' too, either way)
    for (const [list, dir] of [[n.inputs, 'in'], [n.outputs, 'out']]) for (const p of list) {
      if (p.implicit || p.kind === 'value' || p.name.startsWith(IMPLICIT)) continue;
      const wires = wiresBetween(from, { node: n.id, port: p.name, dir, kind: kindOfPort(p) });
      const join = wires.length ? null : joinBetween(from, { node: n.id, port: p.name, dir, kind: kindOfPort(p) });
      if (wires.length || join) cands.push({ wires, join, text: `${where(n)} · ${p.shown || p.name}`, kind: 'pin' });
    }
  }
  const input = h('input', { placeholder: 'Wire to… (type a part or a pin)', 'data-help': 'ui:connectto', 'data-help-type': 'app' });
  const list = h('div', { class: 'ctlist' });
  const box = h('div', { id: 'connectTo' }, input, list);
  let shown = [], at0 = 0;
  const pick = c => { box.remove(); if (c.join) { actOn(c.join.outer.node); send(c.join); return; } actOn(c.wires[0].to); for (const wire of c.wires) send({ op: 'connect', wire }); };
  const filter = () => {
    const words = input.value.toLowerCase().split(/\s+/).filter(Boolean);
    shown = cands.filter(c => words.every(w => c.text.toLowerCase().includes(w))).slice(0, 200);
    at0 = 0;
    list.replaceChildren(...shown.map((c, i) => h('div', { class: 'ctitem ' + c.kind + (i === 0 ? ' active' : ''), onpointerdown: e => { e.preventDefault(); pick(c); } }, c.text)));
    if (!shown.length) list.append(h('div', { class: 'dim ctnone' }, cands.length ? 'nothing matches' : 'no port fits'));
  };
  input.addEventListener('input', filter);
  input.addEventListener('keydown', e => {
    if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
      e.preventDefault();
      if (!shown.length) return;
      at0 = (at0 + (e.key === 'ArrowDown' ? 1 : -1) + shown.length) % shown.length;
      [...list.children].forEach((el, i) => el.classList.toggle('active', i === at0));
      list.children[at0]?.scrollIntoView({ block: 'nearest' });
    } else if (e.key === 'Enter' && shown[at0]) { e.preventDefault(); pick(shown[at0]); }
    else if (e.key === 'Escape') { e.stopPropagation(); box.remove(); }
  });
  input.addEventListener('blur', () => setTimeout(() => box.remove(), 150));
  box.style.left = Math.min(at.left, innerWidth - 330) + 'px';
  box.style.top = Math.min(at.bottom + 2, innerHeight - 320) + 'px';
  document.body.append(box);
  filter();
  input.focus();
}

// ------------------------------------------------------ copy and paste
//
// ⌘C copies the selected nodes (groups with everything inside, the wires
// between them) to the system clipboard, as text; ⌘X also removes them;
// ⌘V pastes at the pointer, into the group or level under it, with
// fresh ids: in this patch, another one loaded later, or another
// window. The browser fills the clipboard only within its own copy
// event, so the piece is made here, from the state we have.
const PIECE = 'deeptronics-piece';
let lastPtr = null; // where the pointer was last over the canvas
canvas.addEventListener('pointermove', e => { lastPtr = { clientX: e.clientX, clientY: e.clientY }; }, true);

function pieceOf(ids) {
  const keep = new Set();
  const add = id => {
    if (keep.has(id)) return;
    keep.add(id);
    for (const n of graph.nodes) if (n.parent === id) add(n.id);
  };
  for (const id of ids) { const n = nodeById(id); if (n && !isPortNode(n)) add(id); }
  if (!keep.size) return null;
  const roots = new Set(ids);
  const nodes = graph.nodes.filter(n => keep.has(n.id)).map(n => ({
    id: n.id, type: n.type, label: n.label || undefined, note: n.note || undefined,
    parent: roots.has(n.id) ? undefined : n.parent, unfolded: n.unfolded || undefined,
    cardw: n.cardw || undefined, cardh: n.cardh || undefined, x: n.x, y: n.y,
    params: n.stored || undefined, settings: n.settings, closed: n.closed || undefined,
  }));
  const wires = graph.wires.filter(w => keep.has(w.from) && keep.has(w.to)).map(w => ({ from: w.from, out: w.out, to: w.to, in: w.in }));
  return { [PIECE]: 1, nodes, wires };
}

// (Typing in a box, or text selected on the page: the browser's own copy
// and paste.)
const textFocus = () => !!document.activeElement?.closest?.('input, textarea, select, [contenteditable]');
const textSelected = () => (getSelection()?.toString() ?? '') !== '';

let copyCut = false; // the copy event comes from ⌘X
function onCopy(e, cut) {
  if (textFocus() || textSelected()) return;
  const ids = selIds(), p = ids.length && pieceOf(ids);
  if (!p) return;
  e.preventDefault();
  e.clipboardData.setData('text/plain', JSON.stringify(p));
  if (cut) {
    for (const id of ids) if (!isPortNode(nodeById(id))) send({ op: 'remove', node: id });
    select(null);
  }
}
document.addEventListener('copy', e => { onCopy(e, copyCut); copyCut = false; });
document.addEventListener('cut', e => onCopy(e, true));

function pastePiece(text) {
  let p;
  try { p = JSON.parse(text); } catch { return false; }
  if (!p?.[PIECE] || !Array.isArray(p.nodes) || !p.nodes.length) return false;
  const r = canvas.getBoundingClientRect();
  const inside = lastPtr && lastPtr.clientX > r.left && lastPtr.clientX < r.right && lastPtr.clientY > r.top && lastPtr.clientY < r.bottom;
  const at = inside ? lastPtr : { clientX: r.left + r.width / 2, clientY: r.top + r.height / 2 };
  const fid = frameAt(document.elementFromPoint(at.clientX, at.clientY)).fid;
  const pos = fromRoot(fid, toWorld(at));
  actOn('new');
  send({ op: 'paste', piece: { nodes: p.nodes, wires: Array.isArray(p.wires) ? p.wires : [] }, parent: fid, x: Math.round(pos.x), y: Math.round(pos.y) });
  return true;
}
let pasteSeen = 0;
document.addEventListener('paste', e => {
  pasteSeen = performance.now();
  if (textFocus()) return;
  if (pastePiece(e.clipboardData?.getData('text/plain') ?? '')) e.preventDefault();
});

// Safari fires no copy event with nothing selected on the page, and may
// fire no paste event outside a text box: the keys ask for them.
document.addEventListener('keydown', e => {
  if (!(e.metaKey || e.ctrlKey) || e.altKey || e.shiftKey || textFocus()) return;
  const k = e.key.toLowerCase();
  if ((k === 'c' || k === 'x') && selIds().length && !textSelected()) {
    copyCut = k === 'x';
    document.execCommand('copy'); // (runs the copy event now, within the key press)
    e.preventDefault();
  } else if (k === 'v') {
    const t0 = performance.now();
    setTimeout(() => {
      if (pasteSeen >= t0 || !navigator.clipboard?.readText) return;
      navigator.clipboard.readText().then(pastePiece, () => {});
    }, 60);
  }
});

// duplicate: copies of the nodes (groups with all inside), 40 px down
// and right; the copies are selected.
function duplicate(ids) {
  ids = ids.filter(id => nodeById(id) && !isPortNode(nodeById(id)));
  const parents = new Set(ids.map(id => nodeById(id).parent || ''));
  if (!ids.length || parents.size > 1) return;
  actOn('new');
  send({ op: 'duplicate', nodes: ids });
}

// editNote: a note's text in a box over the card, at screen size
// (outside the zoomable world: no blur, no scrolling inside it).
// ⌘Enter or a click outside keeps it, Esc cancels; empty removes it.
let noteEd = null;
function editNote(id) {
  const n = nodeById(id), el = nodeEl(id);
  if (!n || !el) return;
  noteEd?.done(true);
  const r = el.getBoundingClientRect();
  const ta = h('textarea', { id: 'noteEdit', spellcheck: 'true', placeholder: 'A note: what this does, why, a to-do …' });
  ta.value = n.note || '';
  ta.style.left = Math.max(4, Math.round(r.left)) + 'px';
  ta.style.top = Math.max(4, Math.round(r.bottom + 4)) + 'px';
  ta.style.width = Math.max(240, Math.round(r.width)) + 'px';
  const fit = () => { ta.style.height = 'auto'; ta.style.height = Math.min(innerHeight * 0.6, ta.scrollHeight + 2) + 'px'; };
  let finished = false;
  const done = ok => {
    if (finished) return;
    finished = true;
    noteEd = null;
    const text = ta.value.replace(/\s+$/, '');
    ta.remove();
    if (ok && text !== (n.note || '')) { actOn(id); send({ op: 'note', node: id, label: text }); }
  };
  ta.addEventListener('input', fit);
  ta.addEventListener('keydown', e => {
    e.stopPropagation();
    if (e.key === 'Escape') { e.preventDefault(); done(false); }
    if (e.key === 'Enter' && (e.metaKey || e.ctrlKey)) { e.preventDefault(); done(true); }
  });
  ta.addEventListener('blur', () => done(true));
  document.body.append(ta);
  noteEd = { done, id };
  fit();
  const bottom = ta.getBoundingClientRect().bottom;
  if (bottom > innerHeight - 4) ta.style.top = Math.max(4, r.top - 4 - ta.offsetHeight) + 'px';
  ta.focus();
}
canvas.addEventListener('dblclick', e => {
  const t = e.target.closest?.('.cardnote, .notecard');
  if (!t) return;
  e.stopPropagation();
  e.preventDefault();
  editNote(t.closest('.node').dataset.id);
}, true);

// setOpaque: an opaque group is folded first.
function setOpaque(id, on) {
  const G = nodeById(id);
  if (!G) return;
  actOn(id);
  if (on && G.unfolded) send({ op: 'fold', node: id, value: 0 });
  send({ op: 'configure', node: id, settings: { opaque: on ? '1' : '' } });
}

// unpinPort: a fixed edge port goes back to the layout's choice (one
// without a name was declared only to be fixed: it's an implicit port
// again).
// unpinPort: the layout places the port again; it stays a port (named
// or not: only Remove port takes it away).
function unpinPort(cid, P) {
  if (!P) return;
  actOn(cid);
  send({ op: 'configure', node: P.id, settings: { pinned: '' } });
}

// fixEdgePort: an edge port stays at y (in the card's units, where its
// row's middle is): a declared port moves there and is pinned; an
// implicit one is declared there, without a name.
function fixEdgePort(cid, dir, key, P, yCard) {
  const f = frames.get(cid);
  if (!f || yCard === undefined) return;
  const unit = yc => Math.round((yc - f.d.y) / f.s);
  const y = unit(yCard);
  actOn(cid);
  // Fixed ports come first, in the order of their stored heights: the
  // others get the heights they are shown at, so this one lands exactly
  // where it was let go among them. Let go below the last fixed one
  // (among or below loose ones), it becomes the last fixed one: the loose
  // ones stay loose, below it (only the order is stored).
  const shownY = k => implicitY.get(cid + '|' + dir + '|' + k);
  const moves = [];
  for (const q of implicitPorts.get(cid)?.[dir] || []) {
    if (q.key === key) continue;
    const Q = edgePortNode(cid, dir, q.key), sy = shownY(q.key);
    if (Q && pinned(Q)) moves.push({ node: Q.id, x: Math.round(Q.x), y: sy === undefined ? Math.round(Q.y) : unit(sy) });
  }
  const p = !P && implicitPorts.get(cid)?.[dir].find(q => q.key === key);
  if (!P && !p?.src) return;
  if (P) moves.push({ node: P.id, x: Math.round(P.x), y });
  if (moves.length) send({ op: 'movemany', moves });
  if (P && !pinned(P)) send({ op: 'configure', node: P.id, settings: { pinned: '1' } });
  if (!P) send({ op: 'declareport', node: cid, crossing: { dir, from: p.src.from, out: p.src.out, settings: { anon: '1', pinned: '1' }, y } });
}

// Double-click an edge port to name it (an implicit one becomes a
// declared port), rename it, or take its name away (only the name: the
// port stays, fixed or loose; Remove port takes it away).
canvas.addEventListener('dblclick', e => {
  const erow = e.target.closest?.('.iports > .port');
  if (!erow || e.target.classList.contains('val')) return;
  e.stopPropagation();
  e.preventDefault();
  nameEdgePort(erow.closest('.node').dataset.id, erow.classList.contains('out') ? 'out' : 'in', erow.dataset.port);
}, true);

async function nameEdgePort(cid, dir, key) {
  const P = edgePortNode(cid, dir, key), p = implicitPorts.get(cid)?.[dir].find(q => q.key === key);
  const suggest = P ? (anon(P) ? portNameOf(P) : key) : dir === 'in' ? (p?.inner.find(x => x.port && !x.port.startsWith(IMPLICIT))?.port || 'in') : (p?.src?.out || 'out');
  const name = await askText(P && !anon(P) ? 'Rename this port (empty: no name):' : 'Name this port:', suggest);
  if (name === null) return;
  const nm = name.trim();
  actOn(cid);
  if (!P) {
    if (nm && p?.src) send({ op: 'declareport', node: cid, crossing: { dir, from: p.src.from, out: p.src.out, name: nm } });
  } else if (!nm) {
    // (only the name goes: fixed stays fixed, the port stays a port)
    send({ op: 'configure', node: P.id, settings: { anon: '1' } });
  } else {
    if (nm !== portNameOf(P)) send({ op: 'label', node: P.id, label: nm });
    if (anon(P)) send({ op: 'configure', node: P.id, settings: { anon: '' } });
  }
}

// dropTarget: where cards being dragged would go if let go here: the
// group under the pointer (an open group's box, or a group's card, folded
// or open), else the level the pointer is on (the one you're at, outside
// every group). Cards that are a group's ports stay in it.
function dropTarget(e) {
  if (drag.items.some(it => it.n.type === 'cin' || it.n.type === 'cout')) return drag.fid;
  for (const el of document.elementsFromPoint(e.clientX, e.clientY)) {
    if (drag.items.some(it => it.el.contains(el)) || el.closest('#wires')) continue; // what's dragged, and wires
    if (!el.closest('#canvas') || el.closest('#crumbs, #finder')) return drag.fid; // over a panel: no change
    const at = frameAt(el), card = at.onBack ? null : el.closest('.node');
    if (!card) return at.fid;
    const n = nodeById(card.dataset.id);
    return n?.type === 'cluster' ? n.id : frameOf(n);
  }
  return base;
}

// showDropTarget lights the group the cards would go into (none: they
// stay where they are, or go out to the level you're at).
function showDropTarget(into) {
  for (const el of nodesEl.querySelectorAll('.node.droptarget')) el.classList.remove('droptarget');
  canvas.classList.toggle('dropout', !!drag && into === base && into !== drag.fid);
  if (into && into !== base && into !== drag?.fid) nodeEl(into)?.classList.add('droptarget');
}

// scrubValue: 200 px of drag covers an input's whole range (Shift = 10×
// finer). Log inputs move by ratios, so low values stay controllable.
function scrubValue(port, v0, px, fine) {
  const lo = port.min, hi = port.max;
  // Two digits are enough while dragging (10 k, 11 k …); Shift: three.
  const tidy = v => +v.toPrecision(fine ? 3 : 2);
  if (hi > lo) {
    if (port.log && lo > 0) return Math.max(lo, Math.min(hi, tidy(v0 * Math.pow(10, px / 60)))); // 60 px: ten times as much
    const span = Math.min(hi - lo, Math.max(Math.abs(v0) * 4, 10));
    return Math.max(lo, Math.min(hi, +(v0 + span * px / 200).toPrecision(3)));
  }
  return v0 + Math.max(Math.abs(v0), 1) * px / 200; // no known range
}

// endInnerDrag: nodes inside a group were dragged. An unfolded group
// grows or shrinks around them, its card moving so nothing inside jumps;
// a folded one glides to its new fit.
function endInnerDrag(fid) {
  const g0 = frozen.get(fid);
  frozen.delete(fid);
  const G = nodeById(fid);
  if (!g0 || !G) return;
  layoutFrames();
  const g1 = groupG.get(fid);
  if (!g1) return;
  if (g1.s >= 1 && g0.s >= 1) {
    const dx = g1.tx - g0.tx, dy = g1.ty - g0.ty;
    if (Math.abs(dx) > 0.01 || Math.abs(dy) > 0.01) {
      G.x -= dx; G.y -= dy;
      const el = nodeEl(fid); // (not built: it's the base, or off screen)
      if (el) { el.style.left = G.x + 'px'; el.style.top = G.y + 'px'; }
      send({ op: 'move', node: fid, x: Math.round(G.x), y: Math.round(G.y) });
    }
    layoutFrames();
    drawWires();
  } else {
    refits.set(fid, { from: g0, t0: performance.now() });
    requestAnimationFrame(refitLoop);
  }
}

// portByDrag: a wire dragged from a port was let go on empty space.
// From a node inside a group, let go
// outside the group: the group gets a declared port wired to it, open
// outside. From a node outside, let go on an editable group's empty
// inside: the group gets a port wired from (or to) it, open inside.
function portByDrag(e) {
  const el = document.elementFromPoint(e.clientX, e.clientY);
  if (!el || !el.closest('#canvas') || el.closest('#finder')) return;
  const at = frameAt(el);
  if (!at.onBack) return; // on a node: nothing to do
  const n = nodeById(drag.node), G = frameOf(n);
  const end = { node: drag.node, port: drag.port };
  // dir of the new port: a node's input needs a cluster input, its output a
  // cluster output (inside); outside the other way round.
  if (G !== cur() && at.fid !== G && frameChain(drag.node).includes(at.fid)) {
    const ids = frameNodes(G).filter(id => id !== drag.node);
    const rect = id => { const m = nodeById(id), r = nodeEl(id); return { x0: m.x, y0: m.y, x1: m.x + r.offsetWidth }; };
    const xs = ids.map(rect);
    const x = drag.dir === 'in' ? Math.min(n.x, ...xs.map(r => r.x0)) - 200 : Math.max(n.x + nodeEl(n.id).offsetWidth, ...xs.map(r => r.x1)) + 60;
    actOn(G);
    send({ op: 'addport', node: G, dir: drag.dir, inner: end, x: Math.round(x), y: Math.round(n.y) });
  } else if (at.fid !== cur() && frameOf(nodeById(at.fid)) === G) {
    const p = fromRoot(at.fid, toWorld(e));
    actOn(at.fid);
    send({ op: 'addport', node: at.fid, dir: drag.dir === 'out' ? 'in' : 'out', outer: end, x: Math.round(p.x), y: Math.round(p.y) });
  }
}

// The port dot under the pointer that the wire being dragged could attach to.
function wireTarget(e) {
  const dot = document.elementFromPoint(e.clientX, e.clientY)?.closest('.dot');
  if (!dot?.closest('.port') || !dot.closest('.node')) return null;
  const to = endOfDot(dot);
  return wiresBetween(drag, to).length || joinBetween(drag, to) ? dot : null;
}

// endOfDot: the wire end a dot stands for: a card's port, or a group's
// edge dot (edge: a declared port, named or not, or a wire crossing
// straight; also an opaque group's row of one).
function endOfDot(dot) {
  const port = dot.closest('.port'), key = port.dataset.port;
  return { node: dot.closest('.node').dataset.id, port: key, dir: port.classList.contains('out') ? 'out' : 'in',
    edge: !!port.closest('.iports') || key.startsWith(IMPLICIT), kind: portKind(port) };
}

// isInside: node id is somewhere inside group cid.
function isInside(id, cid) {
  for (let n = nodeById(id), i = 0; n?.parent && i < 64; n = nodeById(n.parent), i++) if (n.parent === cid) return true;
  return false;
}

// endRole: what an end can do for a wire to `other`: feed it (src: the
// outputs the wire starts at) or be fed (dst: the inputs it ends at).
// A card's port is what it is. A group's edge dot depends on the side
// the other end is on: from outside, a declared port is the group's own
// port, a straight crossing stands for its source (an output edge) or
// the inputs it reaches inside (an input edge); from inside, a declared
// port is its port node, a crossing the other way round.
function endRole(E, other) {
  if (!E.edge) return E.dir === 'out' ? { src: [{ from: E.node, out: E.port }] } : { dst: [{ to: E.node, in: E.port }] };
  const inside = isInside(other.node, E.node);
  const P = edgePortNode(E.node, E.dir, E.port);
  const ip = implicitPorts.get(E.node)?.[E.dir].find(q => q.key === E.port);
  const source = () => ip?.src ? [{ from: ip.src.from, out: ip.src.out }] : [];
  const reached = () => [...(ip?.wires || [])].map(w => ({ to: w.to, in: w.in }));
  if (E.dir === 'out') return inside
    ? { dst: P ? [{ to: P.id, in: 'in' }] : reached() }
    : { src: P ? [{ from: E.node, out: E.port }] : source() };
  return inside
    ? { src: P ? [{ from: P.id, out: 'out' }] : source() }
    : { dst: P ? [{ to: E.node, in: E.port }] : reached() };
}

// kindsFit: a wire joins pins with the same number of bits (a group's
// pin without a kind takes any).
const kindsFit = (A, B) => A.kind === 'blank' || B.kind === 'blank' || A.kind === B.kind;

// joinBetween: two pins on the same side of their cards. A wire is only a
// wire, it doesn't care which end is which; the engine keeps each one
// from a right pin to a left one, and joins two of a side through a wire
// they already have, or a junction.
function joinBetween(A, B) {
  if (!A || !B || (A.node === B.node && A.port === B.port && A.dir === B.dir) || !kindsFit(A, B)) return null;
  const end = r => r.src ? r.src[0] && { node: r.src[0].from, port: 'out:' + r.src[0].out } : r.dst?.[0] && { node: r.dst[0].to, port: r.dst[0].in };
  const a = endRole(A, B), b = endRole(B, A);
  if (!!a.src !== !!b.src) return null;
  const inner = end(a), outer = end(b);
  return inner && outer ? { op: 'join', inner, outer } : null;
}

// wiresBetween: the wires a wire drawn from end A to end B makes (none:
// they don't fit: a node to itself, already wired, buses of different
// widths).
function wiresBetween(A, B) {
  if (!A || !B) return [];
  const a = endRole(A, B), b = endRole(B, A);
  if (!!a.src === !!b.src || !kindsFit(A, B)) return [];
  const [src, dst] = a.src ? [a.src, b.dst] : [b.src, a.dst];
  const out = [];
  for (const s of src) for (const d of dst) {
    if (graph.wires.some(w => w.from === s.from && w.out === s.out && w.to === d.to && w.in === d.in)) continue;
    out.push({ from: s.from, out: s.out, to: d.to, in: d.in });
  }
  return out;
}

window.addEventListener('pointerup', e => {
  if (!drag) return;
  if (drag.type === 'scrub' && !drag.moved) {
    drag.box.focus(); // a click without dragging: type a value
    drag.box.select();
  }
  if (drag.type === 'node') {
    showDropTarget(null);
    const into = drag.moved ? drag.into ?? drag.fid : drag.fid;
    if (into !== drag.fid) {
      // Into another group (or out of this one): the nodes move there, at
      // the place they were dropped on (when that group is drawn), their
      // wires as they are. The layout follows the change.
      const moves = drag.items.map(it => {
        const p = toRoot(drag.fid, { x: it.n.x, y: it.n.y }), q = p && fromRoot(into, p);
        return q && { node: it.n.id, x: Math.round(q.x), y: Math.round(q.y) };
      }).filter(Boolean);
      if (drag.fid !== cur()) endInnerDrag(drag.fid);
      const G = into === cur() ? null : nodeById(into);
      actOn(G && !G.unfolded ? into : drag.id); // a folded group: it keeps its place
      send({ op: 'moveto', nodes: drag.items.map(it => it.n.id), parent: into, moves });
    } else {
      if (drag.moved) for (const it of drag.items) send({ op: 'move', node: it.n.id, x: Math.round(it.n.x), y: Math.round(it.n.y) });
      // (the box of the group it's in, before and after: does it change?)
      const boxOf = () => { const b = drag.fid !== cur() && clusterBoxes.get(drag.fid); return b ? [b.w, b.h] : null; }; // (from data: the group may be the base, not built)
      const box0 = boxOf();
      if (drag.fid !== cur()) endInnerDrag(drag.fid);
      const box1 = boxOf();
      // A hint: the level is laid out again, the dropped node staying where
      // you let it go (the others arrange around it). Not for nodes
      // without wires: nothing needs a new route, so nothing else
      // moves, unless the group they are in changed size (its edge ports
      // and the wires outside move with its box).
      const still = drag.items.every(it => !wiredOut(it.n)) && (!box0 || (Math.abs(box0[0] - box1[0]) < 0.5 && Math.abs(box0[1] - box1[1]) < 0.5));
      if (drag.moved && still) { window.__noLayout = (window.__noLayout || 0) + 1; renderNodes(); }
      else if (drag.moved) { const id = drag.id; arrangeDue++; requestAnimationFrame(() => { arrangeDue--; arrange({ levels: levelsUp(frameOf(nodeById(id)), id, false), keep: id, hint: id }); }); }
    }
  } else if (drag.type === 'edgeport') {
    if (drag.mode === 'move' && drag.y !== undefined) fixEdgePort(drag.cid, drag.dir, drag.key, drag.P, drag.y);
  } else if (drag.type === 'band') {
    drag.el.remove();
    if (drag.x1 !== undefined) {
      // The box in the group's own units.
      const a = fromRoot(drag.fid, { x: Math.min(drag.x0, drag.x1), y: Math.min(drag.y0, drag.y1) });
      const b = fromRoot(drag.fid, { x: Math.max(drag.x0, drag.x1), y: Math.max(drag.y0, drag.y1) });
      const x0 = a.x, y0 = a.y, x1 = b.x, y1 = b.y;
      const prev = selIds().filter(id => frameOf(nodeById(id)) === drag.fid);
      const ids = [...new Set([...prev, ...frameNodes(drag.fid).filter(id => {
        const n = nodeById(id), el = nodeEl(id);
        return n.x < x1 && n.x + el.offsetWidth > x0 && n.y < y1 && n.y + el.offsetHeight > y0;
      })])];
      select(ids.length === 0 ? null : ids.length === 1 ? { kind: 'node', id: ids[0] } : { kind: 'nodes', ids });
    }
  } else if (drag.type === 'wire') {
    if (drag.sticky) return; // (the click that let it wait)
    const dot = wireTarget(e);
    if (dot) connectWireTo(dot);
    else if (!drag.moved) {
      // A click on a port without dragging: the wire waits on the pointer
      // for a click on its other end (pan and zoom meanwhile; Esc or a
      // click elsewhere lets it go).
      drag.sticky = true;
      drag.pan = null;
      drag.at = { clientX: e.clientX, clientY: e.clientY };
      drawTempWire();
      canvas.classList.add('wiring');
      return;
    } else if (!drag.edge) portByDrag(e);
    drag.path.remove();
    for (const d of nodesEl.querySelectorAll('.dot.target')) d.classList.remove('target');
  }
  canvas.classList.remove('panning');
  drag = drag.type === 'pan' && drag.resume ? drag.resume : null; // (back to the waiting wire)
});

// Mouse wheel zooms (around the pointer); on a trackpad two-finger scroll
// pans and pinch zooms (the browser reports a pinch as a wheel event with
// ctrlKey set). Ctrl + wheel zooms either way.
//
// Telling a mouse wheel from a trackpad: trackpads scroll sideways too
// (deltaX), and for them Chrome and Safari report the old wheelDeltaY as
// exactly -3 × deltaY; a mouse wheel's notches don't. Firefox counts a
// mouse wheel in lines (deltaMode 1).
function fromTrackpad(e) {
  if (e.deltaMode !== 0) return false;
  if (e.deltaX !== 0) return true;
  if (e.wheelDeltaY) return e.wheelDeltaY === -3 * e.deltaY;
  return true;
}

// Zooming in far is how you edit deep inside groups (their contents are
// drawn smaller at each level), so the top end follows the nesting: the
// contents of the deepest group can be drawn up to ZOOM.max times their
// own size, however small they are in the card.
const ZOOM = { min: 0.1, max: 4 };
const zoomMax = () => Math.max(ZOOM.max, ...[...frames.keys()].map(f => ZOOM.max / frameScale(f)).filter(Number.isFinite));
function zoomAt(e, factor) {
  const r = canvas.getBoundingClientRect();
  const cx = e.clientX - r.left, cy = e.clientY - r.top;
  const k = Math.max(Math.min(zoomMin(), view.k), Math.min(zoomMax(), view.k * factor));
  view.x = cx - (cx - view.x) * k / view.k;
  view.y = cy - (cy - view.y) * k / view.k;
  view.k = k;
}

canvas.addEventListener('wheel', e => {
  e.preventDefault();
  if (e.ctrlKey) zoomAt(e, Math.exp(-e.deltaY * 0.01)); // pinch, or Ctrl + wheel
  else if (!fromTrackpad(e)) {
    // A mouse wheel notch is about 100 px (or 3 lines): ~14 % per notch.
    const dy = e.deltaMode === 1 ? e.deltaY * 33 : e.deltaMode === 2 ? e.deltaY * 800 : e.deltaY;
    zoomAt(e, Math.exp(-dy * 0.0015));
  } else {
    view.x -= e.deltaX;
    view.y -= e.deltaY;
    panWalls();
  }
  applyView();
}, { passive: false });

canvas.addEventListener('dblclick', async e => {
  const title = e.target.closest('.title');
  if (title) {
    const n = nodeById(title.closest('.node').dataset.id);
    const label = await askText(`Name for this ${n.title} node (empty = default):`, n.label || '', 'Rename');
    if (label !== null) send({ op: 'label', node: n.id, label });
    return;
  }
  if (e.target.closest('#finder, input, select, button, .port')) return;
  const at = frameAt(e.target);
  if (at.onBack) { openFinder(e, at.fid); return; } // add a node here (in that group)
  const card = e.target.closest('.node');
  if (card && hasFrame(nodeById(card.dataset.id))) zoomToCard(card.dataset.id);
});

// ----------------------------------------------------- add-node finder

const finder = $('#finder'), finderInput = $('#finderInput'), finderList = $('#finderList');
let finderAt = null, finderItems = [], finderIndex = 0;

// zoomToCard glides the view onto a cluster card so its contents fill
// the window (and so become editable): double-click replaces "Open".
let zooming = false;
// whenLaidOut runs f once the drawing has settled after a change.
function whenLaidOut(f, tries = 60) {
  setTimeout(() => (tries && (layingOut || anim || arrangeTimer || arrangeQueue.length || dirtyFrames.size || loadPending) ? whenLaidOut(f, tries - 1) : f()), tries === 60 ? 200 : 60);
}
// goInto zooms into a card that has only just appeared: on a busy computer
// it may not be drawn yet, or still move. So it looks whether it got there,
// and tries again, unless you have moved the view yourself meanwhile.
let handsOn = 0; // when you last touched the canvas
for (const t of ['wheel', 'pointerdown']) canvas.addEventListener(t, () => { handsOn = performance.now(); }, { capture: true, passive: true });
function goInto(id, tries = 8, since = performance.now()) {
  whenLaidOut(() => {
    if (!tries || handsOn > since || !nodeById(id)) return;
    const w = nodeEl(id)?.querySelector(':scope > .body > .mini')?.getBoundingClientRect().width || 0;
    const r = canvas.getBoundingClientRect();
    if (w > 0.4 * Math.min(r.width, r.height) && !zooming) return; // (it is there)
    zoomToCard(id);
    setTimeout(() => goInto(id, tries - 1, since), FOLD_MS + 200);
  });
}
function zoomToCard(id) {
  const el = nodeEl(id), mini = el?.querySelector(':scope > .body > .mini');
  if (!mini || zooming) return;
  // (A card that is tiny on the screen doesn't draw its miniature: first
  // to the card, then on from there.)
  const box = mini.getBoundingClientRect().width > 8 ? mini : el;
  glideTo(box.getBoundingClientRect(), Infinity, () => {
    if (box === el) setTimeout(() => { if (nodeEl(id)?.querySelector(':scope > .body > .mini')?.getBoundingClientRect().width > 8) zoomToCard(id); }, 150);
  });
}
// glideTo: a box on the screen comes to fill the window, or grows by most
// at the most.
function glideTo(br, most = Infinity, done) {
  if (zooming) return;
  zooming = true;
  const cr = canvas.getBoundingClientRect(), m = 40;
  const f = Math.min(most, (cr.width - 2 * m) / br.width, (cr.height - 2 * m) / br.height);
  const k1 = Math.max(ZOOM.min, Math.min(zoomMax(), view.k * f));
  // The box's centre goes to the window's centre.
  const c = { x: (br.left + br.width / 2 - cr.left - view.x) / view.k, y: (br.top + br.height / 2 - cr.top - view.y) / view.k };
  const v0 = { ...view }, v1 = { k: k1, x: cr.width / 2 - c.x * k1, y: cr.height / 2 - c.y * k1 };
  const t0 = performance.now();
  const step = now => {
    const t = Math.min(1, (now - t0) / FOLD_MS), e = ease(t);
    // Zoom by ratio (constant speed in scale), pan so the centre moves on a line.
    view.k = v0.k * Math.pow(v1.k / v0.k, e);
    const sx = v0.x + c.x * v0.k, sy = v0.y + c.y * v0.k; // where the centre is on screen
    const ex = cr.width / 2, ey = cr.height / 2;
    view.x = sx + (ex - sx) * e - c.x * view.k;
    view.y = sy + (ey - sy) * e - c.y * view.k;
    applyView();
    if (t < 1) { requestAnimationFrame(step); return; }
    zooming = false;
    done?.();
  };
  requestAnimationFrame(step);
}

let finderParent = '';
function openFinder(e, parent = base) {
  finderParent = parent;
  finderAt = fromRoot(parent, toWorld(e));
  const r = canvas.getBoundingClientRect();
  finder.style.left = Math.min(e.clientX - r.left, r.width - 290) + 'px';
  finder.style.top = Math.min(e.clientY - r.top + 40, r.height - 40) + 'px';
  finder.hidden = false;
  finderInput.value = '';
  filterFinder();
  finderInput.focus();
}

function closeFinder() { finder.hidden = true; }

function filterFinder() {
  const q = finderInput.value.trim().toLowerCase();
  // Best matches first: the name itself, then names starting with the
  // query, then names containing it, then the description.
  const rank = t => {
    const name = t.title.toLowerCase();
    if (name === q || t.name === q) return 0;
    if (name.startsWith(q)) return 1;
    if (name.includes(q)) return 2;
    return 3;
  };
  const saved = clusters.map(c => ({ name: 'cluster', saved: c, title: c, category: 'Library', doc: 'A group from your library' }));
  finderItems = [...catalog, ...saved]
    .filter(t => !q || (t.title + ' ' + t.name + ' ' + t.category + ' ' + t.doc).toLowerCase().includes(q))
    .map((t, i) => [rank(t), i, t]).sort((a, b) => a[0] - b[0] || a[1] - b[1]).map(x => x[2]);
  finderIndex = 0;
  finderList.replaceChildren(...finderItems.map((t, i) =>
    h('div', { class: i === 0 ? 'active' : '', 'data-help': 'node', 'data-help-type': t.name, onpointerdown: ev => { ev.preventDefault(); addNode(t); } },
      h('span', { class: 'cat' }, t.category), t.title, h('div', { class: 'doc' }, t.doc))));
}

function addNode(t) {
  const at = { parent: finderParent, x: Math.round(finderAt.x), y: Math.round(finderAt.y) };
  window.__lastAdd = { t: Math.round(performance.now()), type: t.name, ...at, ws: ws?.readyState }; // for the tests
  actOn('new'); // it stays where you asked for it, the rest arranges around it
  if (t.saved) send({ op: 'addcluster', name: t.saved, ...at });
  else send({ op: 'add', type: t.name, ...at });
  closeFinder();
}

finderInput.addEventListener('input', filterFinder);
finderInput.addEventListener('keydown', e => {
  if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
    e.preventDefault();
    finderIndex = (finderIndex + (e.key === 'ArrowDown' ? 1 : -1) + finderItems.length) % finderItems.length;
    [...finderList.children].forEach((el, i) => el.classList.toggle('active', i === finderIndex));
    finderList.children[finderIndex]?.scrollIntoView({ block: 'nearest' });
  } else if (e.key === 'Enter' && finderItems[finderIndex]) {
    addNode(finderItems[finderIndex]);
  } else if (e.key === 'Escape') {
    closeFinder();
  }
});
finderInput.addEventListener('blur', () => setTimeout(() => { if (document.activeElement !== finderInput) closeFinder(); }, 100)); // (not one opened again meanwhile)

// ------------------------------------------------------ questions
//
// Our own, not the browser's prompt and confirm: a browser can suppress
// those, and then answers "cancelled" without showing anything.

// ask shows a question with a text field or without; only: nothing to cancel.
function ask(text, field, yes, only) {
  return new Promise(done => {
    let answer = null;
    const box = h('dialog', { class: 'ask' }, h('form', { method: 'dialog', onsubmit: () => { answer = field ? field.value : true; } },
      h('p', {}, text), field,
      h('div', { class: 'askrow' }, only ? null : h('button', { type: 'button', onclick: () => box.close() }, 'Cancel'), h('button', { class: 'primary' }, yes))));
    box.addEventListener('keydown', e => e.stopPropagation()); // (not the canvas' keys)
    box.addEventListener('close', () => { box.remove(); done(answer); });
    document.body.append(box);
    box.showModal();
    if (field) { field.focus(); field.select(); } else box.querySelector('.primary').focus();
  });
}
// askText gives what was typed, or null if cancelled; askYes true or null.
const askText = (text, value, yes = 'OK') => ask(text, h('input', { type: 'text', value, spellcheck: 'false', autocomplete: 'off' }), yes);
const askYes = (text, yes = 'OK', only = false) => ask(text, null, yes, only);

// ------------------------------------------------------ patch controls

let listShown = null; // the circuit the list was last drawn for
function renderPatchControls() {
  // The names are the files' names, letter by letter. What you picked but
  // haven't loaded yet stays picked when the list changes.
  const sel = $('#patchList'), shown = BROWSE || patchName;
  const pick = shown === listShown && patches.includes(sel.value) ? sel.value : shown;
  listShown = shown;
  sel.replaceChildren(...(patches.includes(shown) ? [] : [h('option', { value: '' }, 'not saved yet')]), ...patches.map(p => h('option', { value: p }, p)));
  sel.value = patches.includes(pick) ? pick : '';
  sel.title = sel.value;
  $('#patchName').textContent = BROWSE ? `Browsing: ${BROWSE} (read-only)` : '';
}
// Browse: this window shows the chosen patch read-only (the live one
// plays on); Back to live: this window shows the live patch again.
$('#browseBtn').onclick = () => {
  const name = $('#patchList').value;
  if (name) location.search = '?browse=' + encodeURIComponent(name);
};
$('#liveBtn').onclick = () => { location.search = ''; };
if (BROWSE) {
  document.body.classList.add('browse');
  document.title = `Browsing ${BROWSE} – Deeptronics`;
  $('#liveBtn').hidden = false;
  for (const id of ['#loadBtn', '#saveBtn', '#clearBtn', '#aiBtn']) $(id).hidden = true;
}

$('#loadBtn').onclick = async () => {
  const name = $('#patchList').value;
  if (name && await askYes(`Load "${name}"? The current patch is replaced; save it first to keep it.`, 'Load')) {
    send({ op: 'load', name });
  }
};
let saveTimer; // runs while a save has not been answered
const notSaved = why => { clearTimeout(saveTimer); askYes('Not saved: ' + why, 'OK', true); };
$('#saveBtn').onclick = async () => {
  // Asks again, with what you typed, until it can be saved or you cancel.
  for (let name = patchName || 'my circuit', why = ''; ;) {
    name = (await askText(why + 'Save the circuit under this name:', name, 'Save'))?.trim();
    if (!name) return;
    if (/^[.]|[/\\:*?"<>|]/.test(name) || name.length > 100 || name === '_autosave') { why = 'Not saved yet: a file name can\'t start with a dot, contain / \\ : * ? " < > | or be longer than 100 letters.\n\n'; continue; }
    const there = patches.find(p => p.normalize().toLowerCase() === name.normalize().toLowerCase()); // (a Mac's files don't tell A from a)
    if (there && there !== patchName && !await askYes(`There is already a circuit "${there}". Replace it?`, 'Replace')) { why = ''; continue; }
    if (ws?.readyState !== WebSocket.OPEN) { notSaved('there is no connection to Deeptronics. Is it still running?'); return; }
    clearTimeout(saveTimer);
    saveTimer = setTimeout(() => notSaved('Deeptronics did not answer. Is it still running?'), 5000);
    send({ op: 'save', name });
    return;
  }
};
$('#clearBtn').onclick = async () => {
  if (await askYes('Start an empty patch? The current one is replaced; save it first to keep it.', 'Start empty')) send({ op: 'clear' });
};

// --------------------------------------------------------------- misc

let toastTimer;
// ------------------------------------------------------- AI copilot

const ai = { providers: [], busy: false };
const aiLog = $('#aiLog');

function aiTogglePanel(open) {
  $('#ai').hidden = !open;
  $('#aiBtn').classList.toggle('on', open);
  localStorage.setItem('deeptronics.aiOpen', open ? '1' : '');
  if (open) { aiRequestModels(); $('#aiText').focus(); }
}
$('#aiBtn').addEventListener('click', () => aiTogglePanel($('#ai').hidden));

// aiKeysChanged: a key came or went: only what depends on it is drawn
// anew, the chat stays as it is.
function aiKeysChanged(info) {
  if (aiLog.querySelector('.aimsg:not(.info)')) aiSetProviders(info); else aiHello(info);
}
function aiSetProviders(info) {
  ai.providers = info?.providers || [];
  ai.keys = info?.keys || null;
  $('#aiKeysBtn').hidden = !ai.keys;
  aiKeysShow(!ai.providers.length || !$('#aiKeys').hidden);
  const sel = $('#aiProvider');
  sel.replaceChildren(...ai.providers.map(p => h('option', { value: p.id }, p.title)));
  const saved = localStorage.getItem('deeptronics.aiProvider');
  if (ai.providers.some(p => p.id === saved)) sel.value = saved;
  aiShowModel();
}
function aiHello(info) {
  aiSetProviders(info);
  aiLog.replaceChildren();
  if (!ai.providers.length) {
    aiLog.append(h('div', { class: 'aimsg info' },
      'The tutor needs an API key from OpenAI or Anthropic: enter one above, or set it as an environment variable before the start. With both you can switch between them. ',
      'Everything else in Deeptronics works without it.'));
  } else if (!(info.log || []).length) {
    aiLog.append(h('div', { class: 'aimsg info' },
      'Ask anything about the circuit or about electronics: “how does this work?”, “why doesn’t the LED light up?”, ',
      '“build a doorbell with a 555”, “explain an ALU step by step”. ',
      'The tutor sees the circuit, builds and measures in it. Select parts first to ask about just those; ⌘Z undoes what it did.'));
  }
  for (const m of info?.log || []) aiMessage(m, true);
  aiSetBusy(!!info?.busy, info?.seconds);
  if (localStorage.getItem('deeptronics.aiOpen')) aiTogglePanel(true);
}

// The keys. What you type goes to the program on this computer and nowhere
// else: the field is emptied as it is sent, nothing is stored in the browser
// or on disk, and the program never sends a key back. (Not a field of type password: the
// browser would offer to keep it.)
const KEY_PAGES = { openai: 'https://platform.openai.com/api-keys', anthropic: 'https://platform.claude.com/settings/keys' };
function aiKeysShow(open) {
  const box = $('#aiKeys');
  open = open && !!ai.keys;
  box.hidden = !open;
  $('#aiKeysBtn').classList.toggle('on', open);
  // (what is half typed in a field stays)
  const typed = new Map([...box.querySelectorAll('.secret')].map(f => [f.dataset.key, { text: f.value, at: f === document.activeElement ? [f.selectionStart, f.selectionEnd] : null }]));
  box.replaceChildren();
  if (!open) return;
  for (const k of ai.keys.list) {
    const field = h('input', { class: 'secret', 'data-key': k.id, autocomplete: 'off', autocorrect: 'off', autocapitalize: 'off', spellcheck: 'false', 'data-1p-ignore': '', 'data-lpignore': 'true',
      placeholder: k.from ? 'another key' : 'paste the key here' });
    const save = () => {
      const text = field.value.trim();
      field.value = '';
      if (!text) return;
      if (ws?.readyState !== WebSocket.OPEN) { aiKeySay('Not taken: there is no connection to Deeptronics.', true); return; }
      aiKeySay('Checking the key…');
      send({ op: 'ai_key', provider: k.id, text });
    };
    field.addEventListener('keydown', e => { e.stopPropagation(); if (e.key === 'Enter') save(); });
    box.append(h('div', { class: 'keyrow' }, h('b', {}, k.title), ' ',
      h('span', { class: 'dim' }, { typed: '✓ ready, until you quit Deeptronics', env: `✓ from ${k.env}` }[k.from] || 'no key'), ' ',
      h('a', { href: KEY_PAGES[k.id], target: '_blank', rel: 'noopener noreferrer' }, 'get one')),
    h('div', { class: 'keyrow' }, field, h('button', { onclick: save }, 'Use'),
      ...(k.from === 'typed' ? [h('button', { onclick: () => send({ op: 'ai_key', provider: k.id, text: '' }) }, 'Forget')] : [])));
  }
  for (const f of box.querySelectorAll('.secret')) {
    const was = typed.get(f.dataset.key);
    if (was) { f.value = was.text; if (was.at) { f.focus(); f.setSelectionRange(...was.at); } }
  }
  box.append(h('div', { id: 'aiKeySays' }), h('div', { class: 'dim' }, 'A key is stored nowhere, neither on disk nor in the browser: it lives in the memory of the program until you quit it. Or set OPENAI_API_KEY or ANTHROPIC_API_KEY before you start Deeptronics: then you needn\'t enter anything here. You pay the company for what the tutor uses.'));
}
function aiKeySay(text, bad) {
  const el = $('#aiKeySays');
  if (!el) { toast(text); return; }
  el.textContent = text; el.classList.toggle('bad', !!bad);
}
function aiKeySaved(m) {
  aiKeysShow(true);
  aiKeySay(`${ai.keys?.list.find(k => k.id === m.provider)?.title || m.provider}: ${m.removed ? 'the key is forgotten.' : 'the key works.'}`);
  if (!m.removed && ai.providers.some(p => p.id === m.provider)) {
    $('#aiProvider').value = m.provider; localStorage.setItem('deeptronics.aiProvider', m.provider);
    aiShowModel(); aiRequestModels();
  }
}
$('#aiKeysBtn').addEventListener('click', () => aiKeysShow($('#aiKeys').hidden));

function aiProvider() { return $('#aiProvider').value; }
function aiShowModel() {
  const p = ai.providers.find(p => p.id === aiProvider());
  $('#aiModel').value = localStorage.getItem('deeptronics.aiModel.' + aiProvider()) || p?.model || '';
}
function aiRequestModels() { if (aiProvider()) send({ op: 'ai_models', provider: aiProvider() }); }
function aiModels(m) {
  if (m.provider !== aiProvider()) return;
  $('#aiModels').replaceChildren(...m.models.map(id => h('option', { value: id })));
}
$('#aiProvider').addEventListener('change', () => {
  localStorage.setItem('deeptronics.aiProvider', aiProvider());
  aiShowModel(); aiRequestModels();
});
// The browser offers only the models whose name has in it what is in the field:
// so it is empty while you choose, or you would see just the present one's kin.
$('#aiModel').addEventListener('focus', () => { const f = $('#aiModel'); f.placeholder = f.value || 'model'; f.value = ''; });
$('#aiModel').addEventListener('blur', () => { const f = $('#aiModel'); if (!f.value.trim()) aiShowModel(); f.placeholder = 'model'; });
$('#aiModel').addEventListener('change', () => {
  if (!$('#aiModel').value.trim()) return;
  localStorage.setItem('deeptronics.aiModel.' + aiProvider(), $('#aiModel').value.trim());
});
$('#aiReset').addEventListener('click', () => send({ op: 'ai_reset' }));

function aiSend() {
  const text = $('#aiText').value.trim();
  if (ai.busy) { send({ op: 'ai_stop' }); return; }
  if (!text) return;
  send({ op: 'ai_ask', provider: aiProvider(), model: $('#aiModel').value.trim(), text, ...aiPlace() });
  $('#aiText').value = '';
}
// Where you are, for the tutor. groupInView: the innermost group that
// fills most of the window.
function groupInView() {
  const c = canvas.getBoundingClientRect();
  const share = r => Math.max(0, Math.min(r.right, c.right) - Math.max(r.left, c.left)) * Math.max(0, Math.min(r.bottom, c.bottom) - Math.max(r.top, c.top)) / (c.width * c.height);
  let g = base;
  for (let deeper = true; deeper;) {
    deeper = false;
    for (const n of kids(g)) {
      const box = hasFrame(n) && nodeEl(n.id)?.querySelector(':scope > .body > .mini');
      if (box && share(box.getBoundingClientRect()) > 0.5) { g = n.id; deeper = true; break; }
    }
  }
  return g;
}
function aiPlace() {
  const parent = groupInView(), c = canvas.getBoundingClientRect();
  const seen = kids(parent).filter(n => {
    const r = nodeEl(n.id)?.getBoundingClientRect();
    return !isPortNode(n) && r && r.width >= 20 && r.right > c.left && r.left < c.right && r.bottom > c.top && r.top < c.bottom;
  }).map(n => n.id);
  return { nodes: selIds(), parent, seen, ...(selected?.kind === 'wire' ? { wire: selected.wire } : {}) };
}
// The line above the box says the same in words. (Looked at now and then:
// it depends on the view, the selection and the circuit.)
function aiAbout() {
  if ($('#ai').hidden || !graph?.nodes) return;
  const name = id => { const n = nodeById(id); return n ? n.label || n.title || n.type : id; };
  const ids = selIds(), g = groupInView(), w = selected?.kind === 'wire' && selected.wire;
  const what = w ? `the wire ${name(w.from)} · ${w.out} – ${name(w.to)} · ${w.in}`
    : ids.length ? ids.slice(0, 3).map(name).join(', ') + (ids.length > 3 ? ` and ${ids.length - 3} more` : '') : g ? name(g) : 'the whole circuit';
  const home = ids.length ? nodeById(ids[0])?.parent : g; // (a part's own group, zoomed into or not)
  const where = home && (w || ids.length) ? ', in ' + name(home) : '', el = $('#aiAbout');
  if (el.textContent !== 'about: ' + what + where) el.replaceChildren('about: ', h('b', {}, what), where);
}
setInterval(aiAbout, 300);
$('#aiSend').addEventListener('click', aiSend);
$('#aiText').addEventListener('keydown', e => {
  if (e.key === 'Enter' && !e.shiftKey && !e.isComposing) { e.preventDefault(); aiSend(); }
});

// ---------------------------------------------------- spoken commands
//
// Hold the talk key (` or §, the key left of 1) or the Talk button and
// speak: the engine records the mic (the patch hears silence meanwhile),
// OpenAI transcribes it, and the text lands in the box. Enter sends it,
// or it goes at once with "auto" on.

const talk = { available: false, held: false, state: '' };

function talkHello(available) {
  talk.available = available;
  $('#aiMic').hidden = $('#aiAuto').hidden = !available;
  $('#aiAuto').classList.toggle('on', !!localStorage.getItem('deeptronics.autoSend'));
  talkState('');
}
function talkState(state) {
  talk.state = state;
  const b = $('#aiMic');
  b.classList.toggle('on', state === 'listening');
  b.classList.toggle('busy', state === 'transcribing');
  setText(b, state === 'listening' ? '● Listening' : state === 'transcribing' ? 'Writing…' : '🎤 Talk');
}
function talkDown() {
  if (!talk.available || talk.held) return;
  talk.held = true;
  if ($('#ai').hidden) aiTogglePanel(true);
  send({ op: 'ai_talk', value: 1 });
}
function talkUp() {
  if (!talk.held) return;
  talk.held = false;
  send({ op: 'ai_talk', value: 0 });
}
function talkHeard(text) {
  talkState('');
  if (!text) { toast('Nothing understood: hold the key while you speak.'); return; }
  const box = $('#aiText');
  box.value = (box.value.trim() ? box.value.trim() + ' ' : '') + text;
  box.focus();
  if ($('#aiAuto').classList.contains('on') && !ai.busy) aiSend();
}
$('#aiMic').addEventListener('pointerdown', e => {
  try { e.currentTarget.setPointerCapture(e.pointerId); } catch {}
  talkDown();
});
for (const ev of ['pointerup', 'pointercancel', 'lostpointercapture']) $('#aiMic').addEventListener(ev, talkUp);
$('#aiAuto').addEventListener('click', e => {
  const on = !e.currentTarget.classList.contains('on');
  e.currentTarget.classList.toggle('on', on);
  localStorage.setItem('deeptronics.autoSend', on ? '1' : '');
  e.currentTarget.blur();
});
// The talk key: ` on US keyboards, § on Swiss/German Macs (browsers name
// that key IntlBackslash). Not while typing in a field.
const isTalkKey = e => (e.code === 'Backquote' || e.code === 'IntlBackslash') && !e.metaKey && !e.ctrlKey && !e.altKey;
document.addEventListener('keydown', e => {
  if (!talk.available || !isTalkKey(e) || e.target.closest('input, select, textarea')) return;
  e.preventDefault();
  if (!e.repeat) talkDown();
});
document.addEventListener('keyup', e => { if (isTalkKey(e)) talkUp(); });
window.addEventListener('blur', talkUp); // switching apps mid-sentence ends it

let aiHad = null; // the parts there were when the tutor was asked
// While it works: what it is doing, and for how long already.
const PREPARING = { build: 'preparing the circuit', add_node: 'preparing a part', set_note: 'writing a note', configure: 'preparing a setting' };
function aiShowProgress() {
  const el = aiLog.querySelector('.aithinking'); if (!el) return;
  const p = ai.progress || {}, s = Math.floor((performance.now() - ai.since) / 1000);
  const what = p.doing === 'preparing' ? PREPARING[p.tool] || 'preparing the next step' : p.doing || 'thinking';
  el.textContent = what + '…' + (p.chars >= 500 ? ` ${p.chars.toLocaleString('en')} characters` : '') + (s < 3 ? '' : ' · ' + (s < 60 ? `${s} s` : `${Math.floor(s / 60)} min ${s % 60} s`));
}
function aiSetBusy(busy, seconds = 0) {
  clearInterval(ai.ticker); ai.progress = null;
  if (busy) { ai.since = performance.now() - seconds * 1000; ai.ticker = setInterval(aiShowProgress, 1000); }
  ai.busy = busy;
  $('#aiSend').textContent = busy ? 'Stop' : 'Send';
  aiLog.querySelector('.aithinking')?.remove();
  if (busy) aiLog.append(h('div', { class: 'aithinking' }, 'thinking…'));
  if (busy) aiShowProgress();
  // What the tutor built should be seen: if new parts lie outside the
  // window once laid out, the view fits the circuit.
  if (busy) aiHad ||= new Set(graph.nodes.map(n => n.id));
  else if (aiHad) {
    const had = aiHad; aiHad = null;
    const look = tries => {
      if (tries && (layingOut || anim || arrangeTimer || dirtyFrames.size || loadPending)) { setTimeout(() => look(tries - 1), 100); return; }
      const c = canvas.getBoundingClientRect();
      const out = graph.nodes.some(n => { if (had.has(n.id)) return false; const r = nodeEl(n.id)?.getBoundingClientRect(); return r && r.width && (r.left < c.left || r.right > c.right || r.top < c.top || r.bottom > c.bottom); });
      if (out && !base) fitView();
    };
    setTimeout(() => look(50), 200);
  }
  aiScroll();
}

function aiScroll() { aiLog.scrollTop = aiLog.scrollHeight; }

// Minimal formatting for replies: `code` and **bold**; everything else
// stays plain text (no HTML from the model ever reaches the page).
function aiFormat(text) {
  const out = [];
  const re = /(`[^`\n]+`|\*\*[^*\n]+\*\*)/g;
  let last = 0, m;
  while ((m = re.exec(text))) {
    out.push(text.slice(last, m.index));
    const t = m[0];
    out.push(t[0] === '`' ? h('code', {}, t.slice(1, -1)) : h('b', {}, t.slice(2, -2)));
    last = m.index + t.length;
  }
  out.push(text.slice(last));
  return out;
}

function aiMessage(m, old) { // (old: from the log, shown again after a reload)
  const thinking = aiLog.querySelector('.aithinking');
  const add = el => { thinking ? aiLog.insertBefore(el, thinking) : aiLog.append(el); aiScroll(); };
  switch (m.kind) {
    case 'busy': aiSetBusy(m.busy); return;
    case 'progress': ai.progress = m; aiShowProgress(); return;
    case 'reset': aiLog.replaceChildren(); return;
    case 'user': aiLog.querySelectorAll('.aimsg.info').forEach(e => e.remove()); add(h('div', { class: 'aimsg user' }, m.text)); return;
    case 'assistant': add(h('div', { class: 'aimsg assistant' }, ...aiFormat(m.text))); return;
    case 'error': add(h('div', { class: 'aimsg error' }, m.text)); return;
    case 'point':
      add(h('button', { class: 'aipoint', 'data-help': 'ui:point', onclick: () => pointAt(m.nodes) }, '☞ ' + m.text));
      if (!old) pointAt(m.nodes);
      return;
    case 'offer':
      add(h('button', { class: 'aioffer', 'data-help': 'ui:offer', onclick: async () => {
        if (await askYes(`Open "${m.name}"? It takes the place of the circuit on the canvas; save that first to keep it.`, 'Open')) send({ op: 'load', name: m.name });
      } }, '▸ Open ' + m.name));
      return;
    case 'shortened': add(h('div', { class: 'aitool' }, '✂ The conversation got long: its older part is now a summary.')); return;
    case 'usage': {
      const n = x => x.toLocaleString('en');
      add(h('div', { class: 'aiusage', 'data-help': 'ui:usage' }, `${m.steps} ${m.steps === 1 ? 'step' : 'steps'} · ${n(m.in)} tokens read, ${Math.round(100 * m.cached / m.in)} % of them cached · ${n(m.out)} written`));
      if (m.long) add(h('div', { class: 'aimsg info' }, `This conversation has become long: every further step reads about ${n(Math.round(m.size / 1000) * 1000)} tokens again. For something new, start a `,
        h('button', { onclick: () => send({ op: 'ai_reset' }) }, 'New chat'), '; the circuit stays.'));
      return;
    }
    case 'tool':
      ai.progress = null; aiShowProgress();
      if (m.name === 'point_at' && !m.error || m.name === 'offer_circuit' && !m.error) return; // (its button says it)
      add(h('div', { class: 'aitool' + (m.error ? ' bad' : '') }, (m.error ? '✗ ' : '✓ ') + m.summary + (m.error ? ': ' + m.error : '')));
      return;
  }
}

// ---------------------------------------------------------- tooltips
//
// Hover over anything for a short tip; hold Shift for the full
// explanation. The texts come from internal/nodes/help.md (sent with the
// node catalog). Elements say what they are with data-help:
//   "node"         the node itself (its type from the enclosing .node, or
//                  data-help-type)
//   "in:<name>"    an input,  "out:<name>" an output
//   "ui:<name>"    a control its widget draws (or, under
//                  data-help-type="app", a part of the header or panels)
// A plain title attribute still works: it becomes a short tip (the
// browser's own tooltip is switched off so there's only one).

const tip = h('div', { id: 'tip', hidden: '' });
document.body.append(tip);
const tipState = { el: null, timer: 0, shift: false, long: false, quiet: false, warm: 0 };
// A tip waits TIP_DELAY ms of resting on something (450 came too
// soon); while one is showing, or just was, the next comes at once, so
// moving along ports reads them one by one (as in macOS).
const TIP_DELAY = 1200, TIP_WARM = 600;

// helpOf returns { title, short, long, facts, extra } for an element.
function helpOf(el) {
  const key = el.dataset.help;
  const extra = el.dataset.tip || '';
  if (key) {
    const type = el.dataset.helpType || el.closest('[data-help-type]')?.dataset.helpType || el.closest('.node')?.dataset.type;
    const entry = type === 'app' ? null : catalog.find(c => c.name === type);
    const th = type === 'app' ? appHelp : entry?.help;
    if (key === 'node' && entry) return { title: entry.title, short: entry.doc, long: th?.long || '', extra };
    const colon = key.indexOf(':');
    const kind = key.slice(0, colon), name = key.slice(colon + 1);
    const e = th?.[kind]?.[name] || numbered(th?.[kind], name) || clusterPort(type, kind, name, el.closest('.node')?.dataset.id);
    if (e) return { title: kind === 'ui' ? '' : name, short: e.short, long: e.long || '', facts: portFacts(el, kind, name), extra: kind === 'ui' ? extra : '' };
  }
  return extra ? { short: extra } : null;
}

// clusterPort: a cluster's ports are named by whoever made it. Their tip
// says what they do inside: the port's own note first (if it has one),
// then where it leads (an input: every node and input it feeds; an
// output: what feeds it) and that inner port's explanation, looked up the
// same way (a group inside a group: its port's tip). Without any of that,
// the general text of the Cluster input/output node.
function clusterPort(type, kind, name, cid, depth = 0) {
  if (type !== 'cluster' || (kind !== 'in' && kind !== 'out')) return null;
  const io = catalog.find(c => c.name === (kind === 'in' ? 'cin' : 'cout'));
  const general = { short: kind === 'in' ? `Cluster input "${name}": passed to the nodes inside.` : `Cluster output "${name}": comes from the nodes inside.`, long: io?.help?.long || '' };
  const P = cid && graph.nodes.find(m => m.parent === cid && m.type === (kind === 'in' ? 'cin' : 'cout') && portNameOf(m) === name);
  if (!P || depth > 8) return general;
  const title = m => m.label || catalog.find(c => c.name === m.type)?.title || m.type;
  // The inner ends: [node, its port, 'in' | 'out'].
  const ends = kind === 'in'
    ? graph.wires.filter(w => w.from === P.id).map(w => [nodeById(w.to), w.in, 'in'])
    : graph.wires.filter(w => w.to === P.id).map(w => [nodeById(w.from), w.out, 'out']);
  const live = ends.filter(([m]) => m);
  const helpOfEnd = ([m, port, k]) => {
    if (m.type === 'cluster') return clusterPort('cluster', k, port, m.id, depth + 1);
    const th = catalog.find(c => c.name === m.type)?.help;
    return th?.[k]?.[port] || numbered(th?.[k], port);
  };
  const where = live.map(([m, port]) => `${title(m)} · ${port}`).join(', ');
  const inner = live.length ? helpOfEnd(live[0]) : null;
  if (!P.note && !live.length) return general;
  const short = [P.note?.split('\n')[0], where && (kind === 'in' ? '→ ' : '← ') + where + (inner?.short ? ': ' + inner.short : '')].filter(Boolean).join(' ');
  const long = [P.note?.split('\n').slice(1).join('\n').trim(), inner?.long].filter(Boolean).join('\n\n');
  return { short, long };
}

// numbered: the explanation of a numbered port ("7 L") written once with
// N ("N L", "Channel N, left"), the number put back in (graph.PortHelp).
function numbered(m, name) {
  // A port named by the user ("cue iron"): explained once as "cue *".
  const sp = name.indexOf(' ');
  const star = sp > 0 && m?.[name.slice(0, sp) + ' *'];
  if (star) { const put = t => (t || '').replaceAll('*', name.slice(sp + 1)); return { short: put(star.short), long: put(star.long) }; }
  const num = name.match(/[0-9]+/)?.[0];
  const e = num && m?.[name.replace(num, 'N')];
  if (!e) return null;
  const put = t => (t || '').replace(/(^|[^A-Za-z0-9_])N\b/g, '$1' + num);
  return { short: put(e.short), long: put(e.long) };
}

// portFacts: kind, range and current value of a port, for the full view.
function portFacts(el, kind, name) {
  if (kind !== 'in' && kind !== 'out') return '';
  const n = nodeById(el.closest('.node')?.dataset.id);
  const p = n?.[kind === 'in' ? 'inputs' : 'outputs'].find(q => q.name === name);
  if (!p) return '';
  const f = [p.kind === 'value' ? 'value' : (p.bits || 1) > 1 ? `bus of ${p.bits}` : 'pin'];
  const u = p.unit || '';
  if (p.kind === 'value' && !p.options?.length && p.max > p.min) f.push(`from ${eng(p.min, u)} to ${eng(p.max, u)}`);
  if (p.value !== undefined) f.push('now ' + (p.options?.length ? p.options[Math.round(p.value)] : eng(p.value, u)));
  const pins = [...n.inputs.filter(q => q.kind !== 'value'), ...n.outputs], v = lastViews.get(n.id)?.v?.v?.[pins.indexOf(p)];
  if (v !== undefined && p.kind !== 'value') f.push((p.bits || 1) > 1 ? '$' + hex(v, p.bits) : live(v, 'V'));
  return f.join(' · ');
}

function renderTip() {
  const el = tipState.el, hp = el && helpOf(el);
  if (!hp?.short) { tip.hidden = true; return; }
  const long = tipState.shift && (hp.long || hp.facts);
  tipState.long = !!long;
  const kids = [];
  if (long && hp.title) kids.push(h('div', { class: 'tt' }, hp.title));
  kids.push(h('div', { class: 'ts' }, ...aiFormat(hp.short)));
  if (long) {
    for (const para of hp.long.split(/\n\s*\n/).filter(Boolean)) {
      const lines = para.split('\n');
      if (lines.every(l => /^\s*- /.test(l))) {
        kids.push(h('ul', {}, ...lines.map(l => h('li', {}, ...aiFormat(l.replace(/^\s*- /, ''))))));
      } else {
        kids.push(h('p', {}, ...aiFormat(lines.join(' '))));
      }
    }
    if (hp.facts) kids.push(h('div', { class: 'tf' }, hp.facts));
  } else if (hp.long) {
    kids.push(h('div', { class: 'tf' }, '⇧ Shift: more'));
  }
  if (hp.extra && hp.extra !== hp.short) kids.push(h('div', { class: 'tf' }, hp.extra));
  tip.replaceChildren(...kids);
  tip.classList.toggle('long', !!long);
  tip.hidden = false;
  // Below the element if it fits, else above; always on screen.
  const r = el.getBoundingClientRect(), tw = tip.offsetWidth, th = tip.offsetHeight;
  let x = Math.min(Math.max(4, r.left), innerWidth - tw - 4);
  let y = r.bottom + 6;
  if (y + th > innerHeight - 4) y = Math.max(4, r.top - th - 6);
  tip.style.left = x + 'px';
  tip.style.top = y + 'px';
}

function hideTip() {
  clearTimeout(tipState.timer);
  if (!tip.hidden) tipState.warm = performance.now() + TIP_WARM;
  tip.hidden = true;
}

document.addEventListener('mouseover', e => {
  const el = e.target.closest?.('[data-help], [title], [data-tip]');
  if (el?.hasAttribute('title')) { // take over the browser's tooltip
    el.dataset.tip = el.getAttribute('title');
    el.removeAttribute('title');
  }
  if (el === tipState.el) return;
  hideTip();
  tipState.el = el;
  tipState.quiet = false;
  if (!el || e.buttons) return; // nothing to explain, or dragging
  tipState.timer = setTimeout(renderTip, tipState.shift ? 0 : performance.now() < tipState.warm ? 60 : TIP_DELAY);
});
document.addEventListener('mouseout', e => {
  if (tipState.el && !tipState.el.contains(e.relatedTarget)) { hideTip(); tipState.el = null; }
});
document.addEventListener('pointerdown', () => { hideTip(); tipState.warm = 0; tipState.quiet = true; }, true);
document.addEventListener('wheel', hideTip, { passive: true });
document.addEventListener('keydown', e => {
  if (e.key !== 'Shift' || tipState.shift) return;
  tipState.shift = true;
  if (tipState.el && !tipState.quiet) { clearTimeout(tipState.timer); renderTip(); }
});
document.addEventListener('keyup', e => {
  if (e.key !== 'Shift') return;
  tipState.shift = false;
  if (!tip.hidden) renderTip();
});
window.addEventListener('blur', () => { tipState.shift = false; hideTip(); });

function toast(msg) {
  const t = $('#toast');
  t.textContent = msg;
  t.hidden = false;
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => { t.hidden = true; }, 5000);
}

applyView();
// fitHeader shortens the header's texts, step by step, until all of it fits.
const header = $('header');
function fitHeader() {
  for (let i = 1; i <= 6; i++) header.classList.remove('tight' + i);
  for (let i = 1; i <= 6 && header.scrollWidth > header.clientWidth; i++) header.classList.add('tight' + i);
}
{ const seen = new ResizeObserver(fitHeader); for (const el of [header, ...header.children]) seen.observe(el); }
if (localStorage.getItem('deeptronics.legend') === '1') showLegend(true);

// The disclaimer: shown until it has been accepted once in this browser,
// then from the footer. (A new number when its text changes: asked again.)
const DISCLAIMER = '1';
{
  const box = $('#disclaimer'), accepted = () => localStorage.getItem('deeptronics.disclaimer') === DISCLAIMER;
  box.addEventListener('cancel', e => { if (!accepted()) e.preventDefault(); });
  box.addEventListener('keydown', e => { if (e.key === 'Escape' && !accepted()) e.preventDefault(); e.stopPropagation(); }); // (not the canvas' keys)
  $('#disclaimerOk').onclick = () => { localStorage.setItem('deeptronics.disclaimer', DISCLAIMER); box.close(); };
  $('#disclaimerBtn').onclick = e => { e.currentTarget.blur(); box.showModal(); };
  if (!accepted()) box.showModal();
}
connect();
