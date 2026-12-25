package app

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"ccLoad/internal/anthropicauth"
	"ccLoad/internal/antigravityauth"
	"ccLoad/internal/codexauth"
	"ccLoad/internal/model"
	"ccLoad/internal/xaiauth"

	"github.com/tidwall/gjson"
)

/**
 * @brief 为每个批量登录用例模拟独立的上游账号及错误正文，包括无 RT 的仅推理授权。
 * @param t 测试上下文
 * @param method 期望授权方式
 * @return 所有上游请求均由本地 transport 接管的服务
 */
func loginImportServer(t *testing.T, method string) *Server {
	t.Helper()
	setup := strings.Contains(method, "setup")
	client := &http.Client{Transport: oauthUsageRoundTripper(func(r *http.Request) (*http.Response, error) {
		secret := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		cookie, _ := r.Cookie("sessionKey")
		if cookie != nil {
			if r.URL.Host != "claude.ai" || len(r.Cookies()) != 1 {
				t.Error("Cookie sent outside the Claude flow")
			}
			secret = cookie.Value
		}
		if sso, _ := r.Cookie("sso"); sso != nil {
			secret = sso.Value
		}
		if strings.Contains(secret, "invalid") {
			return jsonResponseStatus(r, 401, `{"error":"invalid-secret"}`)
		}
		id := func(value string) string {
			if strings.Contains(value, "two") {
				return "two"
			}
			return "one"
		}
		switch r.URL.Path {
		case "/oauth2/device/code":
			return jsonResponse(r, fmt.Sprintf(`{"device_code":"%s","user_code":"CODE","verification_uri_complete":"https://auth.x.ai/activate?user_code=CODE","interval":1,"expires_in":60}`, id(secret)))
		case "/oauth2/device/verify", "/oauth2/device/approve":
			location := "https://auth.x.ai/consent"
			if strings.HasSuffix(r.URL.Path, "approve") {
				location = "https://auth.x.ai/done"
			}
			resp, err := jsonResponseStatus(r, 302, `{}`)
			resp.Header.Set("Location", location)
			return resp, err
		case "/activate", "/consent", "/done", "/":
			return jsonResponse(r, `{}`)
		case "/api/organizations":
			return jsonResponse(r, `[{"uuid":"personal"},{"uuid":"team-id","raven_type":"team"}]`)
		case "/v1/oauth/team-id/authorize":
			var body map[string]string
			if json.NewDecoder(r.Body).Decode(&body) != nil || body["state"] == "" || body["code_challenge"] == "" || body["organization_uuid"] != "team-id" || strings.Contains(body["scope"], "org:create_api_key") || (body["scope"] == "user:inference") != setup {
				t.Error("invalid Claude Cookie authorization fields")
			}
			return jsonResponse(r, fmt.Sprintf(`{"redirect_uri":"%s?code=%s&state=%s"}`, anthropicauth.RedirectURI, id(secret), body["state"]))
		case "/v1/oauth/token":
			var body map[string]string
			if json.NewDecoder(r.Body).Decode(&body) != nil {
				t.Error("invalid token request")
			}
			value := body["refresh_token"] + body["code"]
			if strings.Contains(value, "invalid") {
				return jsonResponseStatus(r, 400, `{"error":"invalid-secret"}`)
			}
			if value == "" || (body["code"] != "" && (body["code_verifier"] == "" || body["state"] == "")) {
				t.Error("missing Claude grant")
			}
			rt := ""
			if !setup {
				rt = `"refresh_token":"rotated-` + id(value) + `",`
			}
			return jsonResponse(r, fmt.Sprintf(`{%s"access_token":"new-%s","expires_in":3600,"account":{"uuid":"account-%s","email_address":"%s@example.org"}}`, rt, id(value), id(value), id(value)))
		case "/v1/models":
			return jsonResponse(r, `{"data":[{"id":"claude-sonnet-4-6"}]}`)
		case "/oauth2/v2/userinfo":
			return jsonResponse(r, fmt.Sprintf(`{"email":"%s@example.org"}`, id(secret)))
		case "/v1internal:loadCodeAssist":
			if method == "google_one" || method == "code_assist" {
				body, _ := io.ReadAll(r.Body)
				if r.UserAgent() != geminiCLIUserAgent || gjson.GetBytes(body, "metadata.pluginType").String() != "GEMINI" {
					t.Error("wrong Google project discovery client")
				}
			}
			return jsonResponse(r, `{"cloudaicompanionProject":"test-project","currentTier":{"id":"free-tier"}}`)
		case "/v1internal:fetchAvailableModels":
			return jsonResponse(r, `{"models":{"gemini-2.5-pro":{}}}`)
		}
		switch r.URL.String() {
		case codexauth.NewService(nil).WhoAmIURL:
			return jsonResponse(r, fmt.Sprintf(`{"email":"%s@example.org","chatgpt_user_id":"u","chatgpt_account_id":"%s","chatgpt_plan_type":"plus","chatgpt_account_is_fedramp":false}`, id(secret), id(secret)))
		case codexUsageURL:
			return jsonResponse(r, `{}`)
		case xaiauth.CLIBaseURL + "/billing":
			return jsonResponse(r, `{"entitlement_status":"active"}`)
		case antigravityauth.DefaultTokenURL, codexauth.DefaultTokenURL, xaiauth.TokenURL:
			if err := parseTokenRequestForm(r); err != nil {
				return nil, err
			}
			value := r.Form.Get("code") + r.Form.Get("refresh_token") + r.Form.Get("device_code")
			if value == "" {
				t.Error("empty grant")
			}
			if strings.Contains(value, "invalid") {
				return jsonResponseStatus(r, 400, `{"error":"invalid-secret"}`)
			}
			if r.Form.Get("code") != "" && method != "antigravity" && r.Form.Get("code_verifier") == "" {
				t.Error("PKCE verifier missing")
			}
			if method == "ai_studio" && r.Form.Get("client_id") != "studio.apps" {
				t.Error("wrong AI Studio client")
			}
			name := id(value)
			jwt := codexTestIDToken(t, name+"@example.org", name)
			if r.URL.String() == xaiauth.TokenURL {
				jwt = xaiTestJWT(name+"@example.org", name)
			}
			return jsonResponse(r, fmt.Sprintf(`{"access_token":"fresh-%s","refresh_token":"rotated-%s","id_token":%q,"expires_in":3600}`, name, name, jwt))
		}
		return nil, fmt.Errorf("unhandled %s %s", r.Method, r.URL.Path)
	})}
	store := newCodexAuthTestStore(t)
	s := newTestServer(&Server{store: store, client: client, antigravityClient: client, codexService: codexauth.NewService(client), anthropicService: anthropicauth.NewService(client), antigravityService: antigravityauth.NewService(client)})
	s.anthropicOAuth = newAnthropicOAuthManager(s.anthropicService, store, anthropicauth.DefaultUpstreamURL, nil)
	s.codexOAuth = newCodexOAuthManager(s.codexService, store, nil)
	s.antigravityOAuth = newAntigravityOAuthManager(s.antigravityService, store, nil)
	return s
}

/**
 * @brief 经真实管理员接口生成独立授权，检查客户端、回调、scope 与管理员隔离。
 * @param t 测试上下文
 * @param s 隔离的测试服务
 * @param provider 提供商
 * @param method 登录方式
 * @return 每个账户一个独立 state
 */
func loginImportLinks(t *testing.T, s *Server, provider, method string) []oauthImportAuthorization {
	t.Helper()
	body := fmt.Sprintf(`{"provider":%q,"method":%q,"count":4}`, provider, method)
	c, w := newTestContext(t, httptest.NewRequest(http.MethodPost, "/admin/oauth/credentials/authorize", strings.NewReader(body)))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Set(webIdentityContextKey, WebIdentity{Role: model.WebRoleAdmin, SessionHash: "owner"})
	s.HandleOAuthImportAuthorization(c)
	if w.Code != 200 || strings.Contains(w.Body.String(), "code_verifier") || strings.Contains(w.Body.String(), "studio-secret") {
		t.Fatalf("bad link response: %d", w.Code)
	}
	links := mustParseAPIResponse[[]oauthImportAuthorization](t, w.Body.Bytes()).Data
	if len(links) != 4 {
		t.Fatal("wrong link count")
	}
	seen := map[string]bool{}
	for _, link := range links {
		u, err := url.Parse(link.URL)
		if err != nil || link.State == "" || seen[link.State] || u.Query().Get("state") != link.State {
			t.Fatal("missing or reused OAuth state")
		}
		seen[link.State] = true
		if provider == "anthropic" && (u.Query().Get("scope") == "user:inference") != (method == "setup-token") {
			t.Fatal("wrong scope")
		}
		if provider == "gemini" && (u.Query().Get("code_challenge") == "" || (u.Query().Get("redirect_uri") == "http://localhost:1455/auth/callback") != (method == "ai_studio")) {
			t.Fatal("wrong Google PKCE link")
		}
	}
	file := oauthCredentialImportFile{Raw: fmt.Appendf(nil, `{"state":%q,"authorization_code":"one"}`, links[0].State)}
	if s.exchangeImportCode(t.Context(), "other", provider, &file) == nil {
		t.Fatal("accepted another administrator's callback")
	}
	return links
}

/**
 * @brief 按登录对话框的 multipart 契约启动异步导入任务。
 * @param t 测试上下文
 * @param s 隔离的测试服务
 * @param provider 指定的凭据类型
 * @param values 保持提交顺序的单账号 JSON
 * @return 已受理的任务
 */
func startLoginImportJob(t *testing.T, s *Server, provider string, values []string) oauthCredentialImportJobStart {
	t.Helper()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	for i, value := range values {
		part, err := writer.CreateFormFile("files", fmt.Sprintf("line-%05d.json", i+1))
		if err != nil {
			t.Fatal(err)
		}
		if _, err = io.WriteString(part, value); err != nil {
			t.Fatal(err)
		}
	}
	for key, value := range map[string]string{"provider": provider, "priority_increment": "10", "source": "login"} {
		if err := writer.WriteField(key, value); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	c, w := newTestContext(t, httptest.NewRequest(http.MethodPost, "/admin/oauth/credentials/import/jobs", &body))
	c.Request.Header.Set("Content-Type", writer.FormDataContentType())
	c.Set(webIdentityContextKey, WebIdentity{Role: model.WebRoleAdmin, SessionHash: "owner"})
	s.HandleStartOAuthCredentialImportJob(c)
	if w.Code != http.StatusAccepted {
		t.Fatalf("job not accepted: %d", w.Code)
	}
	return mustParseAPIResponse[oauthCredentialImportJobStart](t, w.Body.Bytes()).Data
}

/**
 * @brief 浏览器和各类粘贴逐方式运行成功、失败、重复、成功，再重新导入并比对原账号。
 * @param t 测试上下文
 */
func TestOAuthLoginBatches(t *testing.T) {
	t.Setenv("GEMINI_OAUTH_CLIENT_ID", "studio.apps")
	t.Setenv("GEMINI_OAUTH_CLIENT_SECRET", "studio-secret")
	for _, tc := range []struct{ provider, method, format string }{
		{"anthropic", "oauth", ""}, {"anthropic", "setup-token", ""},
		{"anthropic", "cookie", `{"type":"anthropic","session_key":"Cookie: extra=a; sessionKey=%s-secret"}`},
		{"anthropic", "setup-cookie", `{"type":"anthropic","session_key":"%s-secret","setup_token":true}`},
		{"anthropic", "setup-paste", `{"type":"anthropic","access_token":"sk-ant-oat01-%s-secret","setup_token":true}`},
		{"anthropic", "rt", `{"type":"anthropic","refresh_token":"%s-secret"}`},
		{"anthropic", "flat", `{"access_token":"old","refresh_token":"%s-secret"}`},
		{"anthropic", "json", `{"claudeAiOauth":{"accessToken":"%[1]s-secret","refreshToken":"rt-%[1]s-secret","expiresAt":4102444800000}}`},
		{"anthropic", "sub2api-setup", `{"platform":"anthropic","type":"setup-token","credentials":{"access_token":"sk-ant-oat01-%s-secret"}}`},
		{"codex", "oauth", ""}, {"codex", "pat", `{"type":"codex","auth_mode":"personalAccessToken","access_token":"at-%s-secret"}`},
		{"codex", "rt", `{"type":"codex","refresh_token":"%s-secret"}`},
		{"codex", "mobile", `{"type":"codex","client_id":"app_LlGpXReQgckcGGUo2JrYvtJK","refresh_token":"%s-secret"}`},
		{"codex", "json", `{"tokens":{"refresh_token":"%s-secret"}}`},
		{"antigravity", "oauth", ""}, {"antigravity", "rt", `{"type":"antigravity","refresh_token":"%s-secret"}`},
		{"gemini", "google_one", ""}, {"gemini", "code_assist", ""}, {"gemini", "ai_studio", ""}, {"xai", "manual", ""},
		{"xai", "refresh_token", "%s-secret"}, {"xai", "sso", "sso=%s-secret; extra=unused"},
	} {
		t.Run(tc.provider+"/"+tc.method, func(t *testing.T) {
			method := tc.method
			if tc.provider == "antigravity" {
				method = tc.provider
			}
			s := loginImportServer(t, method)
			run := func() oauthCredentialImportSummary {
				var links []oauthImportAuthorization
				if tc.format == "" {
					links = loginImportLinks(t, s, tc.provider, tc.method)
				}
				var values []string
				for i, identity := range []string{"one", "invalid", "one", "two"} {
					var raw string
					if links != nil {
						raw = fmt.Sprintf(`{"state":%q,"authorization_code":"%s-secret"}`, links[i].State, identity)
					} else {
						raw = fmt.Sprintf(tc.format, identity)
					}
					values = append(values, raw)
				}
				var started oauthCredentialImportJobStart
				if tc.provider == "xai" && links == nil {
					var stream string
					started, stream = startXAICredentialImportTestJob(t, s, tc.method, values, 10)
					if strings.Contains(stream, "secret") {
						t.Fatal("secret in xAI stream")
					}
				} else {
					started = startLoginImportJob(t, s, tc.provider, values)
				}
				view, body := waitXAICredentialImportTestJob(t, s, started.JobID)
				if view.Processed != 4 || len(view.Results) != 4 || strings.Contains(body, "secret") {
					t.Fatal("incomplete batch or leaked secret")
				}
				if links != nil {
					replay := oauthCredentialImportFile{Raw: []byte(values[0])}
					if s.exchangeImportCode(t.Context(), "owner", tc.provider, &replay) == nil {
						t.Error("replayed an authorization code")
					}
				}
				return oauthCredentialImportSummary{Created: view.Created, Skipped: view.Skipped, Failed: view.Failed, Results: view.Results}
			}
			first := run()
			for i, want := range []string{"created", "failed", "skipped", "created"} {
				if first.Results[i].Status != want {
					t.Fatalf("item %d: %+v", i, first)
				}
			}
			old, err := s.store.ListConfigs(t.Context())
			if err != nil || len(old) != 2 {
				t.Fatal("missing accounts", err)
			}
			if again := run(); again.Created != 0 || again.Failed != 1 || again.Skipped != 3 {
				t.Fatalf("repeat: %+v", again)
			}
			for _, cfg := range old {
				current, err := s.store.GetConfig(t.Context(), cfg.ID)
				if err != nil || current.OAuthCredential != cfg.OAuthCredential || current.Name != cfg.Name || strings.Contains(cfg.OAuthCredential, "sessionKey") {
					t.Fatal("reimport mutated an account or retained Cookie")
				}
				if strings.Contains(tc.method, "setup") {
					c, err := anthropicauth.ParseCredential([]byte(cfg.OAuthCredential))
					if err != nil || !c.SetupToken || c.RefreshToken != "" {
						t.Fatal("invalid setup-token lifecycle", err)
					}
					if refresh, err := c.NeedsRefresh(time.Now(), time.Minute); refresh || err != nil {
						t.Fatal("setup-token attempted refresh", err)
					}
				}
				if tc.provider == "gemini" {
					if (geminiCloudProject(cfg) != "") != (tc.method != "ai_studio") || len(cfg.ModelEntries) == 0 {
						t.Fatal("wrong Gemini project or missing models")
					}
					if _, err := s.geminiAccessToken(t.Context(), cfg, gjson.Get(cfg.OAuthCredential, "access_token").String()); err != nil {
						t.Fatal(err)
					}
				}
			}
		})
	}
}

/**
 * @brief 通过正式代理检查 Gemini 个人 OAuth 的原生、Cloud Code 封套与流式响应路径。
 * @param t 测试上下文
 */
func TestGeminiOAuthProxy(t *testing.T) {
	for _, method := range []string{"google_one", "code_assist", "ai_studio"} {
		t.Run(method, func(t *testing.T) {
			cloud := method != "ai_studio"
			upstream := newTestHTTPServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				body, _ := io.ReadAll(r.Body)
				if r.Header.Get("Authorization") != "Bearer access" || r.Header.Get("x-goog-api-key") != "" || r.URL.Query().Has("key") {
					t.Error("wrong Gemini authentication")
				}
				reply := vertexGeminiReply
				if cloud {
					if !strings.HasPrefix(r.URL.Path, "/v1internal:") || gjson.GetBytes(body, "project").String() != "test-project" || gjson.GetBytes(body, "model").String() != vertexTestModel || !gjson.GetBytes(body, "request.contents").Exists() {
						t.Errorf("wrong Cloud Code request %s %s", r.URL.Path, body)
					}
					reply = `{"response":` + reply + `}`
				} else if !strings.Contains(r.URL.Path, "/models/") || !gjson.GetBytes(body, "contents").Exists() {
					t.Error("AI Studio must not use a Cloud Code envelope")
				}
				if strings.Contains(r.URL.Path, "streamGenerateContent") {
					w.Header().Set("Content-Type", "text/event-stream")
					reply = "data: " + reply + "\n\n"
				} else {
					w.Header().Set("Content-Type", "application/json")
				}
				_, _ = io.WriteString(w, reply)
			}))
			defer upstream.Close()
			c := &geminiCredential{Type: "gemini", Method: method, Email: "account@example.org", AccessToken: "access", RefreshToken: "rt", Expired: time.Now().Add(time.Hour)}
			if cloud {
				c.ProjectID = "test-project"
			}
			cfg, err := newGeminiChannel(c)
			if err != nil {
				t.Fatal(err)
			}
			env := setupProxyTestEnv(t, []testChannel{{name: "personal", upstreamProtocol: "gemini", models: vertexTestModel, authType: cfg.AuthType, oauthCredential: cfg.OAuthCredential}}, map[int]string{0: upstream.URL})
			for _, action := range []string{"generateContent", "streamGenerateContent?alt=sse"} {
				resp := doProxyRequest(t, env.engine, "/v1beta/models/"+vertexTestModel+":"+action, map[string]any{"contents": []any{map[string]any{"role": "user", "parts": []any{map[string]any{"text": "hi"}}}}}, map[string]string{"x-goog-api-key": "test-api-key"})
				if resp.Code != 200 || !strings.Contains(resp.Body.String(), `"ok"`) || strings.Contains(resp.Body.String(), `"response":`) {
					t.Fatalf("%s returned %d %s", action, resp.Code, resp.Body.String())
				}
			}
		})
	}
}
