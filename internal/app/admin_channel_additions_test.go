package app

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"ccLoad/internal/model"
	sqlstore "ccLoad/internal/storage/sql"
)

/**
 * @brief 走编辑器保存路径，校验重复值、跨批次重建和原位更新的添加时间。
 * @param t 测试上下文
 */
func TestChannelAdditionsEdit(t *testing.T) {
	s, store, cleanup := setupAdminTestServer(t)
	defer cleanup()
	ctx := t.Context()
	payload := ChannelRequest{Name: "edited", URLs: model.ChannelURLs{{URL: "https://example.test"}}, Models: []model.ModelEntry{{Model: "m"}}, Enabled: true}
	cfg, err := store.CreateConfig(ctx, payload.ToConfig())
	if err != nil {
		t.Fatal(err)
	}
	keys := []*model.APIKey{}
	for i, value := range []string{"A", "B", "C", "A"} {
		keys = append(keys, &model.APIKey{ChannelID: cfg.ID, KeyIndex: i, APIKey: value})
	}
	if err := store.CreateAPIKeysBatch(ctx, keys); err != nil {
		t.Fatal(err)
	}
	if _, err := store.(*sqlstore.SQLStore).ExecContext(ctx, `UPDATE api_keys SET created_at=key_index`); err != nil {
		t.Fatal(err)
	}
	start := time.Now().Unix()
	save := func(values string, want ...int64) {
		t.Helper()
		payload.APIKeys = nil
		for i, value := range strings.Split(values, "") {
			priority, weight := i, 5
			payload.APIKeys = append(payload.APIKeys, ChannelAPIKeyRequest{APIKey: value, Priority: &priority, Weight: &weight, Note: "edited", AllowedModels: []string{"m"}})
		}
		c, w := newTestContext(t, newJSONRequest(t, "PUT", "/admin/channels/1", payload))
		s.handleUpdateChannel(c, cfg.ID)
		if w.Code != 200 {
			t.Fatal(w.Body.String())
		}
		got, err := store.GetAPIKeys(ctx, cfg.ID)
		if err != nil || len(got) != len(want) {
			t.Fatalf("keys=%d err=%v", len(got), err)
		}
		for i, k := range got {
			sec := k.CreatedAt.Unix()
			if (want[i] >= 0 && sec != want[i]) || (want[i] < 0 && sec < start) || k.KeyIndex != i || k.Priority != i || k.Weight != 5 || k.Note != "edited" || k.APIKey != string(values[i]) {
				t.Fatalf("%s index=%d created=%d want=%d", values, i, sec, want[i])
			}
		}
	}
	save("ABCA", 0, 1, 2, 3)
	save("ABCA", 0, 1, 2, 3)
	save("CABA", 2, 0, 1, 3)
	save("CAA", 2, 0, 3)
	save("CAAA", 2, 0, 3, -1)
	save("CDA", 2, -1, 0)
	save("CA", 2, 0)
	save("BCA", -1, 2, 0)
	want := make([]int64, 102)
	for i := range 100 {
		want[i] = -1
	}
	want[100] = 2
	save(strings.Repeat("Z", 100)+"CA", want...)
	rows, total, _, err := store.ListKeyAdditions(ctx, cfg.ID, start, time.Now().Unix(), 200, 0)
	if err != nil || total != 100 || len(rows) != 100 || rows[99].KeyIndex != 99 {
		t.Fatalf("recent=%d rows=%d err=%v", total, len(rows), err)
	}
}

/**
 * @brief 验证闭区间、认证类型、先筛后分页和非法参数拒绝，不读取损坏的模型范围。
 * @param t 测试上下文
 */
func TestChannelAdditionsWindow(t *testing.T) {
	s, store, cleanup := setupAdminTestServer(t)
	defer cleanup()
	ctx := t.Context()
	for i := range 6 {
		cfg, err := store.CreateConfig(ctx, &model.Config{Name: fmt.Sprintf("channel-%d", i), URLs: model.ChannelURLs{{URL: "https://example.test"}}, Enabled: i != 1, ModelEntries: []model.ModelEntry{{Model: "m"}}})
		if err != nil {
			t.Fatal(err)
		}
		if err := store.CreateAPIKeysBatch(ctx, []*model.APIKey{{ChannelID: cfg.ID, APIKey: "secret-value", Note: "private"}}); err != nil {
			t.Fatal(err)
		}
	}
	for _, stmt := range []string{`UPDATE channels SET created_at=CASE id WHEN 6 THEN 3 ELSE id-1 END,auth_type=CASE id WHEN 3 THEN 'system_one' WHEN 4 THEN 'codex_oauth' ELSE '' END`,
		`UPDATE api_keys SET created_at=CASE channel_id WHEN 6 THEN 2 ELSE channel_id-1 END,disabled=1,credential_strikes=3,allowed_models='broken'`} {
		if _, err := store.(*sqlstore.SQLStore).ExecContext(ctx, stmt); err != nil {
			t.Fatal(err)
		}
	}
	get := func(query string, status int) string {
		t.Helper()
		c, w := newTestContext(t, newRequest("GET", "/admin/channel-additions?"+query, nil))
		s.handleChannelAdditions(c)
		body := w.Body.String()
		if w.Code != status || strings.Contains(body, "secret-value") || strings.Contains(body, "private") || strings.Contains(body, "example.test") {
			t.Fatalf("%s: %d %s", query, w.Code, body)
		}
		return body
	}
	const window = "created_from=1&created_to=3&kind="
	for query, expected := range map[string][]string{
		window + "channels&limit=1":                                              {`"total":4`, `"id":4`},
		window + "channels&limit=1&offset=1":                                     {`"id":6`},
		window + "channels&status=disabled&group_id=0&auth_type=api_key&model=m": {`"total":1`, `"id":2`},
		window + "keys&all=true&limit=1":                                         {`"channel_id":3`, `"total":3`, `"auto_disabled":true`},
		window + "keys&all=true&offset=1&limit=1":                                {`"channel_id":6`},
		window + "keys&channel_id=4":                                             {"codex_oauth", `"items":[]`},
		window + "keys&channel_id=2":                                             {`"total":1`, `"created_at":1`},
		window + "keys&all=true&offset=3":                                        {`"items":[]`},
		"created_from=0&created_to=0&kind=keys&all=true":                         {`"total":0`},
	} {
		body := get(query, 200)
		for _, v := range expected {
			if !strings.Contains(body, v) {
				t.Fatalf("%s: %s", query, body)
			}
		}
	}
	for _, q := range []string{"kind=channels", "kind=channels&created_from=3&created_to=2",
		window + "keys",
		window + "keys&all=true&channel_id=1",
		window + "keys&all=false",
		window + "keys&channel_id=0",
		window + "channels&status=cooldown",
		window + "channels&search=a",
		window + "channels&limit=201",
		window + "channels&limit=0",
		window + "channels&offset=-1",
		window + "channels&created_to=4",
		window + "channels&all=true",
		window + "channels&offset=1.2",
		window + "channels&offset=9007199254740992"} {
		get(q, 400)
	}
	if !strings.Contains(get(window+"keys&channel_id=99", 404), "channel_not_found") {
		t.Fatal("missing error code")
	}
}

/**
 * @brief 迁移不继承源时间，合并和重试只报告真正插入的行。
 * @param t 测试上下文
 */
func TestChannelAdditionsMigration(t *testing.T) {
	s, store, cleanup := setupAdminTestServer(t)
	defer cleanup()
	ctx := t.Context()
	start := time.Now().Unix()
	ch := migrationFixture(1, 2)
	ch.Config.CreatedAt = model.JSONTime{Time: time.Unix(123, 0)}
	ch.Keys[0].CreatedAt = ch.Config.CreatedAt
	for run, want := range []int{2, 1, 1, 1} {
		if run == 1 {
			if _, err := store.(*sqlstore.SQLStore).ExecContext(ctx, "UPDATE api_keys SET created_at=123"); err != nil {
				t.Fatal(err)
			}
			ch.Keys[1].APIKey.APIKey = "secret-added"
		}
		if run == 2 {
			ch.Config.ModelEntries = append(ch.Config.ModelEntries, model.ModelEntry{Model: "extra"})
		}
		raw, err := json.Marshal(migrationFile{Version: 1, Channels: []migrationChannel{ch}})
		if err != nil {
			t.Fatal(err)
		}
		plan := migrationRequest(t, s, raw, "", "", false, 200)
		migrationRequest(t, s, raw, plan.Revision, "", false, 200)
		rows, total, _, err := store.ListKeyAdditions(ctx, 0, start, time.Now().Unix(), 50, 0)
		if err != nil || total != want || len(rows) != want || run > 0 && rows[0].KeyIndex != 2 {
			t.Fatalf("run=%d rows=%v err=%v", run, rows, err)
		}
		cfg, err := store.GetConfig(ctx, 1)
		if err != nil || cfg.CreatedAt.Unix() < start {
			t.Fatalf("migration time: %v", err)
		}
	}
}
