package app

import (
	"ccLoad/internal/codexauth"
	"fmt"
	"net/http"
	"strings"
	"testing"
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
