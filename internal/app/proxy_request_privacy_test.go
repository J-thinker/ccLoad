package app

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"ccLoad/internal/model"
)

/**
 * @brief 从实际 HTTP/SSE 上游检查多值、非标准大小写、规则重注入及 URL 凭据，同时验证入站头未变。
 * @param t 测试上下文。
 */
func TestClientIdentityUpstream(t *testing.T) {
	t.Parallel()
	var calls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		body, err := io.ReadAll(r.Body)
		wire := fmt.Sprint(r.Header, r.URL, string(body))
		if err != nil || strings.Contains(wire, "private-marker") || strings.Contains(wire, "203.0.113.") || strings.Contains(wire, "2001:db8") {
			t.Errorf("identity on wire: %s, err=%v", wire, err)
		}
		if r.Header.Get("Authorization") != "Bearer sk-test-0" ||
			r.Header.Get("Session-Id") != "keep-session" || r.Header.Get("X-Client-Request-Id") != "keep-request" ||
			r.URL.Query().Get("api_key") != "provider" || r.URL.Query().Get("beta") != "ok" ||
			!strings.Contains(string(body), `"user":"keep-user"`) {
			t.Errorf("lost protocol data: %s", wire)
		}
		if strings.Contains(string(body), `"stream":true`) {
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = io.WriteString(w, "data: {\"choices\":[{\"index\":0,\"delta\":{\"content\":\"ok\"}}]}\n\ndata: [DONE]\n\n")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"ok"}}]}`)
	}))
	defer upstream.Close()
	rules := &model.CustomRequestRules{Headers: []model.CustomHeaderRule{
		{Name: "X-Real-IP", Action: model.RuleActionOverride, Value: "private-marker"},
		{Name: "Cookie", Action: model.RuleActionAppend, Value: "private-marker"},
	}}
	env := setupProxyTestEnv(t, []testChannel{{name: "private", models: "gpt-test", customRequestRules: rules}}, map[int]string{0: upstream.URL + "/v1/chat/completions?api_key=provider#"})
	env.server.client = upstream.Client()
	for _, stream := range []bool{false, true} {
		req := httptest.NewRequest(http.MethodPost, "/v1/chat/completions?beta=ok&key=private-marker&API_KEY=private-marker&access%5ftoken=private-marker&token=private-marker&bad=%zz", strings.NewReader(fmt.Sprintf(`{"model":"gpt-test","messages":[{"role":"user","content":"hello"}],"user":"keep-user","stream":%t}`, stream)))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer test-api-key")
		req.Header.Set("Session-Id", "keep-session")
		req.Header.Set("X-Client-Request-Id", "keep-request")
		req.Header["x-fOrWaRdEd-For"] = []string{"203.0.113.1", "203.0.113.2"}
		req.Header.Set("X-Forwarded-For", "203.0.113.3")
		req.Header.Set("Forwarded", `for="[2001:db8::1]", for=203.0.113.4`)
		for _, name := range strings.Fields("Via X-Forwarded-Custom X-Forwarded-Email X-Original-URL X-Envoy-External-Address CF-Connecting-IP CF-Connecting-IPv6 CF-IPCountry CF-Ray CloudFront-Viewer-Address True-Client-IP Cookie Cookie2 Origin Referer From X-Auth-Request-Email CF-Access-Jwt-Assertion X-Amzn-Oidc-Data X-Original-Authorization X-Request-ID X-Correlation-Id Traceparent Tracestate Baggage X-B3-SpanId X-Datadog-Trace-ID") {
			req.Header.Set(name, "private-marker")
		}
		w := httptest.NewRecorder()
		env.engine.ServeHTTP(w, req)
		if w.Code != 200 || !strings.Contains(w.Body.String(), "ok") || req.Header.Get("X-Forwarded-For") != "203.0.113.3" || req.Header.Get("Cookie") != "private-marker" {
			t.Fatalf("stream=%t: %d %s inbound=%v", stream, w.Code, w.Body, req.Header)
		}
	}
	if calls.Load() != 2 {
		t.Fatalf("upstream calls=%d", calls.Load())
	}
}

/**
 * @brief 失败换渠道重新选择例外，设置热更新和非法配置拒绝均无需重启。
 * @param t 测试上下文。
 */
func TestClientIdentityChannelRetry(t *testing.T) {
	t.Parallel()
	var calls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := calls.Add(1)
		// 例外渠道 → 受保护的回退渠道 → 全局关闭 → 渠道强制开启。
		wantIP, wantCookie := n == 1 || n == 3, n == 3
		if (r.Header.Get("X-Real-IP") != "") != wantIP || (r.Header.Get("Cookie") != "") != wantCookie || r.URL.Query().Has("access_token") {
			t.Errorf("call %d: %v %s", n, r.Header, r.URL)
		}
		if n == 1 {
			http.Error(w, "try again", 500)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"ok"}}]}`)
	}))
	defer upstream.Close()
	env := setupProxyTestEnvWithSettings(t, []testChannel{{name: "allow", models: "gpt-test"}, {name: "deny", models: "gpt-test"}}, map[int]string{0: upstream.URL, 1: upstream.URL}, map[string]string{identitySettingKey: `{"channels":{"1":["x-REAL-ip"]}}`})
	env.server.client = upstream.Client()
	send := func() {
		t.Helper()
		w := doProxyRequest(t, env.engine, "/v1/chat/completions?access_token=secret", map[string]any{"model": "gpt-test", "messages": []any{map[string]string{"role": "user", "content": "hello"}}}, map[string]string{"X-Real-IP": "203.0.113.1", "Cookie": "id=private"})
		if w.Code != 200 {
			t.Fatalf("%d %s", w.Code, w.Body)
		}
	}
	send()
	for _, setting := range []string{`{"enabled":false}`, `{"enabled":false,"channels":{"2":[],"1":[]}}`} {
		if w := batchUpdateSetting(t, env.server, identitySettingKey, setting); w.Code != 200 {
			t.Fatal(w.Body.String())
		}
		if w := batchUpdateSetting(t, env.server, identitySettingKey, `{"channels":{"2":["X-Forwarded-*"]}}`); w.Code != 400 {
			t.Fatalf("accepted wildcard: %d %s", w.Code, w.Body)
		}
		send()
	}
	if calls.Load() != 4 {
		t.Fatalf("upstream calls=%d", calls.Load())
	}
}

/**
 * @brief OpenAI 转 Anthropic 时重建头与消息都不能重新引入客户端标识。
 * @param t 测试上下文。
 */
func TestClientIdentityAnthropicConversion(t *testing.T) {
	t.Parallel()
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil || r.URL.Path != "/v1/messages" || r.Header.Get("X-Api-Key") != "sk-ant" || strings.Contains(fmt.Sprint(r.Header, string(body)), "private-marker") {
			t.Errorf("unexpected converted request: %s %v %s, err=%v", r.URL, r.Header, body, err)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"id":"msg_1","type":"message","role":"assistant","content":[{"type":"text","text":"reply"}],"model":"claude-3-5-sonnet","stop_reason":"end_turn","usage":{"input_tokens":7,"output_tokens":4}}`)
	}))
	defer upstream.Close()
	env := setupProxyTestEnv(t, []testChannel{{name: "converted", upstreamProtocol: "anthropic", models: "claude-3-5-sonnet", apiKey: "sk-ant"}}, map[int]string{0: upstream.URL})
	env.server.client = upstream.Client()
	w := doProxyRequest(t, env.engine, "/v1/chat/completions", map[string]any{
		"model": "claude-3-5-sonnet", "messages": []map[string]string{{"role": "user", "content": "hi"}},
	}, map[string]string{"X-Forwarded-For": "private-marker", "Cookie": "id=private-marker", "Baggage": "id=private-marker"})
	if w.Code != 200 || !strings.Contains(w.Body.String(), "reply") {
		t.Fatalf("%d %s", w.Code, w.Body)
	}
}
