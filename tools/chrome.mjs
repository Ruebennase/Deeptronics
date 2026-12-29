// Drives the UI in headless Chrome through the DevTools protocol (no
// packages needed, just Node and Google Chrome). Chrome runs with a
// temporary profile; your own is untouched.
import { spawn, execSync } from 'node:child_process';
import { mkdtempSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';

// (CDP_PORT: another port, to run two scripts side by side)
const PORT = process.env.CDP_PORT || 9333;
// A Chrome left over from an earlier run (or a probe) on the debugging
// port would be driven instead of ours, with its old page: refuse.
try { await fetch(`http://127.0.0.1:${PORT}/json`); console.log(`FAIL: port ${PORT} is taken (a headless Chrome left over?): close it first`); process.exit(1); } catch {}
const profile = mkdtempSync(join(tmpdir(), 'deeptronics-chrome-'));
const chrome = spawn('/Applications/Google Chrome.app/Contents/MacOS/Google Chrome', [
  '--headless=new', `--remote-debugging-port=${PORT}`, `--user-data-dir=${profile}`,
  '--window-size=1500,900', '--no-first-run', '--no-default-browser-check', 'about:blank',
], { stdio: 'ignore' });
// The profile (~170 MB) goes when the run ends, however it ends: Chrome
// is killed first so it writes nothing more into it.
process.on('exit', () => { try { chrome.kill('SIGKILL'); } catch {} try { rmSync(profile, { recursive: true, force: true }); } catch {} });
for (const sig of ['SIGINT', 'SIGTERM', 'SIGHUP']) process.on(sig, () => process.exit(130));

export const sleep = ms => new Promise(r => setTimeout(r, ms));
let target;
for (let i = 0; i < 50 && !target; i++) {
  await sleep(200);
  try { target = (await (await fetch(`http://127.0.0.1:${PORT}/json`)).json()).find(t => t.type === 'page'); } catch {}
}
if (!target) { console.log('FAIL: chrome did not start'); chrome.kill(); process.exit(1); }

const ws = new WebSocket(target.webSocketDebuggerUrl);
await new Promise(r => ws.onopen = r);
let id = 0; const pending = new Map(); export const errors = [];
ws.onmessage = e => {
  const m = JSON.parse(e.data);
  if (m.id && pending.has(m.id)) { pending.get(m.id)(m); pending.delete(m.id); }
  if (m.method === 'Runtime.exceptionThrown') errors.push(m.params.exceptionDetails.exception?.description || m.params.exceptionDetails.text);
  if (m.method === 'Runtime.consoleAPICalled' && m.params.type === 'error') errors.push(m.params.args.map(a => a.value).join(' '));
};
export const cdp = (method, params = {}) => new Promise(r => { const i = ++id; pending.set(i, r); ws.send(JSON.stringify({ id: i, method, params })); });
export const ev = async expr => {
  const r = await cdp('Runtime.evaluate', { expression: expr, returnByValue: true, awaitPromise: true });
  if (r.result.exceptionDetails) throw new Error(expr + ': ' + r.result.exceptionDetails.exception?.description);
  return r.result.result.value;
};
export const waitFor = async (expr, what, ms = 3000) => {
  const end = Date.now() + ms;
  while (Date.now() < end) { if (await ev(expr)) return; await sleep(50); }
  throw new Error('timeout: ' + what);
};
export const mouse = (type, x, y, extra = {}) => cdp('Input.dispatchMouseEvent', { type, x, y, button: extra.buttons === 0 ? 'none' : 'left', buttons: type === 'mouseReleased' ? 0 : 1, clickCount: 1, ...extra });
// settled: no layout pending or moving (every structural change is laid
// out within 150 ms and glides into place: read positions after that).
const SETTLED = `!layingOut && !anim && !arrangeTimer && !fadeIn && !dirtyFrames.size && !loadPending && !arrangeQueue.length`;
export const settled = (ms = 5000) => waitFor(SETTLED, 'the layout settled', ms);
// center: the middle of an element on screen. The layout puts nodes
// where it likes and the camera stays put, so one may lie off the
// canvas: then the view pans to centre all the nodes (zoom unchanged).
export const center = async sel => (await settled(), ev(`(() => {
  const el = document.querySelector(${JSON.stringify(sel)}), c = canvas.getBoundingClientRect(), m = 30;
  if (!el) throw new Error('no ' + ${JSON.stringify(sel)} + ' among ' + JSON.stringify(graph.nodes.map(n => [n.id, n.type, n.parent, !!nodeEl(n.id), [...(nodeEl(n.id)?.querySelectorAll('.port') || [])].map(e => e.dataset.port).join(' ')])));
  let r = el.getBoundingClientRect();
  if (canvas.contains(el) && nodesEl.children.length && (r.left < c.left + m || r.right > c.right - m || r.top < c.top + m || r.bottom > c.bottom - m)) {
    const all = [...nodesEl.querySelectorAll(':scope > .node')].map(e => e.getBoundingClientRect());
    const x0 = Math.min(...all.map(q => q.left)), x1 = Math.max(...all.map(q => q.right)), y0 = Math.min(...all.map(q => q.top)), y1 = Math.max(...all.map(q => q.bottom));
    view.x += (c.left + c.right) / 2 - (x0 + x1) / 2; view.y += (c.top + c.bottom) / 2 - (y0 + y1) / 2;
    applyView();
    r = el.getBoundingClientRect();
  }
  return {x: r.left + r.width/2, y: r.top + r.height/2};
})()`));
// look: pan (zoom unchanged) so the element is in the middle of the
// canvas, once the layout has settled; widgets get live views only on
// screen, and the layout may have put the node anywhere.
export const look = async sel => {
  await settled();
  await ev(`(() => { const el = document.querySelector(${JSON.stringify(sel)}), c = canvas.getBoundingClientRect(), r = el.getBoundingClientRect();
    view.x += (c.left + c.width / 2) - (r.left + r.width / 2); view.y += (c.top + c.height / 2) - (r.top + r.height / 2); applyView(); })()`);
  await sleep(250); // the watch set follows, views arrive
};
export const drag = async (a, b) => {
  await mouse('mouseMoved', a.x, a.y, { buttons: 0 });
  await mouse('mousePressed', a.x, a.y);
  for (let i = 1; i <= 8; i++) await mouse('mouseMoved', a.x + (b.x - a.x) * i / 8, a.y + (b.y - a.y) * i / 8);
  await mouse('mouseReleased', b.x, b.y);
};
export const key = async (k, code) => {
  await cdp('Input.dispatchKeyEvent', { type: 'keyDown', key: k, code, windowsVirtualKeyCode: code === 'Enter' ? 13 : code === 'Delete' ? 46 : 0 });
  await cdp('Input.dispatchKeyEvent', { type: 'keyUp', key: k, code });
};
// open loads the page and waits until the circuit is drawn.
export const open = async url => {
  await cdp('Runtime.enable'); await cdp('Page.enable');
  // (the disclaimer is accepted; its own test asks for it: ?ask)
  if (!url.includes('?ask')) await cdp('Page.addScriptToEvaluateOnNewDocument', { source: `localStorage.setItem('deeptronics.disclaimer', '1')` });
  await cdp('Page.navigate', { url });
  try { await waitFor(`typeof send === 'function' && ws?.readyState === 1 && !!structKeys`, 'the page ready', 20000); }
  catch (err) { for (const e of errors) console.log('ERROR', e); throw err; }
  await settled();
};
export const shot = async file => { const r = await cdp('Page.captureScreenshot', { format: 'png' }); writeFileSync(file, Buffer.from(r.result.data, 'base64')); };

