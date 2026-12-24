package sql_test

import (
	"errors"
	"testing"

	"ccLoad/internal/model"
)

/**
 * @brief 验证渠道保存和目录计数。
 * @param t 测试上下文
 */
func TestChannelGroup_CreateListAndConfigFields(t *testing.T) {
	t.Parallel()

	store := newTestStore(t)
	ctx := t.Context()

	group := &model.ChannelGroup{
		Name:        "Premium",
		Description: "paid channels",
		Color:       "#3b82f6",
	}
	if err := store.CreateChannelGroup(ctx, group); err != nil {
		t.Fatalf("create channel group: %v", err)
	}

	created, err := store.CreateConfig(ctx, &model.Config{
		Name:     "grouped-channel",
		GroupID:  group.ID,
		URLs:     model.ChannelURLs{{URL: "https://api.example.com"}},
		Priority: 10,
		Enabled:  true,
		ModelEntries: []model.ModelEntry{
			{Model: "gpt-4.1"},
		},
	})
	if err != nil {
		t.Fatalf("create grouped channel: %v", err)
	}

	got, err := store.GetConfig(ctx, created.ID)
	if err != nil {
		t.Fatalf("get config: %v", err)
	}
	if got.GroupID != group.ID {
		t.Fatalf("group_id=%d, want %d", got.GroupID, group.ID)
	}
	groups, err := store.ListChannelGroups(ctx)
	if err != nil {
		t.Fatalf("list channel groups: %v", err)
	}
	if len(groups) != 1 {
		t.Fatalf("group count=%d, want 1", len(groups))
	}
	if groups[0].ChannelCount != 1 {
		t.Fatalf("channel_count=%d, want 1", groups[0].ChannelCount)
	}
}

/**
 * @brief 验证分组删除与批量写入。
 * @param t 测试上下文
 */
func TestChannelGroup_DeleteRejectsNonEmptyAndBatchUpdate(t *testing.T) {
	t.Parallel()

	store := newTestStore(t)
	ctx := t.Context()

	groupA := &model.ChannelGroup{Name: "Group A", Color: "#64748b"}
	groupB := &model.ChannelGroup{Name: "Group B", Color: "#22c55e"}
	if err := store.CreateChannelGroup(ctx, groupA); err != nil {
		t.Fatalf("create group A: %v", err)
	}
	if err := store.CreateChannelGroup(ctx, groupB); err != nil {
		t.Fatalf("create group B: %v", err)
	}

	ch1 := createTestChannel(t, ctx, store, "channel-a")
	ch2 := createTestChannel(t, ctx, store, "channel-b")

	if _, err := store.UpdateConfig(ctx, ch1, &model.Config{
		Name:     "channel-a",
		GroupID:  groupA.ID,
		URLs:     model.ChannelURLs{{URL: "https://api.example.com"}},
		Priority: 1,
		Enabled:  true,
		ModelEntries: []model.ModelEntry{
			{Model: "gpt-4"},
		},
	}); err != nil {
		t.Fatalf("assign group A to channel-a: %v", err)
	}
	if _, err := store.UpdateConfig(ctx, ch2, &model.Config{
		Name:     "channel-b",
		GroupID:  0,
		URLs:     model.ChannelURLs{{URL: "https://api.example.com"}},
		Priority: 1,
		Enabled:  true,
		ModelEntries: []model.ModelEntry{
			{Model: "gpt-4"},
		},
	}); err != nil {
		t.Fatalf("set channel-b ungrouped: %v", err)
	}

	if err := store.DeleteChannelGroup(ctx, groupA.ID); err == nil {
		t.Fatalf("expected delete non-empty group to fail")
	}

	before, _, version, err := store.GetChannelEditSnapshot(ctx, ch1)
	if err != nil {
		t.Fatal(err)
	}
	updated, err := store.BatchUpdateChannelGroup(ctx, []int64{ch1, ch2}, groupB.ID)
	if err != nil {
		t.Fatalf("batch update channel group: %v", err)
	}
	if updated != 2 {
		t.Fatalf("updated=%d, want 2", updated)
	}

	// 旧表单不能把批量移动后的渠道写回原组。
	if _, err := store.UpdateChannelIfEditVersion(ctx, ch1, before, nil, false, version, nil); !errors.Is(err, model.ErrChannelEditConflict) {
		t.Fatalf("stale edit after group move: %v", err)
	}

	got1, err := store.GetConfig(ctx, ch1)
	if err != nil {
		t.Fatalf("get channel-a: %v", err)
	}
	got2, err := store.GetConfig(ctx, ch2)
	if err != nil {
		t.Fatalf("get channel-b: %v", err)
	}
	if got1.GroupID != groupB.ID || got2.GroupID != groupB.ID {
		t.Fatalf("group ids after batch update = (%d,%d), want both %d", got1.GroupID, got2.GroupID, groupB.ID)
	}

	updated, err = store.BatchUpdateChannelGroup(ctx, []int64{ch1}, 0)
	if err != nil {
		t.Fatalf("batch clear channel group: %v", err)
	}
	if updated != 1 {
		t.Fatalf("updated when clear=%d, want 1", updated)
	}
	got1, err = store.GetConfig(ctx, ch1)
	if err != nil {
		t.Fatalf("get channel-a after clear: %v", err)
	}
	if got1.GroupID != 0 {
		t.Fatalf("channel-a group_id=%d, want 0", got1.GroupID)
	}
}
