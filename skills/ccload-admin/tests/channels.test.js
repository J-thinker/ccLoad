'use strict';

const assert = require('node:assert/strict');
const { execFile } = require('node:child_process');
const { once } = require('node:events');
const { createServer } = require('node:http');
const { test } = require('node:test');
const { promisify } = require('node:util');

/**
 * @brief 通过实际命令行访问本地模拟接口，不继承外部管理凭据。
 * @param t 测试上下文，结束时关闭监听
 * @param respond 按请求 URL 构造数据
 * @param count 模拟接口返回的日志总数，省略时不返回该字段
 * @return 使用指定密钥执行渠道命令并解析 JSON 的函数
 */
async function cli(t, respond, count) {
  const server = createServer((req, res) => {
    const data = respond(new URL(req.url, 'http://localhost'));
    res.end(JSON.stringify({ success: true, data, count }));
  });
  server.listen(0, '127.0.0.1');
  await once(server, 'listening');
  t.after(() => server.close());
  return async (key, ...args) => {
    const env = { HOME: __dirname, CCLOAD_BASE_URL: `http://127.0.0.1:${server.address().port}`, CCLOAD_SKILL_API_KEY: key };
    const { stdout } = await promisify(execFile)(process.execPath, [require.resolve('../scripts/ccload-admin.js'), 'channels', ...args], { env });
    return JSON.parse(stdout);
  };
}

test('keys uses the selected credential prefix, not the variable name', async t => {
  const run = await cli(t, () => [{ api_key: 'sk-private-123', mask: 'server' }, { api_key: 'short', mask: '****' }]);
  assert.deepEqual(await run('ccadmin_test', 'keys', '1'), [{ mask: 'sk-***123' }, { mask: '****' }]);
  assert.deepEqual(await run('ccskill_test', 'keys', '1'), [{ mask: 'server' }, { mask: '****' }]);
});

test('stats folds per channel after summing, without summing peaks or repeating last requests', async t => {
  const run = await cli(t, url => {
    assert.equal(url.searchParams.has('top'), false);
    const stats = Array.from({ length: 12 }, (_, i) => ({ channel_id: 1, model: `m${i}`, success: i, error: 1,
      total: i + 1, total_input_tokens: 2, effective_cost: 0.5, channel_peak_rpm: 30, last_request_id: 42 }));
    stats.push({ channel_id: 2, model: 'other', success: 0, error: 1, total: 1 });
    return { stats: stats.filter(r => !url.searchParams.has('model') || url.searchParams.get('model') === r.model) };
  });
  const stats = (...args) => run('ccskill_test', 'stats', ...args);
  const { channels: [a, b] } = await stats();
  assert.equal(a.models.length, 10);
  assert.equal(a.hidden_models, 2);
  assert.equal(a.models[0].model, 'm11');
  assert.equal(a.total, 78);
  assert.equal(a.success_rate, 66 / 78);
  assert.equal(a.total_input_tokens, 24);
  assert.equal(a.effective_cost, 6);
  assert.equal(a.channel_peak_rpm, 30);
  assert.equal(a.last_request_id, 42);
  assert.equal(a.models[0].last_request_id, undefined);
  assert.equal(b.models.length, 1);
  assert.equal((await stats('--top', '2')).channels[0].models.length, 2);
  assert.equal((await stats('--top', 'all')).channels[0].models.length, 12);
  assert.equal((await stats('--model', 'm0')).channels[0].total, 1);
  await assert.rejects(stats('--top', '0'), /Expected integer/);
});

test('errors reports total and returned log counts before filtering out 2xx', async t => {
  const run = await cli(t, () => [{ status_code: 200 }, { status_code: 429 }], 7);
  assert.deepEqual(await run('ccskill_test', 'errors', '--limit', '2'), {
    total: 7, returned: 2, errors: [{ status_code: 429 }],
  });
});

test('list and health count disabled keys separately; zero filters and restore counts survive', async t => {
  const run = await cli(t, url => {
    if (url.pathname.endsWith('/keys-restore-auto')) return { ok: true, restored: 0 };
    if (url.pathname.endsWith('/logs')) return [{ status_code: Number(url.searchParams.get('status_code') ?? 429) }];
    return [{ id: 1, key_count: 1, key_cooldowns: [{ cooldown_until: 123 }, { disabled: true }] }];
  });
  for (const action of ['list', 'health']) {
    const [channel] = (await run('ccskill_test', action)).channels;
    assert.equal(channel.total_key_count, 2);
    assert.equal(channel.enabled_key_count, 1);
    assert.equal(channel.key_issues.length, 2);
  }
  assert.equal((await run('ccskill_test', 'errors', '--status-code', '0')).errors[0].status_code, 0);
  assert.equal((await run('ccskill_test', 'errors')).errors[0].status_code, 429);
  assert.deepEqual(await run('ccskill_test', 'restore-keys', '--ids', '1'), [{ channel_id: 1, ok: true, restored: 0 }]);
});

test('import-keys counts duplicate keys without masking name conflicts or invalid rows', async t => {
  const fs = require('node:fs');
  const dir = fs.mkdtempSync(require('node:path').join(require('node:os').tmpdir(), 'ccload-'));
  t.after(() => fs.rmSync(dir, { recursive: true, force: true }));
  const file = `${dir}/keys.txt`;
  fs.writeFileSync(file, 'first\nsecond\n');
  const duplicate = { status: 'duplicate', reason: 'duplicateKey' };
  const rows = [duplicate, duplicate];
  const run = await cli(t, () => ({ created: 0, skipped: rows.length, rows }));
  const upload = () => run('ccskill_test', 'import-keys', '--file', file, '--prefix', 'east',
    '--url', 'https://example.test', '--models', 'test');
  const result = await upload();
  assert.equal(result.added, 0);
  assert.equal(result.duplicates, 2);
  assert.deepEqual(result.rows, rows);

  for (const failure of [
    { status: 'duplicate', reason: 'duplicateName' },
    { status: 'invalidKey', reason: 'singleKey' },
    { status: 'failed', error: 'import failed' }
  ]) {
    rows[1] = failure;
    await assert.rejects(upload(), err => {
      assert.equal(err.code, 1);
      const data = JSON.parse(err.stdout);
      assert.equal(data.duplicates, 1);
      assert.ok(data.rows[1].error);
      return true;
    });
  }
});

test('health requests one ranked window, supports full scope and validates thresholds', async t => {
  const queries = [];
  const run = await cli(t, url => {
    assert.equal(url.pathname, '/dashboard/stats');
    queries.push(Object.fromEntries(url.searchParams));
    return [{ id: 9, total: 0, success: 0, window_success_rate: null, api_key: 'private' }];
  });
  const report = await run('ccskill_test', 'health');
  assert.equal(report.channels[0].window_success_rate, null);
  assert.equal(report.channels[0].api_key, undefined);
  await run('ccadmin_test', 'health', '--range', 'last_1h', '--group-id', '0', '--model', 'a+b', '--below', '0.9', '--limit', '3');
  await run('ccskill_test', 'health', '--all');
  assert.deepEqual(queries, [
    { view: 'health', range: 'last_24h', issues_only: '1', limit: '20' },
    { view: 'health', range: 'last_1h', issues_only: '1', group_id: '0', model: 'a+b', below: '0.9', limit: '3' },
    { view: 'health', range: 'last_24h' }
  ]);
  for (const value of ['1.1', 'NaN', '']) await assert.rejects(run('ccskill_test', 'health', '--below', value), /--below/);
  await assert.rejects(run('ccskill_test', 'health', '--limit', '0'), /Expected integer/);
});

test('quality compares proxy pairs before paging, keeps missing speed last and excludes raw data', async t => {
  const run = await cli(t, url => {
    assert.equal(url.pathname, '/dashboard/stats');
    assert.equal(url.searchParams.get('model'), 'm');
    assert.equal(url.searchParams.get('range'), 'last_6h');
    assert.equal(url.searchParams.has('limit'), false);
    const base = { model: 'm', success: 8, total: 10, error: 2, last_request_message: 'private', speed_duration_seconds: 2 };
    return { stats: [
      { ...base, channel_id: 1 }, { ...base, channel_id: 2, speed_output_tokens: 60 },
      { ...base, channel_id: 3, speed_output_tokens: 80 }, { ...base, channel_id: 4, total: 1 },
      { ...base, channel_id: 5, model: 'other' }
    ] };
  });
  const report = await run('ccskill_test', 'quality', '--model', 'm', '--range', 'last_6h', '--min-requests', '5', '--sort', 'speed', '--offset', '1', '--limit', '2');
  assert.equal(report.total, 3);
  assert.deepEqual(report.results.map(r => [r.channel_id, r.tokens_per_second, r.success_rate]), [[2, 30, 0.8], [1, null, 0.8]]);
  assert.ok(!JSON.stringify(report).includes('private'));
});

test('test-batch bounds requests, preserves ordering and isolates HTTP failures', async t => {
  let active = 0, peak = 0;
  const posted = [];
  const server = createServer(async (req, res) => {
    if (req.method === 'GET') {
      const data = [6, 5, 4, 3, 2, 1].map(id => ({ id, enabled: true, test_models: [{ model: 'm' }] }));
      return res.end(JSON.stringify({ success: true, count: data.length, data }));
    }
    const id = Number(req.url.split('/')[3]);
    let raw = '';
    for await (const chunk of req) raw += chunk;
    const body = JSON.parse(raw);
    assert.equal(body.stream, true);
    assert.equal(body.content, 'Count to 20');
    assert.equal(body.max_tokens, 64);
    assert.equal(body.model, 'm');
    posted.push(id);
    peak = Math.max(peak, ++active);
    await new Promise(resolve => setTimeout(resolve, 40));
    active--;
    if (id === 3) {
      res.statusCode = 503;
      return res.end(JSON.stringify({ success: false, error: 'private' }));
    }
    const data = { success: true, duration_ms: 2500, first_byte_duration_ms: 500, api_response: 'private',
      usage: { output_tokens: 100, reasoning_tokens: id === 4 ? 5 : 0, secret: 'private' } };
    res.end(JSON.stringify({ success: true, data }));
  });
  server.listen(0, '127.0.0.1');
  await once(server, 'listening');
  t.after(() => server.close());
  const env = { HOME: __dirname, CCLOAD_BASE_URL: `http://127.0.0.1:${server.address().port}`, CCLOAD_SKILL_API_KEY: 'ccskill_test' };
  const args = [require.resolve('../scripts/ccload-admin.js'), 'channels', 'test-batch', '--model', 'm', '--offset', '1', '--limit', '3', '--stream', '--concurrency', '2', '--content', 'Count to 20', '--max-tokens', '64'];
  await assert.rejects(promisify(execFile)(process.execPath, args, { env }), err => {
    assert.equal(err.code, 1);
    assert.ok(!err.stdout.includes('private'));
    const report = JSON.parse(err.stdout);
    assert.deepEqual([report.total, report.succeeded, report.failed], [6, 2, 1]);
    assert.deepEqual(report.results.map(r => [r.channel_id, r.tokens_per_second ?? r.error]), [[2, 50], [3, 'HTTP 503'], [4, 40]]);
    return true;
  });
  assert.deepEqual(posted.sort(), [2, 3, 4]);
  assert.equal(peak, 2);
  await assert.rejects(promisify(execFile)(process.execPath, [...args, '--failures-only'], { env }), err => {
    const report = JSON.parse(err.stdout);
    assert.equal(report.success_rate, 2 / 3);
    assert.deepEqual(report.results.map(r => r.channel_id), [3]);
    assert.equal(posted.length, 6);
    return true;
  });
});

test('test-batch refuses ambiguous scopes and incomplete legacy catalogs before testing', async t => {
  let reads = 0;
  const run = await cli(t, url => {
    assert.equal(url.pathname, '/admin/channels');
    reads++;
    return [{ id: 1, enabled: true, model_preview: ['m'] }];
  }, 1);
  for (const args of [[], ['--ids', '1', '--channel-id', '2'], ['--model', 'm', '--concurrency', '17'], ['--model', 'm', '--model', 'x'], ['--ids', '1', '--max-tokens', '4097'], ['--model', 'm', '--dry-run', '--failures-only']]) {
    await assert.rejects(run('ccskill_test', 'test-batch', ...args));
  }
  assert.equal(reads, 0);
  await assert.rejects(run('ccskill_test', 'test-batch', '--model', 'm'), /Incomplete test catalog/);
  assert.equal(reads, 1);
});
