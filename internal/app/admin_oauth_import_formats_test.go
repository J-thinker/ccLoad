package app

import (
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
