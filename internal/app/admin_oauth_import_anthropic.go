package app

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"ccLoad/internal/anthropicauth"
)

/**
 * @brief 将 Claude Code 的 claudeAiOauth、sub2api 账号以及扁平 camelCase 凭证映射为导入字段。
 * @param root 单个账号，保留原始的代理和优先级
 * @return 规范化字段，失败为 nil
 * @return 用于 sub2api 包内查重的指纹，失败为零值
 * @return 错误平台、令牌缺失或过期时间非法时返回脱敏错误
 */
func convertAnthropicImport(root map[string]any) (map[string]any, [sha256.Size]byte, error) {
	var empty [sha256.Size]byte
	platform := sub2APIFirstString(root, []string{"platform"}, []string{"provider"})
	if platform != "" && !strings.EqualFold(platform, "anthropic") {
		return nil, empty, errors.New("not an Anthropic account")
	}
	kind := strings.ToLower(sub2APIFirstString(root, []string{"type"}, []string{"auth_type"}, []string{"authType"}))
	switch kind {
	case "", "oauth", "anthropic", "claude", "setup-token":
	default:
		return nil, empty, errors.New("unsupported Anthropic credential type")
	}
	objects := []map[string]any{sub2APIObjectAt(root, "claudeAiOauth"), sub2APIObjectAt(root, "credentials"), sub2APIObjectAt(root, "credential"), sub2APIObjectAt(root, "tokens"), root, sub2APIObjectAt(root, "extra")}
	get := func(names ...string) string { return firstSub2APIMapString(objects, names...) }
	at, rt := get("access_token", "accessToken"), get("refresh_token", "refreshToken")
	setup := kind == "setup-token" || root["setup_token"] == true
	if setup && at == "" || !setup && rt == "" {
		return nil, empty, errors.New("incomplete Anthropic credential")
	}
	out := map[string]any{"type": "anthropic", "account_uuid": get("account_uuid", "accountUuid"), "email_address": get("email_address", "email"),
		"org_uuid": get("org_uuid", "orgUuid"), "plan_type": get("plan_type", "subscriptionType"), "scope": get("scope")}
	for _, field := range []string{"priority", "proxy_url"} {
		if value, ok := root[field]; ok {
			out[field] = value
		}
	}
	var expiry time.Time
	for _, obj := range objects {
		t, ok, err := sub2APIFirstTimestamp(obj, []string{"expired"}, []string{"expires_at"}, []string{"expiresAt"})
		if err != nil {
			return nil, empty, errors.New("invalid Anthropic token expiry")
		}
		if ok {
			expiry = t
			break
		}
	}
	if !expiry.IsZero() {
		out["expired"] = expiry.UTC().Format(time.RFC3339)
	}
	if setup || at != "" && !expiry.IsZero() {
		out["access_token"] = at
	}
	if setup {
		out["setup_token"] = true
		return out, sha256.Sum256([]byte("setup-token\x00" + at)), nil
	}
	out["refresh_token"] = rt
	return out, sha256.Sum256([]byte("anthropic\x00" + rt)), nil
}

/**
 * @brief 在工作线程查重前展开嵌套对象；原有 ccLoad 认证文件直接保留其私有元数据。
 * @param file 单份文件，嵌套格式会替换其 Raw 并擦除旧内容
 * @param provider 用户指定的认证类型
 * @return 已识别为 Anthropic 单账号时返回 true，包括无效账号
 */
func normalizeAnthropicImport(file *oauthCredentialImportFile, provider string) bool {
	if provider != "auto" && provider != "anthropic" {
		return false
	}
	var root map[string]any
	if decodeOAuthAggregateJSON(file.Raw, &root) != nil {
		return false
	}
	// 扁平 JSON 有 RT 但没有到期信息时，按 RT 走同一条可恢复的兑换路径。
	noExpiry := root["refresh_token"] != nil && root["expired"] == nil && root["expires_at"] == nil && root["expires_in"] == nil
	nested := provider == "anthropic" && (noExpiry || root["credentials"] != nil || root["credential"] != nil || root["tokens"] != nil || root["accessToken"] != nil || root["refreshToken"] != nil)
	if !nested && root["claudeAiOauth"] == nil && root["platform"] != "anthropic" && root["type"] != "setup-token" {
		return false
	}
	parsed, _, err := convertAnthropicImport(root)
	if err != nil {
		file.Err = err
		return true
	}
	raw, err := json.Marshal(parsed)
	if err != nil {
		file.Err = errors.New("invalid Anthropic credential")
		return true
	}
	clear(file.Raw)
	file.Raw = raw
	return true
}

/**
 * @brief 分别处理一次性 Cookie、裸 RT、静态 setup-token 和可续期认证文件。
 * @param ctx 当前导入上下文
 * @param file 已展开的单个账号
 * @param login 本次登录的代理选项
 * @param names 已有渠道及原身份对应的名称
 * @param prepared 写入跳过或待创建结果
 * @return 校验、轮换或目录发现失败时返回不包含凭证或上游正文的错误
 * @note 裸 RT 也走持久化刷新回执；只有拿到有效模型目录才允许创建。
 */
func (s *Server) prepareAnthropicImport(ctx context.Context, file oauthCredentialImportFile, login oauthLoginOptions, names map[string]string, prepared *preparedOAuthCredentialImport) error {
	var input struct {
		SessionKey *string `json:"session_key"`   ///< Cookie 仅在本步骤使用
		Setup      bool    `json:"setup_token"`   ///< 显式静态令牌或仅推理授权
		RT         string  `json:"refresh_token"` ///< 首次兑换的授权
		AT         string  `json:"access_token"`  ///< 已有的访问令牌
		Type       string  `json:"type"`          ///< 仅接受显式 Anthropic 类型的裸授权
	}
	if json.Unmarshal(file.Raw, &input) != nil {
		return errors.New("invalid Anthropic credential")
	}
	service := anthropicauth.NewService(s.client)
	if s.anthropicService != nil {
		copyService := *s.anthropicService
		service = &copyService
	}
	service.Client = login.clientOr(service.Client)
	var c *anthropicauth.Credential
	var err error
	switch {
	case input.Type == "anthropic" && input.SessionKey != nil:
		c, err = service.AuthorizeCookie(ctx, *input.SessionKey, input.Setup)
		if err != nil {
			return err
		}
	case input.Type == "anthropic" && !input.Setup && input.AT == "" && strings.TrimSpace(input.RT) != "":
		c = &anthropicauth.Credential{Type: "anthropic", RefreshToken: strings.TrimSpace(input.RT)}
	default:
		c, err = anthropicauth.ParseCredential(file.Raw)
		if err != nil {
			return errors.New("invalid Anthropic credential or token expiry")
		}
	}
	skip := func() bool {
		name := ""
		if c.RefreshToken != "" {
			name = names[anthropicRefreshAlias(c.RefreshToken)]
		}
		if name == "" && (c.AccountUUID != "" || c.EmailAddress != "") {
			name = names[normalizeOAuthCredentialChannelName(uniqueAnthropicChannelName(nil, c))]
		}
		if name == "" && c.AccountUUID != "" {
			name = names["\x00anthropic:"+c.AccountUUID]
		}
		if name == "" {
			return false
		}
		prepared.Result.Status, prepared.Result.ChannelName = "skipped", name
		return true
	}
	if skip() {
		return nil
	}
	refresh := c.AccessToken == ""
	if !refresh {
		refresh, err = c.NeedsRefresh(time.Now(), anthropicauth.CredentialRefreshLead)
		if err != nil {
			return err
		}
	}
	if refresh {
		c, err = refreshImportedAnthropicCredential(ctx, s.store, service, c, names)
		if err != nil {
			return errors.New(importFailureStatus("could not refresh Anthropic credentials; check the grant or authorize again", err.Error()))
		}
		if skip() {
			return nil
		}
	}
	payload, err := c.JSON()
	if err != nil {
		return errors.New("invalid Anthropic token response")
	}
	name := uniqueAnthropicChannelName(nil, c)
	if c.EmailAddress == "" && c.AccountUUID == "" {
		// 无 profile 权限的 setup-token 和 Claude Code 文件没有可显示的账号名。
		hash := sha256.Sum256([]byte(c.AccessToken))
		name = fmt.Sprintf("Anthropic-%x", hash[:6])
	}
	cfg := newAnthropicOAuthChannel(name, payload)
	cfg.ProxyURL = file.ProxyURL
	runtimeCfg := s.withOAuthBaseURLOverride(cfg)
	cfg.ModelEntries, err = requestAnthropicModels(ctx, s.getClientForChannel(runtimeCfg), runtimeCfg.URLs[0].RuntimeURL(), c.AccessToken)
	if err != nil {
		return errors.New(importFailureStatus("could not validate the Anthropic token or load models", err.Error()))
	}
	prepared.Config, prepared.ChannelName = cfg, name
	return nil
}
