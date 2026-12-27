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
