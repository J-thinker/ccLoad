'use strict';

const assert = require('node:assert/strict');
const { execFile } = require('node:child_process');
const { once } = require('node:events');
const { createServer } = require('node:http');
const { test } = require('node:test');
const { promisify } = require('node:util');

test('groups create, update and delete send only the requested fields', async t => {
  const requests = [];
  const server = createServer(async (req, res) => {
    let body = '';
    for await (const chunk of req) body += chunk;
    requests.push([req.method, req.url, body ? JSON.parse(body) : undefined]);
    res.end(JSON.stringify({ success: true, data: { id: 3 } }));
  });
  server.listen(0, '127.0.0.1');
  await once(server, 'listening');
  t.after(() => server.close());
  const env = { ...process.env, CCLOAD_BASE_URL: `http://127.0.0.1:${server.address().port}`, CCLOAD_ADMIN_API_KEY: 'mock' };
  const run = (...args) => promisify(execFile)(process.execPath, [require.resolve('../scripts/ccload-admin.js'), 'groups', ...args], { env });

  await run('create', '--name', '备用', '--color', '#3b82f6');
  await run('update', '3', '--name', '主力');
  await run('update', '3', '--color', '#22c55e');
  const { stdout } = await run('delete', '3');
  assert.deepEqual(JSON.parse(stdout), { id: 3 });
  await assert.rejects(run('create'), /Missing --name/);
  await assert.rejects(run('update', '3'), /Expected --name or --color/);
  await assert.rejects(run('delete', '0'), /Expected integer/);
  assert.deepEqual(requests, [
    ['POST', '/admin/channel-groups', { name: '备用', color: '#3b82f6' }],
    ['PUT', '/admin/channel-groups/3', { name: '主力' }],
    ['PUT', '/admin/channel-groups/3', { color: '#22c55e' }],
    ['DELETE', '/admin/channel-groups/3', undefined]
  ]);
});
