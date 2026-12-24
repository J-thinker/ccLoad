# ccLoad 渠道分组补丁

`patch/channel-groups` 从 `caidaoli/ccLoad` 的 **master**（初始提交 `60ec1c52`）分出，不追稳定版 tag。渠道分组的行为和部分实现参考 `illuz/ccLoad` 的 `c7484f9`，适配本仓库的结构化 URL、编辑版本、表格和混合存储。没有令牌分组、计费分组或按组路由。

## 使用

- 管理后台 → 渠道 → 分组管理。名称唯一，支持说明和预设色。一个渠道最多属于一个组，`0` 表示未分组。非空组必须先移走成员才能删除。
- 新增、编辑、复制、快速添加时选组；勾选渠道后可批量移动，包括移回未分组。原来的 URL、Key、模型、健康度和排序操作仍在同一张表里。
- 分组筛选在服务端分页前生效。分组视图只对**当前页**分段，组标题数字为本页数量，管理弹窗显示全库数量（含停用渠道）。视图与折叠状态保存在浏览器中。
- CSV 使用 `group_name` 而不是数据库 ID。导入在渠道事务内按名称复用或创建分组，空值清除分组。旧 CSV 无此列时新渠道未分组，更新同名渠道保留原分组。CSV 可能含密钥，勿公开。
- 管理 API：`GET/POST /admin/channel-groups`、`PUT/DELETE /admin/channel-groups/:id`；渠道创建、编辑和列表查询支持 `group_id`，更新省略该字段保留原值。批量移动：`POST /admin/channels/batch-group`，例如 `{"channel_ids":[1,2],"group_id":0}`。

首次启动自动创建 `channel_groups` 和 `channels.group_id`（默认 0）及索引。升级前备份数据库；混合模式以 SQLite 为权威，分组目录和渠道归属异步复制到主库。

## 自动跟随 master

1. 把分支推到自己的 fork，设 **`patch/channel-groups` 为默认分支**，开启 Actions 并允许工作流写入仓库内容。不要向上游推送。若分支保护不允许机器人直接写入，改用下方人工流程。
2. 在 Actions → **Track ccLoad master with channel groups** 手动运行一次。之后每天 UTC 04:23 检查上游 master；已包含该提交时跳过定时任务。手动运行即使没有更新也会重建。
3. 工作流固定上游 SHA，做普通三方合并，保留 fork 的 `.github/workflows/`（上游 CI 的变化需人工审阅同步）。执行 Go 全量内部测试、`make verify-web`、Linux amd64 构建。只读验证结束后，独立写入任务重新合并并核对 Git tree，再以非强推方式更新本分支。冲突、测试失败或远端并发提交均不会覆盖分支。只使用默认 `GITHUB_TOKEN`。
4. 下载 `channel-groups` artifact：`upstream.txt` 是确切基线，`channel-groups.patch` 只含 `internal/` 和 `web/` 的功能差异，不含 CI 和本文，另有 `ccload-linux-amd64` 和 `checksums.txt`。在对应上游提交的干净工作区执行 `git apply --check /path/to/channel-groups.patch`，再 `git apply /path/to/channel-groups.patch`。不要在已应用补丁的分支上重复应用。

### 可选：发布给自更新器

默认只更新分支和生成 artifact。若要发布，在 fork 的 Actions Variables 设置 `CHANNEL_GROUPS_RELEASE=true`，再手动运行。发布使用 `v年.月.日-patch.运行序号` 标识 master 快照，设为该 fork 的 Latest，**不代表上游稳定版**；仅提供 Linux amd64。发布失败后可以重新运行任务。Zerops 使用公开 fork 时设置：

```sh
CCLOAD_RELEASE_BASE_URL=https://github.com/OWNER/ccLoad/releases/latest/download
```

将 `OWNER/ccLoad` 换成实际仓库。重启服务，使用 `stable` 更新通道读取 fork 的 Latest，勿选 `preview`（预览源仍指向上游）。首次安装请直接部署补丁二进制。未发布时不要启用指向原版的自动更新。

## 冲突修复、验证与回滚

在干净的补丁分支执行，解决冲突时仅保留渠道标签行为，优先采用上游最新的存储及管理接口：

```sh
git fetch --no-tags https://github.com/caidaoli/ccLoad.git master
base=$(git rev-parse FETCH_HEAD)
git merge --no-ff --no-commit "$base"
# 如有冲突，编辑文件后 git add；如要放弃，git merge --abort
go test -tags sonic ./internal/...
make verify-web
go build -tags sonic -o /tmp/ccload .
git commit -m 'chore(sync): merge upstream master and adapt channel groups'
git diff --binary "$base" HEAD -- internal web > ../channel-groups.patch
```

人工推送到自己的 fork 后手动重跑 Actions。若要回到原版，先关闭跟随任务和自动更新、备份并停机，移除 `CCLOAD_RELEASE_BASE_URL`，手动替换为对应 `upstream.txt` 提交的原版二进制并重启。原版不展示分组，不必删表或删列；跨版本降级请恢复配套备份，不要依赖版本号自动降级。
