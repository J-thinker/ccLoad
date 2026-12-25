package app

import (
	"fmt"
	"net/http"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"ccLoad/internal/codexauth"
	"ccLoad/internal/storage"
)

/**
 * @brief 文件库重开后按凭据续刷 Mobile，并模拟已写回执、尚未写渠道时重启。
 * @param t 测试上下文
 */
func TestMobileCodexImportRestartAndReceipt(t *testing.T) {
	const mobile = "app_LlGpXReQgckcGGUo2JrYvtJK"
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "mobile.db")
	open := func() storage.Store {
		db, err := storage.CreateSQLiteStore(path)
		if err != nil {
			t.Fatal(err)
		}
		return db
	}
	store := open()
	defer func() { _ = store.Close() }()
	restart := func() {
		if err := store.Close(); err != nil {
			t.Fatal(err)
		}
		store = open()
	}
	var calls atomic.Int32
	id := codexTestIDToken(t, "mobile@example.org", "mobile-team")
	client := &http.Client{Transport: oauthUsageRoundTripper(func(r *http.Request) (*http.Response, error) {
		if r.URL.String() == codexUsageURL {
			return jsonResponse(r, `{}`)
		}
		if err := parseTokenRequestForm(r); err != nil {
			return nil, err
		}
		n := calls.Add(1)
		if r.Form.Get("client_id") != mobile || r.Form.Get("refresh_token") != fmt.Sprintf("grant-%d", n) {
			t.Error("wrong client or grant sequence")
		}
		return jsonResponse(r, fmt.Sprintf(`{"access_token":"access-%d","refresh_token":"grant-%d","id_token":%q,"expires_in":3600}`, n, n+1, id))
	})}
	service := codexauth.NewService(client)
	server := newTestServer(&Server{store: store, client: client, codexService: service})
	file := newOAuthCredentialImportFile("line-1.json", "line-1", fmt.Appendf(nil, `{"type":"codex","client_id":%q,"refresh_token":"grant-1"}`, mobile))
	summary, ok := server.runOAuthCredentialImport(ctx, &oauthCredentialImportBatch{Provider: "auto", Files: []oauthCredentialImportFile{file}, NextPriorityByProvider: map[string]int{}}, nil)
	if !ok || summary.Created != 1 || service.ClientID != codexauth.DefaultClientID {
		t.Fatal("mobile import failed or mutated shared service")
	}
	restart()
	configs, err := store.ListConfigs(ctx)
	if err != nil || len(configs) != 1 {
		t.Fatal("channel missing after restart", err)
	}
	cfg := configs[0]
	c, err := codexauth.ParseCredential([]byte(cfg.OAuthCredential))
	if err != nil || c.ClientID != mobile || c.RefreshToken != "grant-2" {
		t.Fatal("import lost client or rotation", err)
	}
	manager := newCodexCredentialManager(service, store, nil, nil)
	c, err = manager.credential(ctx, cfg, true)
	if err != nil || c.ClientID != mobile || c.RefreshToken != "grant-3" {
		t.Fatal("runtime refresh", err)
	}
	selected := service.ForCredential(c)
	if _, err = selected.Refresh(ctx, c.RefreshToken, store); err != nil {
		t.Fatal(err)
	}
	restart()
	cfg, err = store.GetConfig(ctx, cfg.ID)
	if err != nil {
		t.Fatal(err)
	}
	manager = newCodexCredentialManager(service, store, nil, nil)
	c, err = manager.credential(ctx, cfg, true)
	if err != nil || calls.Load() != 3 || c.ClientID != mobile || c.RefreshToken != "grant-4" {
		t.Fatal("receipt recovery replayed or lost grant", err)
	}
	recovered, err := selected.Refresh(ctx, "grant-1", store)
	if err != nil || recovered.ClientID != mobile || recovered.RefreshToken != "grant-4" || calls.Load() != 3 {
		t.Fatal("receipt chain", err)
	}
	if claimed, err := store.RefreshClaim(ctx, codexauth.RefreshGrantKey(mobile, c.RefreshToken), "pending-test"); err != nil || !claimed {
		t.Fatal("claim", err)
	}
	cfg, err = store.GetConfig(ctx, cfg.ID)
	if err != nil {
		t.Fatal(err)
	}
	if required, err := manager.requiresReauthorization(ctx, cfg); err != nil || !required || service.ClientID != codexauth.DefaultClientID {
		t.Fatal("wrong recovery client", err)
	}
}

/**
 * @brief 旧凭据保持默认客户端，嵌套文件、导出包和缺字段刷新合并保留客户端。
 * @param t 测试上下文
 */
func TestCodexImportClientFormats(t *testing.T) {
	service := codexauth.NewService(nil)
	legacy, err := codexauth.ParseCredential([]byte(`{"access_token":"at","refresh_token":"rt","expired":"2100-01-01T00:00:00Z"}`))
	if err != nil || service.ForCredential(legacy).ClientID != codexauth.DefaultClientID {
		t.Fatal("legacy client", err)
	}
	c, err := parseImportedCodexCredential([]byte(`{"tokens":{"client_id":"mobile","refresh_token":"rt"}}`))
	if err != nil || c.ClientID != "mobile" {
		t.Fatal("nested client", err)
	}
	merged, err := c.MergeRefresh(legacy, time.Now())
	if err != nil || merged.ClientID != "mobile" {
		t.Fatal("merge client", err)
	}
	account := map[string]any{"platform": "openai", "type": "oauth", "credentials": map[string]any{"client_id": "mobile", "account_id": "a", "refresh_token": "rt", "access_token": "at", "expires_at": int64(4102444800)}}
	converted, _, err := convertSub2APICredential(account, time.Time{})
	if err != nil || converted["client_id"] != "mobile" {
		t.Fatal("bundle client", err)
	}
}
