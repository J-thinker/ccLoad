package app

import (
	"bytes"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"ccLoad/internal/codexauth"
	"ccLoad/internal/xaiauth"
)

/**
 * @brief 经 multipart 和异步任务两次导入百条混合样本，检查工作区隔离、轮换、错误脱敏和幂等性。
 * @param t 测试上下文
 */
func TestMixedOAuthImportHundred(t *testing.T) {
	const mobile = "app_LlGpXReQgckcGGUo2JrYvtJK"
	store := newCodexAuthTestStore(t)
	var grants atomic.Int32
	client := &http.Client{Transport: oauthUsageRoundTripper(func(r *http.Request) (*http.Response, error) {
		switch {
		case r.URL.Host == "api.anthropic.com":
			return jsonResponse(r, `{"data":[{"id":"claude-fable-5-2"}],"has_more":false}`)
		case r.URL.String() == xaiauth.CLIBaseURL+"/billing":
			return jsonResponse(r, `{"entitlement_status":"active"}`)
		case r.URL.String() == codexUsageURL:
			return jsonResponse(r, `{}`)
		case r.URL.String() == codexauth.DefaultTokenURL:
			if err := parseTokenRequestForm(r); err != nil {
				return nil, err
			}
			rt := r.Form.Get("refresh_token")
			wantClient := codexauth.DefaultClientID
			if rt == "bare-two" {
				wantClient = mobile
			}
			if r.Form.Get("client_id") != wantClient {
				t.Error("mixed batch selected wrong OAuth client")
			}
			if rt == "bad-secret" {
				return jsonResponseStatus(r, 400, `{"error":"bad-secret"}`)
			}
			grants.Add(1)
			if strings.HasPrefix(rt, "bare-") {
				return jsonResponse(r, fmt.Sprintf(`{"access_token":"fresh","expires_in":3600,"id_token":%q}`, codexTestIDToken(t, rt+"@example.org", rt)))
			}
			return jsonResponse(r, fmt.Sprintf(`{"access_token":"fresh","refresh_token":%q,"expires_in":3600}`, "rotated-"+rt))
		default:
			return nil, fmt.Errorf("unexpected request to %s", r.URL.Host)
		}
	})}
	server := newTestServer(&Server{store: store, client: client, antigravityService: newAntigravityPaidTierTestService(t)})
	run := func() oauthCredentialImportSummary {
		var buf bytes.Buffer
		w := multipart.NewWriter(&buf)
		add := func(name, raw string) {
			part, err := w.CreateFormFile("files", name)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = part.Write([]byte(raw)); err != nil {
				t.Fatal(err)
			}
		}
		for i := range 90 {
			expiry := int64(4102444800)
			if i%2 == 0 {
				expiry = 1
			}
			add(fmt.Sprintf("auth-%02d.json", i), fmt.Sprintf(`{"auth_mode":"chatgpt","tokens":{"access_token":"at-secret-%d","refresh_token":"rt-secret-%d","email":"user%d@example.org","account_id":"workspace-%d","expires_at":%d}}`, i, i, i/2, i, expiry))
		}
		for i, rt := range []string{"bare-one", "bare-two", "bare-one", "bad-secret"} {
			raw := fmt.Sprintf(`{"type":"codex","refresh_token":%q}`, rt)
			if rt == "bare-two" {
				raw = fmt.Sprintf(`{"type":"codex","client_id":%q,"refresh_token":%q}`, mobile, rt)
			}
			add(fmt.Sprintf("line-%d.json", i+1), raw)
		}
		add("missing.json", `{"tokens":{"access_token":"at-secret"}}`)
		add("broken.json", `{"broken":`)
		add("bundle.json", `{"type":"sub2api-data","version":1,"accounts":[
 {"platform":"antigravity","type":"oauth","credentials":{"refresh_token":"google-secret"}},
 {"platform":"openai","type":"oauth","credentials":{"access_token":"at","refresh_token":"rt","account_id":"codex-bundle","expires_at":4102444800}},
 {"platform":"anthropic","type":"oauth","credentials":{"access_token":"at","refresh_token":"rt","account_uuid":"anthropic-bundle","email_address":"claude@example.org","expires_at":4102444800}},
 {"platform":"grok","type":"oauth","credentials":{"access_token":"at","refresh_token":"rt","email":"x@example.org","sub":"x-bundle","expires_at":4102444800}}]}`)
		if err := w.Close(); err != nil {
			t.Fatal(err)
		}
		request := httptest.NewRequest(http.MethodPost, "/admin/oauth/credentials/import/jobs", &buf)
		request.Header.Set("Content-Type", w.FormDataContentType())
		response := importOAuthCredentialsViaJob(t, server, request)
		if response.Code != 200 || strings.Contains(response.Body.String(), "secret") {
			t.Fatal("import failed or leaked token", response.Code)
		}
		return mustParseAPIResponse[oauthCredentialImportSummary](t, response.Body.Bytes()).Data
	}
	first := run()
	if first.Created != 96 || first.Failed != 3 || first.Skipped != 1 || len(first.Results) != 100 || grants.Load() != 47 {
		for _, r := range first.Results {
			if r.Status != "created" {
				t.Log(r.FileName, r.Status, r.Error)
			}
		}
		t.Fatalf("created=%d failed=%d skipped=%d grants=%d", first.Created, first.Failed, first.Skipped, grants.Load())
	}
	before, err := store.ListConfigs(t.Context())
	if err != nil || len(before) != 96 {
		t.Fatal("channel count", err)
	}
	second := run()
	if second.Created != 0 || second.Skipped != 97 || second.Failed != 3 || grants.Load() != 47 {
		t.Fatalf("repeat created=%d skipped=%d failed=%d grants=%d", second.Created, second.Skipped, second.Failed, grants.Load())
	}
	rotated := 0
	for _, cfg := range before {
		after, err := store.GetConfig(t.Context(), cfg.ID)
		if err != nil || cfg.OAuthCredential != after.OAuthCredential || cfg.GroupID != after.GroupID || cfg.Priority != after.Priority || cfg.Name != after.Name {
			t.Fatal("repeat changed channel", cfg.ID, err)
		}
		if strings.Contains(after.OAuthCredential, "rotated-rt-secret-") {
			rotated++
		}
	}
	if rotated != 45 {
		t.Fatal("rotated channels", rotated)
	}
}

/**
 * @brief 缺失工作区标识时明确提示，不猜测两个同邮箱账号是否相同。
 * @param t 测试上下文
 */
func TestCodexImportAmbiguousWorkspace(t *testing.T) {
	ids := codexImportIdentities{"codex-same@example.org": {"team": "old"}}
	var result oauthCredentialImportResult
	if ids.resolve(&codexauth.Credential{Email: "SAME@example.org"}, &result) != "" || result.Status != "skipped" || !strings.Contains(result.Error, "account_id") {
		t.Fatal("ambiguous workspace not reported")
	}
}
