package sql

import (
	"context"
	"database/sql"
	"reflect"
	"slices"
	"time"

	"ccLoad/internal/model"
)

/**
 * @brief 仅查找由迁移改名的渠道，不把独立的同地址渠道当作副本。
 * @param ctx 查询上下文
 * @return 渠道编号到来源名的映射
 * @return 查询或扫描失败时返回错误
 */
func (s *SQLStore) MigrationSources(ctx context.Context) (map[int64]string, error) {
	rows, err := s.QueryContext(ctx, `SELECT id,migration_source FROM channels WHERE migration_source <> ''`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	out := map[int64]string{}
	for rows.Next() {
		var id int64
		var name string
		if err := rows.Scan(&id, &name); err != nil {
			return nil, err
		}
		out[id] = name
	}
	return out, rows.Err()
}

/**
 * @brief 锁定目标并复核完整快照，只插入新 Key；模型无增量时不重写。
 * @param ctx 写入上下文
 * @param tx 整批共享的事务
 * @param row 含目标快照、合并后模型以及增量 Key 的计划
 * @return 快照过期、查询或写入失败时返回错误，调用方回滚整批
 */
func (s *SQLStore) appendMigrationTx(ctx context.Context, tx *sql.Tx, row *model.ChannelWithKeys) error {
	id := row.Expected.ID
	current, err := s.loadConfigSnapshotForUpdate(ctx, tx, id)
	if err != nil {
		return err
	}
	q := apiKeysByChannelQuery
	if s.supportsRowLock() {
		q += " FOR UPDATE"
	}
	rows, err := s.queryTx(ctx, tx, q, id)
	if err != nil {
		return err
	}
	keys, err := scanAPIKeys(rows)
	_ = rows.Close()
	if err != nil {
		return err
	}
	current.KeyCount = row.Expected.KeyCount
	if !reflect.DeepEqual(current, row.Expected) || !slices.EqualFunc(keys, row.ExpectedKeys, func(a, b *model.APIKey) bool { return reflect.DeepEqual(a, b) }) {
		return model.ErrChannelEditConflict
	}
	if len(row.Config.ModelEntries) != len(current.ModelEntries) {
		if err := s.saveModelEntriesTx(ctx, tx, id, row.Config.ModelEntries); err != nil {
			return err
		}
	}
	added := make([]*model.APIKey, len(row.APIKeys))
	for i := range row.APIKeys {
		added[i] = &row.APIKeys[i]
		added[i].ChannelID = id
	}
	if err := s.createAPIKeysBatchTx(ctx, tx, added); err != nil {
		return err
	}
	_, err = s.execTx(ctx, tx, `UPDATE channels SET updated_at=? WHERE id=?`, timeToUnix(time.Now()), id)
	return err
}
