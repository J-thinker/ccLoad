package storage

import (
	"context"

	"ccLoad/internal/model"
)

/**
 * @brief 只插入密钥摘要和公开信息。
 * @param ctx 数据库上下文
 * @param k 公开信息
 * @param digest 密钥摘要
 * @return 写库失败时返回数据库错误。
 */
func (h *HybridStore) CreateSkillKey(ctx context.Context, k model.SkillKey, digest string) error {
	return h.primary.CreateSkillKey(ctx, k, digest)
}

/**
 * @brief 按生成时间倒序列出仍有效的密钥，不查询摘要。
 * @param ctx 数据库上下文
 * @return 公开元数据列表。
 * @return 查询或扫描失败时返回数据库错误。
 */
func (h *HybridStore) ListSkillKeys(ctx context.Context) ([]model.SkillKey, error) {
	return h.primary.ListSkillKeys(ctx)
}

/**
 * @brief 单独吊销密钥，重复操作无副作用。
 * @param ctx 数据库上下文
 * @param id 随机编号
 * @return 删除失败时返回数据库错误。
 */
func (h *HybridStore) RevokeSkillKey(ctx context.Context, id string) error {
	return h.primary.RevokeSkillKey(ctx, id)
}

/**
 * @brief 每次查主库认证，同秒重复请求无需写入，吊销后不会重新插入。
 * @param ctx 数据库上下文
 * @param digest 请求密钥摘要
 * @return 不存在时为 false。
 * @return 查询或更新时间失败时返回数据库错误。
 */
func (h *HybridStore) UseSkillKey(ctx context.Context, digest string) (bool, error) {
	return h.primary.UseSkillKey(ctx, digest)
}
