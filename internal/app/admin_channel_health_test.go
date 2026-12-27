package app

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"ccLoad/internal/model"
)

/**
 * @brief 覆盖巡检聚合、无样本、精确模型匹配、阈值边界和身份隔离。
 * @param t 测试上下文
 */
func TestChannelHealthStats(t *testing.T) {
	s, store, cleanup := setupAdminTestServer(t)
	defer cleanup()
	for i := 1; i <= 4; i++ {
		cfg := &model.Config{Name: fmt.Sprintf("ch-%d", i), URLs: model.ChannelURLs{{URL: "https://private.example"}}, Enabled: i != 4, ModelEntries: []model.ModelEntry{{Model: "a"}}}
		if i == 1 {
			cfg.ModelEntries = append(cfg.ModelEntries, model.ModelEntry{Model: "b"})
		}
		if _, err := store.CreateConfig(t.Context(), cfg); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now().Add(-time.Minute)
	for _, entry := range []model.LogEntry{
		{ChannelID: 1, Model: "a", StatusCode: 200}, {ChannelID: 1, Model: "a", StatusCode: 200},
		{ChannelID: 1, Model: "b", StatusCode: 500}, {ChannelID: 2, Model: "a", StatusCode: 0},
		{ChannelID: 3, Model: "a", StatusCode: 200}, {ChannelID: 3, Model: "a", StatusCode: 499},
		{ChannelID: 3, Model: "a", StatusCode: 500, LogSource: model.LogSourceManualTest},
	} {
		entry.Time = model.JSONTime{Time: now}
		if err := store.AddLog(t.Context(), &entry); err != nil {
			t.Fatal(err)
		}
	}
	query := func(params string, role model.WebRole, status int) string {
		t.Helper()
		c, w := newTestContext(t, newRequest(http.MethodGet, "/dashboard/stats?view=health&range=last_1h"+params, nil))
		c.Set(webIdentityContextKey, WebIdentity{Role: role})
		s.HandleStats(c)
		if w.Code != status || strings.Contains(w.Body.String(), "private.example") {
			t.Fatalf("%s: %d %s", params, w.Code, w.Body.String())
		}
		return w.Body.String()
	}
	check := func(params string, count int, ids ...int) {
		t.Helper()
		var resp struct {
			Count int
			Data  []struct {
				ID   int
				Rate *float64 `json:"window_success_rate"`
			}
		}
		body := query(params, model.WebRoleAdmin, 200)
		mustUnmarshalJSON(t, []byte(body), &resp)
		if resp.Count != count || len(resp.Data) != len(ids) {
			t.Fatalf("%s: %s", params, body)
		}
		for i, row := range resp.Data {
			if row.ID != ids[i] || (row.Rate == nil) != (row.ID == 4) {
				t.Fatalf("unexpected order or null: %s", body)
			}
			if row.ID == 1 && params == "" && *row.Rate != 2.0/3 {
				t.Fatalf("incorrect weighted rate: %s", body)
			}
		}
	}
	check("", 4, 2, 1, 3, 4)
	check("&issues_only=1", 3, 2, 1, 4)
	check("&issues_only=1&limit=1", 3, 2)
	check("&below=0.6666666666666666", 1, 2)
	check("&below=0", 0)
	check("&group_id=0&model=b&issues_only=1", 1, 1)
	check("&model=missing", 0)
	for _, bad := range []string{"&issues_only=yes", "&below=NaN", "&below=1.1", "&below=-1", "&limit=0", "&limit=1.2"} {
		query(bad, model.WebRoleAdmin, 400)
	}
	query("", model.WebRoleAPIToken, 403)
}

/**
 * @brief 无流量时只保留有效冷却和禁用状态，同率按 ID 排序。
 * @param t 测试上下文
 */
func TestChannelHealthStateOnly(t *testing.T) {
	now := time.Now()
	until := now.Add(time.Minute)
	cooldowns := channelCooldownSnapshot{channels: map[int64]time.Time{1: until, 6: now}, keys: map[int64]map[int]time.Time{2: {0: until}}, models: map[int64]map[string]time.Time{3: {"a": until}}}
	keys := map[int64][]*model.APIKey{4: {{Disabled: true}}, 5: {{AutoDisabled: true}}}
	var cfgs []*model.Config
	for i := int64(7); i > 0; i-- {
		cfgs = append(cfgs, &model.Config{ID: i, Enabled: true})
	}
	q := channelHealthQuery{issuesOnly: true}
	rows, count := q.selectChannels(cfgs, cooldowns, keys, now)
	var ids []int64
	for _, cfg := range rows {
		ids = append(ids, cfg.ID)
	}
	if count != 5 || !slices.Equal(ids, []int64{1, 2, 3, 4, 5}) {
		t.Fatalf("count=%d ids=%v", count, ids)
	}
}

/**
 * @brief 小样本全败不应挤掉高流量近全败渠道；同分按 ID 排序后才截断。
 * @param t 测试上下文
 */
func TestChannelHealthSeverity(t *testing.T) {
	q := channelHealthQuery{limit: 2, windows: map[int64]healthWindow{
		1: {total: 1},
		2: {total: 100, success: 4},
		3: {total: 5, success: 4},
		4: {total: 10, success: 9},
		5: {total: 30, success: 28},
	}}
	cfgs := []*model.Config{{ID: 5}, {ID: 4}, {ID: 3}, {ID: 2}, {ID: 1}}
	for _, want := range [][]int64{{2, 1}, {2, 1, 3, 5, 4}} {
		rows, count := q.selectChannels(cfgs, channelCooldownSnapshot{}, nil, time.Now())
		var ids []int64
		for _, row := range rows {
			ids = append(ids, row.ID)
		}
		if count != 5 || !slices.Equal(ids, want) {
			t.Fatalf("count=%d ids=%v want=%v", count, ids, want)
		}
		q.limit = 0
	}
}
