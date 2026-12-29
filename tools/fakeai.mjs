// A stand-in for the OpenAI API (Responses) and Claude's (Messages, streamed), for the UI test: no key, no
// cost. node tools/fakeai.mjs 8798, then start Deeptronics with
// OPENAI_API_KEY=test and the base URL variable set to it (see README).
// Every request gets an LED with its resistor and battery through "build";
// once the tool has answered, a text that quotes the answer.
import { createServer } from 'node:http';
const port = +(process.argv[2] || 8798);
let n = 0;
// Claude: thinks for 4 s; then is cut off in the middle of a call if the question ends in "long", else answers.
const sleep = ms => new Promise(r => setTimeout(r, ms));
async function claude(req, res, body) {
  res.setHeader('Content-Type', 'text/event-stream');
  const ev = o => res.write(`event: ${o.type}\ndata: ${JSON.stringify(o)}\n\n`);
  const said = JSON.parse(body).messages.at(-1).content.at(-1).text || '';
  ev({ type: 'message_start', message: { content: [], usage: { input_tokens: 1000, cache_read_input_tokens: 30000, output_tokens: 1 } } });
  ev({ type: 'content_block_start', index: 0, content_block: { type: 'thinking', thinking: '', signature: '' } });
  await sleep(4000);
  ev({ type: 'content_block_delta', index: 0, delta: { type: 'signature_delta', signature: 'sig' } });
  ev({ type: 'content_block_stop', index: 0 });
  const long = /long$/.test(said);
  ev({ type: 'content_block_start', index: 1, content_block: long ? { type: 'tool_use', id: 'toolu_1', name: 'build', input: {} } : { type: 'text', text: '' } });
  for (let i = 0; i < 4; i++) {
    ev({ type: 'content_block_delta', index: 1, delta: long ? { type: 'input_json_delta', partial_json: i ? 'x'.repeat(400) : '{"parts":[{"name":"' } : { type: 'text_delta', text: 'Yes. ' } });
    await sleep(600);
  }
  if (!long) ev({ type: 'content_block_stop', index: 1 });
  ev({ type: 'message_delta', delta: { stop_reason: long ? 'max_tokens' : 'end_turn' }, usage: { output_tokens: 200 } });
  ev({ type: 'message_stop' });
  res.end();
}
createServer((req, res) => {
  let body = '';
  req.on('data', d => { body += d; });
  req.on('end', () => {
    res.setHeader('Content-Type', 'application/json');
    if (/wrong/.test(req.headers.authorization)) { res.statusCode = 401; res.end('{"error":{"message":"Incorrect API key"}}'); return; }
    if (req.url.startsWith('/v1/messages')) { claude(req, res, body); return; }
    if (req.url.startsWith('/v1/models') && req.headers['x-api-key']) { res.end(JSON.stringify({ data: ['claude-opus-5-6', 'claude-opus-5-5', 'claude-sonnet-5-6', 'claude-haiku-5-5'].map(id => ({ id })) })); return; }
    if (req.url.startsWith('/v1/models')) { res.end(JSON.stringify({ data: [{ id: 'gpt-fake', created: 1 }] })); return; }
    const input = JSON.parse(body).input, last = input[input.length - 1];
    // "point at n5": points there. "offer x": a button for that circuit. "echo": what the program told about the place.
    const said = typeof last.content === 'string' ? last.content : (last.content || []).map(c => c.text || '').join('');
    const [, verb, arg] = said.match(/(point at|offer|echo) ?(\w*)$/) || [];
    const call = (name, args) => [{ type: 'function_call', id: 'fc_' + (++n), call_id: 'call_' + n, name, arguments: JSON.stringify(args) }];
    const output = verb === 'point at' ? call('point_at', { nodes: [arg] }) : verb === 'offer' ? call('offer_circuit', { name: arg })
      : verb === 'echo' ? [{ type: 'message', role: 'assistant', content: [{ type: 'output_text', text: said }] }] : last.type === 'function_call_output'
      ? [{ type: 'message', role: 'assistant', content: [{ type: 'output_text', text: 'Built it: ' + last.output.slice(0, 80) }] }]
      : [{ type: 'reasoning', id: 'rs_' + (++n), summary: [] }, { type: 'function_call', id: 'fc_' + (++n), call_id: 'call_' + n, name: 'build', arguments: JSON.stringify({
        parts: [{ name: 'bat', type: 'battery', values: { volts: 5 } }, { name: 'r', type: 'resistor', values: { ohms: 330 }, note: 'Limits the current.' }, { name: 'led', type: 'led' }, { name: 'g', type: 'ground' }],
        wires: [['bat.+', 'r.a'], ['r.b', 'led.a'], ['led.k', 'bat.-'], ['bat.-', 'g.0V']] }) }];
    res.end(JSON.stringify({ output, usage: { input_tokens: 9000, input_tokens_details: { cached_tokens: 8000 }, output_tokens: 100 } }));
  });
}).listen(port, () => console.log('fake AI on', port));
