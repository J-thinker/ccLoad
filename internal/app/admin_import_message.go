package app

import (
	"regexp"
	"strings"

	"github.com/tidwall/gjson"
)

/**
 * @brief 屏蔽诊断、文件名或渠道名中夹带的授权值；HTTP 状态之后的上游正文不进入任务历史。
 */
var (
	importSecretPattern = regexp.MustCompile(`(?i)\b(?:bearer\s+|(?:[\w-]*token|session_?key|api_?key|authorization_code|password|client_secret|sso)["']?\s*[:=]\s*["']?)[^\s"',;}&]+|\b(?:sk-|at-|rt-)[a-zA-Z0-9_.-]+|\b[\w-]+\.[\w-]{10,}\.[\w-]+|https?://[^/\s@]+@`)
	importHTTPStatus    = regexp.MustCompile(`\bHTTP [1-5]\d\d\b`)
)

/**
 * @brief 在发布进度前清除原文中实际提交的敏感字段，包括无固定前缀的令牌。
 * @param result 即将写入任务记录的单项结果
 * @param raw 本条输入，不保留引用
 * @note 就地修改公开字符串，不改动用于落库的渠道名。
 */
func sanitizeImportResult(result *oauthCredentialImportResult, raw []byte) {
	if loc := importHTTPStatus.FindStringIndex(result.Error); loc != nil {
		result.Error = result.Error[:loc[1]]
	}
	var visit func(gjson.Result, gjson.Result) bool
	visit = func(key, value gjson.Result) bool {
		if value.IsObject() || value.IsArray() {
			value.ForEach(visit)
			return true
		}
		name := strings.ToLower(strings.ReplaceAll(key.String(), "_", ""))
		if value.Type == gjson.String && (strings.HasSuffix(name, "token") || strings.HasSuffix(name, "key") || name == "authorizationcode" || name == "password" || name == "clientsecret" || name == "proxyurl" || name == "cookie" || name == "sso" || name == "session" || name == "pat" || name == "secret") {
			secret := strings.TrimSpace(value.String())
			if secret != "" {
				for _, field := range []*string{&result.Error, &result.ChannelName, &result.FileName} {
					if !strings.Contains(*field, secret) {
						continue
					}
					if len(secret) < 4 {
						// 短值只按完整单词匹配，避免把 at、rt 等片段从诊断词中抹掉。
						*field = regexp.MustCompile(`\b`+regexp.QuoteMeta(secret)+`\b`).ReplaceAllString(*field, "[redacted]")
					} else {
						*field = strings.ReplaceAll(*field, secret, "[redacted]")
					}
				}
			}
		}
		return true
	}
	gjson.ParseBytes(raw).ForEach(visit)
	status := importHTTPStatus.FindString(result.Error)
	result.Error = importSecretPattern.ReplaceAllString(strings.TrimSuffix(result.Error, status), "[redacted]") + status
	result.ChannelName = importSecretPattern.ReplaceAllString(result.ChannelName, "[redacted]")
	result.FileName = importSecretPattern.ReplaceAllString(result.FileName, "[redacted]")
}

/**
 * @brief 保留上游 HTTP 状态，不返回响应正文。
 * @param stage 失败步骤
 * @param reason 原始错误
 * @return 带可选状态码的提示
 */
func importFailureStatus(stage, reason string) string {
	if status := importHTTPStatus.FindString(reason); status != "" {
		return stage + ": " + status
	}
	return stage
}
