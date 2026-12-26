package model

/**
 * @brief 运维密钥公开元数据，时间为 Unix 秒，未使用时为零。
 */
type SkillKey struct {
	ID          string `json:"id"`           ///< 独立随机吊销编号，与密钥摘要无关。
	Name        string `json:"name"`         ///< 使用方名称。
	Mask        string `json:"mask"`         ///< 不可还原的显示值。
	GeneratedAt int64  `json:"generated_at"` ///< 生成时间。
	LastUsedAt  int64  `json:"last_used_at"` ///< 最近认证时间。
}
