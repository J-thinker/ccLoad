const CODEX_OAUTH_POLL_INTERVAL_MS = 1000;
const CODEX_OAUTH_MAX_POLLS = 300;
const OAUTH_CREDENTIAL_IMPORT_POLL_INTERVAL_MS = 500;
const OAUTH_CREDENTIAL_IMPORT_MAX_NETWORK_ERRORS = 10;
class OAuthCredentialImportResponseError extends Error {
  constructor(message, status = 0) {
    super(message);
    this.status = status;
  }
}
let activeCodexOAuthFlow = null;
/**
 * @brief 登录框正在跟踪的批量导入请求；关闭时仅停止页面轮询。
 */
let activeOAuthLoginImport = null;
/**
 * @brief 当前登录框未提交的独立浏览器链接，不把授权码写入浏览器存储。
 */
let oauthImportLinks = null;
let codexOAuthStopPromise = null;
let activeXAIImportFlow = null;
let xaiImportStopPromise = null;
let activeZAIKeyFlow = null;
let activeCursorImportFlow = null;
let activeCodeBuddyFileFlow = null;
let activeQoderImportFlow = null;
let activeAccioImportFlow = null;
let activeVertexImportFlow = null;
let oauthPagehideBound = false;
let activeOAuthCredentialCleanup = null;
let oauthCredentialCleanupModelLoadSequence = 0;
let oauthCredentialCleanupOptions = { models: [] };
let oauthCredentialCleanupDialogTrigger = null;
let currentOAuthCredentialJSON = '';
let currentOAuthCredential = null;
let currentOAuthCredentialInfo = null;
let currentOAuthCredentialView = 'decoded';
let currentOAuthCredentialAuthType = '';
let currentOAuthExpiry = '';
let oauthLoginDialogTrigger = null;
let oauthCredentialImportDialogTrigger = null;
const oauthUsageStateByChannelID = new Map();
const anthropicResetCreditsByChannelID = new Map();
const anthropicResetCreditsOperationByChannelID = new Map();
const anthropicResetCreditsChannelVersionByID = new Map();
const oauthUsageOperationByChannelID = new Map();
const oauthUsageLastOperationByChannelID = new Map();
let oauthUsageOperationSequence = 0;
const activeChannelUsageAutoRefreshPendingIDs = new Set();
/**
 * @brief 登录方式沿用凭证导入框的粘贴格式值，区分普通与移动端刷新令牌。
 */
const OAUTH_LOGIN_PASTE_DESCRIPTIONS = Object.freeze({
  codex: 'channels.oauth.rtDescription',
  'codex-mobile': 'channels.codex.mobileRTDescription',
  json: 'channels.codex.authJSONDescription',
  antigravity: 'channels.oauth.rtDescription',
  personalAccessToken: 'channels.codex.personalAccessTokenDescription',
  anthropic: 'channels.oauth.rtDescription',
  'anthropic-cookie': 'channels.anthropic.cookieDescription',
  'anthropic-setup-cookie': 'channels.anthropic.cookieDescription',
  'anthropic-setup': 'channels.anthropic.setupDescription',
  'anthropic-json': 'channels.anthropic.jsonDescription'
});
/**
 * @brief 登录与独立导入共用的假凭据。重复字符仅展示长度，不作为令牌校验规则。
 */
const OAUTH_PASTE_EXAMPLES = Object.freeze({
  codex: `rt_${'0'.repeat(96)}`,
  'codex-mobile': `rt_${'1'.repeat(96)}`,
  personalAccessToken: `at-${'0'.repeat(64)}`,
  anthropic: `sk-ant-ort01-${'0'.repeat(86)}`,
  'anthropic-cookie': `sk-ant-sid01-${'0'.repeat(128)}`,
  'anthropic-setup-cookie': `sk-ant-sid01-${'1'.repeat(128)}`,
  'anthropic-setup': `sk-ant-oat01-${'0'.repeat(86)}`,
  antigravity: `1//${'0'.repeat(100)}`,
  refresh_token: '0'.repeat(128),
  sso: `sso=${'0'.repeat(128)}`
});

/**
 * @brief 离线生成的公开测试密钥，未关联任何服务账号。Vertex 在兑换前会解析完整的 PKCS#8。
 */
const VERTEX_EXAMPLE_PEM = `-----BEGIN PRIVATE KEY-----
MIIEvgIBADANBgkqhkiG9w0BAQEFAASCBKgwggSkAgEAAoIBAQCSEP6dA5mM67n/
Sc7dERwJchlM+qtKVTDpQrLWbVW1fErrhfvqIECx9eNu3wucSsjpDNRi9o9qYnGg
DNdS4WhxDX6ZYMq+PU7cpX9mSqvpJJNbEfWQMoDRSy24n4EEdQM2AYA3ve2sH2Qe
1GGYswfm5QKMWmGN8fcO8WOoLhLz4nza/HkCrqmr9Axmjl6LQcqOd/O1FUN3g8XD
O9iXiKKbku4HlwhwZXGlOtGP9a9+/3dt8bTdpuguwXZPliHyPI7w64fmjwnitMHt
GpPHCHFrzgvgPK6kQ+BRnXepLdoNlxJTfKtgCMXUaVzGuTXNDjZWLUg1DuBQ+J/v
4K/T73e1AgMBAAECggEAB1VwGz0TiBZL0+wGRWY3BKhkac+KKyTE3GlbZlW+AGs5
rcKf59zvsp+4aBgt0o6UsNLSlRdxEvPXZaRPaVtk7YwyZ4wLEestGvn6QA4OvJl4
BpILxM4sVpXSOVtU1H71htAjemkAVmyLD9s0/UA77NVhv99H16Mm9uqayNZrYDBT
Daf7GFaBZ2w9O2OizQ1MKxoJ2hpLv1P6d8+lJfUiH6+CpY41hhrOcDyRPFsFhM2z
Qw8EMNcWJWa+fLmMrk/s8TfG5dZwR4r8vKyje2KW0rzj5gHCDgioXHBh2bZleSNX
BsMpe67FETDou/wRvs9+Qi/zqOTnwWZbTeghmhNerwKBgQDE5r5Dad7Cc0iOfea8
MeKkxzAMVUVYwmYN9OdnZq0D6SbmXa20bKxEc9gLm3Xl41+uR5UyQ5fg8qu6hnHx
sYP2uHCHvQAN7ScEab2u/qAN/+fO1pXLvdAYiZMzlPvZzhs+iCAOmqI9GM8Sfw4n
11cGLi+pd7fJ1YjwqWXm94ICfwKBgQC96EJaI1OjYrWh9YCGZ4YHwW4Hfpv/Rp93
A+LbkvECLZGK3ipI51bzdlDhqGQZwVcJtBc/vnx+WNcm/wPK0A8MmQ1BT4mbX004
9/6MokfGKazZu/7ffkMMCwuuxhqlh+QQ79/DfRDlZTU77yW6D+pf/S86s35Tfgip
dW/QbjADywKBgQCDytZrFP/vM27LQWYhbVqAZHq6ppCmGmhoyxXgVg9UYMiSxP0x
mNOtdcST8Fh3qTsv0eYBINEV1hgv3zGBTwo/J7DaihzxNV06TPSTnwbOmA02mtbk
6oXRBrSqf/wbCyOdNUwPul0BfAuOG9EDxdUP4/Yu/lzcEbt5Kkl00RIKTQKBgQCW
h7/wiwgE/n1Sv7L81ppbE2wP7L/ifSxxvlbYDYWUYGJ5XNjPqPA3U5WRCVUvRR2k
x2eWU3uC+xCwDHwJCxqitb7YAh/lVIl1mr3e49NYtDga7vV8WizzIt5DzyvYAfs5
oaoQ3tXBv5OOymVxMqRpKduCAD0mGUTsbfYPlQfiOQKBgERlQod6yBZXOpZbaXHl
IENTgIAyYQpGz/ngv1yKEMBhlGRePPgM/A/WmmgGluntt+ongucj2b+cP8IvYJXY
LKASVfA8sR72NHiLB01O1Ehg/mhRU1hbJ+giu30U5+O/V9R0IeEhEsOc/b3yU4tH
ZlpUi1l6oeelCzoRkaIn2peN
-----END PRIVATE KEY-----
`;

/**
 * @brief 仅展示 JWT 的三段结构，签名固定为全零，不可用于认证。
 * @param claims 示例令牌的公开字段
 * @return 带过期时间的假 JWT
 */
function oauthExampleJWT(claims) {
  const payload = btoa(JSON.stringify({ ...claims, exp: 1735693200 }))
    .replace(/=/g, '').replace(/\+/g, '-').replace(/\//g, '_');
  return `eyJhbGciOiJSUzI1NiIsInR5cCI6IkpXVCJ9.${payload}.${'A'.repeat(342)}`;
}

/**
 * @brief 按提供商生成带必填标记的 JSON 示例，地区与登录框选择一致。
 * @param provider 自动识别时以 Codex auth.json 为例
 * @param region Accio 和 Qoder 的账户地区
 * @return 使用假值、保留 JSON 转义的示例文本
 */
function oauthJSONExample(provider, region) {
  const accountID = '00000000-0000-4000-8000-000000000000';
  const expired = '2025-01-01T01:00:00Z';
  const project = 'ccload-000000';
  const email = `vertex-000@${project}.iam.gserviceaccount.com`;
  const format = value => JSON.stringify(value, null, 2);
  switch (provider) {
    case 'accio': return format({ ...(region ? { type: 'accio', region } : { '*type': 'accio', '*region': 'cn' }), '*access_token': '0'.repeat(96),
      refresh_token: '1'.repeat(96), device_id: accountID, expires_at: 1735693200 });
    case 'qoder': return format({ '*type': 'qoder', '*region': region || 'cn', '*pat': '0'.repeat(64) });
    case 'codebuddy': return format({
      '*auth': { '*accessToken': oauthExampleJWT({ sub: '0000000000' }), refreshToken: '0'.repeat(96), expiresAt: 1735693200000 },
      account: { uid: '0000000000', nickname: 'User000' }
    });
    case 'anthropic': return format({ '*claudeAiOauth': {
      accessToken: OAUTH_PASTE_EXAMPLES['anthropic-setup'], '*refreshToken': OAUTH_PASTE_EXAMPLES.anthropic,
      expiresAt: 1735693200000,
      scopes: ['org:create_api_key', 'user:profile', 'user:inference', 'user:sessions:claude_code', 'user:mcp_servers', 'user:file_upload', 'user:plugins'],
      subscriptionType: 'pro', rateLimitTier: 'default_claude_pro'
    } });
    case 'antigravity': return format({ '*type': 'antigravity', '*refresh_token': OAUTH_PASTE_EXAMPLES.antigravity,
      access_token: `ya29.${'0'.repeat(180)}`, expired, project_id: project });
    case 'xai': return format({ '*type': 'xai', '*access_token': oauthExampleJWT({ sub: accountID }),
      '*refresh_token': OAUTH_PASTE_EXAMPLES.refresh_token, '*expired': expired });
    case 'vertex': return format({ '*type': 'service_account', '*project_id': project, private_key_id: '0'.repeat(40),
      '*private_key': VERTEX_EXAMPLE_PEM, '*client_email': email, client_id: '0'.repeat(21),
      auth_uri: 'https://accounts.google.com/o/oauth2/auth', token_uri: 'https://oauth2.googleapis.com/token',
      auth_provider_x509_cert_url: 'https://www.googleapis.com/oauth2/v1/certs',
      client_x509_cert_url: `https://www.googleapis.com/robot/v1/metadata/x509/${encodeURIComponent(email)}`,
      universe_domain: 'googleapis.com' });
    default: return format({ auth_mode: 'chatgpt', OPENAI_API_KEY: null, '*tokens': {
      id_token: oauthExampleJWT({ email: '000000@invalid.invalid' }),
      '*access_token': oauthExampleJWT({ exp: 1893456000, email: '000000@invalid.invalid', 'https://api.openai.com/auth': { chatgpt_account_id: accountID } }),
      refresh_token: OAUTH_PASTE_EXAMPLES.codex, account_id: accountID
    }, last_refresh: '2025-01-01T00:00:00Z' });
  }
}

/**
 * @brief 独立导入框按粘贴格式更新说明；只有 JSON 示例跟随认证类型。
 */
function syncOAuthImportExample() {
  const input = document.getElementById('oauthCredentialImportText');
  const hint = document.getElementById('oauthCredentialTextHint');
  if (!input || !hint) return;
  const mode = document.getElementById('oauthCredentialPasteMode')?.value || 'json';
  const provider = document.getElementById('oauthImportProviderSelect')?.value || 'auto';
  const jsonKey = provider === 'codex' ? OAUTH_LOGIN_PASTE_DESCRIPTIONS.json
    : provider === 'anthropic' ? OAUTH_LOGIN_PASTE_DESCRIPTIONS['anthropic-json']
    : `channels.oauth.jsonHint.${provider}`;
  const key = mode === 'json' ? jsonKey : OAUTH_LOGIN_PASTE_DESCRIPTIONS[mode];
  document.getElementById('oauthCredentialJSONHint').hidden = mode !== 'json';
  input.placeholder = mode === 'json' ? oauthJSONExample(provider) : OAUTH_PASTE_EXAMPLES[mode];
  hint.setAttribute('data-i18n', key);
  hint.textContent = window.t(key);
}

/**
 * @brief 回调只展示格式，实际提交时需保留本次授权生成的 state。
 */
const OAUTH_EXAMPLE_STATE = 'A'.repeat(43);
const GOOGLE_EXAMPLE_CODE = `4/0A${'0'.repeat(70)}`;

/**
 * @brief 各提供商的授权会话与回调示例。
 */
const OAUTH_PROVIDER_CONFIGS = Object.freeze({
  accio: Object.freeze({ provider: 'accio', label: 'Accio', i18n: 'channels.accio', callbackPlaceholder: `http://localhost:14567/auth/callback-accio?code=${'0'.repeat(64)}&state=${OAUTH_EXAMPLE_STATE}`, pollOnly: false }),
  qoder: Object.freeze({ provider: 'qoder', label: 'Qoder', i18n: 'channels.qoder', callbackPlaceholder: '', pollOnly: true }),
  codebuddy: Object.freeze({
    provider: 'codebuddy', label: 'CodeBuddy', i18n: 'channels.codebuddy',
    callbackPlaceholder: '', pollOnly: true
  }),
  'codebuddy-international': Object.freeze({
    provider: 'codebuddy-international', label: 'CodeBuddy International', i18n: 'channels.codebuddyInternational',
    callbackPlaceholder: '', pollOnly: true
  }),
  codex: Object.freeze({
    provider: 'codex', label: 'Codex', i18n: 'channels.codex',
    callbackPlaceholder: `http://localhost:1455/auth/callback?code=${'0'.repeat(64)}&state=${OAUTH_EXAMPLE_STATE}`
  }),
  antigravity: Object.freeze({
    provider: 'antigravity', label: 'Antigravity', i18n: 'channels.antigravity',
    callbackPlaceholder: `http://localhost:51121/oauth-callback?code=${encodeURIComponent(GOOGLE_EXAMPLE_CODE)}&state=${OAUTH_EXAMPLE_STATE}`
  }),
  xai: Object.freeze({
    provider: 'xai', label: 'xAI', i18n: 'channels.xai',
    callbackPlaceholder: `http://127.0.0.1:56121/callback?code=${'0'.repeat(64)}&state=${OAUTH_EXAMPLE_STATE}`
  }),
  gemini: Object.freeze({
    provider: 'gemini', label: 'Gemini', i18n: 'channels.gemini',
    callbackPlaceholder: `http://localhost:1455/auth/callback?code=${encodeURIComponent(GOOGLE_EXAMPLE_CODE)}&state=${OAUTH_EXAMPLE_STATE}`, authorizationCode: true
  }),
  anthropic: Object.freeze({
    provider: 'anthropic', label: 'Anthropic', i18n: 'channels.anthropic',
    callbackPlaceholder: `${'0'.repeat(43)}#${OAUTH_EXAMPLE_STATE}`, authorizationCode: true
  }),
  // Z.ai (ZCode) approves in the browser and ccLoad polls for the result, so
  // there is no callback for the administrator to paste back.
  zai: Object.freeze({
    provider: 'zai', label: 'Z.ai', i18n: 'channels.zai',
    callbackPlaceholder: '', pollOnly: true
  })
});

function formatCodexPlanBadgeText(planType, subscriptionActiveUntil) {
  const plan = String(planType || '').trim();
  if (!plan) return '';
  const label = typeof codexPlanLabel === 'function' ? codexPlanLabel(plan) : plan;
  const date = String(subscriptionActiveUntil || '').trim().match(/^(\d{4}-\d{2}-\d{2})/);
  return date ? `${label} · ${date[1]}` : label;
}

function buildOAuthCredentialView() {
  if (!currentOAuthCredential) return null;
  if (currentOAuthCredentialView !== 'decoded' || !currentOAuthCredentialInfo) {
    return currentOAuthCredential;
  }
  return { ...currentOAuthCredential, id_token: currentOAuthCredentialInfo };
}

function updateOAuthCredentialViewControls() {
  document.querySelectorAll('[data-codex-credential-view]').forEach(button => {
    const active = button.dataset.codexCredentialView === currentOAuthCredentialView;
    button.classList.toggle('active', active);
    button.setAttribute('aria-pressed', String(active));
  });
}

function renderCurrentOAuthCredential() {
  const content = document.getElementById('codexCredentialContent');
  const displayedCredential = buildOAuthCredentialView();
  currentOAuthCredentialJSON = displayedCredential ? JSON.stringify(displayedCredential, null, 2) : '';
  updateOAuthCredentialViewControls();
  if (!content) return;

  content.removeAttribute?.('data-highlighted');
  content.classList?.remove('hljs');
  content.textContent = currentOAuthCredentialJSON;
  if (!currentOAuthCredentialJSON || typeof window === 'undefined' || !window.hljs?.highlightElement) return;

  try {
    content.classList?.add('language-json');
    window.hljs.highlightElement(content);
  } catch (error) {
    console.warn('Failed to highlight Codex credential JSON', error);
  }
}

// 各提供商凭证的到期字段不同：expired 为 RFC3339，expires_at 为秒或毫秒时间戳
function oauthCredentialExpiryMs(credential) {
  const expired = Date.parse(String(credential?.expired || ''));
  if (Number.isFinite(expired)) return expired;
  const raw = credential?.expires_at;
  const numeric = Number(raw);
  if (raw !== '' && raw !== null && Number.isFinite(numeric) && numeric > 0) {
    return numeric < 1e12 ? numeric * 1000 : numeric;
  }
  const parsed = Date.parse(String(raw || ''));
  return Number.isFinite(parsed) ? parsed : 0;
}

function formatOAuthCredentialTime(ms) {
  const date = new Date(ms);
  if (!ms || Number.isNaN(date.getTime())) return '';
  const pad = value => String(value).padStart(2, '0');
  return `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())} ${pad(date.getHours())}:${pad(date.getMinutes())}`;
}

function oauthCredentialExpiryState(credential, nowMs = Date.now()) {
  const expiresAt = oauthCredentialExpiryMs(credential);
  if (!expiresAt) return null;
  const remaining = expiresAt - nowMs;
  if (remaining <= 0) return { expiresAt, tone: 'expired', text: window.t('channels.oauthCredential.expired') };
  const text = typeof formatRemainingStatusTime === 'function'
    ? formatRemainingStatusTime(
      remaining,
      'channels.oauthCredential.secondsUntilExpiry',
      'channels.oauthCredential.minutesUntilExpiry',
      'channels.oauthCredential.hoursMinutesUntilExpiry',
      'channels.oauthCredential.daysHoursUntilExpiry'
    )
    : formatOAuthCredentialTime(expiresAt);
  return { expiresAt, tone: remaining < 60 * 60 * 1000 ? 'warning' : 'ok', text };
}

/**
 * @brief 按认证能力生成非空的凭证概要行。
 * @param authType 渠道认证类型。
 * @param credential 已解析私有凭证，可为空。
 * @param credentialInfo 后端提供的安全凭证能力摘要。
 * @param expiry 预先解析的凭证有效期状态。
 * @return 返回用于概要展示的行数组。
 * @details Loomy 使用 user_id 显示账号，不把缺少 refresh_token 误报为缺失能力。
 */
function oauthCredentialSummaryRows(authType, credential, credentialInfo, expiry) {
  const t = key => window.t(`channels.oauthCredential.${key}`);
  const provider = typeof channelAuthTypeFilterLabel === 'function' ? channelAuthTypeFilterLabel(authType) : authType;
  const rawPlan = String(credential.plan_type || credentialInfo?.plan_type || credential.subscription_tier || '').trim();
  const plan = rawPlan && authType === 'codex_oauth' && typeof codexPlanLabel === 'function' ? codexPlanLabel(rawPlan) : rawPlan;
  const refreshToken = String(credential.refresh_token || '').trim();
  const lastRefresh = formatOAuthCredentialTime(Date.parse(String(credential.last_refresh || '')));
  return [
    { label: t('account'), value: credential.email || credential.email_address || '' },
    { label: t('provider'), value: provider },
    { label: t('plan'), value: plan, pill: true },
    {
      label: 'Access Token',
      value: expiry ? formatOAuthCredentialTime(expiry.expiresAt) : '',
      note: expiry?.text || '',
      tone: expiry?.tone || ''
    },
    // Loomy 使用不可续期的 session，不将无 refresh token 显示成缺少配置。
    { label: 'Refresh Token', value: authType === 'loomy_session' ? '' : (refreshToken ? t('refreshTokenAuto') : t('refreshTokenMissing')) },
    { label: t('lastRefresh'), value: lastRefresh },
    {
      label: t('accountId'),
      value: credential.account_id || credentialInfo?.chatgpt_account_id || credential.user_id || credential.project_id || '',
      mono: true
    }
  ].filter(row => String(row.value || '').trim());
}

// 凭证概要：左侧键值卡片 + 标题旁的 Access Token 到期提示，JSON 原文仍在右侧代码面板
function renderOAuthCredentialSummary() {
  if (typeof document === 'undefined') return;
  const summary = document.getElementById('oauthCredentialSummary');
  const pill = document.getElementById('oauthCredentialExpiryPill');
  const credential = currentOAuthCredential;
  const expiry = credential ? oauthCredentialExpiryState(currentOAuthExpiry ? { expired: currentOAuthExpiry } : credential) : null;
  if (pill) {
    pill.hidden = !expiry;
    pill.textContent = expiry ? `Access Token ${expiry.text}` : '';
    if (pill.dataset) pill.dataset.tone = expiry?.tone || '';
  }
  if (!summary || typeof summary.replaceChildren !== 'function') return;
  if (!credential) {
    summary.replaceChildren();
    summary.hidden = true;
    return;
  }
  const rows = oauthCredentialSummaryRows(currentOAuthCredentialAuthType, credential, currentOAuthCredentialInfo, expiry);
  summary.replaceChildren(...rows.map(row => {
    const item = document.createElement('div');
    item.className = 'oauth-credential-summary__row';
    const term = document.createElement('dt');
    term.textContent = row.label;
    const value = document.createElement('dd');
    if (row.pill) {
      const badge = document.createElement('span');
      badge.className = 'oauth-credential-summary__pill';
      badge.textContent = row.value;
      value.append(badge);
    } else {
      value.textContent = row.value;
    }
    if (row.mono) value.classList.add('oauth-credential-summary__mono');
    if (row.note) {
      const note = document.createElement('span');
      note.className = 'oauth-credential-summary__note';
      note.dataset.tone = row.tone;
      note.textContent = row.note;
      value.append(document.createElement('br'), note);
    }
    item.append(term, value);
    return item;
  }));
  summary.hidden = rows.length === 0;
}

function renderOAuthCredential(credential, credentialInfo = null, view = 'decoded') {
  currentOAuthCredential = credential || null;
  currentOAuthCredentialInfo = credentialInfo || null;
  currentOAuthCredentialView = view === 'raw' ? 'raw' : 'decoded';
  renderCurrentOAuthCredential();
  renderOAuthCredentialSummary();
}

function setOAuthCredentialView(view) {
  currentOAuthCredentialView = view === 'raw' ? 'raw' : 'decoded';
  renderCurrentOAuthCredential();
}

async function copyOAuthCredential(copier = window.copyToClipboard) {
  if (!currentOAuthCredentialJSON) throw new Error('OAuth credential is empty');
  if (typeof copier !== 'function') throw new Error('Clipboard is unavailable');
  await copier(currentOAuthCredentialJSON);
}

/**
 * @brief 按渠道认证能力切换凭证、Key、续期与额度编辑状态。
 * @param authType 渠道认证类型。
 * @param credential 已解析的私有凭证，默认无凭证。
 * @param channel 当前渠道快照，创建模式可为空。
 * @param credentialInfo 后端提供的凭证能力摘要，可为空。
 * @param credentialView 凭证显示模式，默认 decoded。
 * @note 修改编辑器 DOM 与只读状态；凭证支持和额度查询支持分别判断。
 */
function applyChannelAuthEditorMode(
  authType,
  credential = null,
  channel = null,
  credentialInfo = null,
  credentialView = 'decoded'
) {
  const codexOAuth = authType === 'codex_oauth';
  const codexStaticToken = codexOAuth && (credential?.auth_mode === 'personalAccessToken' || (credential?.access_token && !credential.refresh_token));
  const xaiOAuth = authType === 'xai_oauth';
  const anthropicOAuth = authType === 'anthropic_oauth';
  const zaiOAuth = authType === 'zai_oauth';
  syncZAIOptions(authType, credential, channel, freeFirst => {
    if (currentOAuthCredential) renderOAuthCredential({ ...currentOAuthCredential, free_first: freeFirst }, currentOAuthCredentialInfo, currentOAuthCredentialView);
  });
  const credentialVisible = isCredentialChannelAuthType(authType);
  const oauth = credentialVisible;
  const keyHeader = document.getElementById('channelAPIKeyHeader');
  const keyTable = document.getElementById('channelAPIKeyTable');
  const hiddenKey = document.getElementById('channelApiKey');
  const importButton = document.getElementById('importKeysBtn');
  const addButton = document.getElementById('addKeyBtn');
  const batchDeleteButton = document.getElementById('batchDeleteKeysBtn');
  const selectAll = document.getElementById('selectAllKeys');
  const credentialTab = document.getElementById('codexCredentialTab');
  const credentialViewDescription = document.getElementById('codexCredentialViewDescription');
  const credentialViewSwitch = document.getElementById('codexCredentialViewSwitch');
  const credentialRefreshButton = document.getElementById('codexCredentialRefreshButton');
  const planBadge = document.getElementById('channelCodexPlanBadge');
  const planType = codexOAuth
    ? String(credential?.plan_type || channel?.codex_plan_type || '').trim()
    : (anthropicOAuth
        ? String(credential?.plan_type || channel?.anthropic_plan_type || '').trim()
        : String(channel?.xai_subscription_tier || '').trim());
  const planBadgeText = codexOAuth
    ? formatCodexPlanBadgeText(planType, channel?.codex_subscription_active_until)
    : ((xaiOAuth || anthropicOAuth) ? planType : '');
  if (planBadge) {
    planBadge.textContent = planBadgeText;
    planBadge.hidden = !planBadgeText;
    const planTone = typeof oauthPlanBadgeTone === 'function' ? oauthPlanBadgeTone(authType, planType) : '';
    ['plus', 'pro', 'team'].forEach(tone => {
      planBadge.classList?.toggle(`ch-oauth-plan-badge--${tone}`, Boolean(planBadgeText) && tone === planTone);
    });
  }
  // xAI OAuth now receives a masked synthetic Key row from the editor API so
  // its channel-level multiplier remains editable. Keep the empty create form
  // uncluttered until such a row exists.
  const hasOAuthSyntheticKey = typeof inlineKeyTableData !== 'undefined' &&
    Array.isArray(inlineKeyTableData) &&
    inlineKeyTableData.some(row => String(row?.api_key || '').trim() !== '');
  const hideXAIKeySurface = xaiOAuth && !hasOAuthSyntheticKey;
  if (keyHeader) keyHeader.hidden = hideXAIKeySurface;
  if (keyTable) keyTable.hidden = hideXAIKeySurface;
  if (hiddenKey) {
    hiddenKey.required = !oauth;
    if (oauth) hiddenKey.value = '';
  }
  if (importButton) importButton.disabled = oauth;
  if (addButton) addButton.disabled = oauth;
  if (batchDeleteButton) batchDeleteButton.disabled = oauth;
  if (selectAll) selectAll.disabled = oauth;
  if (credentialTab) credentialTab.hidden = !credentialVisible;
  const credentialPanel = document.getElementById('advancedSettingsPanelCredential');
  if (credentialPanel) credentialPanel.hidden = !credentialVisible;
  const supportsQuotaOutput = codexOAuth || anthropicOAuth;
  const quotaPassthroughField = document.getElementById('channelOAuthQuotaPassthroughField');
  if (quotaPassthroughField) quotaPassthroughField.hidden = !supportsQuotaOutput;
  const quotaPassthrough = document.getElementById('channelOAuthQuotaPassthrough');
  if (quotaPassthrough) {
    quotaPassthrough.disabled = !supportsQuotaOutput;
    if (!supportsQuotaOutput) quotaPassthrough.checked = false;
  }
  if (credentialViewDescription) credentialViewDescription.hidden = !codexOAuth;
  if (credentialViewSwitch) credentialViewSwitch.hidden = !codexOAuth;
  if (credentialRefreshButton) {
    credentialRefreshButton.hidden = !oauthCredentialRefreshTarget(authType) || Boolean(
      codexStaticToken || (anthropicOAuth && credential?.setup_token) || (authType === 'qoder_oauth' && !credential?.refresh_token && !credential?.pat) || (['codebuddy_oauth', 'accio_oauth'].includes(authType) && !credential?.refresh_token) || (zaiOAuth && !String(credential?.access_token || '').trim())
    );
  }
  currentOAuthCredentialAuthType = authType;
  currentOAuthExpiry = channel?.oauth_expires_at || '';
  renderOAuthCredential(
    credentialVisible ? credential : null,
    codexOAuth ? credentialInfo : null,
    credentialView
  );

  document.querySelectorAll('#inlineKeyTableBody .inline-key-input').forEach(input => {
    input.readOnly = oauth;
  });
  document.querySelectorAll('#inlineKeyTableBody .inline-key-note-input').forEach(input => {
    input.readOnly = oauth;
  });
  document.querySelectorAll('#inlineKeyTableBody [data-action="delete"], #inlineKeyTableBody [data-action="toggle-disabled"]').forEach(button => {
    button.hidden = false;
    button.disabled = oauth;
  });
  const sortButton = document.getElementById('sortKeysBtn');
  if (sortButton) sortButton.disabled = oauth || getValidInlineKeyRows().length < 2;
}

function oauthProviderConfig(provider = 'codex') {
  return OAUTH_PROVIDER_CONFIGS[provider] || OAUTH_PROVIDER_CONFIGS.codex;
}

function normalizeCodeBuddyEdition(edition = 'domestic') {
  return edition === 'international' || edition === 'codebuddy-international'
    ? 'international' : 'domestic';
}

function codeBuddyEdition() {
  if (typeof document === 'undefined') return 'domestic';
  return normalizeCodeBuddyEdition(document.getElementById('codebuddyOAuthEdition')?.value);
}

function codeBuddyOAuthProvider(edition = undefined) {
  return normalizeCodeBuddyEdition(edition === undefined ? codeBuddyEdition() : edition) === 'international'
    ? 'codebuddy-international' : 'codebuddy';
}

function selectedOAuthProvider(provider = (typeof document !== 'undefined'
  ? document.getElementById('oauthProviderSelect')?.value : '') || 'codex') {
  return provider === 'codebuddy' ? codeBuddyOAuthProvider() : oauthProviderConfig(provider).provider;
}

/**
 * @brief 通过公共状态组件更新渠道凭证提示。
 * @param message 提示文本；空值隐藏提示。
 * @param kind 提示级别，空值使用默认样式。
 * @note 原地更新状态节点的文本和样式。
 */
function setCodexAuthStatus(message, kind = '') {
  setOAuthStatus(document.getElementById('codexAuthStatus'), message, kind);
}

/**
 * @brief 统一更新认证状态提示，保持隐藏状态与级别样式一致。
 * @param status 目标 DOM 状态节点；为空时不操作。
 * @param message 纯文本提示；空值隐藏节点。
 * @param kind 提示级别，写入 data-kind。
 * @note 使用 textContent，禁止把上游消息作为 HTML 注入。
 */
function setOAuthStatus(status, message, kind = '') {
  if (!status) return;
  status.textContent = message || '';
  status.hidden = !message;
  status.dataset.kind = kind;
}

function codexOAuthDelay(ms, signal = undefined) {
  return new Promise((resolve, reject) => {
    if (signal?.aborted) {
      reject(new DOMException('Aborted', 'AbortError'));
      return;
    }
    const timer = setTimeout(() => {
      signal?.removeEventListener?.('abort', onAbort);
      resolve();
    }, ms);
    const onAbort = () => {
      clearTimeout(timer);
      reject(new DOMException('Aborted', 'AbortError'));
    };
    signal?.addEventListener?.('abort', onAbort, { once: true });
  });
}

/**
 * @brief 更新 Codex 登录对话框的公共认证状态。
 * @param message 纯文本提示；空值隐藏。
 * @param kind 提示级别，空值使用默认样式。
 * @note 修改对应对话框的状态节点。
 */
function setCodexOAuthDialogStatus(message, kind = '') {
  setOAuthStatus(document.getElementById('oauthLoginDialogStatus'), message, kind);
}

/**
 * @brief 更新发起导入的对话框状态。
 * @param message 纯文本提示；空值隐藏。
 * @param kind 提示级别，空值使用默认样式。
 * @param prefix 导入框或登录框的节点前缀。
 * @note 修改导入状态节点。
 */
function setOAuthCredentialImportStatus(message, kind = '', prefix = 'oauthCredentialImport') {
  setOAuthStatus(document.getElementById(`${prefix}Status`), message, kind);
}

function getOAuthCredentialImportProgressElements(prefix = 'oauthCredentialImport') {
  return {
    container: document.getElementById(`${prefix}Progress`),
    progress: document.getElementById(`${prefix}ProgressBar`),
    counter: document.getElementById(`${prefix}ProgressCounter`),
    detail: document.getElementById(`${prefix}ProgressDetail`),
    counts: document.getElementById(`${prefix}ProgressCounts`),
    errors: document.getElementById(`${prefix}Errors`),
    errorList: document.getElementById(`${prefix}ErrorList`)
  };
}

function resetOAuthCredentialImportProgress(prefix = 'oauthCredentialImport') {
  const { container, progress, counter, detail, counts, errors, errorList } =
    getOAuthCredentialImportProgressElements(prefix);
  if (container) container.hidden = true;
  if (progress) {
    progress.max = 1;
    progress.value = 0;
  }
  if (counter) counter.textContent = '';
  if (detail) detail.textContent = '';
  if (counts) counts.textContent = '';
  if (errors) errors.hidden = true;
  errorList?.replaceChildren();
}

/**
 * @brief 在登录框的 xAI 编辑表单与共用导入进度之间切换。
 * @param state 编辑、导入中或结果状态
 * @param textarea xAI 凭证输入框
 * @param button 提交按钮，省略时使用登录框主按钮
 */
function setXAICredentialImportView(state, textarea, button) {
  if (typeof document === 'undefined') return;
  const secretField = document.getElementById('xaiCredentialSecretField');
  const method = document.getElementById('xaiOAuthMethod');
  const submitButton = button || document.getElementById('oauthAuthorizeButton');
  const { container, detail } = getOAuthCredentialImportProgressElements('oauthLoginDialog');
  const showingResult = state === 'importing' || state === 'result';

  if (secretField) secretField.hidden = showingResult;
  if (method) method.disabled = state === 'importing';
  if (submitButton) submitButton.hidden = showingResult;
  if (state === 'importing') {
    if (container) container.hidden = false;
    if (detail) detail.textContent = window.t('channels.xai.importing');
    container?.focus?.();
  } else if (state === 'edit') {
    resetOAuthCredentialImportProgress('oauthLoginDialog');
    textarea?.removeAttribute?.('aria-invalid');
  }
}

/**
 * @brief 复用凭据概要的一小时预警阈值，按浏览器本地时间展示访问令牌期限。
 * @param timestamp 服务端解析的 UTC 时间
 * @return 带状态的到期文案和色调；未知时为 null
 */
function oauthExpiryLabel(timestamp) {
  const state = oauthCredentialExpiryState({ expired: timestamp });
  if (!state) return null;
  return { tone: state.tone, text: window.t(`channels.oauth.expiry.${state.tone}`, {
    time: formatOAuthCredentialTime(state.expiresAt)
  }) };
}

/**
 * @brief 过滤上游或异常响应可能回显的授权信息；结果只写入文本节点。
 * @param value 错误、文件名或账号标识
 * @return 脱敏后的字符串
 */
function safeImportText(value) {
  return String(value || '').replace(/\b(?:Bearer\s+|(?:[\w-]*token|session_?key|api_?key|authorization_code|password|client_secret|sso)["']?\s*[:=]\s*["']?)(?!HTTP\s)[^\s"',;}&]+|\b(?:sk-|at-|rt-)[\w.-]+|\b[\w-]+\.[\w-]{10,}\.[\w-]+|https?:\/\/[^/\s@]+@/gi, '[redacted]');
}

/**
 * @brief 单账号接口的错误也可能含无前缀的密钥；只对提交内容做精确替换，不保留原文。
 * @param url 原单项接口
 * @param options 请求选项，body 为已验证的 JSON
 * @return 渠道结果，失败时仅抛出净化后的提示
 */
async function fetchSingleImport(url, options) {
  const redact = value => {
    let message = safeImportText(value);
    JSON.parse(options.body, (key, field) => {
      if (typeof field === 'string' && field && /(?:token|key|secret|pat|password|cookie|session|proxy_url)$/i.test(key)) {
        message = message.replaceAll(field, '[redacted]');
      }
      return field;
    });
    return message;
  };
  try {
    const result = await fetchDataWithAuth(url, options);
    if (result?.channel_name) result.channel_name = redact(result.channel_name);
    return result;
  } catch (error) {
    throw new Error(redact(error?.message || window.t('channels.oauth.importFailed')));
  }
}

/**
 * @brief 展示单账号接口返回的新建或更新结果，不改变提供商的保存语义。
 * @param result 单项成功响应；失败时为空
 * @param error 可供用户查看的错误提示
 */
function showSingleImportResult(result, error = '') {
  const prefix = 'oauthLoginDialog';
  resetOAuthCredentialImportProgress(prefix);
  const status = error ? 'failed' : result?.created === false ? 'updated' : 'created';
  const message = error || [window.t(`channels.oauth.progressStatus.${status}`), result?.channel_name].filter(Boolean).join(' · ');
  setCodexOAuthDialogStatus(safeImportText(message), error ? 'error' : 'success');
  const { container, progress, counter, detail } = getOAuthCredentialImportProgressElements(prefix);
  if (container) container.hidden = false;
  if (progress) progress.value = 1;
  if (counter) counter.textContent = '1 / 1';
  if (detail) detail.textContent = window.t('channels.oauth.progressComplete');
  appendOAuthCredentialImportIssue({ file_name: '#1', channel_name: result?.channel_name, status, error, expires_at: result?.expires_at }, prefix);
}

/**
 * @brief 两个弹窗与 xAI 流共用逐条结果；诊断只作为文本展示。
 * @param result 不含原始凭证的单项结果
 * @param prefix 目标对话框控件前缀
 */
function appendOAuthCredentialImportIssue(result, prefix = 'oauthCredentialImport') {
  if (!result) return;
  const { errors, errorList } = getOAuthCredentialImportProgressElements(prefix);
  if (!errors || !errorList) return;
  const status = result.status || 'failed';
  let reason = result.error || result.channel_name;
  if (result.expires_at && reason?.endsWith(` (${result.expires_at})`)) {
    reason = reason.slice(0, -result.expires_at.length - 3);
  }
  if (status === 'skipped' && !result.error) {
    reason = result.channel_name
      ? window.t('channels.oauth.progressSkippedExisting', { channel: result.channel_name })
      : window.t('channels.oauth.progressSkippedUnknown');
  }
  const expiry = oauthExpiryLabel(result.expires_at);
  const item = document.createElement('li');
  item.className = `import-result-${status}`;
  if (expiry && expiry.tone !== 'ok') item.className += ` import-result-${expiry.tone}`;
  const previous = result.previous_expiry && window.t('channels.oauth.expiry.refreshed', {
    time: formatOAuthCredentialTime(Date.parse(result.previous_expiry))
  });
  const detail = window.t('channels.oauth.progressErrorItem', {
    file: safeImportText(result.file_name), error: safeImportText(reason)
  });
  item.textContent = [window.t(`channels.oauth.progressStatus.${status}`), detail, previous, expiry?.text].filter(Boolean).join(' · ');
  errorList.append(item);
  errors.hidden = false;
}

function updateOAuthCredentialImportProgress(event, prefix = 'oauthCredentialImport') {
  if (!event || typeof event !== 'object') return;
  const { container, progress, counter, detail, counts } = getOAuthCredentialImportProgressElements(prefix);
  const total = Math.max(0, Number(event.total) || 0);
  const processed = Math.min(total, Math.max(0, Number(event.processed) || 0));
  const created = Math.max(0, Number(event.created) || 0);
  const skipped = Math.max(0, Number(event.skipped) || 0);
  const failed = Math.max(0, Number(event.failed) || 0);

  if (container) container.hidden = false;
  if (progress) {
    progress.max = Math.max(1, total);
    progress.value = processed;
  }
  if (counter) {
    counter.textContent = window.t('channels.oauth.progressCounter', { processed, total });
  }
  if (counts) {
    counts.textContent = window.t('channels.oauth.progressCounts', { created, skipped, failed });
  }
  if (event.event === 'progress') appendOAuthCredentialImportIssue(event.result, prefix);
  if (!detail) return;
  switch (event.event) {
    case 'preparing':
      detail.textContent = window.t('channels.oauth.progressPreparing', { count: event.file_count || 0 });
      break;
    case 'start':
      detail.textContent = window.t('channels.oauth.progressStarting', { total });
      break;
    case 'processing':
      detail.textContent = window.t('channels.oauth.progressProcessing', { file: safeImportText(event.file_name) });
      break;
    case 'progress': {
      const resultStatus = event.result?.status || 'failed';
      detail.textContent = window.t('channels.oauth.progressProcessed', {
        file: safeImportText(event.result?.file_name || event.file_name),
        status: window.t(`channels.oauth.progressStatus.${resultStatus}`)
      });
      break;
    }
    case 'reconnecting':
      detail.textContent = window.t('channels.oauth.progressReconnecting');
      break;
    case 'complete': {
      detail.textContent = window.t('channels.oauth.progressComplete');
      const { errors, errorList } = getOAuthCredentialImportProgressElements(prefix);
      const firstFailure = errorList?.querySelector?.('.import-result-failed');
      (firstFailure || errors)?.scrollIntoView?.({ block: 'nearest' });
      break;
    }
    default:
      break;
  }
}

/**
 * @brief 按菜单预选提供商，每次打开都从默认授权方式开始。
 * @param trigger 关闭后恢复焦点的入口
 * @param provider 初始认证类型
 * @return 登录控件齐全且已初始化时返回 true
 */
function openOAuthLoginDialog(trigger = null, provider = 'codex') {
  const dialog = document.getElementById('oauthLoginDialog');
  const providerSelect = document.getElementById('oauthProviderSelect');
  const authorizeButton = document.getElementById('oauthAuthorizeButton');
  const loginActions = document.getElementById('oauthLoginActions');
  const sessionFields = document.getElementById('oauthSessionFields');
  const authorizationURL = document.getElementById('oauthAuthorizationURL');
  const openLink = document.getElementById('oauthOpenLink');
  const callbackURL = document.getElementById('oauthCallbackURL');
  if (!dialog || !providerSelect || !authorizeButton || !sessionFields || !authorizationURL || !openLink || !callbackURL) {
    return false;
  }

  oauthLoginDialogTrigger = trigger;
  providerSelect.value = provider;
  providerSelect.disabled = false;
  const codebuddyEditionSelect = document.getElementById('codebuddyOAuthEdition');
  if (codebuddyEditionSelect) {
    codebuddyEditionSelect.value = 'domestic';
    codebuddyEditionSelect.disabled = false;
  }
  const zaiSite = document.getElementById('zaiOAuthSite');
  if (zaiSite) {
    zaiSite.value = 'zai';
    zaiSite.disabled = false;
  }
  authorizeButton.disabled = false;
  if (loginActions) loginActions.hidden = false;
  sessionFields.hidden = true;
  authorizationURL.value = '';
  openLink.removeAttribute?.('href');
  callbackURL.value = '';
  callbackURL.removeAttribute?.('aria-invalid');
  resetXAIOAuthDialog();
  resetOAuthCredentialMethods();
  for (const id of ['qoderOAuthRegion', 'qoderOAuthMethod']) {
    const field = document.getElementById(id);
    if (field) { field.disabled = false; field.value = id === 'qoderOAuthRegion' ? 'cn' : 'oauth'; }
  }
  clearQoderSecrets();
  resetAccioDialog();
  syncOAuthProviderFields();
  setCodexAuthStatus('');
  setCodexOAuthDialogStatus('');
  if (!dialog.open && typeof dialog.showModal === 'function') dialog.showModal();
  providerSelect.focus?.();
  return true;
}

/**
 * @brief 关闭登录框，清除凭证并将焦点还给菜单入口。
 */
function closeOAuthLoginDialogElement() {
  const dialog = document.getElementById('oauthLoginDialog');
  if (dialog?.open) dialog.close();
  clearOAuthCredentialInput(document.getElementById('oauthProxyURL'));
  if (document.getElementById('oauthProviderSelect')?.value === 'accio') clearAccioOAuthSession();
  resetXAIOAuthDialog();
  resetOAuthCredentialMethods();
  for (const id of ['qoderOAuthRegion', 'qoderOAuthMethod']) {
    const field = document.getElementById(id);
    if (field) { field.disabled = false; field.value = id === 'qoderOAuthRegion' ? 'cn' : 'oauth'; }
  }
  clearQoderSecrets();
  resetAccioDialog();
  const trigger = oauthLoginDialogTrigger;
  oauthLoginDialogTrigger = null;
  trigger?.focus?.();
}

/**
 * @brief 清除 xAI 输入并将登录操作恢复为默认的浏览器授权。
 */
function resetXAIOAuthDialog() {
  const controls = document.getElementById('xaiOAuthControls');
  const method = document.getElementById('xaiOAuthMethod');
  const secretField = document.getElementById('xaiCredentialSecretField');
  const textarea = document.getElementById('xaiCredentialValues');
  const authorizeButton = document.getElementById('oauthAuthorizeButton');
  if (controls) controls.hidden = true;
  if (method) {
    method.value = 'manual';
    method.disabled = false;
  }
  if (secretField) secretField.hidden = true;
  clearOAuthCredentialInput(textarea);
  if (textarea) textarea.required = false;
  if (authorizeButton) authorizeButton.hidden = false;
  setOAuthAuthorizeButtonLabel('codex', 'manual');
}

/**
 * @brief 重置浏览器及批量粘贴的授权方式，不保留上一轮的凭证或导入结果。
 */
function resetOAuthCredentialMethods() {
  activeOAuthLoginImport?.abort();
  activeOAuthLoginImport = null;
  for (const id of ['codexOAuthMethod', 'antigravityOAuthMethod', 'anthropicOAuthMethod', 'geminiOAuthMethod']) {
    const method = document.getElementById(id);
    if (method) {
      method.value = id === 'geminiOAuthMethod' ? 'google_one' : 'oauth';
      method.disabled = false;
    }
  }
  oauthImportLinks = null;
  const count = document.getElementById('oauthLinkCount');
  if (count) { count.value = '1'; count.disabled = false; }
  const open = document.getElementById('oauthOpenLink');
  if (open) { open.hidden = false; open.removeAttribute?.('href'); }
  const callback = document.getElementById('oauthSubmitCallback');
  if (callback) callback.disabled = false;
  const callbackInput = document.getElementById('oauthCallbackURL');
  if (callbackInput) callbackInput.readOnly = false;
  const restart = document.getElementById('oauthRestart');
  if (restart) restart.disabled = false;
  for (const id of ['oauthCallbackURL', 'oauthAuthorizationURL', 'geminiProjectID']) {
    clearOAuthCredentialInput(document.getElementById(id));
  }
  const pasteInput = document.getElementById('oauthLoginCredentialText');
  clearOAuthCredentialInput(pasteInput);
  if (pasteInput) pasteInput.readOnly = false;
  resetOAuthCredentialImportProgress('oauthLoginDialog');
}

/**
 * @brief 清空凭证输入及其校验标记。
 * @param input 令牌或粘贴文本输入框，缺失时忽略
 */
function clearOAuthCredentialInput(input) {
  if (!input) return;
  input.value = '';
  input.removeAttribute?.('aria-invalid');
}

/**
 * @brief 取支持批量粘贴的提供商当前使用的授权方式控件。
 * @param provider 登录框当前认证类型
 * @return 当前提供商对应的下拉框；其他类型返回 null
 */
function oauthCredentialMethod(provider) {
  if (!['codex', 'antigravity', 'anthropic', 'gemini'].includes(provider)) return null;
  return document.getElementById(`${provider}OAuthMethod`);
}

/**
 * @brief 切换认证类型或授权方式时同步可见字段、校验要求和操作文案。
 * @note 粘贴凭证不跨方式复用；PAT 和 Cookie 沿用登录代理。
 */
function syncOAuthProviderFields() {
  const provider = document.getElementById('oauthProviderSelect')?.value || 'codex';
  syncQoderOAuthFields(provider);
  const accio = provider === 'accio';
  const accioControls = document.getElementById('accioOAuthControls');
  const accioRegion = document.getElementById('accioOAuthRegion');
  const accioJSON = accio && document.getElementById('accioOAuthMethod')?.value === 'json';
  const accioCredentialField = document.getElementById('accioCredentialField');
  const accioContent = document.getElementById('accioCredentialContent');
  if (accioControls) accioControls.hidden = !accio;
  if (accioRegion) accioRegion.required = accio;
  if (accioCredentialField) accioCredentialField.hidden = !accioJSON;
  if (accioContent) accioContent.required = accioJSON;
  if (!accioJSON) clearAccioSecrets();
  if (!accio) resetAccioDialog();
  const codebuddyMethod = document.getElementById('codebuddyOAuthMethod')?.value || 'oauth';
  const codebuddyProvider = provider === 'codebuddy' || provider === 'codebuddy-international';
  const codebuddyFile = codebuddyProvider && codebuddyMethod === 'file';
  const codebuddyControls = document.getElementById('codebuddyOAuthControls');
  const codebuddyField = document.getElementById('codebuddyCredentialFileField');
  const codebuddyInput = document.getElementById('codebuddyCredentialFile');
  const codebuddyContent = document.getElementById('codebuddyCredentialContent');
  const codebuddyEditionSelect = document.getElementById('codebuddyOAuthEdition');
  if (codebuddyEditionSelect && provider === 'codebuddy-international') {
    codebuddyEditionSelect.value = 'international';
  }
  if (codebuddyControls) codebuddyControls.hidden = !codebuddyProvider;
  if (codebuddyField) codebuddyField.hidden = !codebuddyFile;
  if (codebuddyInput) {
    if (!codebuddyFile) codebuddyInput.value = '';
  }
  if (codebuddyContent) {
    codebuddyContent.required = codebuddyFile;
    if (!codebuddyFile) codebuddyContent.value = '';
  }
  const credentialMethod = oauthCredentialMethod(provider)?.value;
  const pasteDescription = OAUTH_LOGIN_PASTE_DESCRIPTIONS[credentialMethod];
  const paste = Boolean(pasteDescription);
  const xaiMethod = document.getElementById('xaiOAuthMethod')?.value || 'manual';
  const zaiMethod = document.getElementById('zaiOAuthMethod')?.value || 'oauth';
  const xai = provider === 'xai';
  const xaiDescription = xaiMethod === 'sso' ? 'channels.xai.ssoDescription' : 'channels.xai.importDescription';
  const anthropic = provider === 'anthropic';
  const codex = provider === 'codex';
  const zai = provider === 'zai';
  const cursor = provider === 'cursor';
  const vertex = provider === 'vertex';
  const zaiAPIKey = zai && zaiMethod === 'api_key';
  const cursorAPIKey = cursor;
  const controls = document.getElementById('xaiOAuthControls');
  const secretField = document.getElementById('xaiCredentialSecretField');
  const textarea = document.getElementById('xaiCredentialValues');
  const zaiControls = document.getElementById('zaiOAuthControls');
  const zaiAPIKeyField = document.getElementById('zaiAPIKeyField');
  const zaiAPIKeyInput = document.getElementById('zaiCodingPlanKey');
  const cursorControls = document.getElementById('cursorOAuthControls');
  const cursorAPIKeyField = document.getElementById('cursorAPIKeyField');
  const cursorAPIKeyInput = document.getElementById('cursorUserAPIKey');
  const vertexControls = document.getElementById('vertexOAuthControls');
  const vertexFile = document.getElementById('vertexCredentialFile');
  const vertexContent = document.getElementById('vertexCredentialContent');
  const vertexLocation = document.getElementById('vertexLocation');
  const codexControls = document.getElementById('codexOAuthControls');
  const antigravityControls = document.getElementById('antigravityOAuthControls');
  const pasteField = document.getElementById('oauthLoginCredentialField');
  const pasteInput = document.getElementById('oauthLoginCredentialText');
  const proxyControls = document.getElementById('oauthProxyControls');
  const sessionFields = document.getElementById('oauthSessionFields');
  const authorizeButton = document.getElementById('oauthAuthorizeButton');
  const description = document.getElementById('oauthLoginDialogDescription');
  resetOAuthCredentialImportProgress('oauthLoginDialog');
  if (controls) controls.hidden = !xai;
  if (codexControls) codexControls.hidden = !codex;
  if (antigravityControls) antigravityControls.hidden = provider !== 'antigravity';
  for (const name of ['anthropic', 'gemini']) {
    const fields = document.getElementById(`${name}OAuthControls`);
    if (fields) fields.hidden = provider !== name;
  }
  const projectField = document.getElementById('geminiProjectField');
  if (projectField) {
    projectField.hidden = credentialMethod !== 'code_assist';
    if (projectField.hidden) clearOAuthCredentialInput(document.getElementById('geminiProjectID'));
  }
  if (pasteField) {
    if (paste || !pasteField.hidden) setCodexOAuthDialogStatus('');
    pasteField.hidden = !paste;
  }
  clearOAuthCredentialInput(pasteInput);
  if (pasteInput) {
    pasteInput.required = paste;
    pasteInput.placeholder = paste ? OAUTH_PASTE_EXAMPLES[credentialMethod] || oauthJSONExample(provider) : '';
  }
  const jsonProvider = codebuddyProvider ? 'codebuddy' : provider;
  const jsonField = document.getElementById(`${jsonProvider}CredentialContent`);
  if (jsonField && (accioJSON || provider === 'qoder' || codebuddyFile || vertex)) {
    const region = document.getElementById(`${jsonProvider}OAuthRegion`)?.value || 'cn';
    jsonField.placeholder = oauthJSONExample(jsonProvider, region);
  }
  const countField = document.getElementById('oauthLinkCountField');
  if (countField) {
    countField.hidden = paste || !(credentialMethod || (xai && xaiMethod === 'manual'));
    const count = document.getElementById('oauthLinkCount');
    if (count) count.disabled = countField.hidden;
  }
  if (proxyControls) proxyControls.hidden = paste && !pasteUsesLoginProxy(credentialMethod);
  if (zaiControls) zaiControls.hidden = !zai;
  if (cursorControls) cursorControls.hidden = !cursor;
  if (vertexControls) vertexControls.hidden = !vertex;
  if (vertexContent) vertexContent.required = vertex;
  if (!vertex) {
    if (vertexFile) vertexFile.value = '';
    if (vertexContent) vertexContent.value = '';
    if (vertexLocation) vertexLocation.value = '';
  }
  if (zaiAPIKeyField) zaiAPIKeyField.hidden = !zaiAPIKey;
  if (zaiAPIKeyInput) {
    zaiAPIKeyInput.required = zaiAPIKey;
    if (!zaiAPIKey) clearZAICodingPlanKey(zaiAPIKeyInput);
  }
  if (cursorAPIKeyField) cursorAPIKeyField.hidden = !cursorAPIKey;
  if (cursorAPIKeyInput) {
    cursorAPIKeyInput.required = cursorAPIKey;
    if (!cursorAPIKey) clearCursorSecret(cursorAPIKeyInput);
  }
  // 保留 required 的辅助语义，空输入由对应流程提示并聚焦。
  if (authorizeButton) authorizeButton.formNoValidate = cursorAPIKey || paste || (xai && xaiMethod !== 'manual');
  if (sessionFields && (accioJSON || codebuddyFile || xai || paste || zaiAPIKey || cursorAPIKey || vertex)) sessionFields.hidden = true;
  if (secretField) secretField.hidden = !xai || xaiMethod === 'manual';
  if (textarea) {
    textarea.required = xai && xaiMethod !== 'manual';
    textarea.placeholder = xai ? OAUTH_PASTE_EXAMPLES[xaiMethod] || '' : '';
    textarea.setAttribute?.('aria-describedby', 'xaiFormatHint xaiCredentialSecretHint oauthLoginDialogStatus');
    clearOAuthCredentialInput(textarea);
  }
  if (description) {
    const descriptionKey = accio
      ? 'channels.accio.description'
      : provider === 'qoder'
      ? 'channels.qoder.description'
      : codebuddyFile
      ? 'channels.codebuddy.fileHint'
      : provider === 'gemini'
      ? (credentialMethod === 'ai_studio' ? 'channels.gemini.studioDescription' : 'channels.gemini.description')
      : vertex
      ? 'channels.vertex.description'
      : cursor
      ? 'channels.cursor.apiKeyDescription'
      : zai
      ? (zaiAPIKey ? 'channels.zai.apiKeyDescription' : 'channels.zai.oauthDescription')
      : xai
      ? (xaiMethod === 'manual' ? 'channels.xai.manualDescription' : xaiDescription)
      : pasteDescription || (anthropic ? 'channels.anthropic.codeDescription' : 'channels.oauth.loginDialogDescription');
    const inline = paste || (xai && xaiMethod !== 'manual');
    const formatHint = inline && document.getElementById(xai ? 'xaiFormatHint' : 'oauthLoginFormatHint');
    description.hidden = Boolean(formatHint);
    const target = formatHint || description;
    target.setAttribute?.('data-i18n', descriptionKey);
    if (typeof window !== 'undefined' && typeof window.t === 'function') {
      target.textContent = window.t(descriptionKey);
    }
  }
  if (authorizeButton) {
    authorizeButton.hidden = false;
    const method = codebuddyProvider ? codebuddyMethod : document.getElementById(`${provider}OAuthMethod`)?.value;
    setOAuthAuthorizeButtonLabel(provider, method, authorizeButton);
  }
}

/**
 * @brief 根据登录方式设置提交按钮及切换语言时使用的翻译键。
 * @param provider 当前认证类型
 * @param method 当前授权方式
 * @param button 登录表单提交按钮
 */
function setOAuthAuthorizeButtonLabel(provider, method, button = document.getElementById('oauthAuthorizeButton')) {
  if (!button) return;
  const codebuddyInternational = provider === 'codebuddy-international' ||
    (provider === 'codebuddy' && codeBuddyEdition() === 'international');
  const key = provider === 'accio' && method === 'json'
    ? 'channels.accio.import'
    : provider === 'qoder' && method !== 'oauth'
    ? 'channels.qoder.import'
    : (provider === 'codebuddy' || codebuddyInternational) && method === 'file'
    ? (codebuddyInternational ? 'channels.codebuddyInternational.fileSubmit' : 'channels.codebuddy.fileSubmit')
    : provider === 'cursor'
    ? 'channels.cursor.apiKeySubmit'
    : provider === 'vertex'
    ? 'channels.vertex.submit'
    : provider === 'zai'
    ? (method === 'api_key' ? 'channels.zai.apiKeySubmit' : 'channels.oauth.startAuthorization')
    : provider === 'xai'
    ? (method === 'manual' ? 'channels.xai.generateLink' : 'channels.xai.importSecrets')
    : OAUTH_LOGIN_PASTE_DESCRIPTIONS[method]
    ? 'channels.oauth.importCredentials'
    : 'channels.oauth.startAuthorization';
  button.setAttribute?.('data-i18n', key);
  if (typeof window !== 'undefined' && typeof window.t === 'function') button.textContent = window.t(key);
}

/**
 * @brief 重置导入格式与示例后打开凭证对话框。
 * @param trigger 关闭后恢复焦点的按钮
 * @return 缺少必需节点时返回 false
 */
function openOAuthCredentialImportDialog(trigger = null) {
  const dialog = document.getElementById('oauthCredentialImportDialog');
  const providerSelect = document.getElementById('oauthImportProviderSelect');
  const priorityIncrementSelect = document.getElementById('oauthImportPriorityIncrement');
  const input = document.getElementById('oauthCredentialImportInput');
  if (!dialog || !providerSelect || !priorityIncrementSelect || !input) return false;

  oauthCredentialImportDialogTrigger = trigger;
  const pasteMode = document.getElementById('oauthCredentialPasteMode');
  if (pasteMode) pasteMode.value = 'json';
  providerSelect.value = 'auto';
  syncOAuthImportExample();
  providerSelect.disabled = false;
  priorityIncrementSelect.value = '10';
  priorityIncrementSelect.disabled = false;
  input.value = '';
  input.removeAttribute?.('aria-invalid');
  setCodexAuthStatus('');
  setOAuthCredentialImportStatus('');
  resetOAuthCredentialImportProgress();
  if (!dialog.open && typeof dialog.showModal === 'function') dialog.showModal();
  providerSelect.focus?.();
  return true;
}

/**
 * @brief 关闭导入对话框，清除粘贴的凭证并恢复触发按钮焦点。
 */
function closeOAuthCredentialImportDialog() {
  const dialog = document.getElementById('oauthCredentialImportDialog');
  clearOAuthCredentialInput(document.getElementById('oauthCredentialImportText'));
  if (dialog?.open) dialog.close();
  const trigger = oauthCredentialImportDialogTrigger;
  oauthCredentialImportDialogTrigger = null;
  trigger?.focus?.();
}

/**
 * @brief 展示授权链接及与当前方式匹配的回调输入示例。
 * @param session 服务端返回的链接和状态
 * @param provider 当前认证类型
 * @return 缺少链接、状态或必要节点时返回 false
 */
function showOAuthSession(session, provider = 'codex') {
  if (!session?.url || !session?.state) return false;
  const config = oauthProviderConfig(provider);
  const dialog = document.getElementById('oauthLoginDialog');
  const providerSelect = document.getElementById('oauthProviderSelect');
  const sessionFields = document.getElementById('oauthSessionFields');
  const sessionDescription = document.getElementById('oauthSessionDescription');
  const authorizationURL = document.getElementById('oauthAuthorizationURL');
  const openLink = document.getElementById('oauthOpenLink');
  const callbackURL = document.getElementById('oauthCallbackURL');
  const callbackLabel = document.getElementById('oauthCallbackLabel');
  const callbackHint = document.getElementById('oauthCallbackHint');
  const callbackButton = document.getElementById('oauthSubmitCallback');
  const authorizeButton = document.getElementById('oauthAuthorizeButton');
  const loginActions = document.getElementById('oauthLoginActions');
  if (!dialog || !providerSelect || !sessionFields || !authorizationURL || !openLink || !callbackURL) return false;

  providerSelect.value = config.provider === 'codebuddy-international' ? 'codebuddy' : config.provider;
  const codebuddyEditionSelect = document.getElementById('codebuddyOAuthEdition');
  if (codebuddyEditionSelect && (config.provider === 'codebuddy' || config.provider === 'codebuddy-international')) {
    codebuddyEditionSelect.value = normalizeCodeBuddyEdition(config.provider);
    codebuddyEditionSelect.disabled = true;
  }
  providerSelect.disabled = true;
  if (config.provider === 'qoder') {
    for (const id of ['qoderOAuthRegion', 'qoderOAuthMethod']) {
      const field = document.getElementById(id);
      if (field) field.disabled = true;
    }
  }
  if (loginActions) loginActions.hidden = true;
  else if (authorizeButton) authorizeButton.hidden = true;
  sessionFields.hidden = false;
  const googleCode = config.provider === 'gemini' && document.getElementById('geminiOAuthMethod')?.value !== 'ai_studio';
  const sessionKey = config.pollOnly
    ? `${config.i18n}.sessionDescription`
    : googleCode ? 'channels.gemini.description'
    : config.provider === 'anthropic' ? 'channels.anthropic.sessionDescription' : 'channels.oauth.sessionDescription';
  if (sessionDescription) {
    sessionDescription.setAttribute?.('data-i18n', sessionKey);
    sessionDescription.textContent = window.t(sessionKey);
  }
  const pasteCode = googleCode || config.provider === 'anthropic';
  const callbackKey = pasteCode ? 'channels.anthropic.authorizationCode' : 'channels.oauth.callbackURL';
  const hintKey = googleCode ? sessionKey : pasteCode ? 'channels.anthropic.authorizationCodeHint' : 'channels.oauth.callbackHint';
  const submitKey = pasteCode ? 'channels.anthropic.submitAuthorizationCode' : 'channels.oauth.submitCallback';
  if (callbackLabel) {
    callbackLabel.setAttribute?.('data-i18n', callbackKey);
    callbackLabel.textContent = window.t(callbackKey);
  }
  if (callbackHint) {
    callbackHint.setAttribute?.('data-i18n', hintKey);
    callbackHint.textContent = window.t(hintKey);
  }
  if (callbackButton) {
    callbackButton.setAttribute?.('data-i18n', submitKey);
    callbackButton.textContent = window.t(submitKey);
  }
  const callbackFormElement = document.getElementById('oauthCallbackForm');
  if (callbackFormElement) callbackFormElement.hidden = Boolean(config.pollOnly);
  callbackURL.placeholder = googleCode ? GOOGLE_EXAMPLE_CODE : config.callbackPlaceholder;
  authorizationURL.value = session.url;
  openLink.href = session.url;
  callbackURL.value = '';
  callbackURL.removeAttribute?.('aria-invalid');
  setCodexOAuthDialogStatus('');
  if (!dialog.open && typeof dialog.showModal === 'function') dialog.showModal();
  authorizationURL.focus?.();
  authorizationURL.select?.();
  return true;
}

async function copyCodexOAuthLink(url, copier = window.copyToClipboard) {
  const authorizationURL = String(url || '').trim();
  if (!authorizationURL) throw new Error('OAuth authorization URL is empty');
  if (typeof copier !== 'function') throw new Error('Clipboard is unavailable');
  await copier(authorizationURL);
}

async function submitOAuthCallback(provider, callbackURL, fetcher = fetchDataWithAuth, state = '') {
  const config = oauthProviderConfig(provider);
  const normalizedURL = String(callbackURL || '').trim();
  if (!normalizedURL) throw new Error(`${config.label} OAuth ${config.authorizationCode ? 'authorization code' : 'callback URL'} is required`);
  const body = config.authorizationCode
    ? { state: String(state || '').trim(), code: normalizedURL }
    : { callback_url: normalizedURL };
  return fetcher(`/admin/${config.provider}/oauth/callback`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body)
  });
}

async function cancelOAuth(provider, state, fetcher = fetchDataWithAuth) {
  const config = oauthProviderConfig(provider);
  const normalizedState = String(state || '').trim();
  if (!normalizedState) throw new Error(`${config.label} OAuth state is required`);
  return fetcher(`/admin/${config.provider}/oauth/cancel`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ state: normalizedState })
  });
}

// submitZAICodingPlanKey imports a Coding Plan key without a browser round trip.
// The secret is cleared from the page before the request is awaited.
async function submitZAICodingPlanKey(input, fetcher = fetchDataWithAuth, signal = undefined, proxyURL = '', site = 'zai') {
  let apiKey = String(input?.value || '').trim();
  if (!apiKey) {
    input?.setAttribute?.('aria-invalid', 'true');
    input?.focus?.();
    throw new Error(window.t('channels.zai.apiKeyRequired'));
  }
  let body = JSON.stringify({ api_key: apiKey, proxy_url: String(proxyURL || '').trim(), site });
  apiKey = '';
  clearZAICodingPlanKey(input);
  try {
    return await fetcher('/admin/zai/credentials/import', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body,
      signal
    });
  } finally {
    body = '';
  }
}

async function loadCredentialFile(input, content, fileRequiredKey) {
  const file = input?.files?.[0];
  if (!file) return;
  if (file.size === 0 || file.size > 1048576) {
    throw new Error(window.t(fileRequiredKey));
  }
  const previous = content.value;
  const body = await file.text();
  if (input.files?.[0] === file && content.value === previous) content.value = body;
}

function clearAccioSecrets() {
  for (const id of ['accioCredentialFile', 'accioCredentialContent']) {
    const field = document.getElementById(id);
    if (field) { field.value = ''; field.removeAttribute?.('aria-invalid'); }
  }
}

function clearAccioOAuthSession() {
  for (const id of ['oauthAuthorizationURL', 'oauthCallbackURL']) {
    const field = document.getElementById(id);
    if (field) field.value = '';
  }
  document.getElementById('oauthOpenLink')?.removeAttribute?.('href');
  const session = document.getElementById('oauthSessionFields');
  const actions = document.getElementById('oauthLoginActions');
  if (session) session.hidden = true;
  if (actions) actions.hidden = false;
}

function resetAccioDialog() {
  clearAccioSecrets();
  for (const id of ['accioCredentialFile', 'accioOAuthRegion', 'accioOAuthMethod']) {
    const field = document.getElementById(id);
    if (field) { field.value = id === 'accioOAuthMethod' ? 'oauth' : ''; field.disabled = false; }
  }
}

async function submitAccioCredential(region, input, fetcher = fetchDataWithAuth, signal = undefined) {
  const secret = String(input?.value || '').trim();
  if (input) input.value = '';
  if (!['cn', 'global'].includes(region)) throw new Error(window.t('channels.accio.invalidRegion'));
  if (!secret || new TextEncoder().encode(secret).length > 1048576) throw new Error(window.t('channels.accio.contentRequired'));
  let credential;
  try { credential = JSON.parse(secret); } catch { throw new Error(window.t('channels.accio.invalidJSON')); }
  if (!credential || typeof credential !== 'object' || Array.isArray(credential) ||
      (credential.type !== undefined && credential.type !== 'accio') ||
      (credential.region !== undefined && credential.region !== region)) {
    throw new Error(window.t('channels.accio.invalidJSON'));
  }
  signal?.throwIfAborted();
  return fetcher('/admin/accio/credentials/import', {
    method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ region, credential }), signal
  });
}

async function importAccioFromDialog(button) {
  const region = document.getElementById('accioOAuthRegion');
  const method = document.getElementById('accioOAuthMethod');
  const input = document.getElementById('accioCredentialContent');
  const file = document.getElementById('accioCredentialFile');
  const provider = document.getElementById('oauthProviderSelect');
  const flow = { controller: new AbortController(), button };
  activeAccioImportFlow = flow;
  button.disabled = true;
  button.setAttribute?.('aria-busy', 'true');
  if (region) region.disabled = true;
  if (method) method.disabled = true;
  if (file) { file.disabled = true; file.value = ''; }
  try {
    setCodexOAuthDialogStatus(window.t('channels.accio.importing'));
    const result = await submitAccioCredential(region?.value, input, fetchSingleImport, flow.controller.signal);
    if (activeAccioImportFlow !== flow) return;
    showSingleImportResult(result);
    setCodexAuthStatus(window.t('channels.accio.oauthComplete'), 'success');
    await reloadChannelsList();
  } catch (error) {
    if (activeAccioImportFlow === flow) showSingleImportResult(null, error?.message || window.t('channels.accio.oauthFailed'));
  } finally {
    if (activeAccioImportFlow === flow) {
      activeAccioImportFlow = null;
      button.disabled = false;
      button.removeAttribute?.('aria-busy');
      if (region) region.disabled = false;
      if (method) method.disabled = false;
      if (file) file.disabled = false;
      if (provider) provider.disabled = false;
    }
  }
}

function clearQoderSecrets() {
  for (const id of ['qoderPAT', 'qoderCredentialContent']) {
    const field = document.getElementById(id);
    if (field) field.value = '';
  }
}

function syncQoderOAuthFields(provider) {
  const selected = provider === 'qoder';
  const method = document.getElementById('qoderOAuthMethod')?.value || 'oauth';
  const controls = document.getElementById('qoderOAuthControls');
  if (controls) controls.hidden = !selected;
  for (const [kind, fieldID, inputID] of [['pat', 'qoderPATField', 'qoderPAT'], ['json', 'qoderJSONField', 'qoderCredentialContent']]) {
    const enabled = selected && method === kind;
    const field = document.getElementById(fieldID);
    const input = document.getElementById(inputID);
    if (field) field.hidden = !enabled;
    if (input) { input.required = enabled; if (!enabled) input.value = ''; }
  }
  if (selected && method !== 'oauth') {
    const session = document.getElementById('oauthSessionFields');
    if (session) session.hidden = true;
  }
  const international = selected && document.getElementById('qoderOAuthRegion')?.value === 'global';
  const umid = document.getElementById('qoderUMIDControls');
  if (umid) umid.hidden = !international;
  if (international) void loadQoderUMIDStatus().catch(() => {});
}

// Consume the secret before awaiting the request, including rejected imports.
async function submitQoderCredential(region, method, input, fetcher = fetchDataWithAuth, signal = undefined) {
  const secret = String(input?.value || '').trim();
  if (input) input.value = '';
  if (!['cn', 'global'].includes(region)) throw new Error(window.t('channels.qoder.invalidRegion'));
  if (!secret || new TextEncoder().encode(secret).length > 1048576) throw new Error(window.t('channels.qoder.contentRequired'));
  const payload = { region };
  if (method === 'pat') {
    payload.pat = secret;
  } else if (method === 'json') {
    let credential;
    try { credential = JSON.parse(secret); } catch { throw new Error(window.t('channels.qoder.invalidJSON')); }
    if (!credential || typeof credential !== 'object' || Array.isArray(credential) || credential.type !== 'qoder' || credential.region !== region) {
      throw new Error(window.t('channels.qoder.invalidJSON'));
    }
    payload.credential = credential;
  } else {
    throw new Error(window.t('channels.qoder.invalidMethod'));
  }
  signal?.throwIfAborted();
  return fetcher('/admin/qoder/credentials/import', {
    method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(payload), signal
  });
}

async function importQoderFromDialog(button) {
  const region = document.getElementById('qoderOAuthRegion');
  const method = document.getElementById('qoderOAuthMethod');
  const input = document.getElementById(method?.value === 'pat' ? 'qoderPAT' : 'qoderCredentialContent');
  const flow = { controller: new AbortController(), button };
  activeQoderImportFlow = flow;
  button.disabled = true;
  if (region) region.disabled = true;
  if (method) method.disabled = true;
  try {
    setCodexOAuthDialogStatus(window.t('channels.qoder.importing'));
    const result = await submitQoderCredential(region?.value, method?.value, input, fetchSingleImport, flow.controller.signal);
    if (activeQoderImportFlow !== flow) return;
    showSingleImportResult(result);
    setCodexAuthStatus(window.t('channels.qoder.oauthComplete'), 'success');
    await reloadChannelsList();
  } catch (error) {
    if (activeQoderImportFlow === flow) showSingleImportResult(null, error?.message || window.t('channels.qoder.oauthFailed'));
  } finally {
    if (activeQoderImportFlow === flow) {
      activeQoderImportFlow = null;
      button.disabled = false;
      if (region) region.disabled = false;
      if (method) method.disabled = false;
    }
  }
}

const QODER_UMID_POLL_INTERVAL_MS = 500;
let qoderUMIDInstalling = false;
let qoderUMIDWatching = false;
// Bumped on every render; a status requested before a newer render is stale.
let qoderUMIDRenderVersion = 0;

function qoderUMIDDownloadProgress(status) {
  const progress = status?.progress;
  return progress?.phase === 'download' && progress.total > 0 ? progress : null;
}

function qoderUMIDStatusText(status, installing) {
  if (!installing) {
    if (status?.available) return window.t('channels.qoder.componentAvailable');
    if (status?.install_supported && status?.error) return window.t('channels.qoder.installFailed', { error: status.error });
    return window.t('channels.qoder.componentMissing');
  }
  const download = qoderUMIDDownloadProgress(status);
  if (download) {
    const downloaded = download.downloaded || 0;
    const megabytes = bytes => (bytes / 1048576).toFixed(1);
    return window.t('channels.qoder.installDownloading', {
      downloaded: megabytes(downloaded),
      total: megabytes(download.total),
      percent: Math.floor(downloaded / download.total * 100)
    });
  }
  return window.t(status?.progress?.phase === 'verify' ? 'channels.qoder.installVerifying' : 'channels.qoder.installing');
}

// The install button appears only when installing can help, and stays disabled while one runs.
// A message replaces the status text when the status itself could not be loaded.
function renderQoderUMIDStatus(status, message = '') {
  qoderUMIDRenderVersion++;
  const installing = qoderUMIDInstalling || Boolean(status?.installing);
  const label = document.getElementById('qoderUMIDStatus');
  if (label) label.textContent = message || qoderUMIDStatusText(status, installing);
  const bar = document.getElementById('qoderUMIDProgress');
  if (bar) {
    bar.hidden = !installing;
    const download = qoderUMIDDownloadProgress(status);
    // Without a value the bar stays indeterminate until the download size is known.
    if (download) {
      bar.max = download.total;
      bar.value = download.downloaded || 0;
    } else {
      bar.removeAttribute('value');
    }
  }
  const button = document.getElementById('qoderUMIDInstall');
  if (button) {
    button.hidden = !installing && (Boolean(status?.available) || !status?.install_supported);
    button.disabled = installing;
  }
}

function qoderUMIDControlsVisible() {
  const controls = document.getElementById('qoderUMIDControls');
  return Boolean(controls && !controls.hidden && controls.closest('dialog')?.open);
}

async function loadQoderUMIDStatus(fetcher = fetchDataWithAuth, wait = codexOAuthDelay) {
  const version = qoderUMIDRenderVersion;
  let status;
  try {
    status = await fetcher('/admin/qoder/umid');
  } catch (error) {
    if (version === qoderUMIDRenderVersion && !qoderUMIDInstalling) {
      renderQoderUMIDStatus(null, error?.message || window.t('channels.qoder.componentFailed'));
    }
    throw error;
  }
  if (version === qoderUMIDRenderVersion) renderQoderUMIDStatus(status);
  if (status?.installing && !qoderUMIDInstalling) void watchQoderUMIDInstall(fetcher, wait);
  return status;
}

// Polls until the server finishes installing; resolves null once nobody is waiting for the result.
async function pollQoderUMIDInstall(fetcher, wait, active) {
  for (;;) {
    await wait(QODER_UMID_POLL_INTERVAL_MS);
    if (!active()) return null;
    const status = await fetcher('/admin/qoder/umid');
    renderQoderUMIDStatus(status);
    if (!status?.installing) return status;
  }
}

// Follows an installation started elsewhere (such as automatic check-in) while the dialog shows it.
async function watchQoderUMIDInstall(fetcher, wait) {
  if (qoderUMIDWatching) return;
  qoderUMIDWatching = true;
  try {
    await pollQoderUMIDInstall(fetcher, wait, () => !qoderUMIDInstalling && qoderUMIDControlsVisible());
  } catch (error) {
    if (!qoderUMIDInstalling) renderQoderUMIDStatus(null, error?.message || window.t('channels.qoder.componentFailed'));
  } finally {
    qoderUMIDWatching = false;
  }
}

// The server installs in the background; this waits for the result while active() holds,
// and resolves null when abandoned (for example, the dialog closed).
async function installQoderUMID(fetcher = fetchDataWithAuth, wait = codexOAuthDelay, active = () => true) {
  if (qoderUMIDInstalling) return null;
  qoderUMIDInstalling = true;
  renderQoderUMIDStatus({ install_supported: true, installing: true });
  let status;
  try {
    status = await fetcher('/admin/qoder/umid/install', { method: 'POST' });
    renderQoderUMIDStatus(status);
    if (status?.installing) status = await pollQoderUMIDInstall(fetcher, wait, active);
  } catch (error) {
    qoderUMIDInstalling = false;
    renderQoderUMIDStatus({ install_supported: true }, error?.message || window.t('channels.qoder.componentFailed'));
    throw error;
  }
  qoderUMIDInstalling = false;
  if (!status) return null;
  renderQoderUMIDStatus(status);
  if (!status.available) throw new Error(qoderUMIDStatusText(status, false));
  if (window.showSuccess) window.showSuccess(window.t('channels.qoder.componentAvailable'));
  return status;
}

function setupQoderOAuthActions() {
  for (const id of ['qoderOAuthRegion', 'qoderOAuthMethod']) {
    const field = document.getElementById(id);
    if (field && !field.dataset.bound) {
      field.addEventListener('change', syncOAuthProviderFields);
      field.dataset.bound = '1';
    }
  }
  const button = document.getElementById('qoderUMIDInstall');
  if (button && !button.dataset.bound) {
    button.addEventListener('click', () => installQoderUMID(fetchDataWithAuth, codexOAuthDelay, qoderUMIDControlsVisible).catch(error => {
      setCodexOAuthDialogStatus(error?.message || window.t('channels.qoder.componentFailed'), 'error');
    }));
    button.dataset.bound = '1';
  }
}

async function checkInQoder(channelID, fetcher = fetchDataWithAuth) {
  const id = Number(channelID);
  if (!Number.isInteger(id) || id <= 0) throw new Error('A saved Qoder channel is required');
  const persisted = typeof channels !== 'undefined' && Array.isArray(channels) ? channels.find(channel => Number(channel.id) === id)?.oauth_usage : null;
  const previous = getOAuthUsageState(id) || (persisted ? { status: 'ready', data: persisted } : null);
  const operationID = ++oauthUsageOperationSequence;
  oauthUsageOperationByChannelID.set(id, operationID);
  oauthUsageLastOperationByChannelID.set(id, operationID);
  oauthUsageStateByChannelID.set(id, { ...previous, status: previous?.data ? 'ready' : 'idle', checkin_status: 'loading', checkin_error: '' });
  rerenderOAuthUsage();
  try {
    const result = await fetcher(`/admin/channels/${id}/qoder-checkin`, { method: 'POST' });
    if (!['claimed', 'already_claimed', 'unavailable', 'missing_component'].includes(result?.status)) throw new Error(window.t('channels.qoder.checkinFailed'));
    if (oauthUsageOperationByChannelID.get(id) !== operationID) return result;
    oauthUsageOperationByChannelID.delete(id);
    const data = result.usage && Array.isArray(result.usage.windows) ? result.usage : previous?.data;
    oauthUsageStateByChannelID.set(id, { status: data ? 'ready' : 'idle', data, checkin_status: 'ready', checkin_result: result.status, checkin_data: result });
    rerenderOAuthUsage();
    return result;
  } catch (error) {
    if (oauthUsageOperationByChannelID.get(id) === operationID) {
      oauthUsageOperationByChannelID.delete(id);
      oauthUsageStateByChannelID.set(id, { ...previous, status: previous?.data ? 'ready' : 'error', error: error?.message, checkin_status: 'error', checkin_error: error?.message || window.t('channels.qoder.checkinFailed') });
      rerenderOAuthUsage();
    }
    throw error;
  }
}

// oauthImportQuery carries the import options of a raw credential body.
function oauthImportQuery(params) {
  const query = new URLSearchParams();
  for (const [name, value] of Object.entries(params)) {
    const normalized = String(value || '').trim();
    if (normalized) query.set(name, normalized);
  }
  const encoded = query.toString();
  return encoded ? `?${encoded}` : '';
}

async function submitCodeBuddyCredentialFile(
  input, fetcher = fetchDataWithAuth, signal = undefined, edition = 'codebuddy', proxyURL = ''
) {
  const body = String(input?.value || '').trim();
  if (!body || new TextEncoder().encode(body).length > 1048576) {
    throw new Error(window.t('channels.codebuddy.contentRequired'));
  }
  signal?.throwIfAborted();
  try {
    JSON.parse(body);
  } catch {
    throw new Error(window.t('channels.codebuddy.fileInvalid'));
  }
  input.value = '';
  const provider = codeBuddyOAuthProvider(edition);
  return fetcher(`/admin/${provider}/credentials/import${oauthImportQuery({ proxy_url: proxyURL })}`, {
    method: 'POST', headers: { 'Content-Type': 'application/json' }, body, signal
  });
}

// submitVertexCredential imports a service account key. The key leaves the
// page before validation so it never outlives the attempt.
async function submitVertexCredential(content, location, fetcher = fetchDataWithAuth, signal = undefined, proxyURL = '') {
  const body = String(content?.value || '').trim();
  if (content) content.value = '';
  if (!body || new TextEncoder().encode(body).length > 1048576) {
    throw new Error(window.t('channels.vertex.contentRequired'));
  }
  try {
    JSON.parse(body);
  } catch {
    throw new Error(window.t('channels.vertex.contentInvalid'));
  }
  signal?.throwIfAborted();
  const query = oauthImportQuery({ location, proxy_url: proxyURL });
  return fetcher(`/admin/vertex/credentials/import${query}`, {
    method: 'POST', headers: { 'Content-Type': 'application/json' }, body, signal
  });
}

function clearZAICodingPlanKey(input = document.getElementById('zaiCodingPlanKey')) {
  if (!input) return;
  input.value = '';
  input.removeAttribute?.('aria-invalid');
}

function clearCursorSecret(input) {
  if (!input) return;
  input.value = '';
  input.removeAttribute?.('aria-invalid');
}

const CURSOR_USER_API_KEYS_URL = 'https://cursor.com/dashboard/api';

function looksLikeCursorCLISessionSecret(secret) {
  const value = String(secret || '').trim();
  if (value.startsWith('eyJ')) return true;
  if (!value.startsWith('{')) return false;
  try {
    const parsed = JSON.parse(value);
    return Boolean(parsed?.accessToken || parsed?.access_token || parsed?.session?.auth?.accessToken);
  } catch (_) {
    return false;
  }
}

function openCursorUserAPIKeysPage() {
  if (typeof window !== 'undefined' && typeof window.open === 'function') {
    window.open(CURSOR_USER_API_KEYS_URL, '_blank', 'noopener,noreferrer');
  }
}

async function submitCursorCredential(input, fetcher = fetchDataWithAuth, signal = undefined, proxyURL = '') {
  let secret = String(input?.value || '').trim();
  if (!secret) {
    input?.setAttribute?.('aria-invalid', 'true');
    input?.focus?.();
    openCursorUserAPIKeysPage();
    throw new Error(window.t('channels.cursor.apiKeyOpenDashboard'));
  }
  if (looksLikeCursorCLISessionSecret(secret)) {
    input?.setAttribute?.('aria-invalid', 'true');
    input?.focus?.();
    throw new Error(window.t('channels.cursor.apiKeyNotSession'));
  }
  let body = JSON.stringify({ api_key: secret, proxy_url: String(proxyURL || '').trim() });
  secret = '';
  clearCursorSecret(input);
  try {
    return await fetcher('/admin/cursor/credentials/import', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body,
      signal
    });
  } finally {
    body = '';
  }
}

/**
 * @brief 提交 xAI 凭证并将流式结果显示在登录框的共用进度区。
 * @param method 刷新令牌或 SSO Cookie
 * @param textarea 每行一份凭证的输入框
 * @param button 提交期间禁用的按钮
 * @param fetcher 带认证的请求函数
 * @param signal 中止请求和进度跟踪的信号
 * @param delay 断流恢复时的等待函数
 * @param proxyURL 导入及新建渠道使用的代理
 * @return 导入汇总；无效输入或请求失败时拒绝
 * @note 发起请求前清空凭证输入。
 */
async function submitXAICredentialBatch(
  method,
  textarea,
  button,
  fetcher = fetchWithAuth,
  signal = undefined,
  delay = codexOAuthDelay,
  proxyURL = ''
) {
  const normalizedMethod = String(method || '').trim().toLowerCase();
  if (!['refresh_token', 'sso'].includes(normalizedMethod)) {
    throw new Error(window.t('channels.xai.methodInvalid'));
  }
  let secret = String(textarea?.value || '').trim();
  if (!secret) {
    textarea?.setAttribute?.('aria-invalid', 'true');
    textarea?.focus?.();
    throw new Error(window.t('channels.xai.secretRequired'));
  }
  let body = JSON.stringify({
    method: normalizedMethod, values: secret, priority_increment: 10, proxy_url: String(proxyURL || '').trim()
  });
  secret = '';
  clearOAuthCredentialInput(textarea);
  if (button) {
    button.disabled = true;
    button.setAttribute?.('aria-busy', 'true');
  }
  let view = 'edit';
  try {
    if (typeof document !== 'undefined') resetOAuthCredentialImportProgress('oauthLoginDialog');
    setXAICredentialImportView('importing', textarea, button);
    const responsePromise = fetcher('/admin/xai/credentials/import/stream', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json', Accept: 'text/event-stream' },
      body,
      signal
    });
    body = '';
    const response = await responsePromise;
    const onEvent = typeof document === 'undefined'
      ? () => {}
      : event => updateOAuthCredentialImportProgress(event, 'oauthLoginDialog');
    const result = await readXAICredentialImportStream(response, onEvent, {
      fetcher, delay, signal
    });
    view = result.failed > 0 ? 'retry' : 'result';
    return result;
  } finally {
    if (button) {
      button.disabled = false;
      button.removeAttribute?.('aria-busy');
    }
    if (!signal?.aborted) {
      setXAICredentialImportView(view, textarea, button);
      if (view !== 'result') {
        textarea?.setAttribute?.('aria-invalid', 'true');
        textarea?.focus?.();
      }
    }
  }
}

async function pollOAuthStatus(provider, state, options = {}) {
  const config = oauthProviderConfig(provider);
  const fetchStatus = options.fetchStatus || (url => fetchDataWithAuth(url));
  const delay = options.delay || codexOAuthDelay;
  const maxPolls = options.maxPolls || CODEX_OAUTH_MAX_POLLS;
  const interval = options.interval ?? CODEX_OAUTH_POLL_INTERVAL_MS;
  for (let attempt = 0; attempt < maxPolls; attempt++) {
    let status;
    try {
      status = await fetchStatus(`/admin/${config.provider}/oauth/status?state=${encodeURIComponent(state)}`);
    } catch (error) {
      // A failed read does not cancel the server-owned login. Keep the same
      // state and bounded polling window after browser transport failures.
      const networkFailure = error?.name === 'NetworkError' ||
        (error?.name === 'TypeError' && /fetch|network|load failed/i.test(error.message || ''));
      if (!networkFailure || attempt + 1 >= maxPolls) throw error;
      await delay(interval);
      continue;
    }
    if (status?.status === 'complete') return status;
    if (status?.status === 'cancelled') throw new Error(window.t(`${config.i18n}.oauthCancelled`));
    if (status?.status === 'error') throw new Error(status.error || window.t(`${config.i18n}.oauthFailed`));
    await delay(interval);
  }
  throw new Error(window.t(`${config.i18n}.oauthTimedOut`));
}

/**
 * @brief 创建浏览器授权会话，等待回调并刷新渠道。
 * @param provider 认证类型
 * @param button 授权期间禁用的提交按钮
 * @param site Z.ai 站点
 * @return 授权结果；失败或取消时返回 null
 * @note 会话期间锁定授权方式，避免切换到导入表单后无法提交回调。
 */
async function startOAuth(provider, button, site = undefined) {
  const config = oauthProviderConfig(provider);
  if (config.provider === 'zai') return startZAIOAuth(button, site, {
    config, getActive: () => activeCodexOAuthFlow, setActive: flow => { activeCodexOAuthFlow = flow; },
    setCodexAuthStatus, oauthStartOptions, oauthProxyURLValue, showOAuthSession,
    setCodexOAuthDialogStatus, pollOAuthStatus, closeOAuthLoginDialogElement
  });
  let resolveReady;
  let rejectReady;
  const ready = new Promise((resolve, reject) => {
    resolveReady = resolve;
    rejectReady = reject;
  });
  ready.catch(() => {});
  const flow = { state: '', provider: config.provider, button, cancelling: false, ready, readySettled: false };
  activeCodexOAuthFlow = flow;
  const method = oauthCredentialMethod(provider);
  try {
    if (method) method.disabled = true;
    if (button) button.disabled = true;
    setCodexAuthStatus(window.t(`${config.i18n}.oauthStarting`));
    let startOptions = oauthStartOptions(config.provider, { proxyURL: oauthProxyURLValue(), method: method?.value });
    if (config.provider === 'accio') {
      const region = document.getElementById('accioOAuthRegion')?.value;
      if (!['cn', 'global'].includes(region)) throw new Error(window.t('channels.accio.invalidRegion'));
      startOptions = { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ region }) };
      for (const id of ['accioOAuthRegion', 'accioOAuthMethod']) {
        const field = document.getElementById(id);
        if (field) field.disabled = true;
      }
    }
    if (config.provider === 'qoder') {
      startOptions = { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ region: document.getElementById('qoderOAuthRegion')?.value }) };
    }
    const session = await fetchDataWithAuth(`/admin/${config.provider}/oauth/start`, startOptions);
    if (!session?.url || !session?.state) throw new Error(window.t(`${config.i18n}.oauthFailed`));
    flow.state = session.state;
    flow.readySettled = true;
    resolveReady(session.state);
    if (flow.cancelling) return null;
    if (!showOAuthSession(session, config.provider)) throw new Error(window.t(`${config.i18n}.oauthFailed`));
    setCodexAuthStatus(window.t(`${config.i18n}.oauthWaiting`));
    setCodexOAuthDialogStatus(window.t(`${config.i18n}.oauthWaiting`));
    const result = await pollOAuthStatus(config.provider, session.state);
    if (flow.cancelling || activeCodexOAuthFlow !== flow) return null;
    closeOAuthLoginDialogElement();
    setCodexAuthStatus(window.t(`${config.i18n}.oauthComplete`), 'success');
    if (window.showSuccess) window.showSuccess(window.t(`${config.i18n}.oauthComplete`));
    await reloadChannelsList();
    return result;
  } catch (error) {
    if (!flow.readySettled) {
      flow.readySettled = true;
      rejectReady(error);
    }
    if (flow.cancelling) return null;
    // ZAI 在入口交给独立登录流程处理，此处保留其他提供商原有错误提示。
    const message = error?.message || window.t(`${config.i18n}.oauthFailed`);
    setCodexAuthStatus(message, 'error');
    setCodexOAuthDialogStatus(message, 'error');
    if (window.showError) window.showError(message);
    return null;
  } finally {
    if (activeCodexOAuthFlow === flow) {
      activeCodexOAuthFlow = null;
      if (method) method.disabled = false;
      if (button) button.disabled = false;
      if (config.provider === 'accio') {
        for (const id of ['accioOAuthRegion', 'accioOAuthMethod']) {
          const field = document.getElementById(id);
          if (field) field.disabled = false;
        }
      }
    }
  }
}

function oauthProxyURLValue() {
  return document.getElementById('oauthProxyURL')?.value || '';
}

/**
 * @brief 单账号与批量授权共用登录参数，所选代理从授权一直沿用至建渠。
 * @param provider 登录提供商
 * @param options 代理、站点、授权方式及可选批量链接数
 * @return 发送至登录接口的 JSON 请求选项
 */
function oauthStartOptions(provider, { proxyURL = '', site = 'zai', method, count } = {}) {
  const body = { proxy_url: String(proxyURL || '').trim() };
  if (count) Object.assign(body, { provider, method, count });
  if (provider === 'zai') body.site = site;
  if (provider === 'anthropic' && method === 'setup-token') body.method = method;
  if (provider === 'gemini') {
    body.method = method;
    if (method === 'code_assist') body.project_id = document.getElementById('geminiProjectID')?.value.trim();
  }
  return {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body)
  };
}

/**
 * @brief 中止 xAI 进度跟踪并清空未提交的凭证。
 * @param options closeDialog 为 false 时保留登录框
 * @return 清理完成的 Promise；并发调用复用同一次清理
 */
async function stopActiveXAIImport(options = {}) {
  const closeDialog = options.closeDialog !== false;
  if (xaiImportStopPromise) return xaiImportStopPromise;
  const operation = (async () => {
    const flow = activeXAIImportFlow;
    if (flow) {
      flow.cancelling = true;
      flow.controller?.abort?.();
      if (activeXAIImportFlow === flow) activeXAIImportFlow = null;
      clearOAuthCredentialInput(flow.textarea);
      if (flow.button) flow.button.disabled = false;
    }
    const providerSelect = document.getElementById('oauthProviderSelect');
    if (providerSelect) providerSelect.disabled = false;
    clearOAuthCredentialInput(document.getElementById('xaiCredentialValues'));
    if (closeDialog) {
      closeOAuthLoginDialogElement();
      setCodexAuthStatus('');
      setCodexOAuthDialogStatus('');
    }
  })();
  xaiImportStopPromise = operation;
  try {
    return await operation;
  } finally {
    if (xaiImportStopPromise === operation) xaiImportStopPromise = null;
  }
}

/**
 * @brief 中止登录请求和进度跟踪，清除对话框内的凭证。
 * @param options closeDialog 为 false 时保留登录框
 * @return 当前授权停止后完成的 Promise；浏览器会话取消失败时拒绝
 * @note 已提交的批量凭证任务仍由服务端执行。
 */
async function stopActiveOAuth(options = {}) {
  activeOAuthLoginImport?.abort();
  oauthImportLinks = null;
  clearOAuthCredentialInput(document.getElementById('oauthCallbackURL'));
  clearOAuthCredentialInput(document.getElementById('oauthLoginCredentialText'));
  if (activeAccioImportFlow) {
    activeAccioImportFlow.controller.abort();
    activeAccioImportFlow.button.disabled = false;
    activeAccioImportFlow.button.removeAttribute?.('aria-busy');
    activeAccioImportFlow = null;
  }
  clearAccioSecrets();
  if (activeQoderImportFlow) {
    activeQoderImportFlow.controller.abort();
    activeQoderImportFlow.button.disabled = false;
    activeQoderImportFlow = null;
  }
  clearQoderSecrets();
  for (const id of ['qoderOAuthRegion', 'qoderOAuthMethod']) {
    const field = document.getElementById(id);
    if (field) field.disabled = false;
  }
  const fileFlow = activeCodeBuddyFileFlow;
  if (fileFlow) {
    activeCodeBuddyFileFlow = null;
    fileFlow.controller.abort();
    fileFlow.button.disabled = false;
    fileFlow.button.removeAttribute?.('aria-busy');
  }
  const fileInput = document.getElementById('codebuddyCredentialFile');
  if (fileInput) fileInput.value = '';
  const fileContent = document.getElementById('codebuddyCredentialContent');
  if (fileContent) fileContent.value = '';
  const fileMethod = document.getElementById('codebuddyOAuthMethod');
  if (fileMethod) fileMethod.disabled = false;
  const codebuddyEditionSelect = document.getElementById('codebuddyOAuthEdition');
  if (codebuddyEditionSelect) codebuddyEditionSelect.disabled = false;
  const vertexFlow = activeVertexImportFlow;
  if (vertexFlow) {
    activeVertexImportFlow = null;
    vertexFlow.controller.abort();
    vertexFlow.button.disabled = false;
    vertexFlow.button.removeAttribute?.('aria-busy');
  }
  for (const id of ['vertexCredentialFile', 'vertexCredentialContent', 'vertexLocation']) {
    const input = document.getElementById(id);
    if (input) input.value = '';
  }
  await Promise.all([
    stopActiveCodexOAuth({ closeDialog: false }),
    stopActiveXAIImport({ closeDialog: false }),
    stopActiveZAIKeyImport(),
    stopActiveCursorImport()
  ]);
  for (const id of ['accioCredentialFile', 'accioOAuthRegion', 'accioOAuthMethod']) {
    const field = document.getElementById(id);
    if (field) field.disabled = false;
  }
  if (options.closeDialog !== false) {
    closeOAuthLoginDialogElement();
    setCodexAuthStatus('');
    setCodexOAuthDialogStatus('');
  }
}

function stopActiveCursorImport() {
  const flow = activeCursorImportFlow;
  if (flow) {
    flow.cancelling = true;
    flow.controller?.abort?.();
    if (activeCursorImportFlow === flow) activeCursorImportFlow = null;
    if (flow.button) {
      flow.button.disabled = false;
      flow.button.removeAttribute?.('aria-busy');
    }
  }
  clearCursorSecret(flow?.input);
}

function stopActiveZAIKeyImport() {
  const flow = activeZAIKeyFlow;
  if (flow) {
    flow.cancelling = true;
    flow.controller?.abort?.();
    if (activeZAIKeyFlow === flow) activeZAIKeyFlow = null;
    if (flow.button) {
      flow.button.disabled = false;
      flow.button.removeAttribute?.('aria-busy');
    }
  }
  clearZAICodingPlanKey(flow?.input);
  const method = document.getElementById('zaiOAuthMethod');
  if (method) method.disabled = false;
  // 浏览器授权仍存在时，取消 Key 导入不能解锁该授权的站点。
  const site = document.getElementById('zaiOAuthSite');
  if (site && activeCodexOAuthFlow?.provider !== 'zai') site.disabled = false;
}

async function stopActiveCodexOAuth(options = {}) {
  if (activeCodexOAuthFlow?.provider === 'zai') return stopZAIOAuth(activeCodexOAuthFlow, options, {
    getActive: () => activeCodexOAuthFlow, setActive: flow => { activeCodexOAuthFlow = flow; },
    cancelOAuth, setCodexOAuthDialogStatus, closeOAuthLoginDialogElement, setCodexAuthStatus
  });
  const closeDialog = options.closeDialog !== false;
  if (codexOAuthStopPromise) return codexOAuthStopPromise;

  const operation = (async () => {
    const flow = activeCodexOAuthFlow;
    if (flow) {
      flow.cancelling = true;
      setCodexOAuthDialogStatus(window.t('channels.oauth.cancelling'));
      if (!flow.state && flow.ready) {
        try {
          await flow.ready;
        } catch {
          if (closeDialog) {
            closeOAuthLoginDialogElement();
          }
          return;
        }
      }
      try {
        await cancelOAuth(flow.provider, flow.state);
      } catch (error) {
        flow.cancelling = false;
        throw error;
      }
      if (activeCodexOAuthFlow === flow) activeCodexOAuthFlow = null;
      if (flow.button) flow.button.disabled = false;
    }
    if (closeDialog) {
      closeOAuthLoginDialogElement();
      setCodexAuthStatus('');
      setCodexOAuthDialogStatus('');
    }
  })();

  codexOAuthStopPromise = operation;
  try {
    return await operation;
  } finally {
    if (codexOAuthStopPromise === operation) codexOAuthStopPromise = null;
  }
}

async function closeOAuthLoginDialog() {
  try {
    await stopActiveOAuth({ closeDialog: true });
  } catch (error) {
    setCodexOAuthDialogStatus(error?.message || window.t('channels.oauth.cancelFailed'), 'error');
  }
}

async function restartOAuth(provider, button) {
  const config = oauthProviderConfig(provider);
  const site = activeCodexOAuthFlow?.site ?? document.getElementById('zaiOAuthSite')?.value ?? 'zai';
  try {
    if (button) button.disabled = true;
    await stopActiveOAuth({ closeDialog: false });
    setCodexOAuthDialogStatus(window.t(`${config.i18n}.oauthRestarting`));
    const authorizeButton = document.getElementById('oauthAuthorizeButton');
    const completion = startOAuth(config.provider, authorizeButton, site);
    const newFlow = activeCodexOAuthFlow;
    if (newFlow?.ready) await newFlow.ready;
    void completion;
  } catch (error) {
    setCodexOAuthDialogStatus(error?.message || window.t(`${config.i18n}.oauthCancelFailed`), 'error');
  } finally {
    if (button) button.disabled = false;
  }
}

/**
 * @brief 只将登录代理传给支持此契约的导入方式。
 * @param mode 授权方式
 * @return 校验和建渠均使用本次代理时返回 true
 */
function pasteUsesLoginProxy(mode) {
  return ['personalAccessToken', 'anthropic-cookie', 'anthropic-setup-cookie', 'anthropic-setup', 'anthropic'].includes(mode);
}

/**
 * @brief 将 JSON 对象序列拆为独立记录，保留原始数字及字符串；破损的 JSONL 按行恢复。
 * @param text 去除首尾空白的粘贴内容
 * @return 对象原文数组；无法分割时返回原文行以便逐条校验
 */
function splitCredentialObjects(text) {
  const array = text.startsWith('[') && text.endsWith(']');
  const source = array ? text.slice(1, -1) : text;
  const parts = [];
  let depth = 0;
  let start = 0;
  for (const match of source.matchAll(/"(?:\\.|[^"\\\r\n])*"|[{}\[\],\n]/g)) {
    const char = match[0];
    if (char === '{' || char === '[') depth++;
    if (char === '}' || char === ']') depth--;
    if (depth !== 0) continue;
    if (!array && char === '\n') {
      const line = source.slice(start, match.index).trim();
      if (line) parts.push(line);
      start = match.index + 1;
    } else if (array && char === ',') {
      parts.push(source.slice(start, match.index).trim());
      start = match.index + 1;
    } else if (!array && char === '}') {
      parts.push(source.slice(start, match.index + 1).trim());
      start = match.index + 1;
    }
  }
  if (array) return [...parts, source.slice(start).trim()];
  const tail = source.slice(start).trim();
  if (tail) {
    const lines = tail.split(/\r?\n/).map(line => line.trim()).filter(Boolean);
    // 同一行对象后的残缺片段不能静默丢弃或当成下一条独立记录。
    if (source[start - 1] === '}') parts[parts.length - 1] += lines.shift();
    parts.push(...lines);
  }
  return parts;
}

/**
 * @brief 仅按用户选择构造单条导入记录，非法行不会被当成其他提供商的凭证。
 * @param token 单行输入
 * @param mode 当前方式
 * @return 传入导入管线的凭证对象；格式非法时为 null
 */
function oauthLineCredential(token, mode) {
  if (mode === 'anthropic-cookie' || mode === 'anthropic-setup-cookie') {
    const sessionKey = /^[^\s;={}\[\]"]+$/.test(token) ? token
      : token.replace(/^Cookie:\s*/i, '').match(/(?:^|;\s*)sessionKey=([^;\s]+)\s*(?:;|$)/)?.[1];
    if (!sessionKey) return null;
    return { type: 'anthropic', session_key: sessionKey, setup_token: mode === 'anthropic-setup-cookie' };
  }
  if (/\s|^[{["]/.test(token)) return null;
  if (mode === 'personalAccessToken') {
    return /^at-.+/.test(token) ? { type: 'codex', auth_mode: mode, access_token: token } : null;
  }
  if (mode === 'anthropic-setup') {
    return /^sk-ant-oat.+/.test(token) ? { type: 'anthropic', setup_token: true, access_token: token } : null;
  }
  // sub2api@7c874ac CreateAccountModal.vue: OPENAI_MOBILE_RT_CLIENT_ID
  return mode === 'codex-mobile'
    ? { type: 'codex', client_id: 'app_LlGpXReQgckcGGUo2JrYvtJK', refresh_token: token }
    : { type: mode, refresh_token: token };
}

/**
 * @brief 将每个非空行或 JSON 对象交给独立任务项；混合输入的坏项只发送空对象，不回传原文。
 * @param text 粘贴内容
 * @param mode 凭证格式
 * @param login 登录框对原生格式执行额外结构校验
 * @return 可提交的文件；非法记录仅保留位置及错误提示
 */
function pastedOAuthCredentialFiles(text, mode, login) {
  if (!text.trim()) return [];
  const json = mode === 'json' || mode === 'anthropic-json';
  const codexJSON = mode === 'json' && (login || ['auto', 'codex'].includes(document.getElementById('oauthImportProviderSelect')?.value || 'auto'));
  const parts = json ? splitCredentialObjects(text.trim()) : text.split(/\r?\n/);
  const files = [];
  const proxy = login && pasteUsesLoginProxy(mode) ? oauthProxyURLValue() : '';
  for (const [index, part] of parts.entries()) {
    const value = part.trim();
    if (!json && !value) continue;
    let raw;
    const jwt = codexJSON && value.match(/^("?)([\w-]+\.[\w-]+\.[\w-]+)\1$/);
    if (jwt) {
      raw = JSON.stringify({ tokens: { access_token: jwt[2] } });
    } else if (json) {
      try {
        const obj = JSON.parse(value);
        if (obj && typeof obj === 'object' && !Array.isArray(obj) &&
          (!login || (mode === 'json' ? (obj.tokens && typeof obj.tokens === 'object' && !Array.isArray(obj.tokens)) || obj.access_token || obj.accessToken
            : obj.claudeAiOauth || obj.credentials || obj.credential || obj.tokens || obj.refresh_token || obj.refreshToken || obj.access_token || obj.type === 'sub2api-data'))) raw = value;
      } catch { /* 已分隔的非法对象仅影响本项。 */ }
    } else {
      const credential = oauthLineCredential(value, mode);
      if (credential && proxy) credential.proxy_url = proxy;
      if (credential) raw = JSON.stringify(credential);
    }
    const number = String(index + 1).padStart(parts.length >= 10 || !json ? 5 : 1, '0');
    const file = new File([raw || '{}'], `${json ? 'paste' : 'line'}-${number}.json`, { type: 'application/json' });
    if (!raw) file.importError = window.t(oauthPasteErrorKey(mode, login));
    files.push(file);
  }
  return files;
}

/**
 * @brief 按输入方式说明格式要求，不拼接用户输入。
 * @param mode 授权方式
 * @param login 是否来自登录框
 * @return 对应的提示键
 */
function oauthPasteErrorKey(mode, login) {
  return ({
    json: login ? 'channels.codex.authJSONInvalid' : 'channels.oauth.credentialTextInvalid',
    'anthropic-json': 'channels.oauth.credentialTextInvalid',
    'anthropic-cookie': 'channels.anthropic.cookieInvalid',
    'anthropic-setup-cookie': 'channels.anthropic.cookieInvalid',
    'anthropic-setup': 'channels.anthropic.setupInvalid',
    personalAccessToken: 'channels.codex.personalAccessTokenInvalid'
  })[mode] || 'channels.oauth.rtInvalid';
}

/**
 * @brief 全部无效时直接展示本地校验结果，不发请求。
 * @param files 仅含占位内容及安全提示的文件
 * @param prefix 对话框前缀
 */
function showInvalidImportRows(files, prefix) {
  files.forEach((file, index) => updateOAuthCredentialImportProgress({
    event: 'progress', processed: index + 1, failed: index + 1, total: files.length,
    result: { file_name: file.name, status: 'failed', error: file.importError }
  }, prefix));
}

/**
 * @brief 两个对话框共用粘贴校验；只有同时选择了文件时才允许留空。
 * @param input 粘贴输入框
 * @param mode 所选 JSON 或刷新令牌格式
 * @param prefix 当前对话框的状态及进度节点前缀
 * @param fileCount 另选的上传文件数
 * @return 粘贴生成的文件列表；输入无效时提示并聚焦，返回 null
 */
function readOAuthCredentialPaste(input, mode, prefix, fileCount = 0) {
  const text = input?.value || '';
  const login = prefix === 'oauthLoginDialog';
  const pasted = pastedOAuthCredentialFiles(text, mode, login);
  if (fileCount || pasted.some(file => !file.importError)) {
    input?.removeAttribute?.('aria-invalid');
    return pasted;
  }
  const key = pasted.length ? oauthPasteErrorKey(mode, login)
    : login ? 'channels.oauth.pasteRequired' : 'channels.oauth.credentialInputRequired';
  resetOAuthCredentialImportProgress(prefix);
  if (pasted.length) showInvalidImportRows(pasted, prefix);
  setOAuthCredentialImportStatus(window.t(key), 'error', prefix);
  input?.setAttribute?.('aria-invalid', 'true');
  input?.focus?.();
  return null;
}

/**
 * @brief 多账号授权逐一生成独立链接；Gemini 也使用此手动回填流程，不占用 Codex 的本地端口。
 * @param provider 提供商选择框
 * @param method 授权方式选择框
 * @param button 开始或重试按钮
 * @param count 需要的独立登录会话数
 * @return 获取链接并更新对话框后完成的 Promise
 */
async function startOAuthImportLinks(provider, method, button, count) {
  if (activeOAuthLoginImport) return;
  const project = document.getElementById('geminiProjectID');
  if (method.value === 'code_assist' && /[\s/]/.test(project.value.trim())) {
    setCodexOAuthDialogStatus(window.t('channels.gemini.projectInvalid'), 'error');
    project.setAttribute('aria-invalid', 'true');
    project.focus();
    return;
  }
  project?.removeAttribute?.('aria-invalid');
  const controller = new AbortController();
  activeOAuthLoginImport = controller;
  const countInput = document.getElementById('oauthLinkCount');
  countInput.disabled = provider.disabled = method.disabled = button.disabled = true;
  resetOAuthCredentialImportProgress('oauthLoginDialog');
  const config = oauthProviderConfig(provider.value);
  setCodexOAuthDialogStatus(window.t(`${config.i18n}.oauthStarting`));
  try {
    const options = oauthStartOptions(provider.value, { proxyURL: oauthProxyURLValue(), method: method.value, count });
    options.signal = controller.signal;
    const links = await fetchDataWithAuth('/admin/oauth/credentials/authorize', options);
    if (controller.signal.aborted) return;
    if (!Array.isArray(links) || links.length !== count || !showOAuthSession(links[0], provider.value)) {
      throw new Error(window.t(`${config.i18n}.oauthFailed`));
    }
    oauthImportLinks = links;
    document.getElementById('oauthAuthorizationURL').value = links.map(link => link.url).join('\n');
    document.getElementById('oauthOpenLink').hidden = count > 1;
    document.getElementById('oauthSubmitCallback').disabled = false;
    if (count > 1) {
      const hint = document.getElementById('oauthCallbackHint');
      hint.setAttribute('data-i18n', 'channels.oauth.batchCallbackHint');
      hint.textContent = window.t('channels.oauth.batchCallbackHint');
    }
  } catch {
    if (controller.signal.aborted) return;
    if (!oauthImportLinks) provider.disabled = method.disabled = countInput.disabled = false;
    setCodexOAuthDialogStatus(window.t(provider.value === 'gemini' && method.value === 'ai_studio'
      ? 'channels.gemini.studioDescription' : `${config.i18n}.oauthFailed`), 'error');
  } finally {
    if (activeOAuthLoginImport === controller) {
      activeOAuthLoginImport = null;
      button.disabled = false;
    }
  }
}

/**
 * @brief 回调 URL 和 code#state 按 state 匹配，Google 裸码按生成顺序匹配；无效回调不消费链接。
 * @param text 非空回调文本
 * @param links 本次生成的授权链接
 * @return 按输入顺序的导入记录；所有回调均非法时返回 null
 */
function oauthCallbackFiles(text, links) {
  const states = new Set(links.map(link => link.state));
  let valid = 0;
  const files = text.split(/\r?\n/).map(line => line.trim()).filter(Boolean).map((line, index) => {
    let [code, state] = line.split('#');
    if (/^https?:/i.test(line) || /^\??code=/.test(line)) {
      const query = new URLSearchParams(line.slice(line.indexOf('?') + 1).split('#')[0]);
      code = query.get('code');
      state = query.get('state');
    } else if (!line.includes('#')) {
      state = links[index]?.state;
    }
    const ok = code && !/\s/.test(code) && states.has(state);
    if (ok) valid++;
    const raw = ok ? JSON.stringify({ state, authorization_code: code }) : '{}';
    const file = new File([raw], `line-${String(index + 1).padStart(5, '0')}.json`, { type: 'application/json' });
    if (!ok) file.importError = window.t('channels.oauth.invalidCallbackBatch');
    return file;
  });
  if (!valid) {
    resetOAuthCredentialImportProgress('oauthLoginDialog');
    showInvalidImportRows(files, 'oauthLoginDialog');
    return null;
  }
  return files;
}

/**
 * @brief 将登录框粘贴内容交给批量导入，保留对话框以便查看逐项结果。
 * @param provider 认证类型下拉框
 * @param method 当前提供商的授权方式下拉框
 * @param button 登录框提交按钮
 * @param input 本次提交的凭证或回调输入框
 * @param files 已按授权链接绑定的回调文件；普通粘贴从输入框解析
 * @return 导入跟踪结束或校验失败时完成的 Promise
 * @note 提交前清空输入，避免凭证残留和重复提交。
 */
async function importOAuthLoginCredentials(provider, method, button,
  input = document.getElementById('oauthLoginCredentialText'), files = readOAuthCredentialPaste(input, method.value, 'oauthLoginDialog')) {
  if (!files) return;
  const controller = new AbortController();
  activeOAuthLoginImport = controller;
  clearOAuthCredentialInput(input);
  input.readOnly = true;
  provider.disabled = true;
  method.disabled = true;
  try {
    const result = await importOAuthCredentials(files, button, fetchWithAuth, {
      provider: provider.value, prefix: 'oauthLoginDialog', signal: controller.signal
    });
    if (!controller.signal.aborted && (!result || result.failed > 0)) {
      input.readOnly = false;
      input.setAttribute?.('aria-invalid', 'true');
      input.focus?.({ preventScroll: true });
    }
  } finally {
    if (activeOAuthLoginImport === controller) {
      activeOAuthLoginImport = null;
      input.readOnly = false;
      provider.disabled = false;
      method.disabled = false;
      button.disabled = false;
    }
  }
}

/**
 * @brief 提交凭证导入任务并在发起任务的对话框内展示进度和结果。
 * @param files 选取或由粘贴生成的文件
 * @param button 提交期间禁用的按钮
 * @param fetcher 带管理认证的请求函数
 * @param options 凭证类型、优先级增量、轮询等待函数、进度节点前缀和中止信号
 * @return 任务汇总；无文件、请求失败或中止跟踪时返回 null
 * @note 新建渠道后刷新列表；中止页面请求不取消后台任务。
 */
async function importOAuthCredentials(files, button, fetcher = fetchWithAuth, options = {}) {
  const { provider = 'auto', priorityIncrement = 10, delay = codexOAuthDelay,
    prefix = 'oauthCredentialImport', signal } = options;
  const selectedFiles = Array.from(files || []).filter(Boolean);
  if (selectedFiles.length === 0) return null;
  const invalid = new Map(selectedFiles.filter(file => file.importError).map(file => [file.name, file.importError]));
  const onEvent = event => {
    if (event.result?.status === 'failed' && invalid.has(event.result.file_name)) {
      event.result.error = invalid.get(event.result.file_name);
    }
    if (!signal?.aborted) updateOAuthCredentialImportProgress(event, prefix);
  };
  const formData = new FormData();
  selectedFiles.forEach(file => formData.append('files', file));
  formData.append('provider', provider);
  if (prefix === 'oauthLoginDialog') formData.append('source', 'login');
  formData.append('priority_increment', String(priorityIncrement));
  try {
    if (button) button.disabled = true;
    const importingMessage = window.t('channels.oauth.importing', { count: selectedFiles.length });
    setCodexAuthStatus(importingMessage);
    setOAuthCredentialImportStatus(importingMessage, '', prefix);
    resetOAuthCredentialImportProgress(prefix);
    onEvent({ event: 'preparing', file_count: selectedFiles.length });
    const response = await fetcher('/admin/oauth/credentials/import/jobs', {
      method: 'POST',
      body: formData,
      signal
    });
    const started = await parseOAuthCredentialImportResponse(response);
    if (signal?.aborted) return null;
    if (!started?.job_id) throw new Error(window.t('channels.oauth.importFailed'));
    onEvent({ event: 'start', total: started.total });
    const result = await pollOAuthCredentialImportJob(
      started.job_id, started.total, fetcher, onEvent, delay, { signal }
    );
    if (signal?.aborted) return null;
    const created = Number(result?.created) || 0;
    const skipped = Number(result?.skipped) || 0;
    const failed = Number(result?.failed) || 0;
    const message = window.t('channels.oauth.importSummary', { created, skipped, failed });
    const kind = failed > 0 ? 'error' : 'success';
    setCodexAuthStatus(message, kind);
    setOAuthCredentialImportStatus(message, kind, prefix);
    if (failed > 0) {
      const failure = result.results.find(row => row.status === 'failed');
      const diagnostic = failure?.error && window.t('channels.oauth.progressErrorItem', {
        file: safeImportText(failure.file_name), error: safeImportText(failure.error)
      });
      window.showError?.(diagnostic ? `${message} ${diagnostic}` : message);
    } else if (window.showSuccess) {
      window.showSuccess(message);
    }
    if (created > 0) await reloadChannelsList();
    return result;
  } catch (error) {
    if (signal?.aborted) return null;
    const responseError = error instanceof OAuthCredentialImportResponseError;
    const detail = responseError ? safeImportText(error.message) : '';
    const message = detail && (prefix !== 'oauthLoginDialog' || (detail === error.message &&
      /^(too many OAuth credential import jobs|OAuth credential import job|credential import exceeds|credential file|http: request body too large)/i.test(detail)))
      ? detail : window.t('channels.oauth.importFailed');
    setCodexAuthStatus(message, 'error');
    setOAuthCredentialImportStatus(message, 'error', prefix);
    if (window.showError) window.showError(message);
    try {
      await reloadChannelsList();
    } catch {
      console.warn('Failed to reload channels after an interrupted OAuth credential import');
    }
    return null;
  } finally {
    if (button && !signal?.aborted) button.disabled = false;
  }
}

async function parseOAuthCredentialImportResponse(response) {
  return parseAdminJobResponse(response, 'channels.oauth.importFailed');
}

async function parseAdminJobResponse(response, fallbackKey) {
  let payload;
  try {
    payload = JSON.parse(await response.text());
  } catch (_) {
    throw new OAuthCredentialImportResponseError(
      window.t(fallbackKey),
      Number(response?.status) || 0
    );
  }
  if (!response?.ok || !payload?.success) {
    throw new OAuthCredentialImportResponseError(
      payload?.error || window.t(fallbackKey),
      Number(response?.status) || 0
    );
  }
  return payload.data;
}

/**
 * @brief 按已读游标轮询凭证导入结果，暂时断线时有限重试。
 * @param jobID 服务端任务编号
 * @param total 任务凭证总数
 * @param fetcher 带认证的请求函数
 * @param onEvent 接收进度及逐项结果的回调
 * @param delay 两次轮询之间的等待函数
 * @param recovery 已处理的结果、计数和中止信号
 * @return 导入汇总；任务中断、请求失败或终止跟踪时拒绝
 */
async function pollOAuthCredentialImportJob(jobID, total, fetcher, onEvent, delay, recovery = {}) {
  let cursor = Math.max(0, Number(recovery.cursor) || 0);
  let created = Math.max(0, Number(recovery.created) || 0);
  let skipped = Math.max(0, Number(recovery.skipped) || 0);
  let failed = Math.max(0, Number(recovery.failed) || 0);
  let consecutiveNetworkErrors = 0;
  const results = Array.isArray(recovery.results) ? [...recovery.results] : [];
  const signal = recovery.signal;

  for (;;) {
    let view;
    try {
      const response = await fetcher(
        `/admin/oauth/credentials/import/jobs/${encodeURIComponent(jobID)}?after=${cursor}`,
        { method: 'GET', signal }
      );
      view = await parseOAuthCredentialImportResponse(response);
      consecutiveNetworkErrors = 0;
    } catch (error) {
      if (signal?.aborted) throw error;
      if (error instanceof OAuthCredentialImportResponseError &&
          error.status !== 429 && error.status < 500) {
        throw error;
      }
      consecutiveNetworkErrors++;
      if (consecutiveNetworkErrors > OAUTH_CREDENTIAL_IMPORT_MAX_NETWORK_ERRORS) {
        throw new OAuthCredentialImportResponseError(window.t('channels.oauth.importProgressUnavailable', { job: jobID }));
      }
      onEvent({ event: 'reconnecting', processed: cursor, total, created, skipped, failed });
      await delay(Math.min(
        OAUTH_CREDENTIAL_IMPORT_POLL_INTERVAL_MS * consecutiveNetworkErrors,
        5000
      ), signal);
      continue;
    }

    for (const result of Array.isArray(view?.results) ? view.results : []) {
      results.push(result);
      cursor++;
      if (result.status === 'created') created++;
      else if (result.status === 'skipped') skipped++;
      else failed++;
      onEvent({
        event: 'progress', processed: cursor, total,
        created, skipped, failed, file_name: result.file_name, result
      });
    }
    const next = Math.max(cursor, Number(view?.next) || 0);
    cursor = next;

    if (view?.status === 'succeeded') {
      const summary = {
        created: Number(view.created) || 0,
        skipped: Number(view.skipped) || 0,
        failed: Number(view.failed) || 0,
        results
      };
      onEvent({ event: 'complete', processed: cursor, total, ...summary });
      return summary;
    }
    if (view?.status && view.status !== 'running') {
      throw new OAuthCredentialImportResponseError(view.error || window.t('channels.oauth.importJobStopped'));
    }
    onEvent({
      event: 'processing', processed: cursor, total,
      created, skipped, failed, file_name: view?.file_name || ''
    });
    await delay(OAUTH_CREDENTIAL_IMPORT_POLL_INTERVAL_MS, signal);
  }
}

async function readXAICredentialImportStream(response, onEvent, recovery) {
  if (!response?.ok) {
    let message = window.t('channels.oauth.importFailed');
    try {
      const payload = JSON.parse(await response.text());
      message = payload?.error || message;
    } catch (_) {
      // Keep the localized fallback for malformed error responses.
    }
    throw new Error(message);
  }

  const state = {
    jobID: '', total: 0, cursor: 0, created: 0, skipped: 0, failed: 0, results: []
  };
  let complete = null;
  let buffer = '';
  const consumeBlock = block => {
    const data = block
      .split(/\r?\n/)
      .filter(line => line.startsWith('data:'))
      .map(line => line.slice(5).trimStart())
      .join('\n');
    if (!data) return;
    const event = JSON.parse(data);
    if (event.job_id) state.jobID = event.job_id;
    state.total = Math.max(state.total, Number(event.total) || 0);
    if (event.event === 'progress' && event.result) {
      state.results.push(event.result);
      state.cursor = Math.max(state.cursor + 1, Number(event.processed) || 0);
      state.created = Math.max(0, Number(event.created) || 0);
      state.skipped = Math.max(0, Number(event.skipped) || 0);
      state.failed = Math.max(0, Number(event.failed) || 0);
    }
    if (event.event === 'complete') complete = event;
    onEvent(event);
  };
  const drain = final => {
    for (;;) {
      const boundary = /\r?\n\r?\n/.exec(buffer);
      if (!boundary) break;
      consumeBlock(buffer.slice(0, boundary.index));
      buffer = buffer.slice(boundary.index + boundary[0].length);
    }
    if (final && buffer.trim()) {
      consumeBlock(buffer);
      buffer = '';
    }
  };
  const resume = async error => {
    if (!state.jobID || recovery.signal?.aborted) throw error;
    onEvent({
      event: 'reconnecting', processed: state.cursor, total: state.total,
      created: state.created, skipped: state.skipped, failed: state.failed
    });
    return pollOAuthCredentialImportJob(
      state.jobID,
      state.total,
      recovery.fetcher,
      onEvent,
      recovery.delay,
      { ...state, signal: recovery.signal }
    );
  };

  try {
    if (response.body?.getReader) {
      const reader = response.body.getReader();
      const decoder = new TextDecoder();
      for (;;) {
        const { done, value } = await reader.read();
        if (done) break;
        buffer += decoder.decode(value, { stream: true });
        drain(false);
      }
      buffer += decoder.decode();
    } else {
      buffer = await response.text();
    }
    drain(true);
  } catch (error) {
    return resume(error);
  }
  if (!complete) {
    return resume(new Error(window.t('channels.oauth.importStreamIncomplete')));
  }
  return {
    created: Number(complete.created) || 0,
    skipped: Number(complete.skipped) || 0,
    failed: Number(complete.failed) || 0,
    results: state.results
  };
}

/**
 * @brief 复用渠道认证选项名称生成凭证清理的提供商文案。
 * @param authType 渠道认证类型。
 * @return 返回公共选项标签；未登记类型返回原类型文本。
 */
function oauthCredentialCleanupProviderLabel(authType) {
  // 与筛选及编辑器共用名称，未知类型仍保留原值。
  return getChannelAuthTypeOptions().find(option => option.value === authType)?.label || authType;
}

function openOAuthCredentialCleanupDialog(trigger = null) {
  const dialog = document.getElementById('oauthCredentialCleanupDialog');
  const authType = document.getElementById('oauthCredentialCleanupAuthType');
  if (!dialog) return false;
  oauthCredentialCleanupDialogTrigger = trigger;
  if (!dialog.open && typeof dialog.showModal === 'function') dialog.showModal();
  authType?.focus?.();
  return true;
}

function closeOAuthCredentialCleanupDialog() {
  const dialog = document.getElementById('oauthCredentialCleanupDialog');
  if (dialog?.open) dialog.close();
  const trigger = oauthCredentialCleanupDialogTrigger;
  oauthCredentialCleanupDialogTrigger = null;
  trigger?.focus?.();
}

function setOAuthCredentialCleanupButtonState(button, state) {
  if (!button) return;
  const label = button.querySelector?.('span') || button;
  button.dataset.state = state;
  button.removeAttribute?.('aria-busy');
  button.removeAttribute?.('aria-disabled');
  if (state === 'running') {
    if (label.dataset) label.dataset.i18n = 'channels.oauth.cleanupStop';
    if (button.dataset) button.dataset.i18nTitle = 'channels.oauth.cleanupStopTitle';
    label.textContent = window.t('channels.oauth.cleanupStop');
    button.title = window.t('channels.oauth.cleanupStopTitle');
    button.disabled = false;
    return;
  }
  if (state === 'stopping') {
    if (label.dataset) label.dataset.i18n = 'channels.oauth.cleanupStopping';
    if (button.dataset) button.dataset.i18nTitle = 'channels.oauth.cleanupStopTitle';
    label.textContent = window.t('channels.oauth.cleanupStopping');
    button.title = window.t('channels.oauth.cleanupStopTitle');
    button.disabled = false;
    button.setAttribute?.('aria-disabled', 'true');
    button.setAttribute?.('aria-busy', 'true');
    return;
  }
  if (label.dataset) label.dataset.i18n = 'channels.oauth.cleanupStart';
  if (button.dataset) button.dataset.i18nTitle = 'channels.oauth.cleanupTitle';
  label.textContent = window.t('channels.oauth.cleanupStart');
  button.title = window.t('channels.oauth.cleanupTitle');
  button.disabled = false;
}

function replaceOAuthCredentialCleanupModelOptions(select, models, placeholderKey) {
  if (!select) return;
  const placeholder = document.createElement('option');
  placeholder.value = '';
  placeholder.textContent = window.t(placeholderKey);
  const options = [placeholder];
  for (const modelName of models) {
    const option = document.createElement('option');
    option.value = modelName;
    option.textContent = modelName;
    options.push(option);
  }
  select.replaceChildren(...options);
  select.value = '';
}

async function loadOAuthCredentialCleanupModels(
  authType,
  modelSelect,
  cleanupButton,
  fetcher = fetchDataWithAuth
) {
  const selectedModel = String(modelSelect?.value || '').trim();
  const sequence = ++oauthCredentialCleanupModelLoadSequence;
  replaceOAuthCredentialCleanupModelOptions(modelSelect, [], 'channels.oauth.cleanupModelsLoading');
  modelSelect.disabled = true;
  if (!activeOAuthCredentialCleanup) cleanupButton.disabled = true;
  try {
    const result = await fetcher(
      `/admin/oauth/credentials/cleanup/options?auth_type=${encodeURIComponent(authType)}`
    );
    if (sequence !== oauthCredentialCleanupModelLoadSequence) return null;
    const models = [...new Set(Array.isArray(result?.models)
      ? result.models.map(value => String(value).trim()).filter(Boolean)
      : [])];
    oauthCredentialCleanupOptions = { models };
    replaceOAuthCredentialCleanupModelOptions(
      modelSelect,
      models,
      models.length > 0
        ? 'channels.oauth.cleanupSelectModel'
        : 'channels.oauth.cleanupNoModelsForType'
    );
    if (models.includes(selectedModel)) modelSelect.value = selectedModel;
    modelSelect.disabled = models.length === 0 || Boolean(activeOAuthCredentialCleanup);
    if (!activeOAuthCredentialCleanup) cleanupButton.disabled = modelSelect.value.trim() === '';
    return result;
  } catch (error) {
    if (sequence !== oauthCredentialCleanupModelLoadSequence) return null;
    oauthCredentialCleanupOptions = { models: [] };
    replaceOAuthCredentialCleanupModelOptions(modelSelect, [], 'channels.oauth.cleanupModelsLoadFailed');
    modelSelect.disabled = true;
    if (!activeOAuthCredentialCleanup) cleanupButton.disabled = true;
    throw error;
  }
}

function getOAuthCredentialCleanupProgressElements() {
  return {
    container: document.getElementById('oauthCredentialCleanupProgress'),
    progress: document.getElementById('oauthCredentialCleanupProgressBar'),
    counter: document.getElementById('oauthCredentialCleanupProgressCounter'),
    detail: document.getElementById('oauthCredentialCleanupProgressDetail'),
    counts: document.getElementById('oauthCredentialCleanupProgressCounts'),
    results: document.getElementById('oauthCredentialCleanupResults')
  };
}

function resetOAuthCredentialCleanupProgress() {
  const { container, progress, counter, detail, counts, results } = getOAuthCredentialCleanupProgressElements();
  if (container) {
    container.hidden = false;
    delete container.dataset.kind;
  }
  if (progress) {
    progress.max = 1;
    progress.value = 0;
  }
  if (counter) counter.textContent = window.t('channels.oauth.cleanupCounter', { processed: 0, total: 0 });
  if (detail) detail.textContent = window.t('channels.oauth.cleanupStarting');
  if (counts) counts.textContent = window.t('channels.oauth.cleanupCounts', {
    healthy: 0, refreshed: 0, disabled: 0, deleted: 0, failed: 0, skipped: 0
  });
  if (results) results.replaceChildren();
}

function appendOAuthCredentialCleanupResult(event, results) {
  if (!results || event.event !== 'progress') return;
  const item = document.createElement('li');
  const status = window.t(`channels.oauth.cleanupStatus.${event.status || 'failed'}`);
  item.dataset.status = event.status || 'failed';
  item.textContent = window.t('channels.oauth.cleanupResult', {
    channel: event.channel_name || `#${event.channel_id || ''}`,
    status
  });
  if (event.error) item.textContent += ` · ${event.error}`;
  results.append(item);
}

function updateOAuthCredentialCleanupProgress(event) {
  if (!event || typeof event !== 'object') return;
  const { container, progress, counter, detail, counts, results } = getOAuthCredentialCleanupProgressElements();
  const total = Math.max(0, Number(event.total) || 0);
  const processed = Math.min(total, Math.max(0, Number(event.processed) || 0));
  const summary = {
    healthy: Math.max(0, Number(event.healthy) || 0),
    refreshed: Math.max(0, Number(event.refreshed) || 0),
    disabled: Math.max(0, Number(event.disabled) || 0),
    deleted: Math.max(0, Number(event.deleted) || 0),
    failed: Math.max(0, Number(event.failed) || 0),
    skipped: Math.max(0, Number(event.skipped) || 0)
  };
  if (container) container.hidden = false;
  if (progress) {
    progress.max = Math.max(1, total);
    progress.value = processed;
  }
  if (counter) counter.textContent = window.t('channels.oauth.cleanupCounter', { processed, total });
  if (counts) counts.textContent = window.t('channels.oauth.cleanupCounts', summary);
  appendOAuthCredentialCleanupResult(event, results);
  if (!detail) return;

  const stageData = {
    channel: event.channel_name || `#${event.channel_id || ''}`,
    model: event.model || window.t('channels.oauth.cleanupNoModelSelected')
  };
  switch (event.event) {
    case 'start':
      detail.textContent = window.t('channels.oauth.cleanupStarted', { total });
      break;
    case 'testing':
    case 'refreshing':
    case 'disabling':
    case 'deleting':
    case 'retesting':
      detail.textContent = window.t(`channels.oauth.cleanupStage.${event.event}`, stageData);
      break;
    case 'progress':
      detail.textContent = window.t('channels.oauth.cleanupProcessed', {
        channel: stageData.channel,
        status: window.t(`channels.oauth.cleanupStatus.${event.status || 'failed'}`)
      });
      break;
    case 'reconnecting':
      detail.textContent = window.t('channels.oauth.cleanupReconnecting');
      break;
    case 'complete':
      if (event.status === 'cancelled') {
        detail.textContent = window.t('channels.oauth.cleanupStopped');
        if (container) container.dataset.kind = 'warning';
      } else {
        detail.textContent = event.status === 'succeeded'
          ? window.t('channels.oauth.cleanupComplete')
          : (event.error || window.t('channels.oauth.cleanupFailed'));
        if (container) container.dataset.kind = event.status === 'succeeded' ? 'success' : 'error';
      }
      break;
    default:
      break;
  }
}

async function readAdminSSEStream(response, onEvent, failedKey, incompleteKey, eventErrorStatus = 400) {
  if (!response?.ok) {
    await parseAdminJobResponse(response, failedKey);
    throw new Error(window.t(failedKey));
  }

  let buffer = '';
  let complete = null;
  const consumeBlock = block => {
    const data = block
      .split(/\r?\n/)
      .filter(line => line.startsWith('data:'))
      .map(line => line.slice(5).trimStart())
      .join('\n');
    if (!data) return;
    const event = JSON.parse(data);
    if (event.event === 'error') {
      throw new OAuthCredentialImportResponseError(
        event.error || window.t(failedKey),
        eventErrorStatus
      );
    }
    if (event.event === 'complete') complete = event;
    onEvent(event);
  };
  const drain = final => {
    for (;;) {
      const boundary = /\r?\n\r?\n/.exec(buffer);
      if (!boundary) break;
      consumeBlock(buffer.slice(0, boundary.index));
      buffer = buffer.slice(boundary.index + boundary[0].length);
    }
    if (final && buffer.trim()) {
      consumeBlock(buffer);
      buffer = '';
    }
  };

  if (response.body?.getReader) {
    const reader = response.body.getReader();
    const decoder = new TextDecoder();
    for (;;) {
      const { done, value } = await reader.read();
      if (done) break;
      buffer += decoder.decode(value, { stream: true });
      drain(false);
      if (complete) {
        try { await reader.cancel?.(); } catch (_) {}
        return complete;
      }
    }
    buffer += decoder.decode();
  } else {
    buffer = await response.text();
  }
  drain(true);
  if (!complete) throw new Error(window.t(incompleteKey));
  return complete;
}

async function readOAuthCredentialCleanupStream(response, onEvent) {
  return readAdminSSEStream(
    response,
    onEvent,
    'channels.oauth.cleanupFailed',
    'channels.oauth.cleanupStreamIncomplete',
    404
  );
}

async function followOAuthCredentialCleanupJob(jobID, total, fetcher, onEvent, delay = codexOAuthDelay) {
  let cursor = 0;
  let consecutiveNetworkErrors = 0;
  let latest = { processed: 0, total, healthy: 0, refreshed: 0, disabled: 0, deleted: 0, failed: 0, skipped: 0 };
  for (;;) {
    try {
      const response = await fetcher(
        `/admin/oauth/credentials/cleanup/jobs/${encodeURIComponent(jobID)}/stream?after=${cursor}`,
        { method: 'GET', headers: { Accept: 'text/event-stream' } }
      );
      const complete = await readOAuthCredentialCleanupStream(response, event => {
        cursor = Math.max(cursor, Number(event.sequence) || 0);
        latest = { ...latest, ...event };
        consecutiveNetworkErrors = 0;
        onEvent(event);
      });
      if (complete.status !== 'succeeded' && complete.status !== 'cancelled') {
        throw new OAuthCredentialImportResponseError(
          complete.error || window.t('channels.oauth.cleanupFailed'),
          400
        );
      }
      const summary = {
        healthy: Number(complete.healthy) || 0,
        refreshed: Number(complete.refreshed) || 0,
        disabled: Number(complete.disabled) || 0,
        deleted: Number(complete.deleted) || 0,
        failed: Number(complete.failed) || 0,
        skipped: Number(complete.skipped) || 0,
        total: Number(complete.total) || total
      };
      if (complete.status === 'cancelled') summary.cancelled = true;
      return summary;
    } catch (error) {
      if (error instanceof OAuthCredentialImportResponseError && error.status < 500) {
        throw error;
      }
      consecutiveNetworkErrors++;
      onEvent({ ...latest, event: 'reconnecting' });
      await delay(Math.min(OAUTH_CREDENTIAL_IMPORT_POLL_INTERVAL_MS * consecutiveNetworkErrors, 5000));
    }
  }
}

async function cleanupOAuthCredentials(
  authType,
  modelName,
  action = 'disable',
  fetcher = fetchWithAuth,
  onEvent = updateOAuthCredentialCleanupProgress,
  delay = codexOAuthDelay,
  onStarted = null
) {
  action = action === 'delete' ? 'delete' : 'disable';
  const requestID = typeof globalThis.crypto?.randomUUID === 'function'
    ? globalThis.crypto.randomUUID()
    : `cleanup-${Date.now()}-${Math.random().toString(36).slice(2)}`;
  let attempts = 0;
  for (;;) {
    try {
      const response = await fetcher('/admin/oauth/credentials/cleanup/jobs', {
        method: 'POST',
        headers: {
          Accept: 'application/json',
          'Content-Type': 'application/json',
          'Idempotency-Key': requestID
        },
        body: JSON.stringify({ auth_type: authType, model: modelName, action })
      });
      const started = await parseAdminJobResponse(response, 'channels.oauth.cleanupFailed');
      if (!started?.job_id) {
        throw new OAuthCredentialImportResponseError(window.t('channels.oauth.cleanupFailed'), 400);
      }
      if (typeof onStarted === 'function') onStarted(started);
      return followOAuthCredentialCleanupJob(started.job_id, Number(started.total) || 0, fetcher, onEvent, delay);
    } catch (error) {
      const status = error instanceof OAuthCredentialImportResponseError ? error.status : 0;
      const retryable = status === 0 || status === 408 ||
        (status >= 200 && status < 300) || status >= 500;
      if (!retryable) {
        throw error;
      }
      attempts++;
      onEvent({ event: 'reconnecting', processed: 0, total: 0 });
      await delay(Math.min(OAUTH_CREDENTIAL_IMPORT_POLL_INTERVAL_MS * attempts, 5000));
    }
  }
}

async function cancelOAuthCredentialCleanup(
  jobID,
  fetcher = fetchWithAuth,
  delay = codexOAuthDelay,
  signal = undefined
) {
  let attempts = 0;
  for (;;) {
    if (signal?.aborted) throw signal.reason || new Error('Credential cleanup cancellation was aborted');
    try {
      const response = await fetcher(
        `/admin/oauth/credentials/cleanup/jobs/${encodeURIComponent(jobID)}/cancel`,
        { method: 'POST', headers: { Accept: 'application/json' }, signal }
      );
      return await parseAdminJobResponse(response, 'channels.oauth.cleanupStopFailed');
    } catch (error) {
      if (signal?.aborted) throw signal.reason || error;
      const status = error instanceof OAuthCredentialImportResponseError ? error.status : 0;
      const retryable = status === 0 || status === 408 ||
        (status >= 200 && status < 300) || status >= 500;
      if (!retryable) throw error;
      attempts++;
      await delay(Math.min(OAUTH_CREDENTIAL_IMPORT_POLL_INTERVAL_MS * attempts, 5000), signal);
    }
  }
}

function oauthCredentialRefreshTarget(authType) {
  switch (authType) {
    case 'accio_oauth':
      return { resource: 'accio-credential', label: 'Accio', i18n: 'channels.accio', keyNote: 'Accio OAuth AT' };
    case 'qoder_oauth':
      return { resource: 'qoder-credential', label: 'Qoder', i18n: 'channels.qoder', keyNote: 'Qoder OAuth AT' };
    case 'codebuddy_oauth':
      return { resource: 'codebuddy-credential', label: 'CodeBuddy', i18n: 'channels.codebuddy', keyNote: 'CodeBuddy OAuth AT' };
    case 'antigravity_oauth':
      return { resource: 'antigravity-credential', label: 'Antigravity', i18n: 'channels.antigravity', keyNote: 'Antigravity OAuth AT' };
    case 'anthropic_oauth':
      return { resource: 'anthropic-credential', label: 'Anthropic', i18n: 'channels.anthropic', keyNote: 'Anthropic OAuth AT' };
    case 'cursor_oauth':
      return { resource: 'cursor-credential', label: 'Cursor', i18n: 'channels.cursor', keyNote: 'Cursor OAuth AT' };
    case 'xai_oauth':
      return { resource: 'xai-credential', label: 'xAI', i18n: 'channels.xai', keyNote: 'xAI OAuth AT' };
    case 'zai_oauth':
      return { resource: 'zai-credential', label: 'Z.ai', i18n: 'channels.zai', keyNote: 'Z.ai Coding Plan Key', tokenField: 'api_key' };
    case 'codex_oauth':
      return { resource: 'codex-credential', label: 'Codex', i18n: 'channels.codex', keyNote: 'Codex OAuth AT' };
    default:
      return null;
  }
}

// 与后端 util.MaskAPIKey 保持同一规则：OAuth 合成 Key 行显示的掩码值
// 必须和编辑器加载路径（channelKeysForAdmin）产出的值一致。
function maskOAuthSyntheticKey(token) {
  const value = String(token || '');
  if (value.length <= 6) return '****';
  return `${value.slice(0, 3)}.${value.slice(-3)}`;
}

async function refreshOAuthCredential(channelID, fetcher = fetchDataWithAuth, authType = 'codex_oauth') {
  const target = oauthCredentialRefreshTarget(authType);
  if (!target) {
    throw new Error('This channel does not support credential refresh');
  }
  const numericID = Number(channelID);
  if (!Number.isInteger(numericID) || numericID <= 0) {
    throw new Error(`A saved ${target.label} channel is required`);
  }
  return fetcher(`/admin/channels/${numericID}/${target.resource}/refresh`, { method: 'POST' });
}

function getOAuthUsageState(channelID) {
  const numericID = Number(channelID);
  if (!Number.isInteger(numericID) || numericID <= 0) return null;
  return oauthUsageStateByChannelID.get(numericID) || null;
}

function getAnthropicResetCreditsState(channelID) {
  const numericID = Number(channelID);
  const state = anthropicResetCreditsByChannelID.get(numericID);
  if (state) return state;
  const channelList = typeof channels !== 'undefined' && Array.isArray(channels) ? channels : [];
  const channel = channelList.find(item => Number(item?.id) === numericID && item.auth_type === 'anthropic_oauth');
  const data = channel?.oauth_usage?.anthropic_reset_credits;
  return data ? { status: 'ready', data, cached: true } : null;
}

function anthropicResetCreditsChannelVersion(channel) {
  return { identity: JSON.stringify([channel.auth_type, channel.created_at || '']), updatedAt: channel.updated_at || '' };
}

function syncAnthropicResetCreditsFromChannels(channelList) {
  for (const channel of channelList) {
    const channelID = Number(channel?.id);
    const previous = anthropicResetCreditsChannelVersionByID.get(channelID);
    if (!previous) continue;
    const next = anthropicResetCreditsChannelVersion(channel);
    if (next.identity === previous.identity && next.updatedAt === previous.updatedAt) continue;
    anthropicResetCreditsChannelVersionByID.set(channelID, next);
    // Credential refreshes bump updated_at. Keep an in-flight redeem and a
    // fresh usage result when the list contains that same persisted snapshot.
    const state = anthropicResetCreditsByChannelID.get(channelID);
    if (next.identity === previous.identity && (state?.reset_status === 'loading' ||
        (state?.data?.fetched_at && state.data.fetched_at === channel.oauth_usage?.anthropic_reset_credits?.fetched_at))) continue;
    anthropicResetCreditsOperationByChannelID.delete(channelID);
    anthropicResetCreditsByChannelID.delete(channelID);
  }
}

function publishOAuthUsageResult(channelID, data, operationID) {
  oauthUsageStateByChannelID.set(channelID, { status: 'ready', data });
  // A query started before redemption must not restore credits that may have been consumed.
  if ((oauthUsageLastOperationByChannelID.get(channelID) || 0) > operationID ||
      anthropicResetCreditsByChannelID.get(channelID)?.reset_status === 'loading') return;
  const channelList = typeof channels !== 'undefined' && Array.isArray(channels) ? channels : [];
  const channel = channelList.find(item => Number(item?.id) === channelID && item.auth_type === 'anthropic_oauth');
  if (!channel) return;
  anthropicResetCreditsChannelVersionByID.set(channelID, anthropicResetCreditsChannelVersion(channel));
  const credits = data.anthropic_reset_credits;
  anthropicResetCreditsByChannelID.set(channelID, credits
    ? { status: 'ready', data: credits } : { status: 'idle', data: null });
}

function anthropicResetWindowLabels(windows) {
  const keys = { five_hour: 'anthropicResetFiveHour', seven_day: 'anthropicResetSevenDay', seven_day_overage_included: 'anthropicResetSevenDayOverage' };
  return (Array.isArray(windows) ? windows : []).map(name => keys[name]
    ? window.t(`channels.oauth.${keys[name]}`) : name).join(', ');
}

function hasAnthropicResetCredits(state) {
  return state?.status === 'ready' && state.data?.credits?.some(credit =>
    Number(credit?.resets_left) > 0 && (!credit.expires_at || Date.parse(credit.expires_at) > Date.now()));
}

/**
 * @brief 确认消耗持有的 Claude 重置券，兑换资格由上游判断。
 * @param channelID 渠道 ID。
 * @param fetcher 管理 API 请求函数。
 * @param options 兑换后的刷新选项。
 * @return 未确认、操作进行中或没有有效券时为 null，否则返回兑换结果；请求失败抛出错误。
 */
async function confirmAnthropicQuotaReset(channelID, fetcher = fetchDataWithAuth, options = {}) {
  const state = getAnthropicResetCreditsState(channelID);
  if (state?.reset_status === 'loading' || state?.status === 'loading') return null;
  if (!hasAnthropicResetCredits(state)) return null;
  const credit = state.data.credits.find(item => Number(item?.resets_left) > 0 &&
    (!item.expires_at || Date.parse(item.expires_at) > Date.now()));
  const message = window.t('channels.oauth.anthropicResetConfirm', {
    windows: anthropicResetWindowLabels(credit?.clears) || '—',
    count: Math.max(0, state.data.credits.reduce((sum, item) => sum + Math.max(0, Number(item.resets_left) || 0), 0) - 1)
  });
  if (!await window.showConfirm({ message, danger: true })) return null;
  return redeemAnthropicResetCredit(channelID, fetcher, options);
}

async function redeemAnthropicResetCredit(channelID, fetcher = fetchDataWithAuth, options = {}) {
  const numericID = Number(channelID);
  const channelList = typeof channels !== 'undefined' && Array.isArray(channels) ? channels : [];
  const channel = channelList.find(item => Number(item?.id) === numericID && item?.auth_type === 'anthropic_oauth');
  if (!Number.isInteger(numericID) || numericID <= 0 || !channel) throw new Error('An Anthropic OAuth channel is required');
  anthropicResetCreditsChannelVersionByID.set(numericID, anthropicResetCreditsChannelVersion(channel));
  const previous = getAnthropicResetCreditsState(numericID);
  if (previous?.reset_status === 'loading') return null;
  if (!hasAnthropicResetCredits(previous)) {
    throw new Error(window.t('channels.oauth.anthropicResetUnavailable'));
  }
  const operation = Symbol();
  anthropicResetCreditsOperationByChannelID.set(numericID, operation);
  anthropicResetCreditsByChannelID.set(numericID, { ...previous, reset_status: 'loading', reset_error: '', reset_feedback: '' });
  const usageOperation = ++oauthUsageOperationSequence;
  oauthUsageLastOperationByChannelID.set(numericID, usageOperation);
  rerenderOAuthUsage();
  try {
    const result = await fetcher(`/admin/channels/${numericID}/anthropic-reset-credits/redeem`, {
      method: 'POST'
    });
    const outcomeKeys = {
      reset: 'resetSuccess', already_used: 'anthropicResetAlreadyUsed', not_limited: 'anthropicResetNotLimited',
      cooldown: 'anthropicResetInCooldown', ineligible: 'anthropicResetIneligible', unknown: 'anthropicResetUnknown'
    };
    if (!result || !Object.hasOwn(outcomeKeys, result.outcome)) throw new Error(window.t('channels.oauth.resetInvalid'));
    if (anthropicResetCreditsOperationByChannelID.get(numericID) !== operation) return result;
    const hasWarnings = Array.isArray(result.warnings) && result.warnings.length > 0;
    const feedbackKey = result.outcome === 'reset' && (hasWarnings || !result.usage)
      ? 'resetSuccessNeedsRefresh' : outcomeKeys[result.outcome];
    const data = result.credits;
    const validCredits = result.outcome !== 'unknown' && data && typeof data.eligible === 'boolean' && Number.isInteger(data.available_count) && Array.isArray(data.credits);
    anthropicResetCreditsByChannelID.set(numericID, {
      status: validCredits ? 'ready' : 'idle', data: validCredits ? data : null,
      reset_status: result.outcome, reset_feedback: window.t(`channels.oauth.${feedbackKey}`)
    });
    if (oauthUsageLastOperationByChannelID.get(numericID) === usageOperation) {
      if (result.usage && Array.isArray(result.usage.windows)) {
        oauthUsageOperationByChannelID.delete(numericID);
        oauthUsageStateByChannelID.set(numericID, { status: 'ready', data: result.usage });
      } else if (result.outcome === 'reset') {
        oauthUsageOperationByChannelID.delete(numericID);
        oauthUsageStateByChannelID.set(numericID, { status: 'error', error: window.t('channels.oauth.resetNeedsRefresh') });
      }
    }
    // Consumption has finished; a list reload failure must not turn it into a retry.
    if (result.outcome === 'reset' && options.reload !== false && typeof loadChannels === 'function') {
      try { await loadChannels({ refreshUsage: false }); } catch { /* The result remains visible below. */ }
      const currentChannels = typeof channels !== 'undefined' && Array.isArray(channels) ? channels : [];
      if (!getAnthropicResetCreditsState(numericID) && currentChannels.some(item => Number(item?.id) === numericID && item.auth_type === 'anthropic_oauth')) {
        anthropicResetCreditsByChannelID.set(numericID, {
          status: 'idle', reset_status: result.outcome, reset_feedback: window.t(`channels.oauth.${feedbackKey}`)
        });
      }
    }
    return result;
  } catch (error) {
    if (anthropicResetCreditsOperationByChannelID.get(numericID) === operation) {
      // Coded server rejections all precede the claim POST; anything else may have consumed a reset.
      const rejected = typeof error?.response?.data?.code === 'string';
      anthropicResetCreditsByChannelID.set(numericID, rejected ? {
        ...previous, reset_status: 'error',
        reset_error: window.t('channels.oauth.anthropicResetNotPerformed', { message: error.message })
      } : {
        status: 'idle', data: null, reset_status: 'unknown',
        reset_feedback: window.t('channels.oauth.anthropicResetUnknown')
      });
    }
    throw error;
  } finally {
    if (anthropicResetCreditsOperationByChannelID.get(numericID) === operation) anthropicResetCreditsOperationByChannelID.delete(numericID);
    rerenderOAuthUsage();
  }
}

function snapshotOAuthUsageStates() {
  return new Map(oauthUsageStateByChannelID);
}

function syncOAuthUsageFromChannels(channelList, previousStates) {
  if (!previousStates) return;
  for (const channel of channelList) {
    const channelID = Number(channel.id);
    const current = oauthUsageStateByChannelID.get(channelID);
    // Refresh/reset results replace the state object. A list fetched before
    // that operation finished must not overwrite its result or pending state.
    if (!current || current !== previousStates.get(channelID) || current.status !== 'ready' ||
        oauthUsageOperationByChannelID.has(channelID) || !Array.isArray(channel.oauth_usage?.windows)) continue;
    oauthUsageStateByChannelID.set(channelID, { ...current, data: channel.oauth_usage });
  }
}

function rerenderOAuthUsage() {
  if (typeof filterChannels === 'function') filterChannels();
}

function resetActiveChannelUsageAutoRefreshState() {
  activeChannelUsageAutoRefreshPendingIDs.clear();
}

/**
 * @brief 判断渠道是否正在执行会改变额度的签到或重置操作。
 * @param channelID 要检查的渠道 ID。
 * @return 签到或重置进行中返回 true，否则返回 false。
 * @details 普通额度查询应避让变更操作，防止旧余额覆盖操作结果。
 */
function isOAuthUsageMutationPending(channelID) {
  return anthropicResetCreditsByChannelID.get(channelID)?.reset_status === 'loading' ||
    oauthUsageStateByChannelID.get(channelID)?.checkin_status === 'loading';
}

/**
 * @brief 为当前列表的活跃渠道发起可避让变更操作的自动额度刷新。
 * @param channelIDs 当前列表候选渠道 ID，内部去重并过滤无效值。
 * @param fetcher 返回原始 HTTP Response 的认证请求函数，默认 fetchWithAuth。
 * @return Promise：成功返回批量统计；只读、无可刷新渠道或失败时返回 null。
 * @note 读取 SSE 并更新额度缓存；排除已有请求及变更中的渠道，代次校验阻止旧响应覆盖新状态。
 */
async function maybeAutoRefreshActiveChannelUsage(channelIDs, fetcher = fetchWithAuth) {
  const readOnly = typeof isTokenChannelsReadOnly === 'function' && isTokenChannelsReadOnly();
  if (readOnly) return null;
  const pendingIDs = Array.from(new Set((Array.isArray(channelIDs) ? channelIDs : [])
    .map(Number)
    .filter(channelID => Number.isInteger(channelID) && channelID > 0)))
    .filter(channelID => !activeChannelUsageAutoRefreshPendingIDs.has(channelID) &&
      !isOAuthUsageMutationPending(channelID));
  if (pendingIDs.length === 0) return null;
  for (const channelID of pendingIDs) activeChannelUsageAutoRefreshPendingIDs.add(channelID);
  const oauthOperationFloor = oauthUsageOperationSequence;
  const managementOperationFloor = typeof getManagementBalanceOperationSequence === 'function'
    ? getManagementBalanceOperationSequence()
    : 0;
  try {
    const response = await fetcher('/admin/channels/usage/active/batch/stream', {
      method: 'POST',
      headers: { Accept: 'text/event-stream', 'Content-Type': 'application/json' },
      body: JSON.stringify({ channel_ids: pendingIDs })
    });
    const complete = await readAdminSSEStream(
      response,
      event => {
        if (event.event !== 'progress' || !event.result) return;
        const result = event.result;
        const channelID = Number(result.channel_id);
        if (!Number.isInteger(channelID) || channelID <= 0) return;
        if (result.kind === 'management') {
          if (typeof applyManagementBalanceBatchResult === 'function') {
            applyManagementBalanceBatchResult(channelID, result, managementOperationFloor);
          }
          return;
        }
        // A manual refresh started after list-open always wins over this
        // background result.
        if (oauthUsageOperationByChannelID.has(channelID) ||
            (oauthUsageLastOperationByChannelID.get(channelID) || 0) > oauthOperationFloor) return;
        if (result.status === 'succeeded' && result.usage && Array.isArray(result.usage.windows)) {
          publishOAuthUsageResult(channelID, result.usage, oauthOperationFloor);
        } else {
          oauthUsageStateByChannelID.set(channelID, {
            status: 'error', error: result.error || window.t('channels.oauth.usageFailed')
          });
        }
        rerenderOAuthUsage();
      },
      'channels.batchOAuthUsageFailed',
      'channels.batchOAuthUsageIncomplete'
    );
    const total = Number(complete.total) || 0;
    const processed = Number(complete.processed) || 0;
    const succeeded = Number(complete.succeeded) || 0;
    const failed = Number(complete.failed) || 0;
    if (processed !== total || succeeded + failed !== total) {
      throw new Error(window.t('channels.batchOAuthUsageIncomplete'));
    }
    return { total, succeeded, failed };
  } catch (error) {
    console.error('Failed to auto-refresh active channel usage', error);
    return null;
  } finally {
    for (const channelID of pendingIDs) activeChannelUsageAutoRefreshPendingIDs.delete(channelID);
  }
}

/**
 * @brief 刷新单个渠道额度并按操作代次保护最新状态。
 * @param channelID 有效的持久化渠道 ID。
 * @param fetcher 返回已解包业务数据的认证请求函数。
 * @param options 刷新选项对象，默认空对象。
 * @param options.reload 是否刷新渠道列表；false 时仅更新额度显示。
 * @return Promise：返回额度快照；变更操作进行中返回现有快照或 null。
 * @throw Error 渠道 ID 无效、接口或响应格式错误，以及后续列表重载失败时。
 * @note 可能更新额度缓存并重新加载列表。
 */
async function refreshOAuthUsage(channelID, fetcher = fetchDataWithAuth, options = {}) {
  const numericID = Number(channelID);
  if (!Number.isInteger(numericID) || numericID <= 0) {
    throw new Error('A saved OAuth channel is required');
  }
  if (isOAuthUsageMutationPending(numericID)) {
    return getOAuthUsageState(numericID)?.data || null;
  }
  const operationID = ++oauthUsageOperationSequence;
  oauthUsageLastOperationByChannelID.set(numericID, operationID);
  oauthUsageOperationByChannelID.set(numericID, operationID);
  oauthUsageStateByChannelID.set(numericID, { status: 'loading' });
  rerenderOAuthUsage();
  try {
    const result = await fetcher(`/admin/channels/${numericID}/oauth-usage`, { method: 'POST' });
    if (!result || !Array.isArray(result.windows)) {
      throw new Error(window.t('channels.oauth.usageInvalid'));
    }
    if (oauthUsageOperationByChannelID.get(numericID) !== operationID) return result;
    oauthUsageOperationByChannelID.delete(numericID);
    publishOAuthUsageResult(numericID, result, operationID);
    if (options.reload !== false && typeof loadChannels === 'function') {
      await loadChannels({ refreshUsage: false });
    } else {
      rerenderOAuthUsage();
    }
    return result;
  } catch (error) {
    const message = error?.message || window.t('channels.oauth.usageFailed');
    if (oauthUsageOperationByChannelID.get(numericID) === operationID) {
      oauthUsageOperationByChannelID.delete(numericID);
      oauthUsageStateByChannelID.set(numericID, { status: 'error', error: message });
      rerenderOAuthUsage();
    }
    throw error;
  }
}

async function checkInCodeBuddy(channelID, fetcher = fetchDataWithAuth, options = {}) {
  const { isCodeBuddyCheckinStatus } = typeof module !== 'undefined' && module.exports
    ? require('./provider-checkin.js') : window.ProviderCheckin;
  return checkInOAuthChannel(channelID, { provider: 'codebuddy', label: 'CodeBuddy', acceptsStatus: isCodeBuddyCheckinStatus }, fetcher,
    { reload: false, ...options });
}

// Use the same endpoint and per-row result state for individual and bulk requests.
async function batchCheckInSelectedCodeBuddy(fetcher = fetchDataWithAuth) {
  if (isTokenChannelsReadOnly()) return;
  const button = document.getElementById('batchCheckInCodeBuddyBtn');
  if (button.disabled) return;
  const selected = new Set(getSelectedChannelIDs());
  const targets = channels.filter(channel => supportsManualCodeBuddyCheckin(channel) && selected.has(Number(channel.id)));
  const result = { succeeded: 0, alreadyChecked: 0, notCompleted: 0, skipped: selected.size - targets.length };
  setBatchChannelOperationBusy(true);
  try {
    for (const channel of targets) {
      if (isOAuthUsageMutationPending(Number(channel.id))) {
        result.skipped++;
        continue;
      }
      try {
        const { status } = await checkInCodeBuddy(channel.id, fetcher);
        if (status === 'success') result.succeeded++;
        else if (status === 'already_checked') result.alreadyChecked++;
        else result.notCompleted++;
      } catch {
        result.notCompleted++;
      }
    }
    const message = window.t('channels.codebuddy.batchCheckinResult', result);
    if (result.notCompleted || result.skipped) window.showWarning(message);
    else window.showSuccess(message);
    return result;
  } finally {
    setBatchChannelOperationBusy(false);
  }
}

/**
 * @brief 统一处理提供商签到、并发结果保护与余额结果应用。
 * @param channelID 有效的渠道 ID。
 * @param provider 解构配置中的接口提供商标识。
 * @param label 解构配置中的展示名称，用于响应校验错误。
 * @param acceptsStatus 校验接口业务状态；未配置时要求成功或已签到。
 * @param notice 解构配置中的成功提示生成函数，可缺省。
 * @param fetcher 返回已解包签到业务结果的认证请求函数。
 * @param options 签到后的刷新选项对象。
 * @param options.reload false 时只重绘额度，不重载整个渠道列表。
 * @return Promise：返回提供商签到响应；迟到响应仍可返回，但不覆盖更新代次的页面状态。
 * @throw Error 渠道 ID、请求、签到状态或必需额度无效，以及后续列表刷新失败时。
 * @note 标记签到进行中以供余额刷新避让，并按操作代次保护缓存；允许 Loomy 余额刷新失败时保留每日签到成功。
 */
async function checkInOAuthChannel(channelID, { provider, label, acceptsStatus, notice }, fetcher, options = {}) {
  const i18n = `channels.${provider}`;
  const numericID = Number(channelID);
  if (!Number.isInteger(numericID) || numericID <= 0) {
    throw new Error(`A saved ${label} channel is required`);
  }
  const channelList = typeof channels !== 'undefined' && Array.isArray(channels) ? channels : [];
  const channel = channelList.find(item => Number(item?.id) === numericID);
  const persistedUsage = channel?.oauth_usage;
  const previous = oauthUsageStateByChannelID.get(numericID) ||
    (persistedUsage ? { status: 'ready', data: persistedUsage } : null);
  const operationID = ++oauthUsageOperationSequence;
  oauthUsageLastOperationByChannelID.set(numericID, operationID);
  oauthUsageOperationByChannelID.set(numericID, operationID);
  oauthUsageStateByChannelID.set(numericID, {
    ...(previous || {}),
    status: previous?.data ? 'ready' : 'idle',
    checkin_status: 'loading',
    checkin_error: '',
    ...(notice ? { checkin_notice: '' } : {})
  });
  rerenderOAuthUsage();
  try {
    const result = await fetcher(`/admin/channels/${numericID}/${provider}-checkin`, { method: 'POST' });
    const status = result?.status;
    if (!(acceptsStatus ? acceptsStatus(status) : status === 'success' || status === 'already_checked')) {
      throw new Error(result?.warnings?.join('; ') || window.t(`${i18n}.checkinInvalid`));
    }
    if (oauthUsageOperationByChannelID.get(numericID) !== operationID) return result;
    oauthUsageOperationByChannelID.delete(numericID);
    // 列表加载失败后再刷新余额，也不能丢掉已经确认的当日签到状态。
    if (provider === 'loomy' && result.day) {
      // 等待期间筛选或自动刷新可能替换列表，必须更新当前渠道对象。
      const currentChannel = (typeof channels !== 'undefined' && Array.isArray(channels) ? channels : [])
        .find(item => Number(item?.id) === numericID && item.auth_type === 'loomy_session');
      if (currentChannel && result.day > (currentChannel.loomy_last_checkin_day || '')) {
        currentChannel.loomy_last_checkin_day = result.day;
      }
    }
    // 附属余额查询失败不能抹掉已完成的签到或已有余额。
    const usage = Array.isArray(result.usage?.windows) ? result.usage : previous?.data;
    oauthUsageStateByChannelID.set(numericID, {
      status: usage ? 'ready' : 'idle',
      data: usage,
      checkin_status: 'ready',
      checkin_result: result.status,
      ...(provider === 'codebuddy' ? { checkin_data: result } : {}),
      // 余额缺省或随后的列表读取失败时，仍保留这次确认的签到日期。
      ...(result.day ? { checkin_day: result.day } : {}),
      ...(notice ? { checkin_notice: notice(result) } : {})
    });
    // 先显示已完成的签到，列表刷新失败时也不能留下加载中的按钮。
    rerenderOAuthUsage();
    if (options.reload !== false && typeof loadChannels === 'function') {
      await loadChannels({ refreshUsage: false });
    }
    return result;
  } catch (error) {
    const message = (provider === 'codebuddy' ? error?.response?.error : error?.message) || window.t(`${i18n}.checkinFailed`);
    if (oauthUsageOperationByChannelID.get(numericID) === operationID) {
      oauthUsageOperationByChannelID.delete(numericID);
      oauthUsageStateByChannelID.set(numericID, {
        ...previous,
        status: previous?.data ? 'ready' : previous?.status === 'error' ? 'error' : 'idle',
        checkin_status: 'error',
        checkin_error: message,
        ...(notice ? { checkin_notice: '' } : {})
      });
      rerenderOAuthUsage();
    }
    throw error;
  }
}

async function resetCodexQuota(channelID, fetcher = fetchDataWithAuth, options = {}) {
  const numericID = Number(channelID);
  if (!Number.isInteger(numericID) || numericID <= 0) {
    throw new Error('A saved Codex channel is required');
  }
  const channelList = typeof channels !== 'undefined' && Array.isArray(channels) ? channels : [];
  const persistedUsage = channelList.find(channel => Number(channel?.id) === numericID)?.oauth_usage;
  const previous = oauthUsageStateByChannelID.get(numericID) ||
    (persistedUsage ? { status: 'ready', data: persistedUsage } : null);
  const operationID = ++oauthUsageOperationSequence;
  oauthUsageLastOperationByChannelID.set(numericID, operationID);
  oauthUsageOperationByChannelID.set(numericID, operationID);
  oauthUsageStateByChannelID.set(numericID, {
    ...(previous || {}),
    status: previous?.data ? 'ready' : (previous?.status || 'loading'),
    reset_status: 'loading',
    reset_error: ''
  });
  rerenderOAuthUsage();
  try {
    const result = await fetcher(`/admin/channels/${numericID}/codex-quota-reset`, { method: 'POST' });
    if (!result || result.reset !== true) {
      throw new Error(window.t('channels.oauth.resetInvalid'));
    }
    if (oauthUsageOperationByChannelID.get(numericID) !== operationID) return result;
    oauthUsageOperationByChannelID.delete(numericID);
    const usage = result.usage;
    if (usage && Array.isArray(usage.windows)) {
      oauthUsageStateByChannelID.set(numericID, { status: 'ready', data: usage, reset_status: 'ready' });
    } else {
      oauthUsageStateByChannelID.set(numericID, {
        ...(previous || {}),
        status: previous?.data ? 'ready' : 'error',
        error: previous?.data ? previous.error : window.t('channels.oauth.resetNeedsRefresh'),
        reset_status: 'stale',
        reset_error: window.t('channels.oauth.resetNeedsRefresh')
      });
    }
    if (options.reload !== false && typeof loadChannels === 'function') {
      await loadChannels({ refreshUsage: false });
    } else {
      rerenderOAuthUsage();
    }
    return result;
  } catch (error) {
    const message = error?.message || window.t('channels.oauth.resetFailed');
    if (oauthUsageOperationByChannelID.get(numericID) === operationID) {
      oauthUsageOperationByChannelID.delete(numericID);
      if (previous?.data) {
        oauthUsageStateByChannelID.set(numericID, {
          ...previous,
          status: 'ready',
          reset_status: 'error',
          reset_error: message
        });
      } else {
        oauthUsageStateByChannelID.set(numericID, { status: 'error', error: message });
      }
      rerenderOAuthUsage();
    }
    throw error;
  }
}

/**
 * @brief 批量刷新允许执行的渠道额度并核对 SSE 完成结果。
 * @param channelIDs 候选渠道 ID 集合，内部过滤无效、重复及变更中渠道。
 * @param fetcher 返回原始 HTTP Response 的认证请求函数。
 * @param options 批量刷新选项。
 * @param options.reload 是否在结束后重新加载渠道列表。
 * @return Promise：返回 total、succeeded、failed 统计；无可执行渠道时各项为零。
 * @throw Error 请求、SSE、完成结果或额度格式无效，以及重载失败时。
 * @note 消费 SSE 并按渠道操作代次更新缓存。
 */
async function refreshOAuthUsageBatch(channelIDs, fetcher = fetchWithAuth, options = {}) {
  const ids = Array.from(new Set((channelIDs || [])
    .map(id => Number(id))
    .filter(id => Number.isInteger(id) && id > 0 &&
      !isOAuthUsageMutationPending(id))));
  const summary = { total: ids.length, succeeded: 0, failed: 0 };
  if (ids.length === 0) return summary;

  const idSet = new Set(ids);
  const operationID = ++oauthUsageOperationSequence;
  ids.forEach(id => {
    oauthUsageLastOperationByChannelID.set(id, operationID);
    oauthUsageOperationByChannelID.set(id, operationID);
    oauthUsageStateByChannelID.set(id, { status: 'loading' });
  });
  rerenderOAuthUsage();
  try {
    const response = await fetcher('/admin/channels/oauth-usage/batch/stream', {
      method: 'POST',
      headers: {
        Accept: 'text/event-stream',
        'Content-Type': 'application/json'
      },
      body: JSON.stringify({ channel_ids: ids })
    });
    const complete = await readAdminSSEStream(
      response,
      event => {
        if (event.event !== 'progress' || !event.result) return;
        const result = event.result;
        const channelID = Number(result.channel_id);
        if (!idSet.has(channelID) || oauthUsageOperationByChannelID.get(channelID) !== operationID) return;
        if (result.status === 'succeeded') {
          if (!result.usage || !Array.isArray(result.usage.windows)) {
            throw new Error(window.t('channels.oauth.usageInvalid'));
          }
          publishOAuthUsageResult(channelID, result.usage, operationID);
        } else {
          oauthUsageStateByChannelID.set(channelID, {
            status: 'error',
            error: result.error || window.t('channels.oauth.usageFailed')
          });
        }
        oauthUsageOperationByChannelID.delete(channelID);
        rerenderOAuthUsage();
      },
      'channels.batchOAuthUsageFailed',
      'channels.batchOAuthUsageIncomplete'
    );

    summary.succeeded = Number(complete.succeeded) || 0;
    summary.failed = Number(complete.failed) || 0;
    if (Number(complete.processed) !== ids.length || summary.succeeded + summary.failed !== ids.length) {
      throw new Error(window.t('channels.batchOAuthUsageIncomplete'));
    }

    if (options.reload !== false && typeof loadChannels === 'function') {
      await loadChannels({ refreshUsage: false });
    } else {
      rerenderOAuthUsage();
    }
    return summary;
  } catch (error) {
    const message = error?.message || window.t('channels.batchOAuthUsageIncomplete');
    ids.forEach(id => {
      if (oauthUsageOperationByChannelID.get(id) === operationID) {
        oauthUsageOperationByChannelID.delete(id);
        oauthUsageStateByChannelID.set(id, { status: 'error', error: message });
      }
    });
    rerenderOAuthUsage();
    throw error;
  }
}

/**
 * @brief 刷新当前选中且支持额度查询的渠道，并统一反馈统计。
 * @param fetcher 返回原始 HTTP Response 的认证请求函数。
 * @return Promise：成功或所选渠道均不支持时返回含 skipped 的统计；没有选择或捕获执行错误时返回 null。
 * @note 修改批量操作状态并显示成功或错误提示，内部捕获请求失败。
 */
async function batchRefreshSelectedOAuthUsage(fetcher = fetchWithAuth) {
  const selectedIDs = typeof getSelectedChannelIDs === 'function' ? getSelectedChannelIDs() : [];
  if (selectedIDs.length === 0) {
    if (window.showWarning) window.showWarning(window.t('channels.batchNoSelection'));
    return null;
  }

  const channelList = typeof channels !== 'undefined' && Array.isArray(channels) ? channels : [];
  const eligibleIDs = selectedIDs.filter(id => {
    const channel = channelList.find(item => Number(item.id) === id);
    return channelShowsOAuthUsage(channel);
  });
  const skipped = selectedIDs.length - eligibleIDs.length;
  if (eligibleIDs.length === 0) {
    if (window.showWarning) window.showWarning(window.t('channels.batchOAuthUsageNoEligible'));
    return { total: selectedIDs.length, succeeded: 0, failed: 0, skipped };
  }

  const button = document.getElementById('batchRefreshOAuthUsageBtn');
  const label = document.getElementById('batchRefreshOAuthUsageLabel');
  const floatingMenu = document.getElementById('batchFloatingMenu');
  if (button) {
    button.disabled = true;
    button.setAttribute('aria-busy', 'true');
  }
  if (floatingMenu) floatingMenu.setAttribute('aria-busy', 'true');
  if (label) {
    label.setAttribute('data-i18n', 'channels.oauth.usageRefreshing');
    label.textContent = window.t('channels.oauth.usageRefreshing');
  }
  if (typeof updateBatchChannelSelectionUI === 'function') {
    updateBatchChannelSelectionUI();
  }

  try {
    const batch = await refreshOAuthUsageBatch(eligibleIDs, fetcher);
    const result = {
      total: selectedIDs.length,
      succeeded: batch.succeeded,
      failed: batch.failed,
      skipped
    };
    const message = window.t('channels.batchOAuthUsageSummary', result);
    if (batch.failed === batch.total) {
      if (window.showError) window.showError(message);
    } else if (batch.failed > 0) {
      if (window.showWarning) window.showWarning(message);
    } else if (window.showSuccess) {
      window.showSuccess(message);
    }
    return result;
  } catch (error) {
    if (window.showError) {
      window.showError(window.t('channels.batchOAuthUsageFailed', {
        error: error?.message || window.t('common.failed')
      }));
    }
    return null;
  } finally {
    if (button) {
      button.removeAttribute('aria-busy');
      button.disabled = false;
    }
    if (floatingMenu) floatingMenu.removeAttribute('aria-busy');
    if (label) {
      label.setAttribute('data-i18n', 'channels.oauth.usageRefresh');
      label.textContent = window.t('channels.oauth.usageRefresh');
    }
    if (typeof updateBatchChannelSelectionUI === 'function') {
      updateBatchChannelSelectionUI();
    }
  }
}

/**
 * @brief 为渠道页的登录、凭证导入和清理操作绑定一次事件处理器。
 * @note 登录方式和粘贴格式由当前可见的提供商控件决定。
 */
function setupOAuthActions() {
  const addMenu = document.getElementById('channelAddMenu');
  const loginDialog = document.getElementById('oauthLoginDialog');
  const loginForm = document.getElementById('oauthLoginForm');
  const providerSelect = document.getElementById('oauthProviderSelect');
  const codexMethod = document.getElementById('codexOAuthMethod');
  const xaiMethod = document.getElementById('xaiOAuthMethod');
  const xaiCredentialValues = document.getElementById('xaiCredentialValues');
  setupQoderOAuthActions();
  const codebuddyMethod = document.getElementById('codebuddyOAuthMethod');
  const codebuddyEditionSelect = document.getElementById('codebuddyOAuthEdition');
  const codebuddyFile = document.getElementById('codebuddyCredentialFile');
  const codebuddyContent = document.getElementById('codebuddyCredentialContent');
  const accioFile = document.getElementById('accioCredentialFile');
  const accioContent = document.getElementById('accioCredentialContent');
  const zaiMethod = document.getElementById('zaiOAuthMethod');
  const zaiCodingPlanKey = document.getElementById('zaiCodingPlanKey');
  const cursorUserAPIKey = document.getElementById('cursorUserAPIKey');
  const vertexFile = document.getElementById('vertexCredentialFile');
  const vertexContent = document.getElementById('vertexCredentialContent');
  const vertexLocation = document.getElementById('vertexLocation');
  const authorizeButton = document.getElementById('oauthAuthorizeButton');
  const sessionFields = document.getElementById('oauthSessionFields');
  const copyButton = document.getElementById('oauthCopyLink');
  const restartButton = document.getElementById('oauthRestart');
  const authorizationURL = document.getElementById('oauthAuthorizationURL');
  const callbackForm = document.getElementById('oauthCallbackForm');
  const callbackURL = document.getElementById('oauthCallbackURL');
  const callbackButton = document.getElementById('oauthSubmitCallback');
  const importButton = document.getElementById('oauthCredentialImportBtn');
  const cleanupOpenButton = document.getElementById('oauthCredentialCleanupOpenBtn');
  const cleanupDialog = document.getElementById('oauthCredentialCleanupDialog');
  const cleanupForm = document.getElementById('oauthCredentialCleanupForm');
  const cleanupButton = document.getElementById('oauthCredentialCleanupBtn');
  const cleanupAuthType = document.getElementById('oauthCredentialCleanupAuthType');
  const cleanupModel = document.getElementById('oauthCredentialCleanupModel');
  const cleanupAction = document.getElementById('oauthCredentialCleanupAction');
  const importDialog = document.getElementById('oauthCredentialImportDialog');
  const importForm = document.getElementById('oauthCredentialImportForm');
  const importProviderSelect = document.getElementById('oauthImportProviderSelect');
  const importPriorityIncrementSelect = document.getElementById('oauthImportPriorityIncrement');
  const importInput = document.getElementById('oauthCredentialImportInput');
  const importText = document.getElementById('oauthCredentialImportText');
  const importSubmitButton = document.getElementById('oauthCredentialImportSubmit');
  const credentialCopyButton = document.getElementById('codexCredentialCopyButton');
  const credentialRefreshButton = document.getElementById('codexCredentialRefreshButton');

  // 页头「添加」菜单的 OAuth 项：按菜单项预选认证类型，关闭对话框后焦点回到菜单触发按钮
  if (addMenu && !addMenu.dataset.oauthBound) {
    addMenu.addEventListener('click', (event) => {
      const item = event.target.closest('[data-oauth-provider]');
      if (!item) return;
      const trigger = document.querySelector('#channelAddGroup .channel-page-menu__trigger');
      openOAuthLoginDialog(trigger, item.dataset.oauthProvider);
    });
    addMenu.dataset.oauthBound = '1';
  }
  if (providerSelect && typeof providerSelect.addEventListener === 'function' && !providerSelect.dataset?.oauthBound) {
    providerSelect.addEventListener('change', async () => {
      if (activeCodexOAuthFlow?.provider === 'accio' || activeAccioImportFlow) {
        try {
          await stopActiveOAuth({ closeDialog: false });
          clearAccioOAuthSession();
          providerSelect.disabled = false;
        } catch (error) {
          setCodexOAuthDialogStatus(error?.message || window.t('channels.accio.oauthCancelFailed'), 'error');
          return;
        }
      }
      syncOAuthProviderFields();
    });
    if (providerSelect.dataset) providerSelect.dataset.oauthBound = '1';
  }
  if (xaiMethod && !xaiMethod.dataset.bound) {
    xaiMethod.addEventListener('change', syncOAuthProviderFields);
    xaiMethod.dataset.bound = '1';
  }
  for (const method of [codexMethod, ...['antigravity', 'anthropic', 'gemini'].map(oauthCredentialMethod)]) {
    if (!method || method.dataset.bound) continue;
    method.addEventListener('change', syncOAuthProviderFields);
    method.dataset.bound = '1';
  }
  if (codebuddyMethod && !codebuddyMethod.dataset.bound) {
    codebuddyMethod.addEventListener('change', syncOAuthProviderFields);
    codebuddyMethod.dataset.bound = '1';
  }
  if (codebuddyEditionSelect && !codebuddyEditionSelect.dataset.bound) {
    codebuddyEditionSelect.addEventListener('change', syncOAuthProviderFields);
    codebuddyEditionSelect.dataset.bound = '1';
  }
  if (codebuddyFile && codebuddyContent && !codebuddyFile.dataset.bound) {
    codebuddyFile.addEventListener('change', async () => {
      try {
        await loadCredentialFile(codebuddyFile, codebuddyContent, 'channels.codebuddy.fileRequired');
      } catch (error) {
        setCodexOAuthDialogStatus(error?.message || window.t('channels.codebuddy.fileInvalid'), 'error');
      }
    });
    codebuddyFile.dataset.bound = '1';
  }
  if (accioFile && accioContent && !accioFile.dataset.bound) {
    accioFile.addEventListener('change', async () => {
      try {
        await loadCredentialFile(accioFile, accioContent, 'channels.accio.contentRequired');
      } catch (error) {
        setCodexOAuthDialogStatus(error?.message || window.t('channels.accio.invalidJSON'), 'error');
      }
    });
    accioFile.dataset.bound = '1';
  }
  for (const id of ['accioOAuthMethod', 'accioOAuthRegion']) {
    const field = document.getElementById(id);
    if (!field || field.dataset.bound) continue;
    field.addEventListener('change', async () => {
      try {
        if (activeCodexOAuthFlow?.provider === 'accio' || activeAccioImportFlow) {
          await stopActiveOAuth({ closeDialog: false });
        }
        clearAccioSecrets();
        clearAccioOAuthSession();
        if (providerSelect) providerSelect.disabled = false;
        setCodexAuthStatus('');
        setCodexOAuthDialogStatus('');
        syncOAuthProviderFields();
      } catch (error) {
        setCodexOAuthDialogStatus(error?.message || window.t('channels.accio.oauthCancelFailed'), 'error');
      }
    });
    field.dataset.bound = '1';
  }
  if (vertexFile && vertexContent && !vertexFile.dataset.bound) {
    vertexFile.addEventListener('change', async () => {
      try {
        await loadCredentialFile(vertexFile, vertexContent, 'channels.vertex.fileRequired');
      } catch (error) {
        setCodexOAuthDialogStatus(error?.message || window.t('channels.vertex.contentInvalid'), 'error');
      }
    });
    vertexFile.dataset.bound = '1';
  }
  if (zaiMethod && !zaiMethod.dataset.bound) {
    zaiMethod.addEventListener('change', syncOAuthProviderFields);
    zaiMethod.dataset.bound = '1';
  }
  if (loginForm && providerSelect && authorizeButton && !loginForm.dataset.bound) {
    loginForm.addEventListener('submit', async event => {
      event.preventDefault();
      if (activeCodexOAuthFlow || activeOAuthLoginImport || activeXAIImportFlow ||
        activeZAIKeyFlow || activeCursorImportFlow || activeCodeBuddyFileFlow || activeVertexImportFlow || activeQoderImportFlow || activeAccioImportFlow) return;
      const method = oauthCredentialMethod(providerSelect.value);
      if (OAUTH_LOGIN_PASTE_DESCRIPTIONS[method?.value]) {
        return importOAuthLoginCredentials(providerSelect, method, authorizeButton);
      }
      const count = document.getElementById('oauthLinkCount');
      if (providerSelect.value === 'gemini' || (count && !count.disabled && Number(count.value) > 1)) {
        return startOAuthImportLinks(providerSelect, method || xaiMethod, authorizeButton, Number(count?.value) || 1);
      }
      providerSelect.disabled = true;
      resetOAuthCredentialImportProgress('oauthLoginDialog');
      const codebuddyProvider = providerSelect.value === 'codebuddy' || providerSelect.value === 'codebuddy-international';
      const codebuddyEditionValue = providerSelect.value === 'codebuddy-international'
        ? 'international' : codeBuddyEdition();
      if (providerSelect.value === 'accio' && document.getElementById('accioOAuthMethod')?.value === 'json') {
        await importAccioFromDialog(authorizeButton);
      } else if (providerSelect.value === 'qoder' && document.getElementById('qoderOAuthMethod')?.value !== 'oauth') {
        await importQoderFromDialog(authorizeButton);
      } else if (codebuddyProvider && codebuddyMethod?.value === 'file') {
        const flow = { controller: new AbortController(), button: authorizeButton };
        activeCodeBuddyFileFlow = flow;
        codebuddyMethod.disabled = true;
        if (codebuddyEditionSelect) codebuddyEditionSelect.disabled = true;
        authorizeButton.disabled = true;
        authorizeButton.setAttribute?.('aria-busy', 'true');
        const codebuddyI18n = codebuddyEditionValue === 'international'
          ? 'channels.codebuddyInternational' : 'channels.codebuddy';
        try {
          setCodexOAuthDialogStatus(window.t(`${codebuddyI18n}.fileSubmitting`));
          codebuddyFile.value = '';
          const result = await submitCodeBuddyCredentialFile(
            codebuddyContent, fetchSingleImport, flow.controller.signal, codebuddyEditionValue, oauthProxyURLValue()
          );
          if (activeCodeBuddyFileFlow !== flow) return;
          showSingleImportResult(result);
          setCodexAuthStatus(window.t(`${codebuddyI18n}.oauthComplete`), 'success');
          await reloadChannelsList();
        } catch (error) {
          if (activeCodeBuddyFileFlow !== flow) return;
          showSingleImportResult(null, error?.message || window.t(`${codebuddyI18n}.oauthFailed`));
        } finally {
          if (activeCodeBuddyFileFlow === flow) {
            activeCodeBuddyFileFlow = null;
            codebuddyMethod.disabled = false;
            if (codebuddyEditionSelect) codebuddyEditionSelect.disabled = false;
            authorizeButton.disabled = false;
            authorizeButton.removeAttribute?.('aria-busy');
            providerSelect.disabled = false;
          }
        }
      } else if (providerSelect.value === 'xai') {
        const method = xaiMethod?.value || 'manual';
        if (method === 'manual') {
          await startOAuth('xai', authorizeButton);
        } else {
          const controller = typeof AbortController === 'function' ? new AbortController() : null;
          const flow = {
            kind: 'import', session: '', button: authorizeButton, textarea: xaiCredentialValues,
            cancelling: false, controller
          };
          activeXAIImportFlow = flow;
          try {
            setCodexOAuthDialogStatus(window.t('channels.xai.importing'));
            const result = await submitXAICredentialBatch(
              method, xaiCredentialValues, authorizeButton, fetchWithAuth, controller?.signal,
              codexOAuthDelay, oauthProxyURLValue()
            );
            if (flow.cancelling || activeXAIImportFlow !== flow) return;
            const message = window.t('channels.oauth.importSummary', result);
            setCodexOAuthDialogStatus(message, result.failed > 0 ? 'error' : 'success');
            if (result.created > 0) await reloadChannelsList();
          } catch (error) {
            if (flow.cancelling || activeXAIImportFlow !== flow) return;
            const required = window.t('channels.xai.secretRequired');
            const message = error?.message === required ? required : window.t('channels.xai.importFailed');
            setCodexOAuthDialogStatus(message, 'error');
            if (window.showError) window.showError(message);
          } finally {
            if (activeXAIImportFlow === flow) activeXAIImportFlow = null;
          }
        }
      } else if (providerSelect.value === 'cursor') {
        const input = cursorUserAPIKey;
        const controller = typeof AbortController === 'function' ? new AbortController() : null;
        const flow = { button: authorizeButton, input, cancelling: false, controller };
        activeCursorImportFlow = flow;
        authorizeButton.disabled = true;
        authorizeButton.setAttribute?.('aria-busy', 'true');
        try {
          setCodexOAuthDialogStatus(window.t('channels.cursor.apiKeyValidating'));
          const result = await submitCursorCredential(input, fetchSingleImport, controller?.signal, oauthProxyURLValue());
          if (flow.cancelling || activeCursorImportFlow !== flow) return;
          showSingleImportResult(result);
          const message = window.t('channels.cursor.importComplete', { channel: result?.channel_name || '' });
          setCodexAuthStatus(message, 'success');
          if (window.showSuccess) window.showSuccess(message);
          await reloadChannelsList();
        } catch (error) {
          if (flow.cancelling || activeCursorImportFlow !== flow) return;
          input?.setAttribute?.('aria-invalid', 'true');
          input?.focus?.();
          const message = error?.message || window.t('channels.cursor.importFailed');
          showSingleImportResult(null, message);
          if (window.showError) window.showError(message);
        } finally {
          if (activeCursorImportFlow === flow) activeCursorImportFlow = null;
          authorizeButton.disabled = false;
          authorizeButton.removeAttribute?.('aria-busy');
        }
      } else if (providerSelect.value === 'vertex') {
        const flow = { controller: new AbortController(), button: authorizeButton };
        activeVertexImportFlow = flow;
        authorizeButton.disabled = true;
        authorizeButton.setAttribute?.('aria-busy', 'true');
        try {
          setCodexOAuthDialogStatus(window.t('channels.vertex.submitting'));
          if (vertexFile) vertexFile.value = '';
          const result = await submitVertexCredential(
            vertexContent, vertexLocation?.value, fetchSingleImport, flow.controller.signal, oauthProxyURLValue()
          );
          if (activeVertexImportFlow !== flow) return;
          showSingleImportResult(result);
          const message = window.t(result?.created ? 'channels.vertex.importCreated' : 'channels.vertex.importUpdated', {
            channel: result?.channel_name || ''
          });
          setCodexAuthStatus(message, 'success');
          if (window.showSuccess) window.showSuccess(message);
          await reloadChannelsList();
        } catch (error) {
          if (activeVertexImportFlow !== flow) return;
          const message = error?.message || window.t('channels.vertex.importFailed');
          showSingleImportResult(null, message);
          if (window.showError) window.showError(message);
        } finally {
          if (activeVertexImportFlow === flow) {
            activeVertexImportFlow = null;
            authorizeButton.disabled = false;
            authorizeButton.removeAttribute?.('aria-busy');
          }
        }
      } else if (providerSelect.value === 'zai' && zaiMethod?.value === 'api_key') {
        const controller = typeof AbortController === 'function' ? new AbortController() : null;
        const siteSelect = document.getElementById('zaiOAuthSite');
        const flow = { button: authorizeButton, input: zaiCodingPlanKey, site: siteSelect?.value || 'zai', cancelling: false, controller };
        activeZAIKeyFlow = flow;
        if (siteSelect) siteSelect.disabled = true;
        zaiMethod.disabled = true;
        authorizeButton.disabled = true;
        authorizeButton.setAttribute?.('aria-busy', 'true');
        try {
          setCodexOAuthDialogStatus(window.t('channels.zai.apiKeyValidating'));
          const result = await submitZAICodingPlanKey(zaiCodingPlanKey, fetchSingleImport, controller?.signal, oauthProxyURLValue(), flow.site);
          if (flow.cancelling || activeZAIKeyFlow !== flow) return;
          showSingleImportResult(result);
          const message = window.t('channels.zai.apiKeyComplete', { channel: result?.channel_name || '' });
          setCodexAuthStatus(message, 'success');
          if (window.showSuccess) window.showSuccess(message);
          await reloadChannelsList();
        } catch (error) {
          if (flow.cancelling || activeZAIKeyFlow !== flow) return;
          zaiCodingPlanKey?.setAttribute?.('aria-invalid', 'true');
          zaiCodingPlanKey?.focus?.();
          const message = error?.message || window.t('channels.zai.apiKeyFailed');
          showSingleImportResult(null, message);
          if (window.showError) window.showError(message);
        } finally {
          if (activeZAIKeyFlow === flow) {
            activeZAIKeyFlow = null;
            zaiMethod.disabled = false;
            if (siteSelect) siteSelect.disabled = false;
            authorizeButton.disabled = false;
            authorizeButton.removeAttribute?.('aria-busy');
          }
        }
      } else {
        await startOAuth(selectedOAuthProvider(providerSelect.value), authorizeButton);
      }
      if (loginDialog?.open && sessionFields?.hidden) providerSelect.disabled = false;
    });
    loginForm.dataset.bound = '1';
  }
  for (const [button, input] of [[copyButton, authorizationURL]]) {
    if (!button || !input || button.dataset.bound) continue;
    button.addEventListener('click', async () => {
      try {
        await copyCodexOAuthLink(input.value);
        setCodexOAuthDialogStatus(window.t('channels.oauth.linkCopied'), 'success');
      } catch (error) {
        setCodexOAuthDialogStatus(error?.message || window.t('channels.oauth.copyFailed'), 'error');
      }
    });
    button.dataset.bound = '1';
  }
  if (restartButton && !restartButton.dataset.bound) {
    restartButton.addEventListener('click', () => oauthImportLinks
      ? startOAuthImportLinks(providerSelect, oauthCredentialMethod(providerSelect.value) || xaiMethod, restartButton, oauthImportLinks.length)
      : restartOAuth(
      activeCodexOAuthFlow?.provider || selectedOAuthProvider(providerSelect?.value),
      restartButton
    ));
    restartButton.dataset.bound = '1';
  }
  if (callbackForm && callbackURL && !callbackForm.dataset.bound) {
    callbackForm.addEventListener('submit', async event => {
      event.preventDefault();
      const value = callbackURL.value.trim();
      const provider = activeCodexOAuthFlow?.provider || selectedOAuthProvider(providerSelect?.value);
      const providerConfig = oauthProviderConfig(provider);
      if (!value) {
        callbackURL.setAttribute('aria-invalid', 'true');
        callbackURL.focus();
        setCodexOAuthDialogStatus(window.t(providerConfig.authorizationCode
          ? 'channels.anthropic.authorizationCodeRequired' : 'channels.oauth.callbackRequired'), 'error');
        return;
      }
      callbackURL.removeAttribute('aria-invalid');
      if (oauthImportLinks) {
        if (activeOAuthLoginImport) return;
        const links = oauthImportLinks;
        const files = oauthCallbackFiles(value, links);
        if (!files) {
          callbackURL.setAttribute('aria-invalid', 'true');
          callbackURL.focus();
          setCodexOAuthDialogStatus(window.t('channels.oauth.invalidCallbackBatch'), 'error');
          return;
        }
        restartButton.disabled = true;
        try {
          await importOAuthLoginCredentials(providerSelect, oauthCredentialMethod(provider) || xaiMethod,
            callbackButton, callbackURL, files);
        } finally {
          if (oauthImportLinks === links) {
            restartButton.disabled = false;
            callbackButton.disabled = true;
            providerSelect.disabled = true;
            const method = oauthCredentialMethod(provider) || xaiMethod;
            if (method) method.disabled = true;
          }
        }
        return;
      }
      if (/\r|\n/.test(value)) {
        callbackURL.setAttribute('aria-invalid', 'true');
        callbackURL.focus();
        setCodexOAuthDialogStatus(window.t('channels.oauth.invalidCallbackBatch'), 'error');
        return;
      }
      try {
        if (callbackButton) callbackButton.disabled = true;
        setCodexOAuthDialogStatus(window.t(providerConfig.authorizationCode
          ? 'channels.anthropic.authorizationCodeSubmitting' : 'channels.oauth.callbackSubmitting'));
        await submitOAuthCallback(provider, value, fetchDataWithAuth, activeCodexOAuthFlow?.state || '');
        clearOAuthCredentialInput(callbackURL);
        setCodexOAuthDialogStatus(window.t(providerConfig.authorizationCode
          ? 'channels.anthropic.authorizationCodeAccepted' : 'channels.oauth.callbackAccepted'), 'success');
      } catch (error) {
        callbackURL.setAttribute('aria-invalid', 'true');
        callbackURL.focus();
        const config = oauthProviderConfig(activeCodexOAuthFlow?.provider || selectedOAuthProvider(providerSelect?.value));
        setCodexOAuthDialogStatus(error?.message || window.t(`${config.i18n}.oauthFailed`), 'error');
      } finally {
        if (callbackButton) callbackButton.disabled = false;
      }
    });
    callbackForm.dataset.bound = '1';
  }
  document.querySelectorAll('[data-action="close-oauth-login"]').forEach(closeButton => {
    if (closeButton.dataset.bound) return;
    closeButton.addEventListener('click', () => closeOAuthLoginDialog());
    closeButton.dataset.bound = '1';
  });
  if (loginDialog && !loginDialog.dataset.cancelBound) {
    loginDialog.addEventListener('cancel', event => {
      event.preventDefault();
      void closeOAuthLoginDialog();
    });
    loginDialog.dataset.cancelBound = '1';
  }
  if (loginDialog && !loginDialog.dataset.overlayBound) {
    loginDialog.addEventListener('click', event => {
      if (event.target === loginDialog) void closeOAuthLoginDialog();
    });
    loginDialog.dataset.overlayBound = '1';
  }
  if (!oauthPagehideBound && typeof window !== 'undefined' && typeof window.addEventListener === 'function') {
    window.addEventListener('pagehide', () => {
      void stopActiveOAuth({ closeDialog: false }).catch(() => {});
    });
    oauthPagehideBound = true;
  }
  if (importButton && !importButton.dataset.bound) {
    importButton.addEventListener('click', () => openOAuthCredentialImportDialog(importButton));
    importButton.dataset.bound = '1';
  }
  if (cleanupForm && cleanupButton && cleanupAuthType && cleanupModel && cleanupAction && !cleanupForm.dataset.bound) {
    const requestCleanupStop = async flow => {
      if (!flow?.jobID || flow.cancelPromise) return flow?.cancelPromise;
      flow.cancelPromise = cancelOAuthCredentialCleanup(
        flow.jobID,
        fetchWithAuth,
        codexOAuthDelay,
        flow.cancelController?.signal
      ).catch(error => {
        if (flow.cancelController?.signal.aborted || activeOAuthCredentialCleanup !== flow) return null;
        flow.stopRequested = false;
        flow.cancelPromise = null;
        setOAuthCredentialCleanupButtonState(cleanupButton, 'running');
        if (window.showError) {
          window.showError(error?.message || window.t('channels.oauth.cleanupStopFailed'));
        }
        return null;
      });
      return flow.cancelPromise;
    };
    const cleanupModelRetry = document.getElementById('oauthCredentialCleanupModelRetry');
    const refreshCleanupModels = async () => {
      cleanupModel.removeAttribute?.('aria-invalid');
      if (cleanupModelRetry) cleanupModelRetry.hidden = true;
      try {
        await loadOAuthCredentialCleanupModels(
          cleanupAuthType.value,
          cleanupModel,
          cleanupButton
        );
      } catch (error) {
        console.warn('Failed to load OAuth credential cleanup models', error);
        if (cleanupModelRetry) cleanupModelRetry.hidden = false;
      }
    };
    cleanupModelRetry?.addEventListener('click', () => { void refreshCleanupModels(); });
    if (cleanupOpenButton && !cleanupOpenButton.dataset.bound) {
      cleanupOpenButton.addEventListener('click', () => {
        if (!openOAuthCredentialCleanupDialog(cleanupOpenButton)) return;
        if (!activeOAuthCredentialCleanup && cleanupModel.options.length <= 1) {
          void refreshCleanupModels();
        }
      });
      cleanupOpenButton.dataset.bound = '1';
    }
    cleanupAuthType.addEventListener('change', () => { void refreshCleanupModels(); });
    const syncCleanupButtonForModel = () => {
      cleanupModel.removeAttribute?.('aria-invalid');
      if (!activeOAuthCredentialCleanup) cleanupButton.disabled = cleanupModel.value.trim() === '';
    };
    cleanupModel.addEventListener('change', syncCleanupButtonForModel);
    cleanupForm.addEventListener('submit', async event => {
      event.preventDefault();
      if (activeOAuthCredentialCleanup) {
        const flow = activeOAuthCredentialCleanup;
        if (flow.stopRequested) return;
        flow.stopRequested = true;
        setOAuthCredentialCleanupButtonState(cleanupButton, 'stopping');
        const { detail } = getOAuthCredentialCleanupProgressElements();
        if (detail) detail.textContent = window.t('channels.oauth.cleanupStopping');
        if (flow.jobID) void requestCleanupStop(flow);
        return;
      }

      const authType = cleanupAuthType.value;
      const modelName = cleanupModel.value.trim();
      const action = cleanupAction.value === 'delete' ? 'delete' : 'disable';
      if (!modelName) {
        cleanupModel.setAttribute?.('aria-invalid', 'true');
        cleanupModel.focus?.();
        return;
      }
      if (!oauthCredentialCleanupOptions.models.includes(modelName)) {
        cleanupModel.setAttribute?.('aria-invalid', 'true');
        cleanupModel.focus?.();
        return;
      }
      const provider = cleanupAuthType.selectedOptions?.[0]?.textContent?.trim() ||
        oauthCredentialCleanupProviderLabel(authType);
      const confirmKey = action === 'delete'
        ? 'channels.oauth.cleanupConfirmDelete'
        : 'channels.oauth.cleanupConfirmDisable';
      if (!await window.showConfirm({
        message: window.t(confirmKey, { provider, model: modelName }),
        danger: true
      })) return;

      const flow = {
        jobID: '',
        stopRequested: false,
        cancelPromise: null,
        cancelController: typeof AbortController === 'function' ? new AbortController() : null
      };
      activeOAuthCredentialCleanup = flow;
      cleanupAuthType.disabled = true;
      cleanupModel.disabled = true;
      cleanupAction.disabled = true;
      setOAuthCredentialCleanupButtonState(cleanupButton, 'running');
      resetOAuthCredentialCleanupProgress();
      try {
        const result = await cleanupOAuthCredentials(
          authType,
          modelName,
          action,
          fetchWithAuth,
          updateOAuthCredentialCleanupProgress,
          codexOAuthDelay,
          started => {
            if (activeOAuthCredentialCleanup !== flow) return;
            flow.jobID = started.job_id;
            if (flow.stopRequested) void requestCleanupStop(flow);
          }
        );
        const message = result.cancelled
          ? window.t('channels.oauth.cleanupStopped')
          : window.t('channels.oauth.cleanupSummary', result);
        let reloadFailed = false;
        if ((result.disabled > 0 || result.deleted > 0) && typeof reloadChannelsList === 'function') {
          try {
            await reloadChannelsList({ throwOnError: true });
          } catch (error) {
            reloadFailed = true;
            console.warn('OAuth credential cleanup finished, but the channel list could not be reloaded', error);
          }
        }
        const notification = reloadFailed
          ? `${message} ${window.t('channels.oauth.cleanupReloadFailed')}`
          : message;
        if ((result.cancelled || result.failed > 0 || reloadFailed) && window.showWarning) {
          window.showWarning(notification);
        } else if (window.showSuccess) {
          window.showSuccess(message);
        }
      } catch (error) {
        const message = error?.message || window.t('channels.oauth.cleanupFailed');
        const { container, detail } = getOAuthCredentialCleanupProgressElements();
        if (container) container.dataset.kind = 'error';
        if (detail) detail.textContent = message;
        if (window.showError) window.showError(message);
        if (typeof reloadChannelsList === 'function') {
          try { await reloadChannelsList(); } catch (_) {}
        }
      } finally {
        flow.cancelController?.abort();
        activeOAuthCredentialCleanup = null;
        cleanupAuthType.disabled = false;
        cleanupAction.disabled = false;
        setOAuthCredentialCleanupButtonState(cleanupButton, 'idle');
        await refreshCleanupModels();
      }
    });
    cleanupForm.dataset.bound = '1';
  }
  document.querySelectorAll('[data-action="close-oauth-cleanup"]').forEach(closeButton => {
    if (closeButton.dataset.bound) return;
    closeButton.addEventListener('click', () => closeOAuthCredentialCleanupDialog());
    closeButton.dataset.bound = '1';
  });
  if (cleanupDialog && !cleanupDialog.dataset.cancelBound) {
    cleanupDialog.addEventListener('cancel', event => {
      event.preventDefault();
      closeOAuthCredentialCleanupDialog();
    });
    cleanupDialog.dataset.cancelBound = '1';
  }
  if (cleanupDialog && !cleanupDialog.dataset.overlayBound) {
    cleanupDialog.addEventListener('click', event => {
      if (event.target === cleanupDialog) closeOAuthCredentialCleanupDialog();
    });
    cleanupDialog.dataset.overlayBound = '1';
  }
  if (importForm && importProviderSelect && importPriorityIncrementSelect && importInput && importSubmitButton && !importForm.dataset.bound) {
    document.getElementById('oauthCredentialPasteMode')?.addEventListener('change', syncOAuthImportExample);
    importProviderSelect.addEventListener?.('change', syncOAuthImportExample);
    importForm.addEventListener('submit', async event => {
      event.preventDefault();
      const mode = document.getElementById('oauthCredentialPasteMode')?.value || 'json';
      const pasted = readOAuthCredentialPaste(importText, mode, 'oauthCredentialImport', importInput.files.length);
      if (!pasted) return;
      importProviderSelect.disabled = true;
      importPriorityIncrementSelect.disabled = true;
      await importOAuthCredentials([...importInput.files, ...pasted], importSubmitButton, fetchWithAuth, {
        provider: pasted.length && mode !== 'json' ? 'auto' : importProviderSelect.value,
        priorityIncrement: Number(importPriorityIncrementSelect.value)
      });
      importProviderSelect.disabled = false;
      importPriorityIncrementSelect.disabled = false;
    });
    importForm.dataset.bound = '1';
  }
  document.querySelectorAll('[data-action="close-oauth-import"]').forEach(closeButton => {
    if (closeButton.dataset.bound) return;
    closeButton.addEventListener('click', () => closeOAuthCredentialImportDialog());
    closeButton.dataset.bound = '1';
  });
  if (importDialog && !importDialog.dataset.cancelBound) {
    importDialog.addEventListener('cancel', event => {
      event.preventDefault();
      closeOAuthCredentialImportDialog();
    });
    importDialog.dataset.cancelBound = '1';
  }
  if (credentialCopyButton && !credentialCopyButton.dataset.bound) {
    credentialCopyButton.addEventListener('click', async () => {
      try {
        await copyOAuthCredential();
        if (window.showSuccess) window.showSuccess(window.t('channels.codex.credentialCopied'));
      } catch (error) {
        const message = error?.message || window.t('channels.codex.credentialCopyFailed');
        if (window.showError) window.showError(message);
      }
    });
    credentialCopyButton.dataset.bound = '1';
  }
  document.querySelectorAll('[data-codex-credential-view]').forEach(viewButton => {
    if (viewButton.dataset.bound) return;
    viewButton.addEventListener('click', () => setOAuthCredentialView(viewButton.dataset.codexCredentialView));
    viewButton.dataset.bound = '1';
  });
  if (credentialRefreshButton && !credentialRefreshButton.dataset.bound) {
    credentialRefreshButton.addEventListener('click', async () => {
      const previousView = currentOAuthCredentialView;
      const target = oauthCredentialRefreshTarget(editingChannelAuthType);
      try {
        credentialRefreshButton.disabled = true;
        if (!target) throw new Error(window.t('channels.oauth.credentialRefreshUnsupported'));
        const result = await refreshOAuthCredential(editingChannelId, fetchDataWithAuth, editingChannelAuthType);
        const credential = result?.oauth_credential;
        const token = String(credential?.[target.tokenField || 'access_token'] || '').trim();
        if (!token) throw new Error(window.t(`${target.i18n}.credentialRefreshInvalid`));

        if (typeof setInlineKeyTableDataFromAPI === 'function' && typeof renderInlineKeyTable === 'function') {
          // 合成行只回传倍率：写入掩码值与编辑器加载路径保持一致，
          // 明文 AT 落进 Key 输入框会把凭证暴露在普通 Key 列表里。
          // 倍率必须沿用当前行，否则刷新后保存会把渠道倍率重置成默认 1。
          const currentMultiplier = typeof inlineKeyTableData !== 'undefined' &&
            Array.isArray(inlineKeyTableData) && inlineKeyTableData.length > 0
            ? inlineKeyTableData[0]?.cost_multiplier
            : undefined;
          setInlineKeyTableDataFromAPI([{
            channel_id: editingChannelId,
            key_index: 0,
            api_key: maskOAuthSyntheticKey(token),
            note: target.keyNote,
            key_strategy: 'sequential',
            cost_multiplier: currentMultiplier
          }]);
          inlineKeyVisible = true;
          renderInlineKeyTable();
        }
        applyChannelAuthEditorMode(editingChannelAuthType, credential, result, result.oauth_credential_info, previousView);
        await handleChannelUpdateSuccess({ savedChannelId: editingChannelId, response: result });
        if (window.showSuccess) window.showSuccess(window.t(`${target.i18n}.credentialRefreshed`));
      } catch (error) {
        const message = error?.message || (target
          ? window.t(`${target.i18n}.credentialRefreshFailed`)
          : window.t('channels.oauth.credentialRefreshUnsupported'));
        if (window.showError) window.showError(message);
      } finally {
        credentialRefreshButton.disabled = false;
      }
    });
    credentialRefreshButton.dataset.bound = '1';
  }
}

if (typeof module !== 'undefined' && module.exports) {
  module.exports = {
    submitAccioCredential,
    submitQoderCredential,
    checkInQoder,
    loadQoderUMIDStatus,
    installQoderUMID,
    loadCredentialFile,
    submitVertexCredential,
    submitCodeBuddyCredentialFile,
    oauthExpiryLabel,
    applyChannelAuthEditorMode,
    batchRefreshSelectedOAuthUsage,
    cancelOAuth,
    cancelOAuthCredentialCleanup,
    cleanupOAuthCredentials,
    copyOAuthCredential,
    copyCodexOAuthLink,
    formatCodexPlanBadgeText,
    getOAuthUsageState,
    getAnthropicResetCreditsState,
    syncAnthropicResetCreditsFromChannels,
    confirmAnthropicQuotaReset,
    redeemAnthropicResetCredit,
    snapshotOAuthUsageStates,
    syncOAuthUsageFromChannels,
    maybeAutoRefreshActiveChannelUsage,
    importOAuthCredentials,
    loadOAuthCredentialCleanupModels,
    maskOAuthSyntheticKey,
    openOAuthCredentialImportDialog,
    openOAuthLoginDialog,
    pollOAuthStatus,
    refreshOAuthCredential,
    checkInCodeBuddy,
    batchCheckInSelectedCodeBuddy,
    refreshOAuthUsage,
    refreshOAuthUsageBatch,
    resetActiveChannelUsageAutoRefreshState,
    resetCodexQuota,
    renderOAuthCredential,
    oauthStartOptions,
    setOAuthCredentialView,
    setupOAuthActions,
    showOAuthSession,
    submitOAuthCallback,
    submitCursorCredential,
    looksLikeCursorCLISessionSecret,
    CURSOR_USER_API_KEYS_URL,
    submitXAICredentialBatch,
    submitZAICodingPlanKey
  };
}
