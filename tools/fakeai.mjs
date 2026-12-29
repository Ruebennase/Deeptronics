// A stand-in for the OpenAI API (Responses), for the UI test: no key, no
// cost. node tools/fakeai.mjs 8798, then start Deeptronics with
// OPENAI_API_KEY=test and the base URL variable set to it (see README).
// Every request gets an LED with its resistor and battery through "build";
// once the tool has answered, a text that quotes the answer.
import { createServer } from 'node:http';
const port = +(process.argv[2] || 8798);
let n = 0;
createServer((req, res) => {
  let body = '';
  req.on('data', d => { body += d; });
  req.on('end', () => {
    res.setHeader('Content-Type', 'application/json');
    if (/wrong/.test(req.headers.authorization)) { res.statusCode = 401; res.end('{"error":{"message":"Incorrect API key"}}'); return; }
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
    res.end(JSON.stringify({ output }));
  });
}).listen(port, () => console.log('fake AI on', port));
