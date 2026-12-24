package sql

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"ccLoad/internal/model"
)

/**
 * @brief 按索引统计组内渠道，包含停用渠道。
 */
const channelGroupSelectColumns = `
	id, name, description, color, created_at, updated_at,
 (SELECT COUNT(*) FROM channels WHERE group_id = channel_groups.id)
`

/**
 * @brief 解码分组快照。
 * @param scanner 当前行
 * @return 快照，失败为 nil。
 * @return 透传扫描错误，包括 sql.ErrNoRows。
 */
func scanChannelGroup(scanner interface {
	Scan(...any) error
}) (*model.ChannelGroup, error) {
	group := &model.ChannelGroup{}
	var createdAtMs int64
	var updatedAtMs int64
	if err := scanner.Scan(
		&group.ID,
		&group.Name,
		&group.Description,
		&group.Color,
		&createdAtMs,
		&updatedAtMs,
		&group.ChannelCount,
	); err != nil {
		return nil, err
	}

	group.CreatedAt = time.UnixMilli(createdAtMs)
	group.UpdatedAt = time.UnixMilli(updatedAtMs)
	return group, nil
}

/**
 * @brief 校验写入前的必填字段和预设颜色。
 * @param group 待规范化的分组
 * @return 空指针或内容不合法时返回错误。
 * @note 原地修改字段。
 */
func prepareChannelGroupForWrite(group *model.ChannelGroup) error {
	if group == nil {
		return errors.New("group cannot be nil")
	}
	return group.Normalize()
}

/**
 * @brief 创建名称唯一的管理分组。
 * @param ctx 数据库操作上下文
 * @param group 分组草稿
 * @return 参数无效、名称重复或写入失败时返回错误。
 * @note 原地规范化并回填编号和时间。
 */
func (s *SQLStore) CreateChannelGroup(ctx context.Context, group *model.ChannelGroup) error {
	if err := prepareChannelGroupForWrite(group); err != nil {
		return err
	}
	now := time.Now()
	if group.CreatedAt.IsZero() {
		group.CreatedAt = now
	}
	if group.UpdatedAt.IsZero() {
		group.UpdatedAt = now
	}

	query := `
		INSERT INTO channel_groups (name, description, color, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?)
	`
	args := []any{group.Name, group.Description, group.Color, group.CreatedAt.UnixMilli(), group.UpdatedAt.UnixMilli()}
	if s.IsPostgres() {
		return s.QueryRowContext(ctx, query+" RETURNING id", args...).Scan(&group.ID)
	}
	result, err := s.ExecContext(ctx, query, args...)
	if err != nil {
		return err
	}
	group.ID, err = result.LastInsertId()
	return err
}

/**
 * @brief 查询分组和当前渠道数量。
 * @param ctx 数据库操作上下文
 * @param id 分组编号
 * @return 分组快照，失败为 nil。
 * @return 不存在时返回 model.ErrChannelGroupNotFound，否则透传查询错误。
 */
func (s *SQLStore) GetChannelGroup(ctx context.Context, id int64) (*model.ChannelGroup, error) {
	group, err := scanChannelGroup(s.QueryRowContext(
		ctx,
		fmt.Sprintf("SELECT %s FROM channel_groups WHERE id = ?", channelGroupSelectColumns),
		id,
	))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, model.ErrChannelGroupNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get channel group: %w", err)
	}
	return group, nil
}

/**
 * @brief 按名称列出所有分组及渠道数。
 * @param ctx 数据库操作上下文
 * @return 分组快照，无数据为空数组。
 * @return 读取或解码失败时返回错误。
 */
func (s *SQLStore) ListChannelGroups(ctx context.Context) ([]*model.ChannelGroup, error) {
	rows, err := s.QueryContext(ctx, fmt.Sprintf(
		"SELECT %s FROM channel_groups ORDER BY name ASC, id ASC",
		channelGroupSelectColumns,
	))
	if err != nil {
		return nil, fmt.Errorf("list channel groups: %w", err)
	}
	defer func() { _ = rows.Close() }()

	groups := make([]*model.ChannelGroup, 0)
	for rows.Next() {
		group, err := scanChannelGroup(rows)
		if err != nil {
			return nil, fmt.Errorf("scan channel group: %w", err)
		}
		groups = append(groups, group)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return groups, nil
}

/**
 * @brief 修改标签属性，不改渠道归属。
 * @param ctx 数据库操作上下文
 * @param group 含编号的分组
 * @return 参数无效、分组不存在或写入失败时返回错误。
 * @note 原地规范化并回填更新时间。
 */
func (s *SQLStore) UpdateChannelGroup(ctx context.Context, group *model.ChannelGroup) error {
	if group == nil || group.ID <= 0 {
		return errors.New("group id is required")
	}
	if err := prepareChannelGroupForWrite(group); err != nil {
		return err
	}
	group.UpdatedAt = time.Now()
	result, err := s.ExecContext(ctx, `
		UPDATE channel_groups
		SET name = ?, description = ?, color = ?, updated_at = ?
		WHERE id = ?
	`, group.Name, group.Description, group.Color, group.UpdatedAt.UnixMilli(), group.ID)
	if err != nil {
		return fmt.Errorf("update channel group: %w", err)
	}
	rowsAffected, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("get rows affected: %w", err)
	}
	if rowsAffected == 0 {
		return model.ErrChannelGroupNotFound
	}
	return nil
}

/**
 * @brief 仅允许删除空分组。
 * @param ctx 数据库操作上下文
 * @param id 分组编号
 * @return 非空返回 model.ErrChannelGroupNotEmpty，不存在返回 model.ErrChannelGroupNotFound，否则透传数据库错误。
 */
func (s *SQLStore) DeleteChannelGroup(ctx context.Context, id int64) error {
	return s.WithTransaction(ctx, func(tx *sql.Tx) error {
		if id <= 0 {
			return model.ErrChannelGroupNotFound
		}
		if err := s.lockChannelGroup(ctx, tx, id); err != nil {
			return err
		}
		var count int
		if err := s.queryRowTx(ctx, tx, "SELECT COUNT(*) FROM channels WHERE group_id = ?", id).Scan(&count); err != nil {
			return err
		}
		if count > 0 {
			return model.ErrChannelGroupNotEmpty
		}
		_, err := s.execTx(ctx, tx, "DELETE FROM channel_groups WHERE id = ?", id)
		return err
	})
}

/**
 * @brief 分配与删除按同一分组行串行化；SQLite 由事务保护。
 * @param ctx 请求上下文
 * @param tx 写事务
 * @param id 分组编号，0 不加锁
 * @return 目标不存在返回 model.ErrChannelGroupNotFound，否则透传查询错误。
 */
func (s *SQLStore) lockChannelGroup(ctx context.Context, tx *sql.Tx, id int64) error {
	if id == 0 {
		return nil
	}
	q := "SELECT id FROM channel_groups WHERE id = ?"
	if !s.IsSQLite() {
		q += " FOR UPDATE"
	}
	err := s.queryRowTx(ctx, tx, q, id).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return model.ErrChannelGroupNotFound
	}
	return err
}

/**
 * @brief 批量修改渠道标签，不改路由与运行状态。
 * @param ctx 数据库操作上下文
 * @param ids 渠道编号列表
 * @param groupID 目标分组，0 表示取消分组
 * @return 受影响行数，空列表返回零。
 * @return 分组不存在返回 model.ErrChannelGroupNotFound，编号为负或写入失败时返回错误。
 */
func (s *SQLStore) BatchUpdateChannelGroup(ctx context.Context, ids []int64, groupID int64) (int64, error) {
	if len(ids) == 0 {
		return 0, nil
	}
	if groupID < 0 {
		return 0, errors.New("group_id must be >= 0")
	}
	placeholders := make([]string, 0, len(ids))
	args := make([]any, 0, len(ids)+2)
	args = append(args, groupID, timeToUnix(time.Now()))
	for _, id := range ids {
		if id <= 0 {
			continue
		}
		placeholders = append(placeholders, "?")
		args = append(args, id)
	}
	if len(placeholders) == 0 {
		return 0, nil
	}

	query := fmt.Sprintf("UPDATE channels SET group_id = ?, updated_at = ? WHERE id IN (%s)", strings.Join(placeholders, ","))
	var n int64
	err := s.WithTransaction(ctx, func(tx *sql.Tx) error {
		if err := s.lockChannelGroup(ctx, tx, groupID); err != nil {
			return err
		}
		result, err := s.execTx(ctx, tx, query, args...)
		if err != nil {
			return err
		}
		n, err = result.RowsAffected()
		return err
	})
	return n, err
}

/**
 * @brief 在副本原子替换分组目录，避免名称互换造成唯一键冲突。
 * @param ctx 同步上下文
 * @param groups SQLite 权威快照
 * @return 事务或序列推进失败时返回数据库错误。
 */
func (s *SQLStore) SyncChannelGroupsReplica(ctx context.Context, groups []*model.ChannelGroup) error {
	return s.WithTransaction(ctx, func(tx *sql.Tx) error {
		if err := s.lockPostgresExplicitIDTable(ctx, tx, "channel_groups"); err != nil {
			return err
		}
		if _, err := s.execTx(ctx, tx, "DELETE FROM channel_groups"); err != nil {
			return err
		}
		for _, g := range groups {
			if _, err := s.execTx(ctx, tx, "INSERT INTO channel_groups(id,name,description,color,created_at,updated_at) VALUES(?,?,?,?,?,?)", g.ID, g.Name, g.Description, g.Color, g.CreatedAt.UnixMilli(), g.UpdatedAt.UnixMilli()); err != nil {
				return err
			}
		}
		return s.syncPostgresIDSequence(ctx, tx, "channel_groups")
	})
}

/**
 * @brief 与 CSV 渠道写入共用事务，同名分组保留原说明与颜色。
 * @param ctx 请求上下文
 * @param tx 导入事务
 * @param name 已校验的名称
 * @return 目标分组编号，失败为零
 * @return 建组或读取编号失败时透传数据库错误
 */
func (s *SQLStore) importChannelGroup(ctx context.Context, tx *sql.Tx, name string) (int64, error) {
	q := "INSERT INTO channel_groups(name,created_at,updated_at) VALUES(?,?,?)"
	if s.supportsONConflict() {
		q += " ON CONFLICT(name) DO NOTHING"
	} else {
		q += " ON DUPLICATE KEY UPDATE id=id"
	}
	now := time.Now().UnixMilli()
	if _, err := s.execTx(ctx, tx, q, name, now, now); err != nil {
		return 0, err
	}
	var id int64
	q = "SELECT id FROM channel_groups WHERE name=?"
	if !s.IsSQLite() {
		q += " FOR UPDATE"
	}
	err := s.queryRowTx(ctx, tx, q, name).Scan(&id)
	return id, err
}
