package app

import (
	"encoding/json"
	"fmt"

	"ccLoad/internal/anthropicauth"
	"ccLoad/internal/antigravityauth"
	"ccLoad/internal/codexauth"
	"ccLoad/internal/model"
	"ccLoad/internal/xaiauth"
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
	seen := map[string]string{}
	duplicates := map[int]string{}
	for _, cfg := range configs {
		if !cfg.UsesCodexOAuth() && !cfg.UsesAntigravityOAuth() && !cfg.UsesAnthropicOAuth() {
			continue
		}
		var c struct {
			Type         string `json:"type"`
			ClientID     string `json:"client_id"`
			RefreshToken string `json:"refresh_token"`
			AccessToken  string `json:"access_token"`
		}
		if json.Unmarshal([]byte(cfg.OAuthCredential), &c) == nil {
			if c.RefreshToken != "" {
				seen[grantKey(c.Type, c.ClientID, c.RefreshToken)] = "existing channel"
			}
			if c.AccessToken != "" {
				seen[grantKey(c.Type, "access", c.AccessToken)] = "existing channel"
			}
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
		if fields["authorization_code"] != nil {
			state := sub2APIFirstString(fields, []string{"state"})
			if state != "" {
				key := "state:" + state
				if source := seen[key]; source != "" {
					duplicates[i] = "duplicate authorization callback: " + source
				} else {
					seen[key] = fmt.Sprintf("batch #%d", i+1)
				}
			}
			continue
		}
		provider, _ := fields["type"].(string)
		if batch.Provider == "codex" || batch.Provider == "auto" && fields["tokens"] != nil {
			provider = "codex"
		} else if batch.Provider == "auto" && provider == "" && (fields["access_token"] != nil || fields["accessToken"] != nil) {
			provider, _ = detectOAuthCredentialProvider(file.Raw)
		}
		if provider == "claude" || batch.Provider == "anthropic" && (provider == "" || provider == "oauth") {
			provider = "anthropic"
		}
		if provider != "codex" && provider != "antigravity" && provider != "anthropic" || batch.Provider != "auto" && batch.Provider != provider {
			continue
		}
		objects := []map[string]any{sub2APIObjectAt(fields, "tokens"), fields}
		rt := firstSub2APIMapString(objects, "refresh_token", "refreshToken")
		key, reason := "", "duplicate refresh token"
		switch {
		case provider == "anthropic" && fields["session_key"] != nil:
			cookie := anthropicauth.SessionKey(sub2APIFirstString(fields, []string{"session_key"}))
			if cookie == "" {
				continue
			}
			key, reason = grantKey(provider, "cookie", cookie), "duplicate Claude session"
		case fields["setup_token"] == true || fields["auth_mode"] == codexauth.AuthModePersonalAccessToken || provider == "codex" && rt == "":
			at := firstSub2APIMapString(objects, "access_token", "accessToken")
			if at == "" {
				continue
			}
			key, reason = grantKey(provider, "access", at), "duplicate credential"
		case rt != "" && (isRefreshTokenImport(fields, provider) || provider == "anthropic" || fields["tokens"] != nil):
			key = grantKey(provider, firstSub2APIMapString(objects, "client_id", "clientId"), rt)
		default:
			continue
		}
		if source := seen[key]; source != "" {
			duplicates[i] = reason + ": " + source
		} else {
			seen[key] = fmt.Sprintf("batch #%d", i+1)
		}
	}
	return duplicates
}

/**
 * @brief 注册账号的原始身份，渠道改名后仍可跳过相同账号。
 * @param names 仅由导入提交线程更新的索引
 * @param cfg 已落库的渠道
 */
func indexOAuthImportIdentity(names map[string]string, cfg *model.Config) {
	var base string
	switch {
	case cfg.UsesAnthropicOAuth():
		c, err := anthropicauth.ParseCredential([]byte(cfg.OAuthCredential))
		if err != nil {
			return
		}
		if c.EmailAddress != "" || c.AccountUUID != "" {
			base = uniqueAnthropicChannelName(nil, c)
		}
		if c.AccountUUID != "" {
			names["\x00anthropic:"+c.AccountUUID] = cfg.Name
		}
		if c.RefreshToken != "" {
			names[anthropicRefreshAlias(c.RefreshToken)] = cfg.Name
		}
	case cfg.UsesGeminiOAuth():
		var c geminiCredential
		if json.Unmarshal([]byte(cfg.OAuthCredential), &c) == nil && c.Email != "" {
			base = c.channelName()
		}
	case cfg.UsesAntigravityOAuth() && !usesOnlyAICodeURLs(cfg.URLs):
		if c, err := antigravityauth.ParseCredential([]byte(cfg.OAuthCredential)); err == nil && c.Email != "" {
			base = antigravityChannelBaseName(c)
		}
	case cfg.UsesXAIOAuth():
		if c, err := xaiauth.ParseCredential([]byte(cfg.OAuthCredential)); err == nil {
			base = xaiChannelBaseName(c)
		}
	}
	if base != "" {
		names[normalizeOAuthCredentialChannelName(base)] = cfg.Name
	}
}

/**
 * @brief 用摘要关联轮换回执和已落库的 RT，避免恢复旧导入时再次轮换在线渠道。
 * @param token 已解析的非空 RT
 * @return 仅供本次导入查重的索引键
 */
func anthropicRefreshAlias(token string) string {
	return "\x00anthropic-rt:" + codexauth.RefreshGrantKey("", token)
}
