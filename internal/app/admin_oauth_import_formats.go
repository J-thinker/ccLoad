package app

import (
	"errors"
	"time"

	"ccLoad/internal/codexauth"
)

/**
 * @brief 仅在导入边界展开原生 auth.json；缺少可用 AT 或到期时间时留给现有刷新流程补齐。
 * @param raw 单份凭据原文
 * @return 待补全的 OAuth 凭据或已校验的旧格式凭据，失败为 nil
 * @return 原生文件缺少 RT 或旧格式校验失败时返回错误
 */
func parseImportedCodexCredential(raw []byte) (*codexauth.Credential, error) {
	var root map[string]any
	if decodeOAuthAggregateJSON(raw, &root) != nil || root["tokens"] == nil {
		return codexauth.ParseCredential(raw)
	}
	tokens := sub2APIObjectAt(root, "tokens")
	fields := []map[string]any{tokens, root}
	c := &codexauth.Credential{Type: codexauth.ChannelType,
		AccessToken:  firstSub2APIMapString(fields, "access_token", "accessToken"),
		RefreshToken: firstSub2APIMapString(fields, "refresh_token", "refreshToken"),
		IDToken:      firstSub2APIMapString(fields, "id_token", "idToken"),
		AccountID:    firstSub2APIMapString(fields, "account_id", "accountId"),
		Email:        firstSub2APIMapString(fields, "email"),
	}
	if c.RefreshToken == "" {
		return nil, errors.New("Codex auth.json is missing refresh_token; export a renewable credential")
	}
	claims := parseSub2APIJWTPayload(c.AccessToken)
	if c.Email == "" {
		c.Email = firstSub2APIMapString([]map[string]any{parseSub2APIJWTPayload(c.IDToken), sub2APIObjectAt(claims, "https://api.openai.com/profile"), claims}, "email")
	}
	if c.AccountID == "" {
		c.AccountID = firstSub2APIMapString([]map[string]any{sub2APIObjectAt(claims, "https://api.openai.com/auth")}, "chatgpt_account_id")
	}
	expiry, has, err := sub2APIFirstTimestamp(root, []string{"tokens", "expires_at"}, []string{"tokens", "expiresAt"}, []string{"tokens", "expired"}, []string{"expires_at"}, []string{"expiresAt"}, []string{"expired"})
	if jwtExpiry, ok := sub2APIJWTExpiry(claims); ok && (!has || err != nil || jwtExpiry.Before(expiry)) {
		expiry, has, err = jwtExpiry, true, nil
	}
	if c.AccessToken == "" || !has || err != nil {
		return c, nil
	}
	c.Expired = expiry.UTC().Format(time.RFC3339)
	return c, c.Normalize()
}
