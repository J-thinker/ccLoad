package app

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"ccLoad/internal/antigravityauth"
	"ccLoad/internal/codexauth"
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
	if _, err = parseImportedCodexCredential([]byte(`{"tokens":{"access_token":"at-pat"}}`)); err == nil || !strings.Contains(err.Error(), "refresh_token") {
		t.Fatal(err)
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
