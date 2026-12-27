'use strict';

const assert = require('node:assert/strict');
const { execFile } = require('node:child_process');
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
  return promisify(execFile)(process.execPath, [require.resolve('../scripts/ccload-admin.js'), ...args], { env });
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
  for (const [key, status] of [['ccskill_bad', 401], ['ccskill_busy', 503]]) {
    await assert.rejects(run({ ...env, CCLOAD_SKILL_API_KEY: key }, 'whoami'), err => {
      assert.equal(err.code, 1);
      assert.equal(err.stderr, '');
      assert.deepEqual(JSON.parse(err.stdout), { connected: true, identity: null, key_valid: status === 401 ? false : null, error: `HTTP ${status}` });
      return true;
    });
  }
});

test('whoami does not mark an unverified key invalid on connection failure', async () => {
  const env = { CCLOAD_BASE_URL: 'http://127.0.0.1:0', CCLOAD_SKILL_API_KEY: 'ccskill_unverified' };
  await assert.rejects(run(env, 'whoami'), err => {
    const result = JSON.parse(err.stdout);
    assert.equal(result.connected, false);
    assert.equal(result.key_valid, null);
    assert.equal(result.identity, null);
    assert.doesNotMatch(err.stdout + err.stderr, /ccskill_unverified/);
    return true;
  });
});
