package app

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"mime/multipart"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"ccLoad/internal/model"
)

/**
 * @brief 兼容导入用例也必须先预览，再以相同的表单确认。
 * @param t 测试上下文
 * @param s 测试服务
 * @param c 提交请求
 */
func confirmTestMigration(t *testing.T, s *Server, c *gin.Context) {
	t.Helper()
	if c.Query("paste") != "keys" {
		preview, w := newTestContext(t, c.Request)
		s.HandleImportChannels(preview)
		var result struct {
			Data ChannelImportSummary `json:"data"`
		}
		if json.Unmarshal(w.Body.Bytes(), &result) == nil && result.Data.Revision != "" {
			c.Request.PostForm.Set("revision", result.Data.Revision)
		}
	}
	s.HandleImportChannels(c)
}

/**
 * @brief 通过真实 multipart 请求执行一次迁移阶段。
 * @param t 测试上下文
 * @param s 目标服务
 * @param raw 迁移文件
 * @param rev 空串预览，非空确认
 * @param names 按行号改名
 * @param skill 开启受限权限
 * @param status 预期 HTTP 状态码
 * @return 脱敏报告
 */
func migrationRequest(t *testing.T, s *Server, raw []byte, rev, names string, skill bool, status int) ChannelImportSummary {
	t.Helper()
	var body bytes.Buffer
	w := multipart.NewWriter(&body)
	part, err := w.CreateFormFile("file", "channels.json")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write(raw); err != nil {
		t.Fatal(err)
	}
	if err := w.WriteField("revision", rev); err != nil {
		t.Fatal(err)
	}
	if err := w.WriteField("renames", names); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	req := newRequest("POST", "/admin/channels/import", &body)
	req.Header.Set("Content-Type", w.FormDataContentType())
	c, rec := newTestContext(t, req)
	c.Set("skillKey", skill)
	s.HandleImportChannels(c)
	if rec.Code != status || strings.Contains(rec.Body.String(), "secret-") {
		t.Fatalf("status %d: %.500s", rec.Code, rec.Body.String())
	}
	if status != 200 {
		return ChannelImportSummary{}
	}
	return mustParseAPIResponse[ChannelImportSummary](t, rec.Body.Bytes()).Data
}

/**
 * @brief 构造包含限制范围和禁用行的迁移数据。
 * @param n 渠道序号
 * @param count 模型条目数
 * @return 渠道及私有凭证
 */
func migrationFixture(n, count int) migrationChannel {
	cfg := &model.Config{Name: fmt.Sprintf("channel-%d", n), URLs: model.ChannelURLs{{URL: "https://example.com"}}, Enabled: true, Priority: 5, DailyCostLimit: 17, ProxyURL: "http://proxy.example.com", AvailableTimeStart: "08:00", AvailableTimeEnd: "20:00", Weight: 7, CostMultiplier: 1}
	for j := range count {
		cfg.ModelEntries = append(cfg.ModelEntries, model.ModelEntry{Model: fmt.Sprintf("model-%04d", j)})
	}
	return migrationChannel{Config: cfg, GroupName: "Group", Keys: []migrationKey{{APIKey: model.APIKey{APIKey: "secret-original", AllowedModels: []string{"model-0000"}, Disabled: true, Note: "original", Weight: 4, CooldownUntil: 2050000000, CostMultiplier: 1.25, KeyStrategy: "sequential"}, CredentialStrikes: 3}, {APIKey: model.APIKey{APIKey: "secret-keep", KeyStrategy: "sequential", CostMultiplier: 1}}}}
}

/**
 * @brief 对真实 SQLite 库验证大目录预览、创建、增量追加和重复迁移。
 * @param t 测试上下文
 */
func TestChannelMigrationScale(t *testing.T) {
	s := newCSVTestServer(t)
	file := migrationFile{Version: 1}
	total := 0
	for i := range 120 {
		count := 150
		if i == 0 {
			count = 2200
		}
		total += count
		file.Channels = append(file.Channels, migrationFixture(i, count))
	}
	for run := range 3 {
		if run == 1 {
			for i := range file.Channels {
				row := &file.Channels[i]
				row.Config.ModelEntries = append(row.Config.ModelEntries, model.ModelEntry{Model: "extra"})
				row.Config.Priority = 100
				row.Keys[0].AllowedModels = nil
				row.Keys[0].Disabled = false
				row.Keys[0].Note = "replace"
				row.Keys[1] = migrationKey{APIKey: model.APIKey{APIKey: "secret-new", Note: "new", Weight: 3, Disabled: true, CostMultiplier: 0.75, AllowedModels: []string{"extra"}}}
				row.Keys = append(row.Keys, row.Keys[1])
			}
		}
		raw, err := json.Marshal(file)
		if err != nil {
			t.Fatal(err)
		}
		start := time.Now()
		plan := migrationRequest(t, s, raw, "", "", false, 200)
		preview := time.Since(start)
		if plan.Revision == "" || len(plan.Rows) != 120 || plan.Created != []int{120, 0, 0}[run] || plan.Updated != []int{0, 120, 0}[run] || plan.Skipped != []int{0, 0, 120}[run] {
			t.Fatalf("run %d: counts %d/%d/%d, first %+v", run, plan.Created, plan.Updated, plan.Skipped, plan.Rows[0])
		}
		if run == 1 {
			for _, row := range plan.Rows {
				if row.AddedModels != 1 || row.AddedKeys != 1 || !slices.Contains(row.Conflicts, "priority") || !slices.Contains(row.Conflicts, "api_keys") {
					t.Fatalf("invalid delta %+v", row)
				}
			}
		}
		start = time.Now()
		done := migrationRequest(t, s, raw, plan.Revision, "", false, 200)
		elapsed := time.Since(start)
		if done.Revision != "" || !reflect.DeepEqual(plan.Rows, done.Rows) {
			t.Fatal("plan and commit differ")
		}
		t.Logf("phase=%d bytes=%d channels=120 initial_models=%d preview=%v confirm=%v", run, len(raw), total, preview, elapsed)
	}
	cfgs, err := s.store.ListConfigs(t.Context())
	if err != nil || len(cfgs) != 120 {
		t.Fatal(err)
	}
	keys, err := s.store.GetAllAPIKeys(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	actual := 0
	for _, cfg := range cfgs {
		actual += len(cfg.ModelEntries)
		ks := keys[cfg.ID]
		if !cfg.SupportsModel("extra") || cfg.Priority != 5 || cfg.DailyCostLimit != 17 || cfg.ProxyURL != "http://proxy.example.com" || cfg.AvailableTimeStart != "08:00" || cfg.GroupID == 0 || len(ks) != 3 || ks[0].AllowsModel("extra") || ks[0].Note != "original" || !ks[0].Disabled || ks[0].Weight != 4 || ks[0].CooldownUntil != 2050000000 || ks[0].CredentialStrikes != 3 || ks[1].APIKey != "secret-keep" || ks[2].Note != "new" || !ks[2].Disabled || ks[2].Weight != 3 || ks[2].CostMultiplier != 0.75 || ks[2].AllowsModel("model-0000") {
			t.Fatalf("lost settings: %s", cfg.Name)
		}
	}
	if actual != total+120 {
		t.Fatal(actual)
	}
}

/**
 * @brief 改名不误用独立渠道；确认复核来源、目标和角色。
 * @param t 测试上下文
 */
func TestChannelMigrationPreview(t *testing.T) {
	s := newCSVTestServer(t)
	a := migrationFixture(1, 2)
	b := migrationFixture(2, 2)
	b.Config.URLs[0].URL = "https://second.example.com"
	raw, _ := json.Marshal(migrationFile{Version: 1, Channels: []migrationChannel{a, b}})
	plan := migrationRequest(t, s, raw, "", "", false, 200)
	if cfgs, _ := s.store.ListConfigs(t.Context()); len(cfgs) != 0 {
		t.Fatal("preview wrote channels")
	}
	migrationRequest(t, s, raw, plan.Revision, "", false, 200)
	a.Config.URLs = b.Config.URLs
	raw, _ = json.Marshal(migrationFile{Version: 1, Channels: []migrationChannel{a, a}})
	plan = migrationRequest(t, s, raw, "", "", false, 200)
	if plan.Rows[0].Status != "rename" || plan.Created != 1 || plan.Rows[1].AddedKeys != 0 {
		t.Fatal(plan)
	}
	names := `{"1":"custom"}`
	migrationRequest(t, s, raw, plan.Revision, names, false, 409)
	plan = migrationRequest(t, s, raw, "", names, false, 200)
	migrationRequest(t, s, raw, plan.Revision, names, false, 200)
	plan = migrationRequest(t, s, raw, "", "", false, 200)
	if plan.Created+plan.Updated != 0 || plan.Rows[0].Target != "custom" {
		t.Fatal(plan)
	}
	cfgs, _ := s.store.ListConfigs(t.Context())
	if len(cfgs) != 3 {
		t.Fatal(len(cfgs))
	}
	for _, cfg := range cfgs {
		if cfg.Name == "custom" && cfg.Enabled {
			t.Fatal("renamed channel enabled")
		}
	}
	b.Config.ModelEntries = append(b.Config.ModelEntries, model.ModelEntry{Model: "restricted"})
	b.Config.Weight = 55
	b.Keys = append(b.Keys, migrationKey{APIKey: model.APIKey{APIKey: "secret-third"}})
	raw, _ = json.Marshal(migrationFile{Version: 1, Channels: []migrationChannel{b}})
	plan = migrationRequest(t, s, raw, "", "", true, 200)
	if plan.Rows[0].AddedKeys != 1 || plan.Rows[0].AddedModels != 0 || len(plan.Rows[0].Conflicts) != 0 {
		t.Fatal(plan)
	}
	migrationRequest(t, s, raw, plan.Revision, "", false, 409)
	migrationRequest(t, s, raw, plan.Revision, "", true, 200)
	migrationRequest(t, s, raw, plan.Revision, "", true, 409)
	cfgs, _ = s.store.ListConfigs(t.Context())
	for _, cfg := range cfgs {
		if cfg.Weight != 7 || cfg.SupportsModel("restricted") {
			t.Fatal("skill changed config")
		}
	}
}

/**
 * @brief OAuth 按账号和工作区分流，不替换授权；受限身份不能导入。
 * @param t 测试上下文
 */
func TestChannelMigrationOAuthIdentity(t *testing.T) {
	s := newCSVTestServer(t)
	account := func(id, token, modelName string) migrationChannel {
		return migrationChannel{Config: &model.Config{Name: "workspace", AuthType: model.AuthTypeCodexOAuth, Enabled: true, URLs: model.ChannelURLs{{URL: "https://example.com"}}, ModelEntries: []model.ModelEntry{{Model: modelName}}}, Credential: fmt.Sprintf(`{"type":"codex","account_id":%q,"email":"same@example.com","access_token":%q,"refresh_token":"secret-refresh","expired":"2030-01-01T00:00:00Z"}`, id, token)}
	}
	first := account("a", "secret-original", "one")
	raw, _ := json.Marshal(migrationFile{Version: 1, Channels: []migrationChannel{first, account("a", "secret-next", "two"), account("b", "secret-other", "three")}})
	denied := migrationRequest(t, s, raw, "", "", true, 200)
	if denied.Created != 0 || denied.Skipped != 3 {
		t.Fatal(denied)
	}
	plan := migrationRequest(t, s, raw, "", "", false, 200)
	if plan.Created != 2 || plan.Rows[1].AddedModels != 1 || plan.Rows[2].Status != "rename" || !slices.Contains(plan.Rows[1].Conflicts, "oauth_credential") {
		t.Fatal(plan)
	}
	migrationRequest(t, s, raw, plan.Revision, "", false, 200)
	cfgs, err := s.store.ListConfigs(t.Context())
	if err != nil || len(cfgs) != 2 || cfgs[0].OAuthCredential != first.Credential || len(cfgs[0].ModelEntries) != 2 || cfgs[1].Enabled {
		t.Fatal("account identity or credentials lost")
	}
	plan = migrationRequest(t, s, raw, "", "", false, 200)
	if plan.Created+plan.Updated != 0 {
		t.Fatal(plan)
	}
}

/**
 * @brief 规划结束后目标变化，事务必须回滚排在前面的创建。
 * @param t 测试上下文
 */
func TestChannelMigrationRollback(t *testing.T) {
	s := newCSVTestServer(t)
	ctx := t.Context()
	cfg, err := s.store.CreateConfig(ctx, migrationFixture(1, 2).Config)
	if err != nil {
		t.Fatal(err)
	}
	current, err := s.store.GetConfig(ctx, cfg.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.store.UpdateChannelEnabled(ctx, cfg.ID, false); err != nil {
		t.Fatal(err)
	}
	_, _, err = s.store.ImportChannelBatch(ctx, []*model.ChannelWithKeys{{CreateOnly: true, Config: migrationFixture(2, 2).Config, GroupName: "rolling back"}, {CreateOnly: true, Config: current.Clone(), Expected: current}})
	if !errors.Is(err, model.ErrChannelEditConflict) {
		t.Fatalf("expected stale snapshot, got %v", err)
	}
	cfgs, err := s.store.ListConfigs(ctx)
	if err != nil || len(cfgs) != 1 || cfgs[0].Enabled {
		t.Fatal("partial write")
	}
	groups, err := s.store.ListChannelGroups(ctx)
	if err != nil || len(groups) != 0 {
		t.Fatal("group was not rolled back")
	}
}
