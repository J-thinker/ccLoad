'use strict';

const assert = require('node:assert/strict');
const { execFile } = require('node:child_process');
const fs = require('node:fs');
const os = require('node:os');
const path = require('node:path');
const { once } = require('node:events');
const { createServer } = require('node:http');
const { test } = require('node:test');
const { promisify } = require('node:util');

/**
 * @brief 使用隔离的环境执行顶层命令，不继承真实凭据。
 * @param env 测试配置
 * @param args 命令和选项
 * @return 子进程输出；非零退出时拒绝
 */
function run(env, ...args) {
  return promisify(execFile)(process.execPath, [require.resolve('../scripts/ccload-admin.js'), ...args], { env: { HOME: __dirname, ...env } });
}

test('help is scoped and needs neither credentials nor required arguments', async () => {
  const { stdout } = await run({}, 'channels', 'create', '--help');
  assert.match(stdout, /channels create --file VALUE/);
  assert.doesNotMatch(stdout, /channels list|groups/);
  const groups = await run({}, 'groups', '--help');
  assert.match(groups.stdout, /groups update ID/);
  assert.doesNotMatch(groups.stdout, /channels/);
  assert.match((await run({}, 'whoami', '--help')).stdout, /whoami/);
  await assert.rejects(run({}, 'channels', 'typo', '--help'), /Unknown command/);
});

test('whoami checks the selected key and never prints reflected credentials', async t => {
  const server = createServer((req, res) => {
    assert.equal(req.url, '/admin/channel-groups');
    const key = req.headers['x-admin-api-key'];
    res.statusCode = key.endsWith('bad') ? 401 : key.endsWith('busy') ? 503 : 200;
    res.end(JSON.stringify({ success: res.statusCode === 200, error: key, data: [key] }));
  });
  server.listen(0, '127.0.0.1');
  await once(server, 'listening');
  t.after(() => server.close());
  const env = { CCLOAD_BASE_URL: `http://127.0.0.1:${server.address().port}`, CCLOAD_ADMIN_API_KEY: 'ccadmin_test' };
  for (const identity of ['admin', 'skill']) {
    if (identity === 'skill') env.CCLOAD_SKILL_API_KEY = 'ccskill_test';
    const { stdout, stderr } = await run(env, 'whoami');
    assert.deepEqual(JSON.parse(stdout), { connected: true, identity, key_valid: true });
    assert.equal(stderr, '');
  }
  for (const [key, status, code] of [['ccskill_bad', 401, 'invalid_api_key'], ['ccskill_busy', 503, 'http_error']]) {
    await assert.rejects(run({ ...env, CCLOAD_SKILL_API_KEY: key }, 'whoami'), err => {
      assert.equal(err.code, 1);
      assert.equal(err.stderr, '');
      assert.deepEqual(JSON.parse(err.stdout), { connected: true, identity: null, key_valid: status === 401 ? false : null,
        error_code: code, http_status: status, error: `HTTP ${status}` });
      return true;
    });
  }
});

test('whoami distinguishes missing configuration from a refused connection', async t => {
  const { HOME } = configHome(t);
  const server = createServer();
  server.listen(0, '127.0.0.1');
  await once(server, 'listening');
  const CCLOAD_BASE_URL = `http://127.0.0.1:${server.address().port}`;
  server.close();
  await once(server, 'close');
  const CCLOAD_SKILL_API_KEY = 'ccskill_unverified';
  for (const [env, code] of [
    [{ CCLOAD_SKILL_API_KEY }, 'missing_base_url'],
    [{}, 'missing_base_url'],
    [{ CCLOAD_BASE_URL }, 'missing_api_key'],
    [{ CCLOAD_BASE_URL, CCLOAD_SKILL_API_KEY }, 'network_error']
  ]) {
    await assert.rejects(run({ HOME, ...env }, 'whoami'), err => {
      assert.equal(err.code, 1);
      assert.equal(err.stderr, '');
      assert.doesNotMatch(err.stdout, /ccskill_unverified/);
      const { error, ...result } = JSON.parse(err.stdout);
      assert.ok(error);
      assert.deepEqual(result, { connected: false, identity: null, key_valid: null, error_code: code });
      return true;
    });
  }
});

/**
 * @brief 为配置测试创建独立的用户目录。
 * @param t 测试结束时清理目录
 * @return 子进程 HOME 和配置文件路径
 */
function configHome(t) {
  const HOME = fs.mkdtempSync(path.join(os.tmpdir(), 'ccload-admin-'));
  t.after(() => fs.rmSync(HOME, { recursive: true, force: true }));
  const file = path.join(HOME, '.config', 'ccload-admin', 'config.json');
  fs.mkdirSync(path.dirname(file), { recursive: true });
  return { HOME, file };
}

test('config selects URL and key independently, preferring file then skill within each source', async t => {
  const { HOME, file } = configHome(t);
  const keys = [];
  const server = createServer((req, res) => {
    keys.push(req.headers['x-admin-api-key']);
    res.end(JSON.stringify({ success: true, data: [] }));
  });
  server.listen(0, '127.0.0.1');
  await once(server, 'listening');
  t.after(() => server.close());
  const base_url = `http://127.0.0.1:${server.address().port}`;
  const env = { HOME, CCLOAD_BASE_URL: 'http://127.0.0.1:0', CCLOAD_SKILL_API_KEY: 'ccskill_env' };
  const admin_api_key = 'ccadmin_file';
  const skill_api_key = 'ccskill_file';
  for (const [config, variables, identity] of [
    [{ skill_api_key }, { HOME, CCLOAD_BASE_URL: base_url }, 'skill'],
    [{ base_url, admin_api_key }, { HOME }, 'admin'],
    [{ base_url, admin_api_key }, env, 'admin'],
    [{ base_url, admin_api_key, skill_api_key }, env, 'skill'],
    [{ base_url }, env, 'skill']
  ]) {
    fs.writeFileSync(file, JSON.stringify(config), { mode: 0o600 });
    const { stdout, stderr } = await run(variables, 'whoami');
    assert.deepEqual(JSON.parse(stdout), { connected: true, identity, key_valid: true });
    assert.equal(stderr, '');
  }
  assert.deepEqual(keys, [skill_api_key, admin_api_key, admin_api_key, skill_api_key, 'ccskill_env']);
});

test('unsafe or malformed config fails without disclosing contents or using environment credentials', async t => {
  const { HOME, file } = configHome(t);
  const env = { HOME, CCLOAD_ADMIN_API_KEY: 'ccadmin_env', CCLOAD_BASE_URL: 'http://127.0.0.1:0' };
  for (const [text, mode, error] of [
    ['{"skill_api_key":"ccskill_private"}', 0o644, /mode 600/],
    ['{"skill_api_key":ccskill_private}', 0o600, /Invalid .*config.json/],
    ['{"skill_api_key":["ccskill_private"]}', 0o600, /Invalid .*config.json/]
  ]) {
    fs.writeFileSync(file, text);
    fs.chmodSync(file, mode);
    await assert.rejects(run(env, 'whoami'), err => {
      assert.match(err.stderr, error);
      assert.doesNotMatch(err.stdout + err.stderr, /ccskill_private|ccadmin_env/);
      return true;
    });
  }
  assert.match((await run(env, '--help')).stdout, /whoami/);
});

test('--last freezes absolute seconds, validates every page and never exposes raw responses', async t => {
  const home = fs.mkdtempSync(path.join(os.tmpdir(), 'additions-'));
  t.after(() => fs.rmSync(home, { recursive: true, force: true }));
  const clock = path.join(home, 'clock.cjs');
  fs.writeFileSync(clock, 'Date.now = () => 172800999;');
  const secret = 'sk-private-secret';
  const requests = [];
  let mode;
  const server = createServer((req, res) => {
    const url = new URL(req.url, 'http://localhost');
    requests.push(url);
    const q = url.searchParams;
    const offset = Number(q.get('offset'));
    const limit = Number(q.get('limit'));
    const total = 51;
    const data = { kind: q.get('kind'), created_from: Number(q.get('created_from')), created_to: Number(q.get('created_to')),
      limit, offset, total, ...(q.has('channel_id') ? { channel_id: 12, auth_type: 'api_key' } : { all: true }),
      items: Array.from({ length: Math.max(0, Math.min(limit, total - offset)) }, (_, i) => ({ channel_id: 12,
        channel_name: 'example', key_index: offset + i, mask: 'abc***def', disabled: false, auto_disabled: false,
        created_at: offset ? 169200 : 172800, api_key: secret })) };
    if (mode === 'channels') {
      delete data.all;
      data.total = 1;
      data.items = [{ id: 1, name: 'example', group_id: 0, auth_type: 'api_key', enabled: false, created_at: 172800, models: [secret] }];
    }
    if (mode === 'missing') {
      res.statusCode = 404;
      return res.end(JSON.stringify({ error: secret, data: { code: 'channel_not_found' } }));
    }
    if (typeof mode === 'number') {
      res.statusCode = mode;
      return res.end(JSON.stringify({ error: secret }));
    }
    if (mode === 'html') return res.end(`<html>${secret}</html>`);
    if (mode === 'wrong') data.items[0].channel_id++;
    if (mode === 'target') delete data.all;
    if (mode === 'range') data.created_to++;
    if (mode === 'future') data.items[0].created_at++;
    if (mode === 'duplicate' && offset) data.items[0].key_index = 0;
    if (mode === 'changed' && offset) data.total++;
    if (mode === 'empty' && offset) data.items = [];
    res.end(JSON.stringify({ success: true, data: mode === 'old' ? [{ api_key: secret }] : mode === 'array' ? [] : data }));
  });
  server.listen(0, '127.0.0.1');
  await once(server, 'listening');
  t.after(() => server.close());
  const env = { HOME: home, NODE_OPTIONS: `--require=${clock}`, CCLOAD_ADMIN_API_KEY: 'ccadmin_test', CCLOAD_BASE_URL: `http://127.0.0.1:${server.address().port}` };
  const keys = (...args) => run(env, 'channels', 'keys', ...args);
  for (const value of ['0h', '-1h', '1.5h', '1', '1h2m', '', '3d', '99999999999999999h']) {
    await assert.rejects(keys('12', '--last', value));
  }
  for (const args of [['--all'], ['--last', '1h'], ['12', '--all', '--last', '1h'], ['12', '--last', '1h', '--limit', '201'], ['12', '--last', '1h', '--last', '1m']]) await assert.rejects(keys(...args));
  for (const args of [['--search', 'x'], ['--status', 'cooldown']]) await assert.rejects(run(env, 'channels', 'list', '--last', '1h', ...args));
  assert.equal(requests.length, 0);
  const { stdout } = await keys('--all', '--last', '1h');
  assert.ok(!stdout.includes(secret));
  assert.equal(JSON.parse(stdout).returned, 51);
  assert.deepEqual(requests.map(u => u.searchParams.get('offset')), ['0', '50']);
  for (const u of requests) {
    assert.equal(u.searchParams.get('created_from'), '169200');
    assert.equal(u.searchParams.get('created_to'), '172800');
    assert.equal(u.searchParams.has('last'), false);
  }
  const page = JSON.parse((await keys('12', '--last', '1d', '--limit', '2')).stdout);
  assert.equal(page.from, 86400);
  assert.equal(page.returned, 2);
  assert.equal(page.has_more, true);
  assert.equal(requests.length, 3);
  for (mode of ['html', 'old', 'array', 'wrong', 'target', 'range', 'future', 'duplicate', 'changed', 'empty', 401, 403, 404, 405, 503]) {
    const before = requests.length;
    await assert.rejects(keys(mode === 'wrong' ? '12' : '--all', '--last', '1h'), err => err.code === 1 && !err.stdout && !err.stderr.includes(secret));
    assert.equal(requests.length - before, ['duplicate', 'changed', 'empty'].includes(mode) ? 2 : 1);
  }
  mode = 'channels';
  const result = await run(env, 'channels', 'list', '--last', '30m', '--group-id', '0', '--status', 'disabled', '--model', 'm');
  assert.ok(!result.stdout.includes(secret));
  assert.equal(JSON.parse(result.stdout).channels[0].id, 1);
  assert.equal(requests.at(-1).searchParams.get('group_id'), '0');
  assert.equal(requests.at(-1).searchParams.get('created_from'), '171000');
  mode = 'missing';
  await assert.rejects(keys('12', '--last', '1h'), /HTTP 404: channel not found/);
  assert.ok(requests.every(u => u.pathname === '/admin/channel-additions'));
  await new Promise(resolve => server.close(resolve));
  await assert.rejects(keys('12', '--last', '1h'), /Network error/);
});

test('add fails closed on missing support, unsafe input and reflected credentials', async t => {
  const home = fs.mkdtempSync(path.join(os.tmpdir(), 'channel-add-'));
  t.after(() => fs.rmSync(home, { recursive: true, force: true }));
  const file = path.join(home, 'channels.txt');
  const secret = 'private-key-value';
  const calls = [];
  let mode = 'old';
  const server = createServer(async (req, res) => {
    let raw = '';
    for await (const chunk of req) raw += chunk;
    calls.push(req.url);
    assert.equal(req.method, 'POST');
    if (req.url === '/admin/channel-match') {
      assert.deepEqual(JSON.parse(raw), { urls: ['https://a.test/Tenant'], api_keys: [secret] });
      const data = { url_count: 1, key_count: 1, suggested_names: ['a.test'], matches: [] };
      if (mode === 'old') res.statusCode = 403;
      if (mode === 'wrong') data.matches.push({ id: 1, priority: 0, url_indexes: [1], key_indexes: [] });
      if (mode === 'tie') data.matches = [5, 2].map(id => ({ id, priority: -2, url_indexes: [0], key_indexes: [], api_key: secret }));
      return res.end(JSON.stringify({ success: res.statusCode === 200, error: secret, data }));
    }
    assert.equal(req.url, '/admin/channels');
    res.statusCode = 400;
    res.end(JSON.stringify({ error: secret, data: { code: 'invalid_models' } }));
  });
  server.listen(0, '127.0.0.1');
  await once(server, 'listening');
  t.after(() => server.close());
  const env = { HOME: home, CCLOAD_BASE_URL: `http://127.0.0.1:${server.address().port}`, CCLOAD_SKILL_API_KEY: 'ccskill_test' };
  const add = (...args) => run(env, 'channels', 'add', '--file', file, ...args);
  for (const line of [`https://a.test?key=${secret}`, `https://${secret}@a.test`, 'https://a.test/../b', 'https://a.test/v1/chat/completions', 'sk-***123']) {
    fs.writeFileSync(file, `https://a.test\n${line}\n`, { mode: 0o600 });
    await assert.rejects(add(), err => !err.stderr.includes(secret) && /Line 2/.test(err.stderr));
  }
  assert.equal(calls.length, 0);
  fs.writeFileSync(file, `https://A.test:443/Tenant/v1/\r\n${secret}\r\n模型：m1，m2`);
  for (mode of ['old', 'wrong']) await assert.rejects(add(), err => !err.stdout && !err.stderr.includes(secret));
  assert.deepEqual(calls, ['/admin/channel-match', '/admin/channel-match']);
  mode = 'tie';
  const { stdout } = await add('--dry-run');
  assert.equal(JSON.parse(stdout).results[0].channel_id, 2);
  assert.ok(!stdout.includes(secret));
  mode = 'create';
  await assert.rejects(add(), err => !err.stdout.includes(secret) && /invalid|valid/.test(JSON.parse(err.stdout).results[0].error));
  fs.writeFileSync(file, JSON.stringify({ api_key: secret, models: [] }));
  await assert.rejects(run(env, 'channels', 'create', '--file', file), /models required/);
  assert.equal(calls.length, 5);
});
