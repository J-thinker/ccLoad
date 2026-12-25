package app

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"ccLoad/internal/antigravityauth"
	"ccLoad/internal/model"
	cliproxyregistry "ccLoad/internal/protocol/cliproxy/registry"

	"github.com/tidwall/gjson"
)

/**
 * @brief sub2api 7c874ac pkg/geminicli 的公共安装应用及两种推理端点；AI Studio 不可使用 CLI 客户端。
 */
const (
	geminiCLIClientID  = "681255809395-oo8ft2oprdrnp9e3aqf6av3hmdib135j.apps.googleusercontent.com" ///< Google One 与 Code Assist 共用
	geminiCLISecret    = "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"                                      ///< Gemini CLI 公共安装应用参数
	geminiCloudURL     = "https://cloudcode-pa.googleapis.com"                                      ///< 项目发现和 Cloud Code 推理
	geminiStudioURL    = "https://generativelanguage.googleapis.com"                                ///< AI Studio 原生 Gemini 协议
	geminiCLIUserAgent = "GeminiCLI/0.1.5 (Windows; AMD64)"                                         ///< 与上游 CLI 请求一致
)

/**
 * @brief Gemini 私有凭据；只保存授权类型，不将 AI Studio 客户端密钥复制进数据库或导出文件。
 */
type geminiCredential struct {
	Type         string    `json:"type"`                 ///< gemini
	Method       string    `json:"oauth_type"`           ///< 授权时选定的 OAuth 客户端类型
	Email        string    `json:"email"`                ///< Google 返回的账号身份
	ProjectID    string    `json:"project_id,omitempty"` ///< AI Studio 不使用项目封套
	AccessToken  string    `json:"access_token"`         ///< 推理 bearer
	RefreshToken string    `json:"refresh_token"`        ///< 续期授权
	Expired      time.Time `json:"expired"`              ///< 令牌绝对到期时间
}

/**
 * @brief 按授权类型配置独立的 Google 服务，不使用 Antigravity 客户端和全局推理地址。
 * @param client 渠道或登录会话对应的 HTTP 客户端
 * @param method Google OAuth 类型
 * @return 用于链接、交换和刷新的服务，失败为 nil
 * @return 模式无效或 AI Studio 缺少自定义客户端时返回错误
 */
func geminiService(client *http.Client, method string) (*antigravityauth.Service, error) {
	s := antigravityauth.NewService(client)
	s.DailyAPIBaseURL = geminiCloudURL
	s.GeminiCLIUserAgent = geminiCLIUserAgent
	switch method {
	case "google_one", "code_assist":
		s.ClientID, s.ClientSecret = geminiCLIClientID, geminiCLISecret
		s.RedirectURI = "https://codeassist.google.com/authcode"
	case "ai_studio":
		s.ClientID, s.ClientSecret = strings.TrimSpace(os.Getenv("GEMINI_OAUTH_CLIENT_ID")), strings.TrimSpace(os.Getenv("GEMINI_OAUTH_CLIENT_SECRET"))
		if s.ClientID == "" || s.ClientID == geminiCLIClientID || s.ClientSecret == "" {
			return nil, errors.New("AI Studio requires GEMINI_OAUTH_CLIENT_ID and GEMINI_OAUTH_CLIENT_SECRET")
		}
		s.RedirectURI = "http://localhost:1455/auth/callback"
	default:
		return nil, errors.New("invalid Gemini OAuth method")
	}
	return s, nil
}

/**
 * @brief 创建独立的 Google PKCE 链接，只申请相应 API 和账号识别所需权限。
 * @param client 当前登录会话的客户端
 * @param method 明确选择的 Gemini 授权类型
 * @param project 可选 Code Assist 项目；其他模式不接受覆盖
 * @return 待回填的授权链接与服务端交换函数，失败为零值
 * @return 客户端配置、项目参数或链接生成失败时返回错误
 */
func geminiAuthorization(client *http.Client, method, project string) (oauthImportAuthorization, error) {
	s, err := geminiService(client, method)
	if err != nil {
		return oauthImportAuthorization{}, err
	}
	if project != "" && (method != "code_assist" || strings.ContainsAny(project, " /\t\n\r")) {
		return oauthImportAuthorization{}, errors.New("invalid Code Assist project ID")
	}
	state, err := antigravityauth.GenerateState()
	if err != nil {
		return oauthImportAuthorization{}, err
	}
	verifier, err := antigravityauth.GenerateState()
	if err != nil {
		return oauthImportAuthorization{}, err
	}
	link, err := s.AuthorizationLink(state, verifier)
	if err != nil {
		return oauthImportAuthorization{}, err
	}
	u, err := url.Parse(link)
	if err != nil {
		return oauthImportAuthorization{}, errors.New("invalid Google OAuth link")
	}
	q := u.Query()
	scope := "https://www.googleapis.com/auth/cloud-platform https://www.googleapis.com/auth/userinfo.email "
	if method == "ai_studio" {
		scope += "https://www.googleapis.com/auth/generative-language.retriever"
	} else {
		scope += "https://www.googleapis.com/auth/userinfo.profile"
	}
	q.Set("scope", scope)
	q.Set("include_granted_scopes", "true")
	if project != "" {
		q.Set("project_id", project)
	}
	u.RawQuery = q.Encode()
	return oauthImportAuthorization{URL: u.String(), State: state, exchange: func(ctx context.Context, code string) (any, error) {
		token, err := s.ExchangeGrant(ctx, code, verifier)
		if err != nil {
			return nil, err
		}
		email, err := s.FetchUserInfo(ctx, token.AccessToken)
		if err != nil {
			return nil, err
		}
		id := project
		if method != "ai_studio" && id == "" {
			id, err = s.FetchProjectID(ctx, token.AccessToken)
			if err != nil || id == "" {
				return nil, errGeminiProject
			}
		}
		expiry, err := token.Expiry()
		if err != nil {
			return nil, err
		}
		return &geminiCredential{Type: "gemini", Method: method, Email: email, ProjectID: id, AccessToken: token.AccessToken, RefreshToken: token.RefreshToken, Expired: expiry}, nil
	}}, nil
}

/**
 * @brief Google 未分配项目时允许管理员改用 Code Assist 并显式填写项目。
 */
var errGeminiProject = errors.New("could not discover a Gemini project; specify a Code Assist project ID")

/**
 * @brief 同一邮箱可独立授权不同的 Gemini 服务。
 * @return 导入与查重共用的名称
 */
func (c *geminiCredential) channelName() string {
	return "Gemini-" + c.Method + "-" + c.Email
}

/**
 * @brief 仅从已交换的 Google 凭证构造本地转换渠道，AI Studio 和 Cloud Code 分开路由。
 * @param c Google 授权结果
 * @return 待提交渠道；凭据编码失败为 nil
 * @return 私有数据编码失败时返回错误
 */
func newGeminiChannel(c *geminiCredential) (*model.Config, error) {
	raw, err := json.Marshal(c)
	if err != nil {
		return nil, err
	}
	base := geminiCloudURL
	if c.Method == "ai_studio" {
		base = geminiStudioURL
	}
	return &model.Config{Name: c.channelName(), AuthType: model.AuthTypeGeminiOAuth, OAuthCredential: string(raw),
		URLs: model.ChannelURLs{{URL: base, Protocols: []string{"gemini"}}}, ModelEntries: oauthModelEntries(cliproxyregistry.CatalogModelIDs("gemini")),
		ProtocolTransformMode: model.ProtocolTransformModeLocal, Enabled: true, CostMultiplier: 1}, nil
}

/**
 * @brief 加载个人令牌；提前五分钟刷新，401 只刷新仍是被拒版本的令牌。
 * @param ctx 当前请求上下文，取消后停止等待
 * @param cfg 当前渠道快照
 * @param rejected 上游拒绝的访问令牌，首次尝试为空
 * @return 可用访问令牌；失败为空
 * @return 凭证无效、Google 刷新失败或持久化失败时返回安全错误
 * @note 同渠道并发刷新合并，CAS 失败时读取新授权而不覆盖它。
 */
func (s *Server) geminiAccessToken(ctx context.Context, cfg *model.Config, rejected string) (string, error) {
	var c geminiCredential
	if json.Unmarshal([]byte(cfg.OAuthCredential), &c) != nil || c.Type != "gemini" || c.RefreshToken == "" || c.AccessToken == "" || (c.Method != "ai_studio" && c.ProjectID == "") {
		return "", errors.New("invalid Gemini credential")
	}
	if c.Expired.After(time.Now().Add(5*time.Minute)) && c.AccessToken != rejected {
		return c.AccessToken, nil
	}
	result := s.geminiRefreshes.DoChan(oauthCredentialRefreshSingleflightKey(cfg.ID, c.AccessToken, true), func() (any, error) {
		tracked, done, err := s.oauthCredentialRefreshes.begin()
		if err != nil {
			return nil, err
		}
		defer done()
		refreshCtx, cancel := context.WithTimeout(tracked, 30*time.Second)
		defer cancel()
		for attempt := range 2 {
			current, err := s.store.GetConfig(refreshCtx, cfg.ID)
			if err != nil {
				return nil, err
			}
			var latest geminiCredential
			if !current.UsesGeminiOAuth() || json.Unmarshal([]byte(current.OAuthCredential), &latest) != nil {
				return nil, errors.New("stored Gemini credential changed")
			}
			if latest.AccessToken != c.AccessToken && latest.AccessToken != "" && latest.Expired.After(time.Now()) {
				return latest.AccessToken, nil
			}
			if attempt != 0 || latest.RefreshToken != c.RefreshToken {
				break
			}
			service, err := geminiService(s.getClientForChannel(current), latest.Method)
			if err != nil {
				return nil, err
			}
			fresh, err := service.Refresh(refreshCtx, latest.RefreshToken)
			if err != nil {
				return nil, errors.New("could not refresh the Gemini OAuth credential")
			}
			latest.AccessToken = fresh.AccessToken
			if fresh.RefreshToken != "" {
				latest.RefreshToken = fresh.RefreshToken
			}
			latest.Expired, err = fresh.Expiry()
			if err != nil {
				return nil, err
			}
			payload, err := json.Marshal(latest)
			if err != nil {
				return nil, err
			}
			ok, err := s.store.CompareAndSwapOAuthCredential(refreshCtx, cfg.ID, model.AuthTypeGeminiOAuth, current.OAuthCredential, string(payload))
			if err != nil {
				return nil, err
			}
			if ok {
				s.InvalidateChannelListCache()
				return latest.AccessToken, nil
			}
		}
		return nil, errors.New("stored Gemini credential changed during refresh")
	})
	select {
	case <-ctx.Done():
		return "", ctx.Err()
	case r := <-result:
		if r.Err != nil {
			return "", r.Err
		}
		return r.Val.(string), nil
	}
}

/**
 * @brief 返回 Cloud Code 封套的项目 ID；AI Studio 和非 Gemini OAuth 渠道不使用封套。
 * @param cfg 当前渠道
 * @return 项目 ID，原生 Gemini 为空
 */
func geminiCloudProject(cfg *model.Config) string {
	if !cfg.UsesGeminiOAuth() {
		return ""
	}
	return gjson.Get(cfg.OAuthCredential, "project_id").String()
}

/**
 * @brief 使用 sub2api 的最小 Cloud Code 请求封套，响应复用已有 Cloud Code 解包。
 * @param project 已发现或显式指定的项目
 * @param name 目标 Gemini 模型
 * @param body 完成协议转换的 Gemini 请求
 * @return 已封装的请求，失败为 nil
 * @return 非法请求体时返回错误
 */
func wrapGeminiCloudRequest(project, name string, body []byte) ([]byte, error) {
	if name == "" || !json.Valid(body) {
		return nil, errors.New("invalid Gemini Cloud Code request")
	}
	return json.Marshal(map[string]any{"model": name, "project": project, "request": json.RawMessage(body)})
}

/**
 * @brief 使用 Google bearer 而非下游 API Key；仅项目模式发送 Gemini CLI 身份。
 * @param req 已构建的请求，原地修改认证头
 * @param cfg 当前 Gemini 渠道
 * @param token 个人账号短期令牌
 */
func injectGeminiOAuthHeaders(req *http.Request, cfg *model.Config, token string) {
	injectVertexAuthHeaders(req, token)
	if geminiCloudProject(cfg) != "" {
		req.Header.Set("User-Agent", geminiCLIUserAgent)
	}
}
