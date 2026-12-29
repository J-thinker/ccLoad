package app

import (
	"bytes"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"ccLoad/internal/model"

	"github.com/gin-gonic/gin"
)

/**
 * @brief 通过实际路由验证密钥隔离、授权、脱敏及新增写入边界。
 * @param t 测试上下文
 */
func TestSkillKeyPermissions(t *testing.T) {
	s, store, cleanup := setupAdminTestServer(t)
	defer cleanup()
	ctx := t.Context()
	if err := s.configService.LoadDefaults(ctx); err != nil {
		t.Fatal(err)
	}
	s.authService = &AuthService{store: store, validTokens: map[string]model.WebSession{model.HashToken("web"): {Role: model.WebRoleAdmin, ExpiresAt: time.Now().Add(time.Hour)}}}
	r := gin.New()
	s.setupWebRoutes(r)
	const path = "/admin/skill-keys"
	const secret = "sk-very-secret-a1b"
	request := func(key, method, url, body string, status int) string {
		t.Helper()
		typ := "application/json"
		var buf bytes.Buffer
		if strings.HasPrefix(url, "/admin/channels/import") {
			w := multipart.NewWriter(&buf)
			f, err := w.CreateFormFile("file", "channels.csv")
			if err != nil {
				t.Fatal(err)
			}
			_, _ = f.Write([]byte(body))
			if err = w.Close(); err != nil {
				t.Fatal(err)
			}
			typ = w.FormDataContentType()
		} else {
			buf.WriteString(body)
		}
		req := httptest.NewRequest(method, url, &buf)
		req.Header.Set("Content-Type", typ)
		if key == "web" {
			req.Header.Set("Authorization", "Bearer web")
		} else {
			req.Header.Set("X-Admin-API-Key", key)
		}
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if strings.HasPrefix(url, "/admin/channels/import") && w.Code == 200 && req.URL.Query().Get("paste") != "keys" {
			result := mustParseAPIResponse[ChannelImportSummary](t, w.Body.Bytes()).Data
			if result.Revision == "" {
				t.Fatal("missing preview")
			}
			req.PostForm.Set("revision", result.Revision)
			w = httptest.NewRecorder()
			r.ServeHTTP(w, req)
		}
		out := w.Body.String()
		if w.Code != status {
			t.Fatalf("%s %s got %d want %d: %s", method, url, w.Code, status, out)
		}
		if strings.HasPrefix(key, skillKeyPrefix) {
			for _, sensitive := range []string{secret, "sk-appended-secret", "codex-access", "codex-refresh", "api_key_hash", model.HashToken(secret), "untrusted-upstream", key} {
				if strings.Contains(out, sensitive) {
					t.Fatalf("credential or upstream content leaked on %s", url)
				}
			}
		}
		return out
	}
	generate := func(url, name string) (string, string) {
		t.Helper()
		var res struct{ Data struct{ Key, ID string } }
		mustUnmarshalJSON(t, []byte(request("web", "POST", url, `{"name":"`+name+`"}`, 200)), &res)
		if res.Data.Key == "" {
			t.Fatal("missing plaintext")
		}
		return res.Data.Key, res.Data.ID
	}
	first, id := generate(path, "one")
	second, _ := generate(path, "two")
	admin, _ := generate("/admin/api-key", "admin")
	for _, route := range []string{
		"GET /admin/settings",
		"GET /admin/channels/export",
		"GET /admin/channels/1/editor",
		"PUT /admin/channels/1",
		"DELETE /admin/channels/1",
		"DELETE /admin/channels/1/keys/0",
		"POST /admin/channels/batch-group",
		"POST /admin/channels/batch-priority",
		"POST /admin/channels/batch-advanced",
		"POST /admin/channels/batch-delete",
		"POST /admin/channels/1/models",
		"POST /admin/channels/1/key-enable",
		"POST /admin/channels/1/key-disable",
		"POST /admin/channels/1/test-url",
		"POST /admin/channels/1/chat",
		"POST /admin/channels/1/oauth-usage",
		"POST /admin/oauth/credentials/import/jobs",
		"PUT /admin/channel-groups/1",
		"DELETE /admin/channel-groups/1",
		"GET /admin/api-key",
		"POST /admin/api-key",
		"DELETE /admin/api-key",
		"GET " + path,
		"POST " + path,
		"DELETE " + path + "/" + id,
		"GET /dashboard/session",
	} {
		method, url, _ := strings.Cut(route, " ")
		request(first, method, url, "{}", 403)
	}
	for _, route := range []string{
		"GET /admin/totp",
		"POST /admin/totp/setup",
		"POST /admin/totp",
		"DELETE /admin/totp",
		"GET /admin/sessions",
		"DELETE /admin/sessions",
		"DELETE /admin/sessions/other",
	} {
		method, url, _ := strings.Cut(route, " ")
		request(first, method, url, "", 403)
		request(admin, method, url, "", 401)
	}
	request(admin, "GET", path, "", 401)
	request(admin, "POST", path, "{}", 401)
	request(admin, "DELETE", path+"/"+id, "", 401)
	request(admin, "GET", "/admin/settings", "", 200)
	upstream := newTestHTTPServer(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"chatcmpl-test","object":"chat.completion","model":"gpt-4","choices":[{"index":0,"message":{"role":"assistant","content":"untrusted-upstream sk-very-secret-a1b"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1,"total_tokens":2}}`))
	}))
	defer upstream.Close()
	s.client = upstream.Client()
	request(first, "POST", "/admin/channel-groups", `{"name":"team"}`, 200)
	request(first, "GET", "/admin/channel-groups", "", 200)
	body := fmt.Sprintf(`{"name":"original","urls":[{"url":%q}],"api_key":%q,"models":[{"model":"gpt-4"}],"priority":999999}`, upstream.URL, secret)
	request(first, "POST", "/admin/channels", body, 201)
	cfg, err := store.GetConfig(ctx, 1)
	if err != nil || !cfg.Enabled || cfg.Priority != 0 {
		t.Fatalf("default enabled or priority: %v %v", cfg, err)
	}
	batch := fmt.Sprintf(`{"api_keys":[%q,"sk-appended-secret"," sk-appended-secret "]}`, secret)
	for i, key := range []string{first, admin} {
		out := request(key, "POST", "/admin/channels/1/keys", batch, 200)
		if !strings.Contains(out, fmt.Sprintf(`"added":%d`, 1-i)) || !strings.Contains(out, fmt.Sprintf(`"duplicates":%d`, 2+i)) {
			t.Fatal(out)
		}
	}
	const additions = "/admin/channel-additions?created_from=0&created_to=4102444800&kind="
	request("ccskill_invalid", "GET", additions+"channels", "", 401)
	for _, identity := range []string{first, admin} {
		out := request(identity, "GET", additions+"keys&all=true", "", 200)
		if !strings.Contains(out, `"total":2`) || !strings.Contains(out, "sk-***a1b") || strings.Contains(out, secret) || strings.Contains(out, "sk-appended-secret") {
			t.Fatal("unsafe or incomplete additions")
		}
		if !strings.Contains(request(identity, "GET", additions+"keys&channel_id=999", "", 404), "channel_not_found") {
			t.Fatal("missing channel error code")
		}
	}
	if out := request(first, "GET", "/admin/channels/1/keys", "", 200); !strings.Contains(out, "sk-***a1b") {
		t.Fatal(out)
	}
	if out := request(first, "GET", "/admin/channels?view=test-targets&model=gpt-4", "", 200); !strings.Contains(out, `"test_models"`) || strings.Contains(out, upstream.URL) || strings.Contains(out, `"pricing"`) {
		t.Fatal("invalid test catalog projection")
	}
	for _, extra := range []string{"", `,"key_index":1`} {
		out := request(first, "POST", "/admin/channels/1/test", `{"model":"gpt-4","client_protocol":"openai"`+extra+`}`, 200)
		if !strings.Contains(out, `"tested_key_index"`) || !strings.Contains(out, `"output_tokens":1`) || strings.Contains(out, `"success":false`) {
			t.Fatal(out)
		}
	}
	request(first, "POST", "/admin/channels/1/test", `{"model":"gpt-4","api_key":"override"}`, 403)
	for _, enabled := range []string{"false", "true"} {
		request(first, "POST", "/admin/channels/batch-enabled", `{"channel_ids":[1],"enabled":`+enabled+`}`, 200)
	}
	request(first, "POST", "/admin/channels/batch-clear-cooldowns", `{"channel_ids":[1]}`, 200)
	if err := store.CreateAPIKeysBatch(ctx, []*model.APIKey{
		{ChannelID: 1, KeyIndex: 2, APIKey: "auto-disabled", Disabled: true, CredentialStrikes: 3},
		{ChannelID: 1, KeyIndex: 3, APIKey: "manual-disabled", Disabled: true},
	}); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`"restored":1`, `"restored":0`} {
		if out := request(first, "POST", "/admin/channels/1/keys-restore-auto", "{}", 200); !strings.Contains(out, want) {
			t.Fatal(out)
		}
	}
	restored, err := store.GetAPIKeys(ctx, 1)
	if err != nil || len(restored) != 4 || restored[2].Disabled || !restored[3].Disabled {
		t.Fatal("restore must only enable automatically disabled keys")
	}
	csv := `name,api_key,urls,models,priority
original,sk-overwrite,"[{""url"":""https://bad.example""}]",gpt-4,1000
added,sk-new-secret,"[{""url"":""https://new.example""}]",gpt-4,1000
`
	out := request(first, "POST", "/admin/channels/import", csv, 200)
	if !strings.Contains(out, `"created":1`) || !strings.Contains(out, "duplicateName") {
		t.Fatal(out)
	}
	if out := request(first, "GET", additions+"keys&channel_id=2", "", 200); !strings.Contains(out, `"total":1`) || strings.Contains(out, "sk-new-secret") {
		t.Fatal("CSV insert missing or unmasked")
	}
	added, err := store.GetConfig(ctx, 2)
	if err != nil || added.Priority != 0 || !added.Enabled {
		t.Fatalf("import defaults: %v %v", added, err)
	}
	original, err := store.GetConfig(ctx, 1)
	if err != nil || original.URLs[0].URL != upstream.URL || original.Priority != 0 {
		t.Fatal("duplicate import changed original channel")
	}
	keys, err := store.GetAPIKeys(ctx, 1)
	if err != nil || len(keys) != 4 || keys[0].APIKey != secret || keys[1].APIKey != "sk-appended-secret" {
		t.Fatal("append or import replaced keys")
	}
	if _, err := store.CreateConfig(ctx, &model.Config{Name: "oauth", AuthType: model.AuthTypeCodexOAuth, OAuthCredential: `{"type":"codex","access_token":"codex-access","refresh_token":"codex-refresh","expired":"2030-01-01T00:00:00Z"}`, URLs: model.ChannelURLs{{URL: "https://example.org"}}, Enabled: true}); err != nil {
		t.Fatal(err)
	}
	if err := store.AddLog(ctx, &model.LogEntry{Time: model.JSONTime{Time: time.Now()}, ChannelID: 1, Model: "gpt-4", StatusCode: 401, Message: secret, APIKeyHash: model.HashToken(secret)}); err != nil {
		t.Fatal(err)
	}
	for _, identity := range []string{first, admin} {
		out := request(identity, "GET", additions+"channels", "", 200)
		if !strings.Contains(out, `"total":3`) || !strings.Contains(out, "codex_oauth") || strings.Contains(out, "codex-access") || strings.Contains(out, "codex-refresh") {
			t.Fatal("invalid channel projection")
		}
		if !strings.Contains(request(identity, "GET", additions+"keys&channel_id=3", "", 200), `"items":[]`) {
			t.Fatal("unexpected OAuth key")
		}
	}
	for _, url := range []string{"/admin/channels", "/admin/channels?limit=10&models=preview", "/admin/channels/1", "/admin/channels/3", "/admin/channels/3/keys", "/dashboard/stats", "/dashboard/stats?view=health", "/dashboard/logs?log_source=all"} {
		request(first, "GET", url, "", 200)
	}
	if !strings.Contains(request(admin, "GET", "/admin/channels/1/keys", "", 200), secret) {
		t.Fatal("admin response changed")
	}
	request(admin, "GET", "/admin/channels/export", "", 200)
	request(first, "POST", "/admin/channels/import?paste=keys", strings.NewReplacer("added,", "pasted,", "sk-new-secret", "sk-pasted-secret").Replace(csv), 200)
	pasted, err := store.GetConfig(ctx, 4)
	if err != nil || !pasted.Enabled || pasted.Priority != 0 {
		t.Fatal("pasted keys bypassed defaults")
	}

	list := request("web", "GET", path, "", 200)
	if strings.Contains(list, first) || strings.Contains(list, model.HashToken(first)) || !strings.Contains(list, "***") || !strings.Contains(list, `"last_used_at":0`) {
		t.Fatal("invalid skill metadata")
	}
	var result struct{ Data []model.SkillKey }
	mustUnmarshalJSON(t, []byte(list), &result)
	if len(result.Data) != 2 {
		t.Fatal(list)
	}
	for _, k := range result.Data {
		if k.GeneratedAt == 0 || k.Name == "one" && k.LastUsedAt == 0 {
			t.Fatal(list)
		}
	}
	request("web", "DELETE", path+"/"+id, "", 200)
	request(first, "GET", "/admin/channels", "", 401)
	request(second, "GET", "/admin/channels", "", 200)
	request(admin, "GET", "/admin/settings", "", 200)
}
