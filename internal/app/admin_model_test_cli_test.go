package app

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os/exec"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"ccLoad/internal/model"

	"github.com/gin-gonic/gin"
)

/**
 * @brief 用真实 Skill 鉴权、SQLite、CLI 和模拟上游验证大目录探测与代理质量隔离。
 * @param t 测试上下文；无 Node 22+ 时跳过
 */
func TestModelTestCLI(t *testing.T) {
	if exec.Command("node", "-e", "process.exit(Number(process.versions.node.split('.')[0]) < 22 ? 1 : 0)").Run() != nil {
		t.Skip("requires Node 22+")
	}
	s, store, cleanup := setupAdminTestServer(t)
	defer cleanup()
	ctx := t.Context()
	if err := s.configService.LoadDefaults(ctx); err != nil {
		t.Fatal(err)
	}
	const token = "ccskill_local_model_fixture"
	if err := store.CreateSkillKey(ctx, model.SkillKey{ID: "cli", Name: "fixture"}, model.HashToken(token)); err != nil {
		t.Fatal(err)
	}
	s.authService = &AuthService{store: store}
	const errorBody = `{"error":{"message":"Model bad requires a paid plan","code":"plan_required","echo":"sk-mock-123456789"}}` + "\n"
	var calls atomic.Int32
	upstream := newTestHTTPServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		var body struct {
			Model  string
			Stream bool
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		if body.Stream {
			w.Header().Set("Content-Type", "text/event-stream")
			time.Sleep(10 * time.Millisecond)
			_, _ = w.Write([]byte(`data: {"id":"chatcmpl-test","object":"chat.completion.chunk","model":"gpt-4","choices":[{"index":0,"delta":{"content":"private-output"}}]}

data: {"id":"chatcmpl-test","object":"chat.completion.chunk","model":"gpt-4","choices":[{"index":0,"delta":{},"finish_reason":"stop"}],"usage":{"prompt_tokens":10,"completion_tokens":7,"total_tokens":17}}

data: [DONE]

`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if body.Model == "bad" || body.Model == "m14" {
			w.WriteHeader(400)
			_, _ = w.Write([]byte(errorBody))
			return
		}
		time.Sleep(5 * time.Millisecond)
		_, _ = w.Write([]byte(`{"id":"chatcmpl-test","object":"chat.completion","model":"gpt-4","choices":[{"index":0,"message":{"role":"assistant","content":"private-answer"},"finish_reason":"stop"}],"usage":{"prompt_tokens":5,"completion_tokens":3,"total_tokens":8,"extra":"private-usage"}}`))
	}))
	s.client = upstream.Client()
	r := gin.New()
	s.setupWebRoutes(r)
	server := httptest.NewServer(r)
	defer server.Close()
	for i := 1; i <= 121; i++ {
		cfg := &model.Config{Name: fmt.Sprintf("c%d", i), URLs: model.ChannelURLs{{URL: upstream.URL}}, Enabled: i != 121}
		if i == 120 {
			for j := range 15 {
				cfg.ModelEntries = append(cfg.ModelEntries, model.ModelEntry{Model: fmt.Sprintf("m%d", j)})
			}
			cfg.ModelEntries = append(cfg.ModelEntries, model.ModelEntry{Model: "off", Disabled: true}, model.ModelEntry{Model: "pair", RedirectModel: "good"}, model.ModelEntry{Model: "pair", RedirectModel: "bad"})
		}
		cfg.ModelEntries = append(cfg.ModelEntries, model.ModelEntry{Model: "gpt-4"})
		if _, err := store.CreateConfigWithAPIKeys(ctx, cfg, []*model.APIKey{{APIKey: fmt.Sprintf("private-key%d", i)}}); err != nil {
			t.Fatal(err)
		}
	}
	dir := t.TempDir()
	run := func(want int, args ...string) string {
		t.Helper()
		cmd := exec.CommandContext(ctx, "node", append([]string{"../../skills/ccload-admin/scripts/ccload-admin.js", "channels"}, args...)...)
		cmd.Env = []string{"HOME=" + dir, "CCLOAD_BASE_URL=" + server.URL, "CCLOAD_SKILL_API_KEY=" + token}
		out, err := cmd.CombinedOutput()
		if strings.Contains(string(out), "private-") || strings.Contains(string(out), token) || strings.Contains(string(out), upstream.URL) {
			t.Fatal("unsafe CLI output")
		}
		if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != want || !json.Valid(out) {
			t.Fatalf("%v %s", err, out)
		}
		return string(out)
	}
	if out := run(0, "test-batch", "--channel-id", "120", "--dry-run"); !strings.Contains(out, `"total": 18`) || strings.Contains(out, `"off"`) || calls.Load() != 0 {
		t.Fatal(out)
	}
	if out := run(0, "test-batch", "--model", "gpt-4", "--concurrency", "5"); strings.Count(out, `"output_tokens": 3`) != 120 || calls.Load() != 120 {
		t.Fatalf("calls=%d: %.1200s", calls.Load(), out)
	}
	if out := run(0, "test", "120", "--model", "gpt-4", "--stream"); !strings.Contains(out, `"output_tokens": 7`) || !strings.Contains(out, `"first_byte_duration_ms": `) || strings.Contains(out, `"first_byte_duration_ms": null`) || strings.Contains(out, `"tokens_per_second": null`) {
		t.Fatal(out)
	}
	var single struct {
		Error string `json:"error"`
	}
	out := run(1, "test", "120", "--model", "m14")
	if err := json.Unmarshal([]byte(out), &single); err != nil || single.Error == errorBody || strings.Contains(out, "plan_required") {
		t.Fatal(out)
	}
	var batch struct {
		Failed  int `json:"failed"`
		Results []struct {
			Error       string `json:"error"`
			ActualModel string `json:"actual_model"`
			Status      int    `json:"status_code"`
		} `json:"results"`
	}
	out = run(1, "test-batch", "--ids", "120", "--model", "pair")
	if err := json.Unmarshal([]byte(out), &batch); err != nil || batch.Failed != 1 || len(batch.Results) != 2 {
		t.Fatal(out)
	}
	for _, row := range batch.Results {
		if row.ActualModel == "good" && row.Status == 200 && row.Error == "" {
			continue
		}
		if row.ActualModel != "bad" || row.Status != 400 || row.Error == errorBody || strings.Contains(out, "plan_required") {
			t.Fatal(out)
		}
	}
	for _, status := range []int{200, 503} {
		if err := store.AddLog(ctx, &model.LogEntry{Time: model.JSONTime{Time: time.Now().Add(-time.Minute)}, ChannelID: 120, Model: "gpt-4", LogSource: model.LogSourceProxy, StatusCode: status, Duration: 2, FirstByteTime: 0.5, IsStreaming: true, OutputTokens: 30}); err != nil {
			t.Fatal(err)
		}
	}
	if out := run(0, "quality", "--model", "gpt-4"); !strings.Contains(out, `"success_rate": 0.5`) || !strings.Contains(out, `"total": 2`) || strings.Count(out, `"channel_id"`) != 1 || !strings.Contains(out, `"avg_first_byte_time_seconds": 0.5`) {
		t.Fatal(out)
	}
}
