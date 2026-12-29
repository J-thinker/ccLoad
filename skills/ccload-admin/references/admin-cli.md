# ccLoad Admin CLI

## 配置与轮换

在 `skills/ccload-admin` 下运行。Node.js 22+，不需要 npm install。请管理员先创建配置文件并限制权限，再用本地编辑器填写：

```bash
mkdir -p ~/.config/ccload-admin
(umask 077; touch ~/.config/ccload-admin/config.json)
chmod 600 ~/.config/ccload-admin/config.json
```

日常巡检使用 Skill Key，示例中的占位符需替换：

```json
{
  "skill_api_key": "<SKILL_KEY>"
}
```

环境变量只保留站点根地址（不带 `/admin`，远程使用 HTTPS）。迁移后从启动脚本中移除旧 Key 变量，并在当前终端执行：

```bash
unset CCLOAD_SKILL_API_KEY CCLOAD_ADMIN_API_KEY
export CCLOAD_BASE_URL='http://127.0.0.1:8080'
node scripts/ccload-admin.js whoami
```

需要管理员权限时改用 `admin_api_key`。URL 也可以一起放入文件，此时无需设置环境变量：

```json
{
  "base_url": "https://ccload.example.com",
  "admin_api_key": "<ADMIN_KEY>"
}
```

- URL 优先取文件的 `base_url`，其次取 `CCLOAD_BASE_URL`。
- Key 按 `skill_api_key` → `admin_api_key` → `CCLOAD_SKILL_API_KEY` → `CCLOAD_ADMIN_API_KEY` 选取。请求失败不换 Key。文件格式或权限错误时停止，不回退。

管理员网页登录 → 设置 → 功能模块 → **Skill API Key**，按使用方命名并生成。密钥不自动过期；轮换时先生成新密钥，更新文件并用 `whoami` 验证后，再单独吊销旧密钥。

CLI 只发 `X-Admin-API-Key`，不跟随重定向。管理 `/admin/api-key` 与 `/admin/skill-keys` 只接受管理员网页会话。下列命令中 `usage`、`priority`、`move`、`groups update/delete`、`import-oauth` 和 `export` 仅管理员可用。Skill Key 不可读取原始错误、上游凭据或编辑器配置。

## whoami 验证结果

成功时 `connected` 和 `key_valid` 均为 `true`，`identity` 按 Key 前缀识别为 `admin` 或 `skill`。以下失败均以退出码 1 结束，stdout 输出 JSON，`identity` 为 `null`。调用方按 `error_code` 分支；`error` 是简短提示，不含 Key 或服务端响应正文。

| `error_code` | `connected` | `key_valid` | `http_status` | 处理方式 |
| --- | --- | --- | --- | --- |
| `missing_base_url` | `false` | `null` | 无 | 补齐 `base_url` 或 `CCLOAD_BASE_URL`；两项都缺时先报此项 |
| `missing_api_key` | `false` | `null` | 无 | 配置 Skill 或 Admin API Key |
| `network_error` | `false` | `null` | 无 | 未收到 HTTP 响应，检查地址和网络 |
| `invalid_api_key` | `true` | `false` | `401` | 请管理员确认 Key 和轮换状态 |
| `http_error` | `true` | `null` | 实际状态码 | 检查权限、服务状态或响应格式，不自动换 Key |

## 最近添加（需后端支持 `--last`）

```bash
node scripts/ccload-admin.js channels list --last 1h
node scripts/ccload-admin.js channels keys 12 --last 30m
node scripts/ccload-admin.js channels keys --all --last 7d --limit 50
```

`--last` 接受正整数加 `m`、`h` 或 `d`（一天按 24 小时），CLI 按本机时间计算，含起止两秒。只查本实例当前仍存在的渠道或真实 Key，含停用记录；OAuth 只计渠道。查 Key 时 ID 与 `--all` 二选一。渠道可按分组、认证类型、精确模型、启用或停用筛选，不支持 `--search` 和 `--status cooldown`。默认逐页取完；指定 `--limit`（默认 50，最大 200）或 `--offset` 只取一页，按 `has_more` 判断是否还有结果。旧后端报错时先升级，不要当作零命中。

## 质量巡检

```bash
node scripts/ccload-admin.js groups list
node scripts/ccload-admin.js channels list --search east --group-id 3 --model gpt-4o --limit 100 --offset 0
node scripts/ccload-admin.js channels list --status cooldown --auth-type api_key
node scripts/ccload-admin.js channels health --range last_24h --group-id 3
node scripts/ccload-admin.js channels health --range last_1h --model gpt-4o --below 0.95 --limit 10
node scripts/ccload-admin.js channels health --all
node scripts/ccload-admin.js channels stats --channel-id 12 --range today
node scripts/ccload-admin.js channels stats --channel-id 12 --top 5
node scripts/ccload-admin.js channels stats --channel-id 12 --top all
node scripts/ccload-admin.js channels stats --channel-id 12 --model gpt-4o
node scripts/ccload-admin.js channels errors --status-code 0
node scripts/ccload-admin.js channels errors --channel-id 12 --range last_6h --limit 200 --offset 0
node scripts/ccload-admin.js channels errors --status-code 429
node scripts/ccload-admin.js channels expiry --group-id 3
node scripts/ccload-admin.js channels usage 18
node scripts/ccload-admin.js channels quality --model gpt-4 --range last_6h --min-requests 5 --sort failures
node scripts/ccload-admin.js channels quality --channel-id 120 --sort speed --limit 10
node scripts/ccload-admin.js channels test 12 --model gpt-4o --protocol openai --key-index 0
node scripts/ccload-admin.js channels test 120 --model gpt-4 --stream --content 'Count from 1 to 50' --max-tokens 256
node scripts/ccload-admin.js channels test-batch --channel-id 120 --dry-run
node scripts/ccload-admin.js channels test-batch --model gpt-4 --limit 10 --concurrency 3 --stream
node scripts/ccload-admin.js channels test-batch --ids 1,8,120 --model gpt-4 --failures-only
```

- `list` 默认全部；`--status enabled|disabled|cooldown`。指定分页时每页最多 1000，`total` 是过滤后总数；模型名最多预览 12 个，可用 `--model` 精确筛选。`list` 和 `health` 中，`total_key_count` 是 Key 总数，`enabled_key_count` 是未禁用数（包含冷却中，不等于立即可用数）。`key_issues` 仅列出冷却或停用的 Key 索引和状态。
- `health` 默认只列前 20 个异常渠道：窗口内有代理失败，或当前渠道、Key、模型有冷却，或渠道、Key 已禁用。`--limit N` 指定正整数上限；`--all` 取消默认异常筛选和默认上限，仍保留显式筛选和上限。顶层 `total` 是截取前匹配的渠道数。
- `health` 在服务端按严重分（失败数 / (请求数 + 20)）降序排序后截取，`window_success_rate` 仍是窗口内代理 2xx 数 / 非 499 请求数（0–1）。同分按渠道 ID 升序；无流量为 `null`，排在最后。`--below 0.95` 只保留成功率严格低于 95% 的渠道，不含无流量渠道。`--model` 限定配置了该模型的渠道及该模型的统计，当前状态仍看整个渠道。`success_rate` 和 `effective_priority` 来自服务端健康度模式，可能缺省，和指定窗口不是同一口径。
- `stats` 只统计代理流量，CLI 按渠道汇总成功、失败、总请求数、成功率（0–1）、Token 和费用。`channels[].models` 默认按请求数降序展示每个渠道前 10 个模型，保留模型时延和 RPM。`model_count` 是匹配模型数，`hidden_models` 是折叠数。`--top N`（正整数）和 `--top all` 只影响展示，不改变汇总；`--model NAME` 在服务端筛选后再汇总。最近请求与渠道峰值 RPM 只在渠道层展示。
- `errors` 在一页日志中筛出非 2xx（包括状态 0），含手动测试、定时检测等来源；默认每页 200 条。`total` 是符合服务端查询条件的日志总数，`returned` 是本页筛选非 2xx 前的日志数。按 `returned` 递增 `--offset` 直到覆盖 `total`，不要因本页 `errors` 为空就停止翻页。已知状态码可用 `--status-code` 在服务端过滤，例如 `--status-code 0` 只查网络错误；省略时不限制状态码。
- `--range` 默认 `last_24h`，也支持 `last_1h`、`last_6h`、`today`、`yesterday`、`this_week`、`last_week`、`this_month`、`last_month`。
- `expiry` 分开显示 OAuth 访问令牌和 Codex 订阅的到期时间及过期判断，`null` 表示未知或不适用。结合 `codex_requires_reauthorization` 判断是否需要重新授权。`usage` 主动刷新单个 OAuth 渠道的上游额度。
- `test` 默认 `openai`；按入口选 `anthropic`、`codex`、`gemini`，决策渠道传 `system_one`。`--key-index` 从 0 开始，省略由后端选 Key。默认提示 `Reply OK`、`--max-tokens` 32（范围 1–4096），`--content` 必须非空且会发给所选上游，不要放机密。`--stream` 观察首个流式内容时间；决策渠道（`system_one`）忽略流式。失败即使 HTTP 200 也非零退出。返回状态、实际模型、协议、首字节和总耗时（毫秒）、输入/输出/推理/缓存 token、`tokens_per_second`、费用、Key 序号和冷却动作。测速口径：非推理、首字节在 (0, 3s] 且其后至少还有 1s 时扣除首字节，否则用全程；没有有效样本为 `null`。短探测噪声大，不是答案质量打分。
- `quality` 只读，比较代理流量里的渠道×请求模型，不发探测、不写日志、不计费。默认 `last_24h`、20 行，沿用 `--range`，可用 `--channel-id`、`--model`、`--min-requests`（默认 1）、`--limit`、`--offset`。每行有成功、失败、总数、成功率（0–1）、首字节与总耗时均值（秒）及各自样本数、按有效输出和生成秒数算出的 `tokens_per_second`、用量、标准费用和倍率后费用。`--sort` 默认 `failures`（失败数降序）；`success`、`speed`、`requests` 分别按成功率、速度、请求数降序，`first-byte`、`duration` 按时延升序，缺指标的排在后面。先按全窗口筛选排序再分页。只含有代理流量的组合：没有样本就不会出现，不要当成失败。同名重定向不拆开，不混入手动测试或定时检测。`--limit` 只限制展示行数，不限制后端统计扫描。
- `test-batch` 按渠道或按模型批量探测，必须给 `--channel-id N`、`--ids N,N` 或 `--model NAME` 之一。`--channel-id` 与 `--ids` 互斥；`--model` 可与渠道取交集；可用 `--group-id`（含 0）。只展开启用渠道的启用配置行，模型名精确匹配，不模糊发现，也不测字面 `*`。同一请求名的多个目标各占一行并带上 `redirect_model`。顺序是渠道 ID 升序、渠道内保持配置顺序。`--offset` 从 0 起，`--limit` 在发请求前截取，默认测整个匹配集合；不设数量上限，也不必强制分批。`total` 是分页前的目标数（不是渠道数），`selected` 是本页数；显式 ID 里没有启用匹配的放进 `unmatched_ids`。完全没有目标、超出页尾或目录不完整（旧后端没有 test-targets 投影）会报错并且不发探测。
- `--dry-run` 可选，只取目录、看 `total` 和目标列表。实测可能计费、写检测日志，并触发冷却或已有的自动处置。并发可选，默认 5、范围 1–16，结果保持计划顺序；同一模型跨渠道并发没有额外影响，单渠道多模型并发注意上游限流即可。`succeeded`、`failed`、`success_rate` 只统计本次实际测试。单条失败不打断其余目标，有失败仍输出 JSON、退出码 1。`--failures-only` 只缩短实测输出，不减少请求，不能和 `--dry-run` 一起用。没有自动重试。`--protocol` 取 `openai`（默认）、`anthropic`、`gemini`、`codex`；System One 自动省略协议且非流式。`--key-index` 只在限定一个渠道时可用。提示和预算与单测相同。目录不是跨请求事务快照，大范围会先读完匹配目录。

## 维护

`groups create` 必填 `--name`，可选 `--color`；`groups update ID` 至少指定其中一项，`groups delete ID` 只能删除空分组。

```bash
node scripts/ccload-admin.js groups create --name 备用 --color '#3b82f6'
node scripts/ccload-admin.js groups update 3 --name 主力 --color '#22c55e'
node scripts/ccload-admin.js groups delete 3
```

```bash
node scripts/ccload-admin.js channels disable --ids 12,15
node scripts/ccload-admin.js channels enable --ids 12
node scripts/ccload-admin.js channels priority --ids 12,15 --value 80
node scripts/ccload-admin.js channels move --ids 12,15 --group-id 3
node scripts/ccload-admin.js channels move --ids 15 --group-id 0
node scripts/ccload-admin.js channels clear-cooldowns --ids 12,15
node scripts/ccload-admin.js channels restore-keys --ids 12
```

`--ids` 支持单个或逗号分隔的正整数；优先级数值越大越优先，负数写作 `--value=-10`。分组 0 表示移出分组。启用也会清冷却。`clear-cooldowns` 清渠道、Key、模型和 URL 的冷却；`restore-keys` 逐渠道恢复因错误自动停用的 Key，不恢复手动停用或模型范围为空的 Key，不删除日志。成功时每个渠道返回实际恢复数 `restored`，没有可恢复项时为 0。检查 `updated`、`unchanged`、`not_found`，分组和优先级只返回计数，务必回读。

## 按 URL 添加渠道与 Key

用户只给 URL 和 Key、不给渠道名时用 `channels add`，不要用 `create` 逐个拼 JSON。判重、追加还是新建、缺模型怎么处理见 [SKILL.md](../SKILL.md#按-url-添加渠道与-key)，本节只列 CLI 细节。

```bash
node scripts/ccload-admin.js channels add --file channels.txt --dry-run
node scripts/ccload-admin.js channels add --file channels.txt
```

输入文件每段第一行是 HTTP(S) 基础地址，之后每行一把裸 Key，可选一行 `模型：m1，m2` 或 `models: m1,m2`（分隔符 `,` `，` `、` 或空白）；空行和 `#` 注释行忽略，同一文件可有多段，同一地址自动合并 Key 和模型，`lines` 保留该地址所有原始行号。Key 行不能带空格、冒号、星号或形如 `abc.def` 的掩码样式；地址不能带凭据、查询串、片段、编码路径或 `/v1/...` 这样的接口路径。结构错误报 `Line N: ...`，整份不写，不发任何写请求。

- 有同址目标 → `append`，走 `POST /admin/channels/{id}/keys`；不需要模型。
- 无同址目标 → `create`，需要模型；`name` 由服务端按主机名建议，重名追加 `(2)` 等，不拿路径当名字；创建为 `enabled: true`、`auth_type: api_key`、`urls: [{url}]`，不传 `group_id`、`priority`、`protocols`。
- `--dry-run` 只读管理端，返回计划数 `would_add`，不是服务端完整校验。

输出：`dry_run`、`blocks`（输入 URL 行数）、`added`（实际新增 Key 数；预演时 0）、`would_add`（仅预演）、`duplicates`（文件内和库内跳过数）、`failed`（带 `error` 的段数）、`results[]`。每项含 `lines`、`origin`、`candidates`（同址候选 ID，按优先级降序）、`channel_id`（目标或新渠道 ID）、`name`、`action`（`append`/`create`/`skip`）、`added`、`duplicates`、`would_add`（仅预演）、`error`。`error` 取值：`models_required_for_create`（无同址渠道且缺模型，未创建；按 SKILL.md 的做法每次重新向上游拉模型清单，拉不到再问用户）、`missing_keys`（段内没有 Key）、`not_attempted`（前面已停止）、或带 HTTP 状态的写入错误。

退出码：有失败段时为 1 但仍输出完整 JSON；全部重复或全部成功为 0。网络或认证失败（含 401/403）立即停止后续写入，不换 Key、不重试；状态不明时先用 `channels match` 或 `channels list` 核对，再单独重跑失败段（重跑幂等）。后端不支持 `/admin/channel-match` 时 CLI 直接报错停止，不能当成零命中。写入是先查后逐地址写，不是跨请求事务；遇到并发改动时重跑核对。

## 定位渠道：`match` 与 `list --url`

只读查询，用于核对 `add` 结果，或回答用户「某个 URL / 某把 Key 在哪个渠道」；`add` 自带定位，不用先跑这里。

```bash
node scripts/ccload-admin.js channels match --url https://api.example.test/v1
node scripts/ccload-admin.js channels match --file keys.txt
node scripts/ccload-admin.js channels match --url https://api.example.test --file keys.txt
node scripts/ccload-admin.js channels list --url https://api.example.test/v1
```

- 同址判定沿用 `add` 的基础地址规则（见 [SKILL.md](../SKILL.md#按-url-添加渠道与-key)）。
- `match` 的 `--url` 和 `--file` 至少给一个。`--file` 是每行一把 Key 的纯文本（不是 `add` 的 URL 分段文件），忽略空行；Key 不放在命令参数或查询串里。
- 输出 `target_id`（只由 URL 决定，只查 Key 时为 `null`）和 `matches[]`，按优先级降序、ID 升序：`id`、`name`、`group_id`、`enabled`、`priority`、`url_indexes`（`[0]` 表示命中所给 URL）、`key_indexes`（忽略空行后的零基输入序号，不是库里的 `key_index`）。命中 URL **或** Key 的渠道都列出，不返回存量 Key、摘要或渠道 URL。
- `list --url URL` 必须单独使用，按 `add` 的基础地址规则精确定位后输出常规渠道摘要；没有命中时 `total: 0`。
- 后端不支持时停止并报告需要升级；不要把错误当作零命中。

## 添加、导入与导出

用户未指定优先级时省略 `priority`。普通渠道优先用上面的 `channels add`。将示例凭据替换为自己的值，使用权限受限的本地文件。`create` 接受 `POST /admin/channels` 的单个 JSON 对象，例如 `channel.json`：

```json
{
  "name": "east-01",
  "auth_type": "api_key",
  "urls": [{"url": "https://api.openai.com", "protocols": ["openai"]}],
  "api_keys": [{"api_key": "sk-example-a"}, {"api_key": "sk-example-b"}],
  "models": [{"model": "gpt-4o"}, {"model": "gpt-4o-mini"}],
  "enabled": true
}
```

```bash
node scripts/ccload-admin.js channels create --file channel.json
node scripts/ccload-admin.js channels keys 12
node scripts/ccload-admin.js channels append-keys 12 --file keys.txt
node scripts/ccload-admin.js channels import-keys --file keys.txt --prefix east --url https://api.openai.com --models gpt-4o,gpt-4o-mini
node scripts/ccload-admin.js channels import-csv --file channels.csv
node scripts/ccload-admin.js channels import-oauth --provider codex --file a.json --file b.json
node scripts/ccload-admin.js channels export --ids 12,15 --file backup.csv
```

- `create` 需要非空的 `models`，本地缺模型时直接报错（`models required for create; use channels add for existing URLs`），不发请求；已有渠道补 Key 用 `channels add` 或 `append-keys`，不需要模型。模型清单每次从上游模型列表接口现拉（通常是 `GET <基础地址>/v1/models`，Key 放请求头，做法见 SKILL.md），不复用本地旧清单；拉不到再问用户，不要自己猜或编默认值；报告时说明模型来自上游接口。
- Skill Key 新建渠道默认启用、无分组，优先级封顶为当前最高值（空库 0），协议不指定时走自动模式。`keys` 只展示索引、掩码和状态。CLI 按实际密钥前缀处理：`ccskill_` 沿用服务端掩码，`ccadmin_` 在本地掩码（首尾各三位，长度不超过六位时全遮盖）。
- `append-keys` 给已有 API Key 渠道追加，不改旧 Key。每行一把，忽略空行和首尾空白；与本渠道已有 Key（含禁用项）或文件内前面行相同的值跳过。
- `import-keys` 读取无表头的 `keys.txt`，每行一个裸 Key，按行创建渠道 `east-1`、`east-2`。重复 URL + Key 跳过；仅渠道同名时不覆盖，报错并非零退出。要把多个 Key 放入**同一渠道**，用上述 `create`。
- `append-keys` 和 `import-keys` 返回 `added`（新增数）和 `duplicates`（跳过的重复行数）。全部 N 行重复时返回 `added: 0`、`duplicates: N`，退出码为 0。
- `import-csv` 使用 Skill Key 时只新增 API Key 渠道，跳过同名行；管理员 Key 仍可更新同名渠道。优先使用本服务导出的模板。最小示例（`urls` 是 CSV 转义后的 JSON 数组）：

```csv
name,api_key,urls,models,group_name
OpenAI-01,sk-example-a,"[{""url"":""https://api.openai.com""}]","gpt-4o,gpt-4o-mini",OpenAI
```

- `import-oauth` 将多个文件一次上传到现有 OAuth 导入任务，按游标轮询到结束。省略 `--provider` 自动识别。使用原始凭据文件，例如 Codex `auth.json` 的结构如下（示意值无法通过上游验证）：

```json
{"auth_mode":"chatgpt","tokens":{"access_token":"ACCESS_TOKEN","refresh_token":"REFRESH_TOKEN","id_token":"ID_TOKEN","account_id":"ACCOUNT_ID","expires_at":1893456000000}}
```

- `export` 省略 `--ids` 导出全部；含上游凭据，使用新文件名（独占创建，Unix 权限 0600），不输出 CSV 正文。
- 标准输出为 JSON；API/参数错误到标准错误。混合结果非零退出时仍读取 JSON：`add` 看 `results[].lines/action/error`，Key/CSV 看 `rows[].line/status/error`，OAuth 看 `results[].file_name/channel_name/status/error`。任务 `succeeded` 只表示执行完毕。核对已保存项，修正失败记录后再单独重试。
