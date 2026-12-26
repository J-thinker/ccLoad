package sql

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"ccLoad/internal/model"
)

/**
 * @brief 只插入密钥摘要和公开信息。
 * @param ctx 数据库上下文
 * @param k 公开信息
 * @param digest 密钥摘要
 * @return 写库失败时返回数据库错误。
 */
func (s *SQLStore) CreateSkillKey(ctx context.Context, k model.SkillKey, digest string) error {
	_, err := s.ExecContext(ctx, "INSERT INTO skill_keys(id,name,mask,generated_at,digest) VALUES(?,?,?,?,?)", k.ID, k.Name, k.Mask, k.GeneratedAt, digest)
	return err
}

/**
 * @brief 按生成时间倒序列出仍有效的密钥，不查询摘要。
 * @param ctx 数据库上下文
 * @return 公开元数据列表。
 * @return 查询或扫描失败时返回数据库错误。
 */
func (s *SQLStore) ListSkillKeys(ctx context.Context) ([]model.SkillKey, error) {
	rows, err := s.QueryContext(ctx, "SELECT id,name,mask,generated_at,last_used_at FROM skill_keys ORDER BY generated_at DESC,id")
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := []model.SkillKey{}
	for rows.Next() {
		var k model.SkillKey
		if err := rows.Scan(&k.ID, &k.Name, &k.Mask, &k.GeneratedAt, &k.LastUsedAt); err != nil {
			return nil, err
		}
		out = append(out, k)
	}
	return out, rows.Err()
}

/**
 * @brief 单独吊销密钥，重复操作无副作用。
 * @param ctx 数据库上下文
 * @param id 随机编号
 * @return 删除失败时返回数据库错误。
 */
func (s *SQLStore) RevokeSkillKey(ctx context.Context, id string) error {
	_, err := s.ExecContext(ctx, "DELETE FROM skill_keys WHERE id=?", id)
	return err
}

/**
 * @brief 每次查主库认证，同秒重复请求无需写入，吊销后不会重新插入。
 * @param ctx 数据库上下文
 * @param digest 请求密钥摘要
 * @return 不存在时为 false。
 * @return 查询或更新时间失败时返回数据库错误。
 */
func (s *SQLStore) UseSkillKey(ctx context.Context, digest string) (bool, error) {
	var last int64
	err := s.QueryRowContext(ctx, "SELECT last_used_at FROM skill_keys WHERE digest=?", digest).Scan(&last)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	now := time.Now().Unix()
	if last < now {
		_, err = s.ExecContext(ctx, "UPDATE skill_keys SET last_used_at=? WHERE digest=? AND last_used_at<?", now, digest, now)
	}
	return err == nil, err
}
