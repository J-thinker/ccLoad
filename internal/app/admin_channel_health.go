package app

import (
	"cmp"
	"math"
	"net/http"
	"slices"
	"strconv"
	"time"

	"ccLoad/internal/model"

	"github.com/gin-gonic/gin"
)

/**
 * @brief 窗口内按渠道累计的代理请求，排除取消请求。
 */
type healthWindow struct {
	success int ///< 2xx 请求数
	total   int ///< 所有非 499 请求数
}

/**
 * @brief 计算跨模型加权成功率。
 * @return 无流量返回正无穷，仅用于阈值比较，输出时为 null
 */
func (w healthWindow) rate() float64 {
	if w.total == 0 {
		return math.Inf(1)
	}
	return float64(w.success) / float64(w.total)
}

/**
 * @brief 按请求量折减小样本失败率，等价于失败率 × 请求数 / (请求数 + 20)。
 * @return 严重分；无流量返回 -1，排在有请求且全成功的渠道之后
 */
func (w healthWindow) severity() float64 {
	if w.total == 0 {
		return -1
	}
	return float64(w.total-w.success) / (float64(w.total) + 20)
}

/**
 * @brief 仅用于管理和运维巡检的渠道级统计视图。
 */
type channelHealthQuery struct {
	issuesOnly bool                   ///< 仅保留窗口失败或当前状态异常的渠道
	below      *float64               ///< 成功率严格上界，nil 不过滤
	limit      int                    ///< 最多返回渠道数，零不截断
	windows    map[int64]healthWindow ///< 按渠道 ID 汇总，不修改统计缓存
}

/**
 * @brief 获取轻量代理统计，不查询逐模型最近消息、RPM 或时间线。
 * @param c 仪表盘请求；普通令牌身份无权查看渠道运行状态
 */
func (s *Server) handleChannelHealth(c *gin.Context) {
	identity, _ := WebIdentityFromContext(c)
	if !isSkill(c) && identity.Role != model.WebRoleAdmin {
		RespondErrorMsg(c, http.StatusForbidden, "channel health requires admin or skill access")
		return
	}
	var q channelHealthQuery
	switch c.DefaultQuery("issues_only", "0") {
	case "1":
		q.issuesOnly = true
	case "0":
	default:
		RespondErrorMsg(c, 400, "issues_only must be 0 or 1")
		return
	}
	if raw, ok := c.GetQuery("below"); ok {
		v, err := strconv.ParseFloat(raw, 64)
		if err != nil || math.IsNaN(v) || v < 0 || v > 1 {
			RespondErrorMsg(c, 400, "below must be between 0 and 1")
			return
		}
		q.below = &v
	}
	if raw, ok := c.GetQuery("limit"); ok {
		v, err := strconv.Atoi(raw)
		if err != nil || v <= 0 {
			RespondErrorMsg(c, 400, "limit must be a positive integer")
			return
		}
		q.limit = v
	}
	params := ParsePaginationParams(c)
	start, end := params.GetTimeRange()
	filter := BuildLogFilter(c)
	filter.LogSource = model.LogSourceProxy
	stats, err := s.statsCache.GetStatsLite(c.Request.Context(), start, end, &filter)
	if err != nil {
		RespondError(c, http.StatusInternalServerError, err)
		return
	}
	q.windows = make(map[int64]healthWindow)
	for _, row := range stats {
		if row.ChannelID == nil {
			continue
		}
		id := int64(*row.ChannelID)
		w := q.windows[id]
		w.success += row.Success
		w.total += row.Total
		q.windows[id] = w
	}
	s.respondChannelList(c, &q)
}

/**
 * @brief 先筛异常和成功率，再按严重分降序、渠道 ID 升序截取；无样本仅凭状态入选异常。
 * @param cfgs 已按分组、模型等条件筛选的渠道
 * @param cooldowns 渠道、Key 和模型冷却快照
 * @param keys 渠道 Key 禁用状态
 * @param now 判定冷却的时间点
 * @return 截取后的渠道列表
 * @return 截取前的匹配总数
 */
func (q *channelHealthQuery) selectChannels(cfgs []*model.Config, cooldowns channelCooldownSnapshot, keys map[int64][]*model.APIKey, now time.Time) ([]*model.Config, int) {
	rows := filterConfigs(cfgs, func(cfg *model.Config) bool {
		w := q.windows[cfg.ID]
		if q.below != nil && w.rate() >= *q.below {
			return false
		}
		if !q.issuesOnly || w.success < w.total || !cfg.Enabled || cooldowns.hasActiveCooldown(cfg.ID, now) {
			return true
		}
		return slices.ContainsFunc(keys[cfg.ID], func(k *model.APIKey) bool { return k.Disabled || k.AutoDisabled })
	})
	slices.SortFunc(rows, func(a, b *model.Config) int {
		return cmp.Or(cmp.Compare(q.windows[b.ID].severity(), q.windows[a.ID].severity()), cmp.Compare(a.ID, b.ID))
	})
	count := len(rows)
	if q.limit > 0 {
		rows = rows[:min(count, q.limit)]
	}
	return rows, count
}
