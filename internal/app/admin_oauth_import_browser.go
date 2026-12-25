package app

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"ccLoad/internal/antigravityauth"
	"ccLoad/internal/codexauth"
	"ccLoad/internal/xaiauth"

	"github.com/gin-gonic/gin"
)

/**
 * @brief 浏览器批量授权的一条独立 PKCE 会话；前端只接收链接和 state，不持有 verifier。
 */
type oauthImportAuthorization struct {
	URL      string                                     `json:"url"`   ///< 在独立账号的浏览器中打开
	State    string                                     `json:"state"` ///< 与回调一一对应
	owner    string                                     ///< 发起授权的管理员会话
	provider string                                     ///< 只允许原提供商消费此授权
	proxyURL string                                     ///< 绑定生成链接时选择的代理
	expires  time.Time                                  ///< 未消费链接的截止时间
	exchange func(context.Context, string) (any, error) ///< 所选提供商已有的交换步骤，不执行重新授权更新
}

/**
 * @brief 为批量回调逐条准备链接；不抢占已有的本机回调监听器。
 * @param c 管理端登录请求
 * @note 仅在全部链接准备成功后登记会话；与导入任务一起清理过期会话。
 */
func (s *Server) HandleOAuthImportAuthorization(c *gin.Context) {
	owner, ok := xaiAdminSessionHash(c)
	if !ok {
		RespondErrorMsg(c, http.StatusUnauthorized, "administrator session is unavailable")
		return
	}
	var r struct {
		oauthLoginStartRequest
		Provider  string `json:"provider"`   ///< 登录提供商
		Method    string `json:"method"`     ///< 授权类型
		ProjectID string `json:"project_id"` ///< Code Assist 可选项目
		Count     int    `json:"count"`      ///< 每账号一个独立链接
	}
	if err := BindAndValidate(c, &r); err != nil || r.Count < 1 || r.Count > maxOAuthCredentialImportEntries {
		RespondErrorMsg(c, 400, "invalid OAuth batch size or proxy")
		return
	}
	options, err := s.oauthLoginOptions(r.oauthLoginStartRequest, r.Provider == "antigravity")
	if err != nil {
		RespondErrorMsg(c, 400, "invalid login proxy")
		return
	}
	options.hint = r.Method
	links := make([]oauthImportAuthorization, r.Count)
	for i := range links {
		link, err := s.prepareImportAuthorization(r.Provider, strings.TrimSpace(r.ProjectID), options)
		if err != nil {
			RespondError(c, http.StatusBadRequest, err)
			return
		}
		link.owner, link.provider, link.proxyURL = owner, r.Provider, options.proxyURL
		link.expires = time.Now().Add(30 * time.Minute)
		links[i] = link
	}
	jobs := s.ensureOAuthCredentialImportJobs()
	jobs.mu.Lock()
	jobs.evictExpiredLocked(time.Now())
	if jobs.closing || len(jobs.authorizations)+len(links) > maxOAuthCredentialImportEntries {
		jobs.mu.Unlock()
		RespondErrorMsg(c, http.StatusTooManyRequests, "too many pending OAuth links")
		return
	}
	for _, link := range links {
		jobs.authorizations[link.State] = link
	}
	jobs.mu.Unlock()
	c.Header("Cache-Control", "no-store")
	RespondJSON(c, http.StatusOK, links)
}

/**
 * @brief 复用单账号登录的 PKCE 和令牌交换，批量不调用覆盖旧渠道的 commit。
 * @param provider 所选提供商
 * @param projectID Code Assist 项目，可空
 * @param options 生成链接时的授权方式及代理
 * @return 单账号链接和授权码兑换函数，失败为零值
 * @return 授权方式不支持或链接生成失败时返回错误
 */
func (s *Server) prepareImportAuthorization(provider, projectID string, options oauthLoginOptions) (oauthImportAuthorization, error) {
	var manager *codexOAuthManager
	var redirect string
	switch provider {
	case "gemini":
		return geminiAuthorization(options.clientOr(s.client), options.hint, projectID)
	case "xai":
		if options.hint != "manual" {
			return oauthImportAuthorization{}, errors.New("unsupported xAI authorization method")
		}
		service := xaiauth.NewService(options.clientOr(s.client))
		link, err := service.NewAuthorization()
		if err != nil {
			return oauthImportAuthorization{}, err
		}
		return oauthImportAuthorization{URL: link.URL, State: link.State, exchange: func(ctx context.Context, code string) (any, error) {
			return service.ExchangeCode(ctx, code, link.CodeVerifier)
		}}, nil
	case "codex":
		manager, redirect = s.codexOAuth, codexauth.DefaultRedirectURI
	case "antigravity":
		manager, redirect = s.antigravityOAuth, antigravityauth.DefaultRedirectURI
	case "anthropic":
		manager = s.anthropicOAuth
	}
	validMethod := options.hint == "oauth" || provider == "anthropic" && options.hint == "setup-token"
	if manager == nil || !validMethod {
		return oauthImportAuthorization{}, errors.New("unsupported OAuth authorization method")
	}
	state, link, exchange, _, err := manager.prepare(redirect, options)
	return oauthImportAuthorization{URL: link, State: state, exchange: exchange}, err
}

/**
 * @brief 按管理员、提供商和 state 原子取走一次授权；错误不包含授权码和上游返回值。
 * @param ctx 导入任务上下文
 * @param owner 当前管理员会话
 * @param provider 本批提供商
 * @param file 单个回调；成功时用交换结果替换临时数据并绑定登录代理
 * @return 授权过期、回调不匹配或兑换失败时的安全提示
 */
func (s *Server) exchangeImportCode(ctx context.Context, owner, provider string, file *oauthCredentialImportFile) error {
	var input struct {
		State string `json:"state"`              ///< 由回调携带，裸码按授权链接顺序绑定
		Code  string `json:"authorization_code"` ///< 单次授权码
	}
	if json.Unmarshal(file.Raw, &input) != nil || input.State == "" || input.Code == "" || strings.ContainsAny(input.Code, " \t\r\n") {
		return errors.New("invalid OAuth callback")
	}
	jobs := s.ensureOAuthCredentialImportJobs()
	jobs.mu.Lock()
	link, ok := jobs.authorizations[input.State]
	if !ok || owner == "" || link.owner != owner || link.provider != provider || !time.Now().Before(link.expires) {
		jobs.mu.Unlock()
		return errors.New("invalid, expired or already used OAuth state")
	}
	delete(jobs.authorizations, input.State)
	jobs.mu.Unlock()
	credential, err := link.exchange(ctx, input.Code)
	if errors.Is(err, errGeminiProject) {
		return errGeminiProject
	}
	if err != nil {
		return errors.New(importFailureStatus("authorization code exchange failed", err.Error()))
	}
	data, err := json.Marshal(credential)
	if err != nil {
		return errors.New("invalid OAuth token response")
	}
	file.Raw, file.ProxyURL = data, link.proxyURL
	return nil
}

/**
 * @brief 登录结果不回传解析器、存储层或上游提供的自由文本，仅保留固定的操作提示。
 * @param reason 单条导入内部错误
 * @return 可安全写入任务和进度流的错误说明
 */
func oauthLoginFailure(reason string) string {
	if status := importHTTPStatus.FindString(reason); status != "" && strings.HasSuffix(reason, ": "+status) {
		return oauthLoginFailure(strings.TrimSuffix(reason, ": "+status)) + ": " + status
	}
	switch reason {
	case "invalid credential format: missing token or authorization code", "invalid OAuth token response", "invalid Gemini credential", "Gemini requires an authorization code",
		"invalid Codex credential JSON", "codex credential is missing access_token", "codex personal access token must start with at-", "codex credential without refresh_token requires an access token JWT", "codex credential is missing expired",
		"invalid Anthropic credential", "invalid Anthropic token response", "invalid Antigravity refresh credential", errGeminiProject.Error(), "invalid OAuth callback", "invalid, expired or already used OAuth state", "authorization code exchange failed", "invalid login proxy",
		"invalid Claude sessionKey", "no Claude organization available", "invalid Claude authorization callback", "anthropic setup-token expired; authorize again",
		"could not refresh Anthropic credentials; check the grant or authorize again", "could not validate the Anthropic token or load models", "invalid Anthropic credential or token expiry",
		"codex without refresh_token requires a JWT and expiry", "codex access token expired; authorize again", "Codex personal access token validation failed", "antigravity refresh failed":
		return reason
	default:
		for _, stage := range []string{"Codex access token rejected", "Codex personal access token validation failed", "Codex refresh failed", "Codex refresh response was invalid", "validate Codex access token", "refreshed Codex access token validation failed", "refreshed Codex access token was not accepted"} {
			if strings.Contains(reason, stage) {
				return importFailureStatus(stage, reason)
			}
		}
		if strings.HasPrefix(reason, "create ") {
			return "could not save the imported channel"
		}
		return importFailureStatus("credential validation failed; check the format and authorization", reason)
	}
}
