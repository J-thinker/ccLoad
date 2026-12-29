package app

import (
	"fmt"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"ccLoad/internal/model"

	"github.com/gin-gonic/gin"
)

/**
 * @brief 真实 CLI、Skill 鉴权和 SQLite 联测：同址优先级、批内和跨渠道判重、缺模型与重跑。
 * @param t 测试上下文，无 Node 22+ 时跳过跨语言测试
 */
func TestChannelAddCLI(t *testing.T) {
	if exec.Command("node", "-e", "process.exit(Number(process.versions.node.split('.')[0]) < 22 ? 1 : 0)").Run() != nil {
		t.Skip("requires Node 22+")
	}
	s, store, cleanup := setupAdminTestServer(t)
	defer cleanup()
	ctx := t.Context()
	if err := s.configService.LoadDefaults(ctx); err != nil {
		t.Fatal(err)
	}
	const token = "ccskill_local_fixture"
	if err := store.CreateSkillKey(ctx, model.SkillKey{ID: "cli", Name: "fixture"}, model.HashToken(token)); err != nil {
		t.Fatal(err)
	}
	s.authService = &AuthService{store: store}
	r := gin.New()
	s.setupWebRoutes(r)
	server := httptest.NewServer(r)
	defer server.Close()
	for i := 1; i <= 120; i++ {
		base, priority := fmt.Sprintf("https://backup%d.test", i), 0
		keys := []string{"private-shared"}
		switch i {
		case 1:
			base, priority = "https://star.test", 30
			keys = append(keys, "private-disabled")
		case 8:
			base, priority = "https://blue.test", 40
			keys = []string{"private-blue"}
		case 120:
			base, priority = "https://star.test", 50
			keys = append(keys, "private-star")
		default:
			keys = []string{fmt.Sprintf("private-backup%d", i)}
		}
		cfg := &model.Config{Name: fmt.Sprintf("c%d", i), URLs: model.ChannelURLs{{URL: base}}, Priority: priority, Enabled: true, ModelEntries: []model.ModelEntry{{Model: "m"}}}
		var rows []*model.APIKey
		for j, k := range keys {
			rows = append(rows, &model.APIKey{APIKey: k, KeyIndex: j, Disabled: k == "private-disabled"})
		}
		if _, err := store.CreateConfigWithAPIKeys(ctx, cfg, rows); err != nil {
			t.Fatal(err)
		}
	}
	dir := t.TempDir()
	file := filepath.Join(dir, "channels.txt")
	run := func(want int, args ...string) string {
		t.Helper()
		cmd := exec.CommandContext(ctx, "node", append([]string{"../../skills/ccload-admin/scripts/ccload-admin.js", "channels"}, args...)...)
		cmd.Env = []string{"HOME=" + dir, "CCLOAD_BASE_URL=" + server.URL, "CCLOAD_SKILL_API_KEY=" + token}
		out, err := cmd.CombinedOutput()
		if strings.Contains(string(out), "private-") || strings.Contains(string(out), token) {
			t.Fatal("credential in output")
		}
		if cmd.ProcessState == nil || cmd.ProcessState.ExitCode() != want {
			t.Fatalf("%v %s", err, out)
		}
		return string(out)
	}
	if err := os.WriteFile(file, []byte("private-shared\nprivate-disabled\n"), 0600); err != nil {
		t.Fatal(err)
	}
	out := run(0, "match", "--url", "https://STAR.test:443/v1/", "--file", file)
	if !strings.Contains(out, `"target_id": 120`) || strings.Count(out, `"key_indexes"`) != 2 {
		t.Fatal(out)
	}
	const input = `https://star.test
private-new
https://blue.test/v1
private-blue
private-fresh
https://light.test
private-a
模型：m1，m2
https://fog.test
private-x
private-y
private-x
https://sea.test
private-c
private-d
models: m1
https://light.test/
private-a
private-b
`
	if err := os.WriteFile(file, []byte(input), 0600); err != nil {
		t.Fatal(err)
	}
	for i, want := range []string{`"would_add": 6`, `"added": 6`, `"added": 0`} {
		args := []string{"add", "--file", file}
		if i == 0 {
			args = append(args, "--dry-run")
		}
		out = run(1, args...)
		if !strings.Contains(out, want) || !strings.Contains(out, `"failed": 1`) || !strings.Contains(out, "models_required_for_create") {
			t.Fatal(out)
		}
	}
	cfgs, err := store.ListConfigs(ctx)
	if err != nil || len(cfgs) != 122 {
		t.Fatalf("count %d err %v", len(cfgs), err)
	}
	for _, cfg := range cfgs {
		if cfg.ID > 120 && (cfg.GroupID != 0 || cfg.Priority != 0 || !cfg.Enabled || len(cfg.URLs[0].Protocols) > 0) {
			t.Fatal("unexpected new channel defaults")
		}
	}
	for id, n := range map[int64]int{1: 2, 8: 2, 120: 3, 121: 2, 122: 2} {
		keys, err := store.GetAPIKeys(ctx, id)
		if err != nil || len(keys) != n {
			t.Fatalf("channel %d: %d keys, %v", id, len(keys), err)
		}
	}
	if err := os.WriteFile(file, []byte("https://star.test\nprivate-shared\nprivate-disabled\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if out = run(0, "add", "--file", file); !strings.Contains(out, `"duplicates": 2`) {
		t.Fatal(out)
	}

	if err := os.WriteFile(file, []byte("https://light.test/Tenant\nprivate-one\nmodels: m\nhttps://light.test/tenant\nprivate-two\nmodels: m\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if out = run(0, "add", "--file", file); !strings.Contains(out, `"added": 2`) || !strings.Contains(out, "light.test (3)") {
		t.Fatal(out)
	}
	if out = run(0, "list", "--url", "https://light.test/Tenant/v1"); !strings.Contains(out, `"total": 1`) || !strings.Contains(out, `"id": 123`) || strings.Contains(out, "Tenant") {
		t.Fatal(out)
	}
	if out = run(0, "match", "--url", "https://light.test/Tenant/v1"); !strings.Contains(out, `"target_id": 123`) || strings.Count(out, `"url_indexes"`) != 1 {
		t.Fatal(out)
	}
	if err := os.WriteFile(file, []byte(`{"name":"invalid","urls":[{"url":"https://s.test"}],"api_key":"private-invalid","models":[{"model":"*"}]}`), 0600); err != nil {
		t.Fatal(err)
	}
	if out = run(1, "create", "--file", file); !strings.Contains(out, "HTTP 400: models") {
		t.Fatal(out)
	}
}
