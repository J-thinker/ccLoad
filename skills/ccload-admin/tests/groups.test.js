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
  const env = { HOME: __dirname, CCLOAD_BASE_URL: `http://127.0.0.1:${server.address().port}`, CCLOAD_ADMIN_API_KEY: 'mock' };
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

test('skill key takes precedence, append is insert-only and export never retries as admin', async t => {
  const fs = require('node:fs');
  const dir = fs.mkdtempSync(require('node:path').join(require('node:os').tmpdir(), 'ccload-'));
  t.after(() => fs.rmSync(dir, { recursive: true, force: true }));
  const requests = [];
  const server = createServer(async (req, res) => {
    let body = '';
    for await (const chunk of req) body += chunk;
    requests.push([req.headers['x-admin-api-key'], req.method, req.url, body]);
    if (req.url.endsWith('/export')) res.writeHead(403).end('{}');
    else res.end(JSON.stringify({ success: true, data: req.method === 'POST' ? { added: 2 } : [{ key_index: 0, mask: 'sk-***abc', api_key: 'hidden' }] }));
  });
  server.listen(0, '127.0.0.1');
  await once(server, 'listening');
  t.after(() => server.close());
  const env = { HOME: __dirname, CCLOAD_BASE_URL: `http://127.0.0.1:${server.address().port}`, CCLOAD_ADMIN_API_KEY: 'admin', CCLOAD_SKILL_API_KEY: 'skill' };
  const run = (...args) => promisify(execFile)(process.execPath, [require.resolve('../scripts/ccload-admin.js'), 'channels', ...args], { env, cwd: dir });
  fs.writeFileSync(`${dir}/keys.txt`, 'first\n\nsecond\r\n');
  await run('append-keys', '12', '--file', 'keys.txt');
  const { stdout } = await run('keys', '12');
  assert.deepEqual(JSON.parse(stdout), [{ key_index: 0, mask: 'sk-***abc' }]);
  await assert.rejects(run('export', '--file', 'out.csv'), /Skill API Keys cannot export/);
  assert.equal(fs.existsSync(`${dir}/out.csv`), false);
  assert.deepEqual(requests, [
    ['skill', 'POST', '/admin/channels/12/keys', '{"api_keys":["first","second"]}'],
    ['skill', 'GET', '/admin/channels/12/keys', ''],
    ['skill', 'GET', '/admin/channels/export', '']
  ]);
});
