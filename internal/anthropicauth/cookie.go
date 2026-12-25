package anthropicauth

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
)

/**
 * @brief sub2api 7c874ac 的浏览器外授权权限；内部 API 不允许 org:create_api_key。
 */
const (
	ScopeInference = "user:inference"                                                                          ///< setup-token 链接和 Cookie 共用
	cookieScope    = "user:profile user:inference user:sessions:claude_code user:mcp_servers user:file_upload" ///< 普通 Cookie
	claudeOrigin   = "https://claude.ai"                                                                       ///< 会话 Cookie 仅发送到此来源
)

/**
 * @brief 从 sessionKey 或 Cookie 请求头中只取当前会话，不转发其他 Cookie。
 * @param raw 单条输入
 * @return 会话值；缺失或非法时为空
 */
func SessionKey(raw string) string {
	raw = strings.TrimSpace(raw)
	if header, value, ok := strings.Cut(raw, ":"); ok && strings.EqualFold(header, "Cookie") {
		raw = strings.TrimSpace(value)
	}
	if strings.ContainsAny(raw, "=;") {
		cookies, err := http.ParseCookie(raw)
		if err != nil {
			return ""
		}
		raw = ""
		for _, c := range cookies {
			if c.Name == "sessionKey" {
				raw = c.Value
				break
			}
		}
	}
	if strings.ContainsAny(raw, " \t{}[]") || (&http.Cookie{Name: "sessionKey", Value: raw}).Valid() != nil {
		return ""
	}
	return raw
}

/**
 * @brief 使用管理员提供的 Claude 会话完成一次授权，组织选择与 sub2api 一致（team 优先）。
 * @param ctx 本项导入上下文，取消时停止整个交换
 * @param raw 单条 sessionKey 或 Cookie
 * @param setup 是否只申请推理权限
 * @return 可持久化的凭证，不包含 Cookie；失败为 nil
 * @return Cookie 无效、找不到组织、回调不匹配或令牌交换失败时返回不含上游正文的错误
 * @note 仅使用服务副本；不同账号的 PKCE、Cookie 和状态隔离。
 */
func (s Service) AuthorizeCookie(ctx context.Context, raw string, setup bool) (*Credential, error) {
	key := SessionKey(raw)
	if key == "" {
		return nil, errors.New("invalid Claude sessionKey")
	}
	ctx, cancel := context.WithTimeout(ctx, defaultTokenTimeout)
	defer cancel()
	client := *s.Client
	client.Jar = nil
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	s.Client = &client
	var orgs []struct {
		UUID      string `json:"uuid"`       ///< 所属组织
		RavenType string `json:"raven_type"` ///< team 优先
	}
	if err := s.cookieRequest(ctx, key, "/api/organizations", nil, &orgs); err != nil {
		return nil, err
	}
	org := ""
	for _, o := range orgs {
		if o.UUID == "" {
			continue
		}
		if org == "" || o.RavenType == "team" {
			org = o.UUID
		}
		if o.RavenType == "team" {
			break
		}
	}
	if org == "" {
		return nil, errors.New("no Claude organization available")
	}
	state, err := GenerateState()
	if err != nil {
		return nil, err
	}
	pkce, err := GeneratePKCE()
	if err != nil {
		return nil, err
	}
	s.Scope = cookieScope
	if setup {
		s.Scope = ScopeInference
	}
	payload := map[string]string{"response_type": "code", "client_id": s.ClientID, "organization_uuid": org,
		"redirect_uri": s.RedirectURI, "scope": s.Scope, "state": state, "code_challenge": pkce.Challenge, "code_challenge_method": "S256"}
	var result struct {
		Redirect string `json:"redirect_uri"`
	}
	if err := s.cookieRequest(ctx, key, "/v1/oauth/"+url.PathEscape(org)+"/authorize", payload, &result); err != nil {
		return nil, err
	}
	redirect, err := url.Parse(result.Redirect)
	if err != nil || redirect.Query().Get("code") == "" || redirect.Query().Get("state") != state {
		return nil, errors.New("invalid Claude authorization callback")
	}
	credential, err := s.ExchangeCode(ctx, redirect.Query().Get("code"), state, pkce)
	if err != nil {
		return nil, errors.New("anthropic cookie token exchange failed")
	}
	if credential.OrgUUID == "" {
		credential.OrgUUID = org
	}
	return credential, nil
}

/**
 * @brief 向固定来源发送组织查询或授权请求，禁止将响应正文和会话信息带回导入结果。
 * @param ctx 单账号授权上下文
 * @param key 已校验的会话值
 * @param path 站内 API 路径
 * @param body 授权字段；nil 表示查询组织
 * @param result 响应目标指针
 * @return 请求失败、非成功状态、响应非法时返回脱敏错误
 */
func (s Service) cookieRequest(ctx context.Context, key, path string, body map[string]string, result any) error {
	method := http.MethodGet
	var data io.Reader
	if body != nil {
		method = http.MethodPost
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		data = bytes.NewReader(b)
	}
	r, err := http.NewRequestWithContext(ctx, method, claudeOrigin+path, data)
	if err != nil {
		return errors.New("invalid Claude authorization request")
	}
	r.AddCookie(&http.Cookie{Name: "sessionKey", Value: key})
	r.Header.Set("Accept", "application/json")
	if body != nil {
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Origin", claudeOrigin)
		r.Header.Set("Referer", claudeOrigin+"/new")
		r.Header.Set("Cache-Control", "no-cache")
		r.Header.Set("Accept-Language", "en-US,en;q=0.9")
	}
	resp, err := s.Client.Do(r)
	if err != nil {
		return errors.New("anthropic cookie authorization request failed")
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode/100 != 2 {
		return fmt.Errorf("anthropic cookie authorization returned HTTP %d", resp.StatusCode)
	}
	if json.NewDecoder(io.LimitReader(resp.Body, maxTokenResponseSize)).Decode(result) != nil {
		return errors.New("invalid Claude Cookie authorization response")
	}
	return nil
}
