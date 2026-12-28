package app

import (
	"cmp"
	"database/sql"
	"errors"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"ccLoad/internal/model"
)

/**
 * @brief 添加时间巡检的固定窗口与分页，零渠道 ID 仅用于明确的跨渠道查询。
 */
type additionQuery struct {
	kind          string ///< channels 或 keys
	from, to      int64  ///< 闭区间 Unix 秒
	id            int64  ///< 单渠道目标
	limit, offset int    ///< 页大小和起始行
}

/**
 * @brief 严格校验窗口、目标和允许的组合，不能忽略未实现的筛选。
 * @param raw 原始查询串
 * @return 解析后的窗口，失败时不可用
 * @return 参数完整且无重复时为真
 */
func parseAdditionQuery(raw string) (additionQuery, bool) {
	v, err := url.ParseQuery(raw)
	q := additionQuery{kind: v.Get("kind"), limit: 50}
	if err != nil || (q.kind != "keys" && q.kind != "channels") || !v.Has("created_from") || !v.Has("created_to") {
		return q, false
	}
	for name, values := range v {
		value := values[0]
		if len(values) != 1 || strings.TrimSpace(value) == "" {
			return q, false
		}
		switch name {
		case "kind":
		case "created_from", "created_to", "limit", "offset", "group_id", "channel_id":
			n, err := strconv.ParseUint(value, 10, 53)
			if err != nil {
				return q, false
			}
			switch name {
			case "created_from":
				q.from = int64(n)
			case "created_to":
				q.to = int64(n)
			case "limit":
				if n < 1 || n > 200 {
					return q, false
				}
				q.limit = int(n)
			case "offset":
				if n > uint64(^uint(0)>>1) {
					return q, false
				}
				q.offset = int(n)
			case "channel_id":
				if q.kind != "keys" || n == 0 {
					return q, false
				}
				q.id = int64(n)
			case "group_id":
				if q.kind != "channels" {
					return q, false
				}
			}
		case "all":
			if q.kind != "keys" || value != "true" {
				return q, false
			}
		case "status":
			if q.kind != "channels" || (value != "enabled" && value != "disabled") {
				return q, false
			}
		case "auth_type":
			if q.kind != "channels" || (value != "all" && model.NormalizeAuthType(value) == "") {
				return q, false
			}
		case "model":
			if q.kind != "channels" {
				return q, false
			}
		default:
			return q, false
		}
	}
	return q, q.from <= q.to && (q.kind != "keys" || v.Has("all") == (q.id == 0))
}

/**
 * @brief 只返回添加摘要和经确认的查询范围，两种管理密钥共享同一投影。
 * @param c 管理路由上下文，写入 JSON 响应
 */
func (s *Server) handleChannelAdditions(c *gin.Context) {
	q, ok := parseAdditionQuery(c.Request.URL.RawQuery)
	if !ok {
		RespondErrorMsg(c, 400, "invalid channel additions query")
		return
	}
	ctx := c.Request.Context()
	data := gin.H{"kind": q.kind, "created_from": q.from, "created_to": q.to, "limit": q.limit, "offset": q.offset}
	if q.kind == "keys" {
		items, total, auth, err := s.store.ListKeyAdditions(ctx, q.id, q.from, q.to, q.limit, q.offset)
		if errors.Is(err, sql.ErrNoRows) {
			RespondErrorWithData(c, 404, "channel not found", gin.H{"code": "channel_not_found"})
			return
		}
		if err != nil {
			RespondErrorMsg(c, 500, "cannot read key additions")
			return
		}
		if q.id != 0 {
			data["channel_id"], data["auth_type"] = q.id, auth
		} else {
			data["all"] = true
		}
		data["items"], data["total"] = items, total
	} else {
		cfgs, err := s.store.ListConfigsForHealth(ctx, strings.TrimSpace(c.Query("model")))
		if err != nil {
			RespondErrorMsg(c, 500, "cannot read channel additions")
			return
		}
		cfgs = filterConfigs(cfgs, func(cfg *model.Config) bool {
			sec := cfg.CreatedAt.Unix()
			return sec > 0 && sec >= q.from && sec <= q.to
		})
		cfgs = applyChannelListFilters(cfgs, c, channelCooldownSnapshot{}, time.Time{}, nil)
		slices.SortFunc(cfgs, func(a, b *model.Config) int {
			return cmp.Or(cmp.Compare(b.CreatedAt.Unix(), a.CreatedAt.Unix()), cmp.Compare(a.ID, b.ID))
		})
		page := cfgs[min(q.offset, len(cfgs)):]
		page = page[:min(q.limit, len(page))]
		items := make([]gin.H, 0, len(page))
		for _, cfg := range page {
			items = append(items, gin.H{"id": cfg.ID, "name": cfg.Name, "auth_type": cfg.GetAuthType(), "group_id": cfg.GroupID, "enabled": cfg.Enabled, "created_at": cfg.CreatedAt.Unix()})
		}
		data["items"], data["total"] = items, len(cfgs)
	}
	RespondJSON(c, 200, data)
}
