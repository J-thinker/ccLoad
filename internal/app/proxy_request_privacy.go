package app

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"ccLoad/internal/model"
	"golang.org/x/net/http/httpguts"
)

/**
 * @brief 独立于正文脱敏的出站身份保护配置键。
 */
const identitySettingKey = "client_identity_protection"

/**
 * @brief 发布后只读；显式列出的渠道始终保护，只允许精确匹配的例外。
 */
type identityPolicy struct {
	Enabled  bool               `json:"enabled"`  ///< 未指定时开启。
	Channels map[int64][]string `json:"channels"` ///< 渠道 ID 到小写例外头名；空数组强制保护。
}

/**
 * @brief 校验配置，避免将通配符或渠道 ID 错写成例外。
 * @param raw 系统设置的 JSON 对象。
 * @return 不可变策略，失败时为 nil。
 * @return 非法 JSON、未知字段或无效例外返回错误。
 */
func parseIdentityPolicy(raw string) (*identityPolicy, error) {
	p := &identityPolicy{Enabled: true}
	d := json.NewDecoder(strings.NewReader(raw))
	d.DisallowUnknownFields()
	if !json.Valid([]byte(raw)) || !strings.HasPrefix(strings.TrimSpace(raw), "{") {
		return nil, fmt.Errorf("expected a JSON object")
	}
	if err := d.Decode(p); err != nil {
		return nil, err
	}
	for id, names := range p.Channels {
		if id <= 0 || names == nil {
			return nil, fmt.Errorf("expected positive channel ID and header array: %d", id)
		}
		for i, name := range names {
			name = strings.ToLower(name)
			if !httpguts.ValidHeaderFieldName(name) || strings.Contains(name, "*") || !clientIdentityHeader(name) {
				return nil, fmt.Errorf("invalid identity header exception: %q", name)
			}
			names[i] = name
		}
	}
	return p, nil
}

/**
 * @brief 匹配客户端网络、代理认证、浏览器来源、地域和普通追踪信息，不包含协议会话 ID。
 * @param name 小写头名。
 * @return 非身份头返回 false。
 */
func clientIdentityHeader(name string) bool {
	switch name {
	case "forwarded", "via", "x-real-ip", "x-client-ip", "client-ip", "true-client-ip", "fastly-client-ip", "x-azure-clientip", "x-appengine-user-ip",
		"x-cluster-client-ip", "x-original-forwarded-for", "x-originating-ip", "x-remote-ip", "x-remote-addr", "x-proxyuser-ip", "x-envoy-external-address", "x-envoy-original-dst-host",
		"x-original-host", "x-original-url", "x-original-uri", "x-rewrite-url", "x-original-authorization", "x-client-cert", "x-real-client-ip", "x-proxy-user-ip",
		"cookie", "cookie2", "referer", "http-referer", "origin", "from", "remote-user", "x-remote-user", "x-remote-email", "x-user-email", "x-goog-iap-jwt-assertion",
		"cf-ray", "cf-region", "cf-region-code", "cf-postal-code", "cf-timezone", "cf-visitor", "cf-pseudo-ipv4", "cf-ipcountry", "cf-ipcity", "cf-ipcontinent", "cf-iplatitude", "cf-iplongitude", "cdn-loop",
		"x-request-id", "request-id", "x-correlation-id", "traceparent", "tracestate", "baggage", "b3", "x-amzn-trace-id", "x-cloud-trace-context", "sentry-trace", "uber-trace-id", "x-trace-id", "x-vercel-id":
		return true
	}
	for _, prefix := range []string{"x-forwarded-", "cf-connecting-", "cf-access-", "cloudfront-viewer-", "x-authenticated-", "x-auth-request-", "x-amzn-oidc-", "x-goog-authenticated-user-", "x-b3-", "x-datadog-", "x-vercel-ip-", "x-appengine-city", "x-appengine-country", "x-appengine-region"} {
		if strings.HasPrefix(name, prefix) {
			return true
		}
	}
	return false
}

/**
 * @brief 固定一次渠道尝试的策略；未加载配置的实例也默认保护。
 * @param id 本次目标渠道 ID。
 * @return nil 表示关闭；否则返回判断头名是否应剥离的函数。
 */
func (s *Server) identityFilter(id int64) headerFilter {
	p := s.identityPolicy.Load()
	var allowed []string
	if p != nil {
		var explicit bool
		allowed, explicit = p.Channels[id]
		if !explicit && !p.Enabled {
			return nil
		}
	}
	return func(name string) bool {
		name = strings.ToLower(strings.TrimSpace(name))
		return clientIdentityHeader(name) && !slices.Contains(allowed, name)
	}
}

/**
 * @brief 单次尝试的身份头拦截判定，nil 表示不拦截。
 */
type headerFilter func(string) bool

/**
 * @brief 按实际键删除所有大小写变体，保留 CodeBuddy 从渠道凭据生成的指纹。
 * @param h 本次尝试独占的头表。
 * @param codeBuddy 是否已经由 CodeBuddy 完整重建。
 * @note 原地删除头及其全部值。
 */
func (block headerFilter) strip(h http.Header, codeBuddy bool) {
	if block == nil {
		return
	}
	for name := range h {
		if codeBuddy && (strings.EqualFold(name, "Origin") || strings.EqualFold(name, "Referer") || strings.EqualFold(name, "X-Request-Id")) {
			continue
		}
		if block(name) {
			delete(h, name)
		}
	}
}

/**
 * @brief 在签名、重建或重试重新应用渠道规则前移除被禁止的规则。
 * @param cfg 共享渠道配置。
 * @return 无需裁剪时返回原配置，否则返回本次尝试独占的副本。
 */
func (block headerFilter) filterRules(cfg *model.Config) *model.Config {
	if block == nil {
		return cfg
	}
	blocked := func(rule model.CustomHeaderRule) bool { return block(rule.Name) }
	if !slices.ContainsFunc(cfg.HeaderRules(), blocked) {
		return cfg
	}
	out := cfg.Clone()
	out.CustomRequestRules.Headers = slices.DeleteFunc(out.HeaderRules(), blocked)
	return out
}
