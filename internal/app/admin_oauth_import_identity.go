package app

import (
	"encoding/json"

	"ccLoad/internal/codexauth"
	"ccLoad/internal/model"
)

/**
 * @brief 按邮箱和工作区区分 Codex 身份，兼容已改名渠道；准备阶段只读，提交阶段按序更新副本。
 */
type codexImportIdentities map[string]map[string]string

/**
 * @brief 记录渠道身份而非仅记录显示名称。
 * @param cfg 已持久化的渠道
 * @note 只记录可解析且有身份的 Codex 渠道，调用方须串行写入。
 */
func (ids codexImportIdentities) add(cfg *model.Config) {
	if !cfg.UsesCodexOAuth() {
		return
	}
	c, err := codexauth.ParseCredential([]byte(cfg.OAuthCredential))
	if err != nil || c.Email == "" && c.AccountID == "" {
		return
	}
	key := normalizeOAuthCredentialChannelName(codexChannelBaseName(c))
	if ids[key] == nil {
		ids[key] = map[string]string{}
	}
	ids[key][c.AccountID] = cfg.Name
}

/**
 * @brief 只有两个工作区 ID 都已知且不同时才使用带 ID 的新名称。
 * @param c 当前待导入凭据
 * @param result 身份相同或无法区分时填入跳过结果
 * @return 可用名称；跳过时为空
 * @note 不改动旧渠道或凭据。
 */
func (ids codexImportIdentities) resolve(c *codexauth.Credential, result *oauthCredentialImportResult) string {
	base := codexChannelBaseName(c)
	group := ids[normalizeOAuthCredentialChannelName(base)]
	if len(group) == 0 {
		return base
	}
	if name, ok := group[c.AccountID]; ok && c.AccountID != "" {
		result.Status, result.ChannelName = "skipped", name
		return ""
	}
	if _, unknown := group[""]; unknown || c.AccountID == "" {
		result.Status, result.Error = "skipped", "cannot distinguish Codex workspaces without account_id"
		return ""
	}
	return base + "-" + c.AccountID
}

/**
 * @brief 裸 RT 在并发兑换前去重，避免同一批中两个工作线程同时消费一个授权。
 * @param configs 已有渠道
 * @param batch 按提交顺序排列的导入任务
 * @return 已知重复的文件下标及原因，其他文件仍走原有校验
 */
func duplicateRefreshImports(configs []*model.Config, batch *oauthCredentialImportBatch) map[int]string {
	grantKey := func(provider, clientID, rt string) string {
		if provider == codexauth.ChannelType && clientID == "" {
			clientID = codexauth.DefaultClientID
		}
		return provider + ":" + codexauth.RefreshGrantKey(clientID, rt)
	}
	seen := map[string]bool{}
	duplicates := map[int]string{}
	for _, cfg := range configs {
		if !cfg.UsesCodexOAuth() && !cfg.UsesAntigravityOAuth() {
			continue
		}
		var c struct {
			Type         string `json:"type"`
			ClientID     string `json:"client_id"`
			RefreshToken string `json:"refresh_token"`
		}
		if json.Unmarshal([]byte(cfg.OAuthCredential), &c) == nil && c.RefreshToken != "" {
			seen[grantKey(c.Type, c.ClientID, c.RefreshToken)] = true
		}
	}
	for i, file := range batch.Files {
		if file.Err != nil {
			continue
		}
		var fields map[string]any
		if decodeOAuthAggregateJSON(file.Raw, &fields) != nil {
			continue
		}
		provider, _ := fields["type"].(string)
		if provider != "codex" && provider != "antigravity" || batch.Provider != "auto" && batch.Provider != provider || !isRefreshTokenImport(fields, provider) {
			continue
		}
		key := grantKey(provider, sub2APIFirstString(fields, []string{"client_id"}, []string{"clientId"}), sub2APIFirstString(fields, []string{"refresh_token"}))
		if seen[key] {
			duplicates[i] = "duplicate refresh token"
		}
		seen[key] = true
	}
	return duplicates
}
