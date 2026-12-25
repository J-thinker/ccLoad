package app

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"ccLoad/internal/antigravityauth"
	"ccLoad/internal/codexauth"
	"ccLoad/internal/model"
)

/**
 * @brief 原生文件不继承 chatgpt 模式，也不将最后刷新时间当有效期。
 * @param t 测试上下文
 */
func TestNativeCodexImport(t *testing.T) {
	raw := []byte(`{"auth_mode":"chatgpt","tokens":{"access_token":"at","refresh_token":"rt","id_token":"id","account_id":"workspace","expires_at":1893456000000}}`)
	if provider, err := detectOAuthCredentialProvider(raw); err != nil || provider != "codex" {
		t.Fatal(provider, err)
	}
	c, err := parseImportedCodexCredential(raw)
	if err != nil || c.AuthMode != "" || c.AccountID != "workspace" || c.Expired != "2030-01-01T00:00:00Z" || c.IDToken != "id" {
		t.Fatal("native mapping", err)
	}
	c, err = parseImportedCodexCredential([]byte(`{"last_refresh":"2030-01-01T00:00:00Z","tokens":{"access_token":"at","refresh_token":"rt"}}`))
	if err != nil || c.Expired != "" {
		t.Fatal("unknown expiry", err)
	}
	jwt := codexTestIDToken(t, "explicit@example.org", "explicit")
	c, err = parseImportedCodexCredential(fmt.Appendf(nil, `{"tokens":{"access_token":%q,"expires_at":1893456000}}`, jwt))
	if err != nil || c.Expired != "2030-01-01T00:00:00Z" || c.RefreshToken != "" {
		t.Fatal("JWT missing exp should use explicit expiry", err)
	}
	if _, err = parseImportedCodexCredential([]byte(`{"tokens":{"access_token":"at-pat"}}`)); err == nil || !strings.Contains(err.Error(), "refresh_token") {
		t.Fatal(err)
	}
}

/**
 * @brief 批量导入只有 JWT 的原生和扁平凭据；临近过期仍可用，到期或被拒后不兑换空 grant。
 * @param t 测试上下文
 */
func TestCodexJWTOnlyImport(t *testing.T) {
	store := newCodexAuthTestStore(t)
	expiry := time.Now().UTC().Truncate(time.Second).Add(3 * time.Minute)
	jwt := func(account string, exp time.Time) string {
		payload := fmt.Appendf(nil, `{"email":"%s@example.org","exp":%d,"https://api.openai.com/auth":{"chatgpt_account_id":%q,"chatgpt_user_id":"user","chatgpt_plan_type":"plus"}}`, account, exp.Unix(), account)
		return "x." + base64.RawURLEncoding.EncodeToString(payload) + ".y"
	}
	client := &http.Client{Transport: oauthUsageRoundTripper(func(r *http.Request) (*http.Response, error) {
		if r.Method != http.MethodGet {
			t.Error("unexpected token exchange")
		}
		if r.Header.Get("Authorization") == "Bearer "+jwt("rejected", expiry) {
			return jsonResponseStatus(r, http.StatusUnauthorized, `{}`)
		}
		return jsonResponse(r, `{}`)
	})}
	server := newTestServer(&Server{store: store, client: client})
	batch := &oauthCredentialImportBatch{Provider: "auto", NextPriorityByProvider: map[string]int{}}
	for i, raw := range []string{
		fmt.Sprintf(`{"auth_mode":"chatgpt","tokens":{"access_token":%q}}`, jwt("one", expiry)),
		fmt.Sprintf(`{"access_token":%q}`, jwt("two", expiry)),
		fmt.Sprintf(`{"access_token":%q}`, jwt("two", expiry)),
		fmt.Sprintf(`{"tokens":{"access_token":%q}}`, jwt("one", expiry)+"2"),
		fmt.Sprintf(`{"tokens":{"access_token":%q}}`, jwt("one", expiry)),
		fmt.Sprintf(`{"tokens":{"access_token":%q}}`, jwt("old", expiry.Add(-190*time.Second))),
		fmt.Sprintf(`{"tokens":{"access_token":%q}}`, codexTestIDToken(t, "unknown@example.org", "unknown")),
		fmt.Sprintf(`{"tokens":{"access_token":%q}}`, jwt("rejected", expiry)),
	} {
		name := fmt.Sprintf("jwt-%d.json", i)
		batch.Files = append(batch.Files, newOAuthCredentialImportFile(name, name, []byte(raw)))
	}
	summary, ok := server.runOAuthCredentialImport(t.Context(), batch, nil)
	if !ok || summary.Created != 3 || summary.Failed != 3 || summary.Skipped != 2 {
		t.Fatalf("unexpected JWT import: %+v", summary)
	}
	if summary.Results[0].ExpiresAt != expiry.Format(time.RFC3339) || !strings.Contains(summary.Results[5].Error, expiry.Add(-190*time.Second).Format(time.RFC3339)) || !strings.Contains(summary.Results[5].Error, "expired") {
		t.Fatalf("missing expiry details: %+v", summary.Results)
	}
	configs, err := store.ListConfigs(t.Context())
	if err != nil || len(configs) != 3 {
		t.Fatal(len(configs), err)
	}
	manager := newCodexCredentialManager(codexauth.NewService(client), store, nil, nil)
	for _, cfg := range configs {
		manager.now = func() time.Time { return expiry.Add(-time.Second) }
		c, err := manager.credential(t.Context(), cfg, false)
		if err != nil || c.RefreshToken != "" || c.IsPersonalAccessToken() || c.Expired != expiry.Format(time.RFC3339) ||
			c.Email != c.AccountID+"@example.org" || c.ChatGPTUserID != "user" || c.PlanType != "plus" || !strings.HasPrefix(c.AccessToken, jwt(c.AccountID, expiry)) {
			t.Fatal("JWT metadata or access token not preserved", err)
		}
		if _, err := manager.credentialAfterUnauthorized(t.Context(), cfg, c.AccessToken); !oauthRefreshTokenRejected(err) {
			t.Fatal("rejected JWT was not terminal", err)
		}
		manager.now = func() time.Time { return expiry }
		got, err := manager.credential(t.Context(), cfg, false)
		if got != nil || !oauthRefreshTokenRejected(err) {
			t.Fatal("expired JWT was not terminal", err)
		}
		if _, disabled := server.applyTerminalOAuthRejection(t.Context(), cfg, "Codex", err); !disabled {
			t.Fatal("expired JWT channel was not disabled")
		}
		if required, err := manager.requiresReauthorization(t.Context(), cfg); err != nil || !required {
			t.Fatal("expired JWT should require reauthorization", err)
		}
	}
}

/**
 * @brief 使用真实回执和导入工作队列验证逐行兑换、坏行隔离及错误脱敏。
 * @param t 测试上下文
 */
func TestCodexRefreshTokenImport(t *testing.T) {
	store := newCodexAuthTestStore(t)
	id := codexTestIDToken(t, "one@example.org", "one")
	client := &http.Client{Transport: oauthUsageRoundTripper(func(r *http.Request) (*http.Response, error) {
		if r.Method == http.MethodGet {
			return jsonResponse(r, `{}`)
		}
		if err := parseTokenRequestForm(r); err != nil {
			return nil, err
		}
		if r.Form.Get("client_id") != codexauth.DefaultClientID {
			t.Error("unexpected client")
		}
		if r.Form.Get("refresh_token") == "bad-secret" {
			return jsonResponseStatus(r, 400, `{"error":"bad-secret"}`)
		}
		return jsonResponse(r, fmt.Sprintf(`{"access_token":"at","expires_in":3600,"id_token":%q}`, id))
	})}
	server := newTestServer(&Server{store: store, client: client})
	batch := &oauthCredentialImportBatch{Provider: "auto", NextPriorityByProvider: map[string]int{}}
	for i, rt := range []string{"bad-secret", "ok-secret"} {
		name := fmt.Sprintf("line-%d.json", i+1)
		batch.Files = append(batch.Files, newOAuthCredentialImportFile(name, name, fmt.Appendf(nil, `{"type":"codex","refresh_token":%q}`, rt)))
	}
	summary, ok := server.runOAuthCredentialImport(t.Context(), batch, nil)
	if !ok || summary.Created != 1 || summary.Failed != 1 || summary.Results[0].Status != "failed" || strings.Contains(fmt.Sprint(summary), "secret") {
		t.Fatal("unexpected import outcomes or leaked credentials")
	}
	configs, err := store.ListConfigs(t.Context())
	if err != nil || len(configs) != 1 {
		t.Fatal(err)
	}
	c, err := codexauth.ParseCredential([]byte(configs[0].OAuthCredential))
	if err != nil || c.RefreshToken != "ok-secret" || c.AccountID != "one" {
		t.Fatal("missing persisted identity or RT", err)
	}
}

/**
 * @brief 同一包内完整凭据不兑换，仅 RT 记录在 Google 不轮换时仍可续刷。
 * @param t 测试上下文
 */
func TestAntigravityRefreshTokenImport(t *testing.T) {
	raw := []byte(`{"type":"sub2api-data","version":1,"accounts":[{"platform":"antigravity","type":"oauth","credentials":{"refresh_token":"first","project_id":"p1"}},{"platform":"antigravity","type":"oauth","credentials":{"refresh_token":"second","access_token":"second-at","expires_at":1893456000000,"project_id":"p2"}},{"platform":"antigravity","type":"apikey","credentials":{"refresh_token":"wrong"}}]}`)
	files, err := expandOAuthCredentialContainers([]oauthCredentialImportFile{newOAuthCredentialImportFile("bundle.json", "bundle", raw)}, "auto")
	if err != nil || len(files) != 3 || files[2].Err == nil {
		t.Fatal("bundle expansion", err)
	}
	calls := 0
	service := antigravityauth.NewService(&http.Client{Transport: oauthUsageRoundTripper(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.ParseForm() != nil || r.Form.Get("refresh_token") != "first" {
			t.Error("unexpected grant")
		}
		return jsonResponse(r, `{"access_token":"new-at","expires_in":3600}`)
	})})
	c, err := parseImportedAntigravityCredential(t.Context(), service, files[0].Raw)
	if err != nil || c.RefreshToken != "first" || c.AccessToken != "new-at" || c.ProjectID != "p1" {
		t.Fatal("RT exchange", err)
	}
	c, err = parseImportedAntigravityCredential(t.Context(), service, files[1].Raw)
	if err != nil || calls != 1 || c.ProjectID != "p2" || c.Expired != "2030-01-01T00:00:00Z" {
		t.Fatal("complete credential", err)
	}
}

/**
 * @brief 列表只投影访问令牌到期时间，导入错误保留步骤和 HTTP 状态但不暴露凭据。
 * @param t 测试上下文
 */
func TestImportExpiryAndRedaction(t *testing.T) {
	for _, raw := range []string{`{"expires_at":1893456000}`, `{"expires_at":1893456000000}`, `{"expired":"2030-01-01T08:00:00+08:00"}`, `{"access_token":"x.eyJleHAiOjE4OTM0NTYwMDB9.y","expired":"2031-01-01T00:00:00Z"}`} {
		if got := (channelOAuthMetadata{}).channelView(&model.Config{AuthType: model.AuthTypeCodexOAuth, OAuthCredential: raw}).OAuthExpiresAt; got != "2030-01-01T00:00:00Z" {
			t.Errorf("expiry = %q", got)
		}
	}
	result := oauthCredentialImportResult{Error: "invalid opaque-secret: HTTP 401 body", FileName: "sk-file-secret.json", ChannelName: "Bearer another-secret"}
	sanitizeImportResult(&result, []byte(`{"tokens":{"refresh_token":"opaque-secret"}}`))
	if strings.Contains(fmt.Sprint(result), "secret") || result.Error != "invalid [redacted]: HTTP 401" {
		t.Fatal("unsafe or incomplete diagnostic")
	}
}

/**
 * @brief 从登录任务 API 验证临期、刚过期、损坏、重复记录的定位、诊断和脱敏。
 * @param t 测试上下文
 */
func TestLoginJobJWTDiagnostics(t *testing.T) {
	server := loginImportServer(t, "json")
	now := time.Now().UTC().Truncate(time.Second)
	record := func(exp time.Time) string {
		claims := fmt.Appendf(nil, `{"exp":%d,"email":"batch@example.org"}`, exp.Unix())
		return fmt.Sprintf(`{"tokens":{"access_token":"x.%s.private-signature"}}`, base64.RawURLEncoding.EncodeToString(claims))
	}
	good := record(now.Add(3 * time.Minute))
	expired := now.Add(-time.Second)
	started := startLoginImportJob(t, server, "codex", []string{record(expired), `{bad`, good, good})
	view, body := waitXAICredentialImportTestJob(t, server, started.JobID)
	if len(view.Results) != 4 || view.Failed != 2 || view.Created != 1 || view.Skipped != 1 || strings.Contains(body, "private-signature") {
		t.Fatal("unexpected job summary or exposed token")
	}
	rows := view.Results
	if !strings.Contains(rows[0].Error, expired.Format(time.RFC3339)) || !strings.Contains(rows[1].Error, "decode credential") || rows[2].ExpiresAt != now.Add(3*time.Minute).Format(time.RFC3339) || !strings.Contains(rows[3].Error, "duplicate") {
		t.Fatalf("job diagnostics: %+v", rows)
	}
	for i, row := range rows {
		if row.FileName != fmt.Sprintf("line-%05d.json", i+1) {
			t.Fatal("lost input position")
		}
	}
}
