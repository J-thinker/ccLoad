package app

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"time"

	"ccLoad/internal/antigravityauth"
	"ccLoad/internal/codexauth"
)

/**
 * @brief 仅在导入边界展开原生 auth.json；缺少可用 AT 或到期时间时留给现有刷新流程补齐。
 * @param raw 单份凭据原文
 * @return 待补全的 OAuth 凭据或已校验的旧格式凭据，失败为 nil
 * @return 无 RT 且 JWT 或有效期不可用，或旧格式校验失败时返回错误
 */
func parseImportedCodexCredential(raw []byte) (*codexauth.Credential, error) {
	var root map[string]any
	if decodeOAuthAggregateJSON(raw, &root) != nil {
		return nil, errors.New("invalid Codex credential JSON")
	}
	tokens := sub2APIObjectAt(root, "tokens")
	fields := []map[string]any{tokens, root}
	at := firstSub2APIMapString(fields, "access_token", "accessToken")
	rt := firstSub2APIMapString(fields, "refresh_token", "refreshToken")
	// 原生 auth.json 和顶层 JWT 共用字段映射；PAT 和可续期的 ccLoad 凭据保留原有校验。
	flatJWT := at != "" && rt == "" && (root["type"] == nil || root["type"] == codexauth.ChannelType) &&
		(root["auth_mode"] == nil || root["auth_mode"] == "chatgpt" || root["auth_mode"] == "")
	if tokens == nil && !flatJWT && !isRefreshTokenImport(root, codexauth.ChannelType) {
		return codexauth.ParseCredential(raw)
	}
	c := &codexauth.Credential{Type: codexauth.ChannelType,
		ClientID:     firstSub2APIMapString(fields, "client_id", "clientId"),
		AccessToken:  at,
		RefreshToken: rt,
		IDToken:      firstSub2APIMapString(fields, "id_token", "idToken"),
		AccountID:    firstSub2APIMapString(fields, "account_id", "accountId"),
		Email:        firstSub2APIMapString(fields, "email"),
	}
	claims := parseSub2APIJWTPayload(c.AccessToken)
	idClaims := parseSub2APIJWTPayload(c.IDToken)
	if c.Email == "" {
		c.Email = firstSub2APIMapString([]map[string]any{idClaims, sub2APIObjectAt(claims, "https://api.openai.com/profile"), claims}, "email")
	}
	accessAuth := sub2APIObjectAt(claims, "https://api.openai.com/auth")
	idAuth := sub2APIObjectAt(idClaims, "https://api.openai.com/auth")
	if rt == "" {
		identity := []map[string]any{tokens, root, idAuth, accessAuth}
		if c.AccountID == "" {
			c.AccountID = firstSub2APIMapString(identity, "chatgpt_account_id", "chatgptAccountId")
		}
		c.PlanType = firstSub2APIMapString(identity, "plan_type", "planType", "chatgpt_plan_type")
		c.ChatGPTUserID = firstSub2APIMapString(identity, "chatgpt_user_id", "user_id")
		if c.ChatGPTUserID == "" {
			c.ChatGPTUserID = firstSub2APIMapString([]map[string]any{idClaims, claims}, "sub")
		}
	} else if c.AccountID == "" {
		c.AccountID = firstSub2APIMapString([]map[string]any{accessAuth, idAuth}, "chatgpt_account_id")
	}
	expiry, has, err := sub2APIFirstTimestamp(root, []string{"tokens", "expires_at"}, []string{"tokens", "expiresAt"}, []string{"tokens", "expired"}, []string{"expires_at"}, []string{"expiresAt"}, []string{"expired"})
	if jwtExpiry, ok := sub2APIJWTExpiry(claims); ok && (!has || err != nil || jwtExpiry.Before(expiry)) {
		expiry, has, err = jwtExpiry, true, nil
	}
	if rt == "" && (claims == nil || !has || err != nil) {
		return nil, errors.New("codex without refresh_token requires a JWT and expiry")
	}
	if c.AccessToken == "" || !has || err != nil {
		return c, nil
	}
	c.Expired = expiry.UTC().Format(time.RFC3339)
	return c, c.Normalize()
}

/**
 * @brief 裸 RT 必须由输入方式指定提供商，不能靠令牌内容猜测。
 * @param fields 导入记录
 * @param provider 当前分支的提供商
 * @return 仅明确指定提供商且不带 AT 的刷新记录返回 true
 */
func isRefreshTokenImport(fields map[string]any, provider string) bool {
	return fields["type"] == provider && fields["auth_mode"] == nil && fields["access_token"] == nil && sub2APIFirstString(fields, []string{"refresh_token"}) != ""
}

/**
 * @brief 将 sub2api 的 Antigravity 记录转为普通凭据或只含 RT 的首次兑换输入。
 * @param account 单个 OAuth 账号
 * @return 导入字段，失败为 nil
 * @return 包内查重指纹，失败为零值
 * @return 缺少 RT 或优先级、到期时间非法时返回错误
 */
func convertAntigravityImport(account map[string]any) (map[string]any, [sha256.Size]byte, error) {
	fields := []map[string]any{sub2APIObjectAt(account, "credentials"), sub2APIObjectAt(account, "extra"), account}
	rt := firstSub2APIMapString(fields, "refresh_token", "refreshToken")
	if rt == "" {
		return nil, [sha256.Size]byte{}, errors.New("missing refresh_token")
	}
	out := map[string]any{"type": antigravityauth.ChannelType, "refresh_token": rt, "project_id": firstSub2APIMapString(fields, "project_id", "projectId"), "email": firstSub2APIMapString(fields, "email", "email_address")}
	if priority, ok, err := sub2APIFirstInteger(account, []string{"priority"}); err != nil {
		return nil, [sha256.Size]byte{}, errors.New("invalid priority")
	} else if ok {
		out["priority"] = priority
	}
	if at := firstSub2APIMapString(fields, "access_token", "accessToken"); at != "" {
		expiry, has, err := sub2APIFirstTimestamp(account, []string{"credentials", "expires_at"}, []string{"credentials", "expiresAt"}, []string{"credentials", "expired"}, []string{"extra", "expires_at"}, []string{"expires_at"}, []string{"expired"})
		if err != nil {
			return nil, [sha256.Size]byte{}, errors.New("invalid token expiry")
		}
		if has {
			out["access_token"] = at
			out["expired"] = expiry.UTC().Format(time.RFC3339)
		}
	}
	return out, sha256.Sum256([]byte("antigravity\x00" + rt)), nil
}

/**
 * @brief 裸 RT 先兑换，再交给原有端点发现与校验；合并时保留未轮换的 RT。
 * @param ctx 导入任务上下文
 * @param service 当前渠道的服务副本
 * @param raw 单条导入 JSON
 * @return 普通凭据，失败为 nil
 * @return 格式无效或上游兑换失败时返回不含令牌的错误
 */
func parseImportedAntigravityCredential(ctx context.Context, service *antigravityauth.Service, raw []byte) (*antigravityauth.Credential, error) {
	var fields map[string]any
	if decodeOAuthAggregateJSON(raw, &fields) != nil || !isRefreshTokenImport(fields, antigravityauth.ChannelType) {
		return antigravityauth.ParseCredential(raw)
	}
	var seed antigravityauth.Credential
	if json.Unmarshal(raw, &seed) != nil {
		return nil, errors.New("invalid Antigravity refresh credential")
	}
	refreshed, err := service.Refresh(ctx, seed.RefreshToken)
	if err != nil {
		return nil, errors.New(importFailureStatus("antigravity refresh failed", err.Error()))
	}
	return seed.MergeRefresh(refreshed)
}
