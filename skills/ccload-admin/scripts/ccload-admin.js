#!/usr/bin/env node
'use strict';

const fs = require('node:fs');
const path = require('node:path');
const { parseArgs } = require('node:util');
const { setTimeout: sleep } = require('node:timers/promises');

/**
 * @brief 帮助和参数解析共用无值开关集合。
 */
const booleanOptions = new Set(['all', 'dry-run', 'stream', 'failures-only']);

/**
 * @brief 每个命令只接受列出的选项，防止拼错筛选条件后误操作。
 */
const commands = {
  whoami: { help: 'Verify connectivity and API key identity without printing credentials.' },
  'channels list': { help: '--url matches an exact API-key base URL, alone. --last 30m|1h|7d excludes search and cooldown.', optional: ['url', 'last', 'search', 'status', 'group-id', 'auth-type', 'model', 'limit', 'offset'] },
  'channels health': { help: 'Default: top 20 issues by failures / (requests + 20), last_24h. --below filters success rate (0–1); --all removes both default restrictions.', optional: ['range', 'group-id', 'model', 'below', 'limit', 'all'] },
  'channels expiry': { optional: ['group-id'] },
  'channels stats': { optional: ['channel-id', 'range', 'model', 'top'] },
  'channels errors': { help: 'Use --status-code 0 for network errors. Page through results with --limit and --offset.', optional: ['channel-id', 'range', 'model', 'status-code', 'limit', 'offset'] },
  'channels keys': { id: true, help: 'Use ID or --all with --last 30m|1h|7d.', optional: ['last', 'all', 'limit', 'offset'] },
  'channels append-keys': { id: true, required: ['file'] },
  'channels usage': { id: true },
  'channels test': { id: true, required: ['model'], optional: ['protocol', 'key-index', 'stream', 'content', 'max-tokens'] },
  'channels test-batch': { help: 'Use --channel-id N or --ids N,N and/or --model NAME. Enabled rows only. Preview with --dry-run; --limit bounds actual requests. Default concurrency 5 (1–16). Use --stream for first-byte timing. --failures-only filters output, not requests. Live tests may incur cost and cooldowns.', optional: ['channel-id', 'ids', 'model', 'group-id', 'protocol', 'key-index', 'stream', 'content', 'max-tokens', 'concurrency', 'limit', 'offset', 'dry-run', 'failures-only'] },
  'channels quality': { help: 'Proxy traffic only, last_24h, 20 rows. --sort failures|success|first-byte|duration|speed|requests (latency ascending, others descending).', optional: ['channel-id', 'model', 'range', 'min-requests', 'sort', 'limit', 'offset'] },
  'channels enable': { required: ['ids'] },
  'channels disable': { required: ['ids'] },
  'channels priority': { required: ['ids', 'value'] },
  'channels clear-cooldowns': { required: ['ids'] },
  'channels restore-keys': { required: ['ids'] },
  'channels move': { required: ['ids', 'group-id'] },
  'channels match': { help: 'Read-only exact API-key channel lookup. Provide --url and/or --file (one Key per line). Indexes are zero-based, ignoring blank lines.', optional: ['url', 'file'] },
  'channels add': { help: 'URL blocks: HTTP(S) URL on its own line, one Key per line, optional models: m1,m2 or 模型：m1，m2. Merge repeated URLs. Append to highest priority (lowest ID on ties); models required only for new channels. --dry-run does not write.', required: ['file'], optional: ['dry-run'] },
  'channels create': { help: 'Read one channel JSON object from --file. See references/admin-cli.md for the schema.', required: ['file'] },
  'channels import-keys': { required: ['file', 'prefix', 'url', 'models'] },
  'channels import': { help: 'Preview JSON or CSV. Confirm the same file with --revision from the preview.', required: ['file'], optional: ['revision'] },
  'channels import-csv': { required: ['file'], optional: ['revision'] },
  'channels import-oauth': { required: ['file'], optional: ['provider'], multiFile: true },
  'channels export': { required: ['file'], optional: ['ids'] },
  'groups list': {},
  'groups create': { required: ['name'], optional: ['color'] },
  'groups update': { id: true, optional: ['name', 'color'] },
  'groups delete': { id: true }
};

/**
 * @brief 命令帮助与参数校验共享定义。
 * @param cmd 资源与操作名
 * @return 用法摘要
 */
function usage(cmd) {
  if (cmd === 'channels keys') return 'channels keys ID | channels keys (ID | --all) --last DURATION [--limit N] [--offset N]';
  const { id, required = [], optional = [], multiFile } = commands[cmd];
  return [cmd, ...(id ? ['ID'] : []), ...required.map(k => `--${k} VALUE`),
    ...(multiFile ? ['[--file VALUE ...]'] : []), ...optional.map(k => booleanOptions.has(k) ? `[--${k}]` : `[--${k} VALUE]`)].join(' ');
}

/**
 * @brief 拒绝空值、小数和超出 JS 精度的目标编号。
 * @param raw 命令行文本
 * @param min 允许的下界
 * @return 安全整数
 */
function integer(raw, min = 0) {
  const n = Number(raw);
  if (!/^-?\d+$/.test(raw) || !Number.isSafeInteger(n) || n < min) throw Error(`Expected integer >= ${min}: ${raw}`);
  return n;
}

/**
 * @brief 单次命令的请求、身份判断与脱敏共用同一份配置。
 */
let connection;

/**
 * @brief 仅在配置文件不存在时视为空配置，不将解析错误中的文件片段带入输出。
 * @return 站点和凭据配置；缺失字段由调用方从环境补齐
 */
function readConfig() {
  const file = path.join(require('node:os').homedir(), '.config', 'ccload-admin', 'config.json');
  let fd;
  try {
    fd = fs.openSync(file, 'r');
  } catch (err) {
    if (err.code === 'ENOENT') return {};
    throw Error('Cannot open ccload-admin config.json');
  }
  try {
    const stat = fs.fstatSync(fd);
    if (!stat.isFile() || (stat.mode & 0o777) !== 0o600) throw Error('ccload-admin config.json must be a regular file with mode 600');
    const config = JSON.parse(fs.readFileSync(fd, 'utf8'));
    if (!config || typeof config !== 'object' || Array.isArray(config) ||
        Object.entries(config).some(([name, value]) => !['base_url', 'skill_api_key', 'admin_api_key'].includes(name) || typeof value !== 'string' || !value.trim())) {
      throw Error('Invalid ccload-admin config.json fields');
    }
    return config;
  } catch (err) {
    if (err instanceof SyntaxError) throw Error('Invalid ccload-admin config.json');
    throw err;
  } finally {
    fs.closeSync(fd);
  }
}

/**
 * @brief 管理员响应只保留首尾各三位；短 Key 全遮盖，运维响应沿用服务端掩码。
 * @param row 渠道 Key 记录
 * @return 不含明文凭据的状态记录
 */
function keyStatus(row) {
  const status = pick(row, 'key_index disabled auto_disabled cooldown_until');
  if (connection.key.startsWith('ccadmin_')) {
    const chars = Array.from(row.api_key || '');
    status.mask = chars.length <= 6 ? '****' : `${chars.slice(0, 3).join('')}***${chars.slice(-3).join('')}`;
  } else {
    status.mask = row.mask;
  }
  return status;
}

/**
 * @brief 只向配置的站点发送密钥；保留导入失败响应中的逐行结果。
 * @param route 固定 API 路径（可含查询串）
 * @param body 可选 JSON 或上传表单
 * @param method 默认有请求体时用 POST，否则用 GET
 * @return ccLoad 响应信封或迁移 JSON 字节；普通 HTTP 错误携带 status，便于区分认证与网络故障
 */
async function request(route, body, method = body ? 'POST' : 'GET') {
  const { base, key } = connection;
  if (!base || !key) throw Error('Configure a base URL and API key in ccload-admin config.json or the environment');
  if (/[^!-~]/.test(key)) throw Error('Invalid API key');
  const url = new URL(base);
  if (!['http:', 'https:'].includes(url.protocol) || url.username || url.password || url.search || url.hash) throw Error('Invalid base URL');
  const headers = { 'X-Admin-API-Key': key };
  if (body && !(body instanceof FormData)) {
    headers['Content-Type'] = 'application/json';
    body = JSON.stringify(body);
  }
  const windowRequest = route.startsWith('/admin/channel-additions?');
  const res = await fetch(base.replace(/\/+$/, '') + route, {
    method, headers, body, redirect: 'error', signal: AbortSignal.timeout(180000)
  }).catch(err => {
    if (windowRequest) throw Error('Network error requesting channel additions');
    throw err;
  });
  if (res.ok && route.startsWith('/admin/channels/export') && res.headers.get('content-type')?.startsWith('application/json')) {
    return Buffer.from(await res.arrayBuffer());
  }
  const result = await res.json().catch(() => null);
  if (!res.ok || result?.success !== true) {
    if (method === 'POST' && (route === '/admin/channel-match' || route === '/admin/channels' || /^\/admin\/channels\/\d+\/keys$/.test(route))) {
      const reasons = new Map([['invalid_models', 'models must be non-empty and valid without duplicate targets'],
        ['name_required', 'channel name required'], ['invalid_urls', 'invalid base URL or protocols'], ['invalid_api_keys', 'invalid or missing api_keys']]);
      const detail = reasons.get(result?.data?.code) ?? (route === '/admin/channel-match' ? 'check channel-match support, permissions and input' :
        res.status === 400 ? 'check name, base URL, protocols, api_keys and models' :
        res.status === 409 ? 'write conflict; recheck channel state' : 'channel request failed');
      throw Object.assign(Error(`HTTP ${res.status}: ${detail}`), { status: res.status });
    }
    if (windowRequest) {
      if (res.status === 404 && result?.data?.code === 'channel_not_found') throw Error('HTTP 404: channel not found');
      if (res.status === 403) throw Error('HTTP 403: check permissions and backend support for --last');
      throw Error(`HTTP ${res.status}: ${[404, 405].includes(res.status) || res.ok ? 'check backend support for --last' : 'additions request failed'}`);
    }
    if (res.status === 403 && route.startsWith('/admin/channels/export')) {
      throw Error('HTTP 403: Skill API Keys cannot export channels or credentials');
    }
    if (route.startsWith('/admin/channels/import') && result?.data?.rows) return result;
    throw Object.assign(Error(`HTTP ${res.status}: ${result?.error || 'unexpected response'}`), { status: res.status });
  }
  return result;
}

/**
 * @brief 固定命令启动时的闭区间，逐页验证后才返回脱敏结果。
 * @param kind channels 或 keys
 * @param id 单渠道目标，跨渠道时未定义
 * @param opts 已解析的命令行选项
 * @param query 已验证的筛选参数，原位补入窗口和分页
 * @return 已确认的当前记录摘要，契约不符或跨页不一致时失败
 */
async function additions(kind, id, opts, query) {
  const match = /^([1-9]\d*)([mhd])$/.exec(opts.last);
  const to = Math.floor(Date.now() / 1000);
  const seconds = match && Number(match[1]) * { m: 60, h: 3600, d: 86400 }[match[2]];
  if (!Number.isSafeInteger(seconds) || seconds > to) throw Error('Invalid --last; use a positive duration like 30m, 1h or 7d');
  if (opts.search !== undefined || opts.status === 'cooldown') throw Error('--last does not support --search or cooldown');
  for (const name of ['status', 'model', 'auth-type']) {
    if (opts[name] !== undefined && !opts[name].trim()) throw Error(`Invalid --${name}`);
  }
  const from = to - seconds;
  const singlePage = query.has('limit') || query.has('offset');
  const limit = Number(query.get('limit') ?? 50);
  let offset = Number(query.get('offset') ?? 0);
  if (limit > 200) throw Error('--limit must be at most 200');
  const scope = kind === 'channels' ? {} : id ? { channel_id: id } : { all: true };
  const expected = { kind, created_from: from, created_to: to, ...scope, limit };
  for (const [name, value] of Object.entries(expected)) query.set(name, value);
  const items = [];
  const seen = new Set();
  const invalid = Error('Invalid or inconsistent additions response; check backend support and retry');
  const natural = n => Number.isSafeInteger(n) && n >= 0;
  let total, auth;
  do {
    query.set('offset', offset);
    const { data } = await request(`/admin/channel-additions?${query}`);
    if (!data || Object.entries(expected).some(([k, v]) => data[k] !== v) || data.offset !== offset ||
        data.channel_id !== scope.channel_id || data.all !== scope.all || !natural(data.total) ||
        (total !== undefined && total !== data.total) || !Array.isArray(data.items) ||
        data.items.length !== Math.max(0, Math.min(limit, data.total - offset))) throw invalid;
    if (id && (!data.auth_type || typeof data.auth_type !== 'string' || (auth && auth !== data.auth_type))) throw invalid;
    auth = data.auth_type;
    total = data.total;
    for (const row of data.items) {
      if (!natural(row?.created_at) || !row.created_at || row.created_at < from || row.created_at > to) throw invalid;
      const channel = kind === 'channels';
      const channelID = channel ? row.id : row.channel_id;
      const identity = channel ? channelID : `${channelID}:${row.key_index}`;
      if (!natural(channelID) || !channelID || (id && id !== channelID) || seen.has(identity)) throw invalid;
      seen.add(identity);
      if (channel) {
        if (typeof row.name !== 'string' || !natural(row.group_id) || typeof row.enabled !== 'boolean' ||
            typeof row.auth_type !== 'string' || !row.auth_type) throw invalid;
        items.push(pick(row, 'id name group_id auth_type enabled created_at'));
      } else {
        if (!natural(row.key_index) || typeof row.channel_name !== 'string' || typeof row.mask !== 'string' ||
            (row.mask !== '****' && !(row.mask.length <= 9 && row.mask.includes('***'))) || typeof row.disabled !== 'boolean' || typeof row.auto_disabled !== 'boolean') throw invalid;
        items.push(pick(row, 'channel_id channel_name key_index mask disabled auto_disabled created_at'));
      }
    }
    offset += data.items.length;
  } while (!singlePage && offset < total);
  return { from, to, ...scope, ...(id ? { auth_type: auth } : {}), total, returned: items.length, has_more: offset < total, [kind]: items };
}

/**
 * @brief 保留允许展示的字段，避免输出上游请求、凭据和响应头。
 * @param row API 记录
 * @param fields 空格分隔的字段名
 * @return 精简记录
 */
function pick(row, fields) {
  return Object.fromEntries(fields.split(' ').map(k => [k, row[k]]));
}

/**
 * @brief 按渠道汇总完整窗口，再按请求数截取模型；渠道峰值和最近请求不能按模型累加。
 * @param data 统计接口数据，保留窗口及全局 RPM
 * @param top 每个渠道最多展示的模型数，Infinity 表示全部
 * @return 渠道汇总及折叠后的模型明细
 */
function statsReport({ stats, ...window }, top) {
  const channels = [];
  const common = 'channel_id channel_name channel_auth_type channel_priority cost_multiplier_min cost_multiplier_max ' +
    'channel_peak_rpm last_success_at last_success_id last_request_at last_request_id last_request_status last_request_message';
  const channelFields = common.split(' ');
  const totals = ['success', 'error', 'total', 'total_input_tokens', 'total_output_tokens', 'total_cache_read_input_tokens',
    'total_cache_creation_input_tokens', 'total_cost', 'effective_cost'];
  for (const rows of Map.groupBy(stats || [], row => row.channel_id).values()) {
    const channel = pick(rows[0], common);
    for (const row of rows) {
      for (const field of totals) {
        if (row[field] != null) channel[field] = (channel[field] ?? 0) + row[field];
      }
    }
    channel.success_rate = channel.total ? channel.success / channel.total : null;
    channel.model_count = rows.length;
    channel.hidden_models = Math.max(0, rows.length - top);
    rows.sort((a, b) => b.total - a.total || a.model.localeCompare(b.model));
    channel.models = rows.slice(0, top).map(row => {
      const model = { ...row };
      for (const field of channelFields) delete model[field];
      return model;
    });
    channels.push(channel);
  }
  return { ...window, channels };
}

/**
 * @brief 使用网页的单 Key 粘贴格式；保留空行位置使错误行号对应原文件。
 * @param opts Key 文件和共享配置
 * @return 上传用 CSV
 */
function keyCSV(opts) {
  const quote = value => `"${value.replaceAll('"', '""')}"`;
  const urls = JSON.stringify([{ url: opts.url }]);
  const lines = fs.readFileSync(opts.file, 'utf8').split(/\r?\n/);
  if (!lines.some(s => s.trim())) throw Error('Empty keys file');
  return ['name,api_key,urls,models', ...lines.map((line, i) => line.trim() &&
    [`${opts.prefix}-${i + 1}`, line.trim(), urls, opts.models].map(quote).join(','))].join('\n');
}

/**
 * @brief 单 Key 导入跳过重复 URL 和 Key，事务回滚时保留批次根因与每行原始错误。
 * @param opts 导入参数
 * @param keys 是否使用单 Key 模式
 * @return 逐行导入结果
 */
async function importCSV(opts, keys) {
  const form = new FormData();
  form.append('file', new Blob([keys ? keyCSV(opts) : fs.readFileSync(opts.file)]), keys ? 'channels.csv' : path.basename(opts.file));
  const route = '/admin/channels/import' + (keys ? '?paste=keys' : '');
  if (opts.revision) form.append('revision', opts.revision);
  const { data, error } = await request(route, form);
  const reasons = {
    duplicateName: '渠道名称已存在', duplicateKey: '相同 URL 和 Key 已存在', requiresKey: '需要 API Key',
    singleKey: '每行只能有一个不含空白的 Key 和一个 URL', notCommitted: `批次未提交：${error}`
  };
  if (keys) {
    data.added = data.created;
    data.duplicates = 0;
  }
  for (const row of data.rows || []) {
    if (keys && row.status === 'duplicate' && row.reason === 'duplicateKey' && !row.error) {
      data.duplicates++;
      continue;
    }
    if (!row.error && row.reason) row.error = reasons[row.reason] || row.reason;
    if (row.status === 'empty') row.error = '空记录，未导入';
    if (row.error || row.status === 'failed') process.exitCode = 1;
  }
  if (error || !data.rows?.length) {
    process.exitCode = 1;
    data.error = error || 'No data rows';
  }
  return data;
}

/**
 * @brief 复用 OAuth 后台任务；按游标收集结果，不重复上传或重试写操作。
 * @param opts 多个凭据文件及提供商
 * @return 任务终态和每个账号的独立错误
 */
async function importOAuth(opts) {
  const form = new FormData();
  for (const file of opts.file) form.append('files', new Blob([fs.readFileSync(file)]), path.basename(file));
  if (opts.provider) form.append('provider', opts.provider);
  const route = '/admin/oauth/credentials/import/jobs';
  const { data: job } = await request(route, form);
  const results = [];
  let after = 0;
  for (;;) {
    const { data } = await request(`${route}/${encodeURIComponent(job.job_id)}?after=${after}`).catch(err => {
      throw Error(`Job ${job.job_id}: ${err.message}`);
    });
    results.push(...(data.results || []));
    if (data.status !== 'running') {
      for (const row of results) {
        if (row.status === 'skipped' && !row.error && row.channel_name) row.error = `账号或渠道已存在：${row.channel_name}`;
      }
      if (data.failed || data.skipped || data.status !== 'succeeded') process.exitCode = 1;
      return { ...data, results };
    }
    after = data.next;
    await sleep(1000);
  }
}

/**
 * @brief 聚合渠道列表或输出到期状态，避免逐渠道查询。
 * @param action list、health 或 expiry
 * @param query 已校验的渠道筛选条件
 * @param range 代理统计窗口
 * @return 当前页摘要、到期列表或窗口健康报告
 */
async function channelReport(action, query, range) {
  const health = action === 'health';
  if (health) {
    query.set('view', 'health');
    query.set('range', range);
  } else {
    query.set('models', 'preview');
  }
  const route = health ? '/dashboard/stats' : '/admin/channels';
  const { data, count } = await request(`${route}?${query}`);
  if (health && !Array.isArray(data)) throw Error('Server does not support channel health');
  const expiryFields = 'oauth_expires_at codex_subscription_active_until codex_requires_reauthorization';
  if (action === 'expiry') {
    const now = Date.now();
    const expired = date => {
      const timestamp = Date.parse(date);
      return Number.isFinite(timestamp) ? timestamp <= now : null;
    };
    return data.map(c => ({
      ...pick(c, `id name auth_type ${expiryFields}`),
      token_expired: expired(c.oauth_expires_at),
      subscription_expired: expired(c.codex_subscription_active_until)
    }));
  }
  const fields = 'id name group_id group_name auth_type enabled priority effective_priority success_rate ' +
    `cooldown_until model_cooldowns reachability ${expiryFields}`;
  const rows = data.map(c => {
    const row = pick(c, health ? `${fields} success total window_success_rate` : fields);
    row.total_key_count = c.key_cooldowns?.length ?? c.key_count;
    row.enabled_key_count = c.key_count;
    row.key_issues = c.key_cooldowns?.filter(k => k.disabled || k.auto_disabled || k.cooldown_until);
    if (action === 'list') {
      row.models = c.model_preview || c.models?.map(m => m.model);
      row.model_count = c.model_count ?? row.models?.length;
    }
    return row;
  });
  return { ...(health ? { range } : {}), total: count ?? rows.length, channels: rows };
}

/**
 * @brief 复用批量更新接口，不读取或回写完整渠道凭据。
 * @param action 批量操作
 * @param ids 去重后的渠道编号
 * @param opts 操作参数
 * @return 后端实际处理计数
 */
async function batchUpdate(action, ids, opts) {
  let endpoint;
  let body = { channel_ids: ids };
  switch (action) {
    case 'enable':
    case 'disable':
      endpoint = 'enabled';
      body.enabled = action === 'enable';
      break;
    case 'priority': {
      endpoint = 'priority';
      const priority = integer(opts.value, -99999);
      body = { updates: ids.map(id => ({ id, priority })) };
      break;
    }
    case 'move':
      endpoint = 'group';
      body.group_id = integer(opts['group-id']);
      break;
    case 'clear-cooldowns':
      endpoint = action;
      break;
    default: throw Error('Unknown batch action');
  }
  const { data } = await request(`/admin/channels/batch-${endpoint}`, body);
  if (data.not_found_count) process.exitCode = 1;
  return data;
}

/**
 * @brief 仅接受普通基础地址，保留路径大小写，拒绝可能被 URL 解析器静默改写的路径。
 * @param raw 用户提供的 URL
 * @return 去除末尾斜线和版本段的地址；无效时抛出不含原文的错误
 */
function baseURL(raw) {
  const url = URL.parse(raw);
  if (!url || !/^https?:\/\/[^/]/i.test(raw) || /[\s\\?#@%]|\/\.{1,2}(?:\/|$)/.test(raw) || url.pathname.includes('%')) {
    throw Error('Invalid HTTP(S) base URL; exclude credentials, query, fragment and encoded paths');
  }
  const path = url.pathname.replace(/\/+$/, '').replace(/\/v1$/, '').replace(/\/+$/, '');
  if (path.includes('/v1')) throw Error('Expected a base URL, not an API endpoint');
  return url.origin + path;
}

/**
 * @brief 一次请求精确定位 URL 和 Key；旧后端或不完整响应不能视作零命中。
 * @param urls 去重后的普通渠道地址
 * @param keys 去重后的 Key，不放入查询串或参数
 * @return 按配置优先级降序、ID 升序排列的渠道、命中下标及建议名称
 */
async function matchChannels(urls, keys) {
  const { data } = await request('/admin/channel-match', { urls, api_keys: keys });
  const indexes = (a, size) => Array.isArray(a) && a.every(i => Number.isSafeInteger(i) && i >= 0 && i < size);
  if (data?.url_count !== urls.length || data.key_count !== keys.length || !Array.isArray(data.matches) ||
      data.matches.some(c => !Number.isSafeInteger(c?.id) || c.id < 1 || !Number.isSafeInteger(c.priority) ||
        !indexes(c.url_indexes, urls.length) || !indexes(c.key_indexes, keys.length))) {
    throw Error('Invalid channel-match response; check backend support');
  }
  const matches = data.matches.map(c => pick(c, 'id name group_id enabled priority url_indexes key_indexes'))
    .sort((a, b) => b.priority - a.priority || a.id - b.id);
  return { matches, names: data.suggested_names };
}

/**
 * @brief 按原文件行号归并同地址段，拒绝将未知标签和掩码写作 Key。
 * @param text 每段由 URL 起始，其后是裸 Key 和可选模型行
 * @return 按首次出现顺序排列的地址、行号、Key 和模型
 */
function readBlocks(text) {
  const groups = new Map();
  let group;
  for (const [i, raw] of text.split(/\r?\n/).entries()) {
    const line = raw.trim();
    if (!line || line.startsWith('#')) continue;
    if (/^https?:\/\//i.test(line)) {
      let url;
      try { url = baseURL(line); } catch (err) { throw Error(`Line ${i + 1}: ${err.message}`); }
      group = groups.get(url) ?? { url, lines: [], keys: [], models: new Set() };
      groups.set(url, group);
      group.lines.push(i + 1);
      continue;
    }
    if (!group) throw Error(`Line ${i + 1}: expected URL`);
    const models = /^(?:模型|models?)\s*[:：](.*)$/i.exec(line);
    if (models) {
      for (const model of models[1].split(/[,，、\s]+/).filter(Boolean)) group.models.add(model);
    } else {
      if (/[\s:,，：*\x00]/.test(line) || /^...\....$/.test(line)) throw Error(`Line ${i + 1}: expected one unmasked Key`);
      group.keys.push(line);
    }
  }
  if (!groups.size) throw Error('No URL blocks');
  return [...groups.values()];
}

/**
 * @brief 先批量判重，再逐地址追加或创建；已存在的同 URL Key 不复制到更高优先级渠道。
 * @param opts 输入文件及只读预演开关
 * @return 每组行号、候选、目标、实际或计划计数和失败原因
 * @note 未提供模型只阻止新建。局部失败非零退出，不重试写入，认证或网络失败后停止。
 */
async function addChannels(opts) {
  const groups = readBlocks(fs.readFileSync(opts.file, 'utf8'));
  const keys = [...new Set(groups.flatMap(g => g.keys))];
  const { matches, names } = await matchChannels(groups.map(g => g.url), keys);
  if (!Array.isArray(names) || names.length !== groups.length || names.some(n => typeof n !== 'string' || !n.trim())) {
    throw Error('Missing channel names; check channel-match support');
  }
  const dry = !!opts['dry-run'];
  const addedByChannel = new Map();
  const results = [];
  let stopped = false;
  for (const [i, group] of groups.entries()) {
    const candidates = matches.filter(c => c.url_indexes.includes(i));
    const target = candidates[0];
    const seen = new Set(candidates.flatMap(c => [...c.key_indexes.map(k => keys[k]), ...(addedByChannel.get(c.id) ?? [])]));
    const fresh = [...new Set(group.keys)].filter(k => !seen.has(k));
    const row = { lines: group.lines, origin: new URL(group.url).origin, candidates: candidates.map(c => c.id),
      channel_id: target?.id, name: target?.name ?? names[i], added: 0, duplicates: group.keys.length - fresh.length };
    results.push(row);
    if (!group.keys.length || (!target && !group.models.size)) {
      row.error = !group.keys.length ? 'missing_keys' : 'models_required_for_create';
      process.exitCode = 1;
      continue;
    }
    row.action = !fresh.length ? 'skip' : target ? 'append' : 'create';
    if (!fresh.length) continue;
    if (stopped) { row.error = 'not_attempted'; continue; }
    try {
      if (dry) {
        row.would_add = fresh.length;
      } else if (target) {
        const { data } = await request(`/admin/channels/${target.id}/keys`, { api_keys: fresh });
        if (!Number.isSafeInteger(data?.added) || data.added < 0 || !Number.isSafeInteger(data.duplicates) || data.duplicates < 0 || data.added + data.duplicates !== fresh.length) throw Error('Invalid append result');
        row.added = data.added;
        row.duplicates += data.duplicates;
      } else {
        const { data } = await request('/admin/channels', { name: row.name, enabled: true, auth_type: 'api_key',
          urls: [{ url: group.url }], api_keys: fresh.map(api_key => ({ api_key })), models: [...group.models].map(model => ({ model })) });
        if (!Number.isSafeInteger(data?.id) || data.id < 1) throw Error('Invalid create result');
        row.channel_id = data.id;
        row.added = fresh.length;
      }
      if (target) addedByChannel.set(target.id, [...(addedByChannel.get(target.id) ?? []), ...fresh]);
    } catch (err) {
      process.exitCode = 1;
      row.error = err.status ? err.message : 'Unconfirmed write; check channel state';
      stopped = !err.status || [401, 403].includes(err.status);
    }
  }
  const sum = field => results.reduce((n, row) => n + (row[field] ?? 0), 0);
  return { dry_run: dry, blocks: results.reduce((n, row) => n + row.lines.length, 0), added: sum('added'),
    ...(dry ? { would_add: sum('would_add') } : {}), duplicates: sum('duplicates'), failed: results.filter(r => r.error).length, results };
}

/**
 * @brief 单测与批测共用短探测默认值；显式放大输出预算时限制意外开销。
 * @param o 命令选项
 * @return 发给测试接口的内容和最大输出 Token 数
 */
function testPrompt(o) {
  const content = o.content ?? 'Reply OK';
  const max = integer(o['max-tokens'] ?? '32', 1);
  if (!content.trim() || max > 4096) throw Error('Expected non-empty --content and --max-tokens 1–4096');
  return { content, max_tokens: max };
}

/**
 * @brief 提取测试数值；速度与前端 calculateTokenSpeed 一致，不将缺失的用量视为零。
 * @param data 单次测试结果
 * @return 测试摘要
 */
function testMetrics(data) {
  const result = pick(data, 'success status_code actual_model client_protocol upstream_protocol first_byte_duration_ms duration_ms tested_key_index cost_usd cooldown_action');
  const usage = data.usage || {};
  Object.assign(result, pick(usage, 'input_tokens output_tokens reasoning_tokens cache_read_input_tokens cache_creation_input_tokens'));
  const first = data.first_byte_duration_ms;
  let duration = data.duration_ms;
  if (!(usage.reasoning_tokens > 0) && first > 0 && first <= 3000 && duration - first >= 1000) duration -= first;
  result.tokens_per_second = duration > 0 && usage.output_tokens > 0 ? Number((1000 * usage.output_tokens / duration).toFixed(1)) : null;
  return result;
}

/**
 * @brief 从完整目录展开指定渠道或模型，按稳定顺序分页后才发送探测请求。
 * @param o 已解析的选项
 * @param ids 限定的渠道编号，未指定时按模型跨渠道
 * @return 计划或逐目标结果及失败计数
 * @note 实测可能产生费用、检测日志和冷却；不重试失败，部分失败退出 1。
 */
async function batchTest(o, ids) {
  if (o['channel-id'] && ids) throw Error('Use --channel-id or --ids, not both');
  if (o['channel-id']) ids = [integer(o['channel-id'], 1)];
  if (!ids && !o.model) throw Error('Specify --channel-id, --ids or --model');
  if (o.model === '*' || (o.model !== undefined && !o.model.trim())) throw Error('Expected a concrete --model');
  if (o['dry-run'] && o['failures-only']) throw Error('Use --failures-only only for live tests');
  const prompt = testPrompt(o);
  const concurrency = integer(o.concurrency ?? '5', 1);
  if (concurrency > 16) throw Error('Maximum concurrency is 16');
  const protocol = o.protocol ?? 'openai';
  if (!['openai', 'anthropic', 'gemini', 'codex'].includes(protocol)) throw Error('Invalid --protocol');
  const keyIndex = o['key-index'] === undefined ? undefined : integer(o['key-index']);
  if (keyIndex !== undefined && ids?.length !== 1) throw Error('--key-index requires one channel');
  const query = new URLSearchParams({ view: 'test-targets', status: 'enabled' });
  if (ids) query.set('test_ids', ids.join(','));
  if (o.model) query.set('model', o.model);
  if (o['group-id'] !== undefined) query.set('group_id', o['group-id']);
  const { data, count } = await request(`/admin/channels?${query}`);
  if (!Array.isArray(data) || count !== data.length || data.some(c => !Array.isArray(c.test_models))) {
    throw Error('Incomplete test catalog; check backend support for test-targets');
  }
  const selected = new Set(ids);
  const targets = [];
  for (const c of data.sort((a, b) => a.id - b.id)) {
    if (!c.enabled || (ids && !selected.has(c.id))) continue;
    for (const m of c.test_models) {
      if (m.disabled || m.model === '*' || (o.model && m.model !== o.model)) continue;
      targets.push({ channel_id: c.id, channel_name: c.name, model: m.model, redirect_model: m.redirect_model || m.model,
        client_protocol: c.auth_type === 'system_one' ? undefined : protocol });
    }
  }
  const matched = new Set(targets.map(t => t.channel_id));
  const offset = Number(o.offset ?? 0);
  const results = targets.slice(offset, offset + Number(o.limit ?? targets.length));
  const report = { total: targets.length, offset, selected: results.length, dry_run: !!o['dry-run'],
    unmatched_ids: ids?.filter(id => !matched.has(id)), results };
  if (!results.length) throw Error(`No enabled test targets at this offset (total: ${targets.length})`);
  if (o['dry-run']) return report;
  let next = 0;
  await Promise.all(Array.from({ length: Math.min(concurrency, results.length) }, async () => {
    while (next < results.length) {
      const row = results[next++];
      try {
        const { data } = await request(`/admin/channels/${row.channel_id}/test`, {
          ...pick(row, 'model redirect_model client_protocol'), ...prompt,
          stream: !!o.stream && !!row.client_protocol, key_index: keyIndex
        });
        if (typeof data?.success !== 'boolean') throw Error('Invalid test response');
        Object.assign(row, testMetrics(data));
        if (!row.success) row.error = ['model unavailable', 'credential unavailable'].includes(data.error) ? data.error : 'test_failed';
      } catch (err) {
        row.success = false;
        row.error = err.status ? `HTTP ${err.status}` : 'request_failed';
      }
    }
  }));
  report.failed = results.filter(r => !r.success).length;
  report.succeeded = results.length - report.failed;
  report.success_rate = report.succeeded / results.length;
  if (o['failures-only']) report.results = results.filter(r => !r.success);
  if (report.failed) process.exitCode = 1;
  return report;
}

/**
 * @brief 比较代理流量的渠道×模型质量；先过滤排序，再截取，缺少时延或速度样本排末尾。
 * @param o 筛选和排序选项
 * @param query 统计窗口的渠道和模型过滤条件
 * @param range 时间范围
 * @return 总匹配数与当前页质量明细，不混入手动测试
 */
async function qualityReport(o, query, range) {
  const sort = o.sort ?? 'failures';
  if (!['failures', 'success', 'first-byte', 'duration', 'speed', 'requests'].includes(sort)) throw Error('Invalid --sort');
  const minimum = integer(o['min-requests'] ?? '1', 1);
  if (o.model !== undefined && !o.model.trim()) throw Error('Invalid --model');
  query.delete('limit');
  query.delete('offset');
  query.set('range', range);
  const { data } = await request(`/dashboard/stats?${query}`);
  const rows = [];
  for (const s of data.stats || []) {
    if (s.total < minimum || (o.model && s.model !== o.model) || (o['channel-id'] && s.channel_id !== Number(o['channel-id']))) continue;
    const row = pick(s, 'channel_id channel_name model total success error first_byte_count duration_count avg_first_byte_time_seconds avg_duration_seconds total_input_tokens total_output_tokens total_cache_read_input_tokens total_cache_creation_input_tokens total_cost effective_cost');
    row.success_rate = s.success / s.total;
    row.tokens_per_second = s.speed_duration_seconds > 0 && s.speed_output_tokens > 0 ? Number((s.speed_output_tokens / s.speed_duration_seconds).toFixed(1)) : null;
    rows.push(row);
  }
  const score = r => ({ failures: -r.error, success: -r.success_rate, 'first-byte': r.avg_first_byte_time_seconds,
    duration: r.avg_duration_seconds, speed: r.tokens_per_second == null ? Infinity : -r.tokens_per_second, requests: -r.total })[sort] ?? Infinity;
  rows.sort((a, b) => score(a) - score(b) || b.total - a.total || a.channel_id - b.channel_id || a.model.localeCompare(b.model));
  const offset = Number(o.offset ?? 0);
  return { range, log_source: 'proxy', sort, total: rows.length, offset, results: rows.slice(offset, offset + Number(o.limit ?? 20)) };
}

/**
 * @brief 校验每个命令的选项、目标范围和必填参数后再请求服务。
 * @return 可序列化的命令结果；帮助模式不返回结果
 * @note whoami 验证失败时设置非零退出码，只输出固定诊断和 HTTP 状态，不回显凭据或响应正文
 */
async function main() {
  const [resource, ...args] = process.argv.slice(2);
  const action = resource === 'whoami' ? undefined : args.shift();
  const cmd = action ? `${resource} ${action}` : resource;
  if (!resource || resource === '--help' || action === '--help') {
    const names = Object.keys(commands).filter(name => action !== '--help' || name.startsWith(`${resource} `));
    if (!names.length) throw Error('Unknown command; see --help');
    console.log('Usage: node scripts/ccload-admin.js <command>\n' + names.map(usage).join('\n'));
    return;
  }
  if (!Object.hasOwn(commands, cmd)) throw Error('Unknown command; see --help');
  if (args.includes('--help')) {
    console.log(`Usage: node scripts/ccload-admin.js ${usage(cmd)}`);
    if (commands[cmd].help) console.log(commands[cmd].help);
    return;
  }
  const { required = [], optional = [], id: needsID, multiFile } = commands[cmd];
  const options = {};
  for (const name of [...required, ...optional]) {
    options[name] = { type: booleanOptions.has(name) ? 'boolean' : 'string', multiple: !!multiFile && name === 'file' };
  }
  const { values: o, positionals, tokens } = parseArgs({ args, options, allowPositionals: true, tokens: true });
  if ((o.last !== undefined || ['channels add', 'channels match', 'channels test-batch', 'channels quality'].includes(cmd)) &&
      tokens.filter(t => t.kind === 'option').length !== Object.keys(o).length) {
    throw Error('Duplicate option');
  }
  for (const name of required) {
    if (!o[name]?.length) throw Error(`Missing --${name}`);
  }
  if (cmd === 'channels keys' && o.last === undefined && (o.all || o.limit !== undefined || o.offset !== undefined)) throw Error('Requires --last');
  if (positionals.length !== (needsID && !o.all ? 1 : 0)) throw Error(`Usage: ${usage(cmd)}`);
  const id = positionals.length ? integer(positionals[0], 1) : undefined;
  const ids = o.ids !== undefined ? [...new Set(o.ids.split(',').map(v => integer(v, 1)))] : undefined;
  const query = new URLSearchParams();
  for (const name of ['group-id', 'channel-id', 'limit', 'offset', 'status-code']) {
    if (o[name] !== undefined) query.set(name.replace('-', '_'), integer(o[name], ['group-id', 'offset', 'status-code'].includes(name) ? 0 : 1));
  }
  for (const name of ['model', 'search', 'auth-type', 'status']) {
    if (o[name]) query.set(name.replace('-', '_'), o[name]);
  }
  if (o.status && !['enabled', 'disabled', 'cooldown'].includes(o.status)) throw Error('Invalid --status');
  const range = o.range ?? 'last_24h';
  if (!['today', 'yesterday', 'last_1h', 'last_6h', 'last_24h', 'this_week', 'last_week', 'this_month', 'last_month'].includes(range)) throw Error('Invalid --range');
  const channels = '/admin/channels';
  const groups = '/admin/channel-groups';
  if (o.name !== undefined && !o.name.trim()) throw Error('Invalid --name');
  const config = readConfig();
  connection = {
    base: config.base_url || process.env.CCLOAD_BASE_URL,
    key: config.skill_api_key || config.admin_api_key || process.env.CCLOAD_SKILL_API_KEY || process.env.CCLOAD_ADMIN_API_KEY
  };
  if (cmd === 'channels list' && o.url !== undefined) {
    if (tokens.filter(t => t.kind === 'option').length !== 1) throw Error('Use --url alone');
    const { matches } = await matchChannels([baseURL(o.url)], []);
    const ids = new Set(matches.map(c => c.id));
    if (!ids.size) return { total: 0, channels: [] };
    const report = await channelReport(action, query, range);
    const rows = report.channels.filter(c => ids.has(c.id));
    if (rows.length !== ids.size) throw Error('Channel list changed; retry lookup');
    return { total: rows.length, channels: rows };
  }
  if (o.last !== undefined) return additions(action === 'list' ? 'channels' : 'keys', id, o, query);
  switch (cmd) {
    case 'whoami': {
      const { base, key } = connection;
      const unverified = { connected: false, identity: null, key_valid: null };
      if (!base || !key) {
        process.exitCode = 1;
        return !base
          ? { ...unverified, error_code: 'missing_base_url', error: 'Configure base_url or CCLOAD_BASE_URL' }
          : { ...unverified, error_code: 'missing_api_key', error: 'Configure a Skill or Admin API key' };
      }
      try {
        await request(groups);
        const identity = key.startsWith('ccadmin_') ? 'admin' : key.startsWith('ccskill_') ? 'skill' : null;
        return { connected: true, identity, key_valid: true };
      } catch (err) {
        process.exitCode = 1;
        if (!err.status) return { ...unverified, error_code: 'network_error', error: 'Cannot connect to ccLoad' };
        const unauthorized = err.status === 401;
        return { connected: true, identity: null, key_valid: unauthorized ? false : null,
          error_code: unauthorized ? 'invalid_api_key' : 'http_error', http_status: err.status, error: `HTTP ${err.status}` };
      }
    }
    case 'groups list': return (await request(groups)).data;
    case 'groups create': return (await request(groups, o)).data;
    case 'groups update':
      if (o.name === undefined && o.color === undefined) throw Error('Expected --name or --color');
      return (await request(`${groups}/${id}`, o, 'PUT')).data;
    case 'groups delete': return (await request(`${groups}/${id}`, undefined, 'DELETE')).data;
    case 'channels list':
    case 'channels expiry': return channelReport(action, query, range);
    case 'channels health': {
      if (!o.all) {
        query.set('issues_only', '1');
        if (!query.has('limit')) query.set('limit', '20');
      }
      if (o.below !== undefined) {
        const threshold = Number(o.below);
        if (!o.below.trim() || !(threshold >= 0 && threshold <= 1)) throw Error('Expected --below between 0 and 1');
        query.set('below', threshold);
      }
      return channelReport(action, query, range);
    }
    case 'channels stats': {
      const top = o.top === 'all' ? Infinity : integer(o.top ?? '10', 1);
      query.set('range', range);
      return statsReport((await request(`/dashboard/stats?${query}`)).data, top);
    }
    case 'channels errors': {
      query.set('range', range);
      query.set('log_source', 'all');
      const { data, count } = await request(`/dashboard/logs?${query}`);
      const errors = (data || []).filter(r => r.status_code < 200 || r.status_code >= 300);
      return { total: count, returned: data?.length || 0, errors: errors.map(r => pick(r, 'id time channel_id channel_name log_source model status_code message')) };
    }
    case 'channels keys': {
      const { data } = await request(`${channels}/${id}/keys`);
      return data.map(keyStatus);
    }
    case 'channels append-keys': {
      const keys = fs.readFileSync(o.file, 'utf8').split(/\r?\n/).map(line => line.trim()).filter(Boolean);
      if (!keys.length) throw Error('Empty keys file');
      return (await request(`${channels}/${id}/keys`, { api_keys: keys })).data;
    }
    case 'channels usage': return (await request(`${channels}/${id}/oauth-usage`, {})).data;
    case 'channels quality': return qualityReport(o, query, range);
    case 'channels test-batch': return batchTest(o, ids);
    case 'channels test': {
      const body = { model: o.model, client_protocol: o.protocol === 'system_one' ? undefined : o.protocol || 'openai', ...testPrompt(o) };
      if (o.stream) body.stream = true;
      if (o['key-index'] !== undefined) body.key_index = integer(o['key-index']);
      const { data } = await request(`${channels}/${id}/test`, body);
      if (!data.success) process.exitCode = 1;
      return { ...testMetrics(data), ...pick(data, 'message') };
    }
    case 'channels add': return addChannels(o);
    case 'channels match': {
      const urls = o.url === undefined ? [] : [baseURL(o.url)];
      const lines = o.file === undefined ? [] : fs.readFileSync(o.file, 'utf8').split(/\r?\n/).map(s => s.trim()).filter(Boolean);
      if (o.file !== undefined && !lines.length) throw Error('Empty keys file');
      if (!urls.length && !lines.length) throw Error('Expected --url or --file');
      const keys = [...new Set(lines)];
      const { matches } = await matchChannels(urls, keys);
      const target = matches.find(c => c.url_indexes.length);
      for (const c of matches) {
        const found = new Set(c.key_indexes.map(i => keys[i]));
        c.key_indexes = lines.flatMap((key, i) => found.has(key) ? [i] : []);
      }
      return { target_id: target?.id ?? null, matches };
    }
    case 'channels create': {
      let body;
      try { body = JSON.parse(fs.readFileSync(o.file, 'utf8')); } catch (err) {
        if (err instanceof SyntaxError) throw Error('Invalid channel JSON');
        throw err;
      }
      if (!body || typeof body !== 'object' || Array.isArray(body)) throw Error('Expected one channel object');
      if (!Array.isArray(body.models) || !body.models.length) throw Error('models required for create; use channels add for existing URLs');
      return pick((await request(channels, body)).data, 'id name enabled priority group_id');
    }
    case 'channels import-keys': return importCSV(o, true);
    case 'channels import':
    case 'channels import-csv': return importCSV(o, false);
    case 'channels import-oauth': return importOAuth(o);
    case 'channels export': {
      const snapshot = await request(`${channels}/export${ids ? `?ids=${ids.join(',')}` : ''}`);
      if (!Buffer.isBuffer(snapshot)) throw Error('Expected JSON migration file');
      fs.writeFileSync(o.file, snapshot, { mode: 0o600, flag: 'wx' });
      return { file: o.file, bytes: snapshot.length };
    }
    case 'channels restore-keys': {
      const results = [];
      for (const channel_id of ids) {
        try {
          const { data } = await request(`${channels}/${channel_id}/keys-restore-auto`, {});
          results.push({ channel_id, ok: true, restored: data.restored });
        } catch (err) {
          process.exitCode = 1;
          results.push({ channel_id, error: err.message });
        }
      }
      return results;
    }
    default: return batchUpdate(action, ids, o);
  }
}

main().then(result => {
  if (result !== undefined) console.log(JSON.stringify(result, null, 2));
}).catch(err => {
  console.error([err.message, err.cause?.message].filter(Boolean).join(': '));
  process.exitCode = 1;
});
