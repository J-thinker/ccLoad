package app

import (
	"time"

	"github.com/tidwall/gjson"
)

/**
 * @brief 提取访问令牌的最早到期时间；不读取 ID Token、订阅或配额窗口。
 * @param raw 已保存凭据或导入的原生凭据
 * @return UTC RFC3339；未知时为空，不把未验证的 JWT 声明用作授权依据
 */
func oauthAccessExpiry(raw string) string {
	if raw == "" {
		return ""
	}
	root := gjson.Parse(raw)
	var expiry time.Time
	for _, obj := range []gjson.Result{root, root.Get("tokens"), root.Get("claudeAiOauth")} {
		if !obj.IsObject() {
			continue
		}
		for _, key := range []string{"expired", "expires_at", "expiresAt", "expiry"} {
			if t, err := parseSub2APITimestamp(obj.Get(key).String()); err == nil && !t.IsZero() && (expiry.IsZero() || t.Before(expiry)) {
				expiry = t
			}
		}
		at := obj.Get("access_token").String()
		if at == "" {
			at = obj.Get("accessToken").String()
		}
		if at == "" {
			at = obj.Get("jwt_token").String()
		}
		if at == "" {
			at = obj.Get("session").String()
		}
		if t, ok := sub2APIJWTExpiry(parseSub2APIJWTPayload(at)); ok && (expiry.IsZero() || t.Before(expiry)) {
			expiry = t
		}
	}
	if expiry.IsZero() || expiry.Year() > 9999 {
		return ""
	}
	return expiry.UTC().Format(time.RFC3339)
}
