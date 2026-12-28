package storage

import (
	"context"

	"ccLoad/internal/model"
)

/**
 * @brief 读取最新目录并原子镜像到主库。
 * @param ctx 复制上下文
 * @return 读取或复制失败时返回错误，交由写回队列重试。
 */
func (h *HybridStore) syncChannelGroups(ctx context.Context) error {
	groups, err := h.sqlite.ListChannelGroups(ctx)
	if err != nil {
		return err
	}
	return h.primary.SyncChannelGroupsReplica(ctx, groups)
}

/**
 * @brief 合并尚未执行的目录同步任务，不保留调用方指针。
 * @note 异步写入主库。
 */
func (h *HybridStore) enqueueChannelGroups() {
	h.primarySync.enqueue("channel-groups", "channel groups", h.syncChannelGroups)
}

/**
 * @brief 创建名称唯一的管理分组。
 * @param ctx 数据库操作上下文
 * @param g 分组草稿
 * @return 参数无效、名称重复或写入失败时返回错误。
 * @note 原地规范化并回填编号和时间。
 */
func (h *HybridStore) CreateChannelGroup(ctx context.Context, g *model.ChannelGroup) error {
	if err := h.sqlite.CreateChannelGroup(ctx, g); err != nil {
		return err
	}
	h.enqueueChannelGroups()
	return nil
}

/**
 * @brief 修改标签属性，不改渠道归属。
 * @param ctx 数据库操作上下文
 * @param g 含编号的分组
 * @return 参数无效、分组不存在或写入失败时返回错误。
 * @note 原地规范化并回填更新时间。
 */
func (h *HybridStore) UpdateChannelGroup(ctx context.Context, g *model.ChannelGroup) error {
	if err := h.sqlite.UpdateChannelGroup(ctx, g); err != nil {
		return err
	}
	h.enqueueChannelGroups()
	return nil
}

/**
 * @brief 仅允许删除空分组。
 * @param ctx 数据库操作上下文
 * @param id 分组编号
 * @return 非空返回 model.ErrChannelGroupNotEmpty，不存在返回 model.ErrChannelGroupNotFound，否则透传数据库错误。
 */
func (h *HybridStore) DeleteChannelGroup(ctx context.Context, id int64) error {
	if err := h.sqlite.DeleteChannelGroup(ctx, id); err != nil {
		return err
	}
	h.enqueueChannelGroups()
	return nil
}

/**
 * @brief 查询分组和当前渠道数量。
 * @param ctx 数据库操作上下文
 * @param id 分组编号
 * @return 分组快照，失败为 nil。
 * @return 不存在时返回 model.ErrChannelGroupNotFound，否则透传查询错误。
 */
func (h *HybridStore) GetChannelGroup(ctx context.Context, id int64) (*model.ChannelGroup, error) {
	return h.sqlite.GetChannelGroup(ctx, id)
}

/**
 * @brief 按名称列出所有分组及渠道数。
 * @param ctx 数据库操作上下文
 * @return 分组快照，无数据为空数组。
 * @return 读取或解码失败时返回错误。
 */
func (h *HybridStore) ListChannelGroups(ctx context.Context) ([]*model.ChannelGroup, error) {
	return h.sqlite.ListChannelGroups(ctx)
}

/**
 * @brief 批量修改渠道标签，不改路由与运行状态。
 * @param ctx 数据库操作上下文
 * @param ids 渠道编号列表
 * @param groupID 目标分组，0 表示取消分组
 * @return 受影响行数，空列表返回零。
 * @return 分组不存在返回 model.ErrChannelGroupNotFound，编号为负或写入失败时返回错误。
 */
func (h *HybridStore) BatchUpdateChannelGroup(ctx context.Context, ids []int64, groupID int64) (int64, error) {
	n, err := h.sqlite.BatchUpdateChannelGroup(ctx, ids, groupID)
	if err == nil {
		for _, id := range ids {
			h.markChannelDirty(id, false)
		}
	}
	return n, err
}

/**
 * @brief 从权威库读取改名来源。
 * @param ctx 查询上下文
 * @return 渠道编号到原名的映射
 * @return 查询失败时返回错误
 */
func (h *HybridStore) MigrationSources(ctx context.Context) (map[int64]string, error) {
	return h.sqlite.MigrationSources(ctx)
}
