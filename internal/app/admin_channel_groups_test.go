package app

import (
	"fmt"
	"net/http"
	"testing"

	"ccLoad/internal/model"

	"github.com/gin-gonic/gin"
)

/**
 * @brief 验证分组创建、计数和编辑响应。
 * @param t 测试上下文
 */
func TestAdminAPI_ChannelGroupsCRUD(t *testing.T) {
	server := newInMemoryServer(t)

	c, w := newTestContext(t, newJSONRequest(t, http.MethodPost, "/admin/channel-groups", map[string]any{
		"name":        "Premium",
		"description": "paid channels",
		"color":       "#3b82f6",
	}))
	server.HandleCreateChannelGroup(c)
	if w.Code != http.StatusOK {
		t.Fatalf("create status=%d, body=%s", w.Code, w.Body.String())
	}

	created := mustParseAPIResponse[model.ChannelGroup](t, w.Body.Bytes()).Data
	if created.ID <= 0 {
		t.Fatalf("expected created group id > 0")
	}
	if created.Color != "#3b82f6" {
		t.Fatalf("color=%q, want #3b82f6", created.Color)
	}

	c, w = newTestContext(t, newRequest(http.MethodGet, "/admin/channel-groups", nil))
	server.HandleListChannelGroups(c)
	if w.Code != http.StatusOK {
		t.Fatalf("list status=%d, body=%s", w.Code, w.Body.String())
	}
	resp := mustParseAPIResponse[struct {
		Groups []*model.ChannelGroup `json:"groups"`
	}](t, w.Body.Bytes())
	if len(resp.Data.Groups) != 1 {
		t.Fatalf("group count=%d, want 1", len(resp.Data.Groups))
	}

	c, w = newTestContext(t, newJSONRequest(t, http.MethodPut, fmt.Sprintf("/admin/channel-groups/%d", created.ID), map[string]any{
		"name":        "Premium+",
		"description": "updated",
		"color":       "#22c55e",
	}))
	c.Params = gin.Params{{Key: "id", Value: fmt.Sprintf("%d", created.ID)}}
	server.HandleUpdateChannelGroup(c)
	if w.Code != http.StatusOK {
		t.Fatalf("update status=%d, body=%s", w.Code, w.Body.String())
	}
	updated := mustParseAPIResponse[model.ChannelGroup](t, w.Body.Bytes()).Data
	if updated.Name != "Premium+" || updated.Color != "#22c55e" {
		t.Fatalf("updated group=%+v", updated)
	}
}

/**
 * @brief 验证非空删除保护及批量移动和移出。
 * @param t 测试上下文
 */
func TestAdminAPI_ChannelGroupDeleteRejectsNonEmptyAndBatchMove(t *testing.T) {
	server := newInMemoryServer(t)
	ctx := t.Context()

	groupA := &model.ChannelGroup{Name: "A", Color: "#64748b"}
	groupB := &model.ChannelGroup{Name: "B", Color: "#22c55e"}
	if err := server.store.CreateChannelGroup(ctx, groupA); err != nil {
		t.Fatalf("create group A: %v", err)
	}
	if err := server.store.CreateChannelGroup(ctx, groupB); err != nil {
		t.Fatalf("create group B: %v", err)
	}

	created, err := server.store.CreateConfig(ctx, (&ChannelRequest{
		Name:    "channel-a",
		APIKey:  "sk-a",
		URLs:    model.ChannelURLs{{URL: "https://api.example.com"}},
		GroupID: &groupA.ID,
		Models:  []model.ModelEntry{{Model: "gpt-4.1"}},
		Enabled: true,
	}).ToConfig())
	if err != nil {
		t.Fatalf("create config: %v", err)
	}

	c, w := newTestContext(t, newRequest(http.MethodDelete, fmt.Sprintf("/admin/channel-groups/%d", groupA.ID), nil))
	c.Params = gin.Params{{Key: "id", Value: fmt.Sprintf("%d", groupA.ID)}}
	server.HandleDeleteChannelGroup(c)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("delete non-empty status=%d, want %d, body=%s", w.Code, http.StatusBadRequest, w.Body.String())
	}

	c, w = newTestContext(t, newJSONRequest(t, http.MethodPost, "/admin/channels/batch-group", map[string]any{
		"channel_ids": []int64{created.ID},
		"group_id":    groupB.ID,
	}))
	server.HandleBatchUpdateChannelGroup(c)
	if w.Code != http.StatusOK {
		t.Fatalf("batch-group status=%d, body=%s", w.Code, w.Body.String())
	}

	got, err := server.store.GetConfig(ctx, created.ID)
	if err != nil {
		t.Fatalf("get config: %v", err)
	}
	if got.GroupID != groupB.ID {
		t.Fatalf("group_id=%d, want %d", got.GroupID, groupB.ID)
	}

	c, w = newTestContext(t, newJSONRequest(t, http.MethodPost, "/admin/channels/batch-group", map[string]any{
		"channel_ids": []int64{created.ID},
		"group_id":    int64(0),
	}))
	server.HandleBatchUpdateChannelGroup(c)
	if w.Code != http.StatusOK {
		t.Fatalf("clear batch-group status=%d, body=%s", w.Code, w.Body.String())
	}
	got, err = server.store.GetConfig(ctx, created.ID)
	if err != nil {
		t.Fatalf("get config after clear: %v", err)
	}
	if got.GroupID != 0 {
		t.Fatalf("group_id after clear=%d, want 0", got.GroupID)
	}
}

/**
 * @brief 校验创建、兼容旧客户端编辑、过滤及无效分组被拒绝。
 * @param t 测试上下文
 */
func TestAdminChannelGroupFilter(t *testing.T) {
	s := newInMemoryServer(t)
	g := &model.ChannelGroup{Name: "Blue", Color: "#3b82f6"}
	if err := s.store.CreateChannelGroup(t.Context(), g); err != nil {
		t.Fatal(err)
	}
	payload := map[string]any{"name": "one", "group_id": g.ID, "urls": []model.ChannelURL{{URL: "https://example.com"}}, "api_key": "sk-test", "models": []model.ModelEntry{{Model: "example"}}, "enabled": true}
	c, w := newTestContext(t, newJSONRequest(t, http.MethodPost, "/admin/channels", payload))
	s.handleCreateChannel(c)
	if w.Code != http.StatusCreated {
		t.Fatal(w.Body)
	}
	id := mustParseAPIResponse[model.Config](t, w.Body.Bytes()).Data.ID
	delete(payload, "group_id")
	payload["priority"] = 7
	c, w = newTestContext(t, newJSONRequest(t, http.MethodPut, fmt.Sprintf("/admin/channels/%d", id), payload))
	s.handleUpdateChannel(c, id)
	if w.Code != http.StatusOK {
		t.Fatal(w.Body)
	}
	for _, n := range []int64{0, g.ID} {
		c, w = newTestContext(t, newRequest(http.MethodGet, fmt.Sprintf("/admin/channels?group_id=%d&limit=1", n), nil))
		s.handleListChannels(c)
		if w.Code != http.StatusOK {
			t.Fatal(w.Body)
		}
		items := mustParseAPIResponse[[]ChannelWithCooldown](t, w.Body.Bytes()).Data
		if n == 0 && len(items) != 0 || n != 0 && (len(items) != 1 || items[0].GroupName != g.Name || items[0].GroupColor != g.Color || items[0].Priority != 7) {
			t.Fatalf("unexpected list: %s", w.Body)
		}
	}
	for _, invalid := range []any{nil, -1, g.ID + 1} {
		c, w = newTestContext(t, newJSONRequest(t, http.MethodPost, "/admin/channels/batch-group", map[string]any{"channel_ids": []int64{id}, "group_id": invalid}))
		s.HandleBatchUpdateChannelGroup(c)
		if w.Code != http.StatusBadRequest {
			t.Fatalf("invalid group %v: %s", invalid, w.Body)
		}
	}
}
