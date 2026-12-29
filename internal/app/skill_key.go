package app

import (
	"crypto/rand"
	"encoding/hex"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gin-gonic/gin"

	"ccLoad/internal/model"
	"ccLoad/internal/util"
)

/**
 * @brief 区分运维密钥与管理员密钥、代理令牌及网页登录会话。
 */
const skillKeyPrefix = "ccskill_"

/**
 * @brief 只认可中间件已验证的运维身份，不从请求参数推断权限。
 * @param c 请求上下文
 * @return 是否应使用运维响应投影。
 */
func isSkill(c *gin.Context) bool { return c.GetBool("skillKey") }

/**
 * @brief 在网页登录和管理密钥分流前按方法与路由模板授权，新增接口默认拒绝。
 * @param c 管理或仪表盘请求
 * @note 运维身份不创建管理员会话。
 */
func (s *AuthService) authorizeSkill(c *gin.Context) {
	key := c.GetHeader("X-Admin-API-Key")
	if !strings.HasPrefix(key, skillKeyPrefix) {
		return
	}
	c.Header("Cache-Control", "no-store")
	valid, err := s.store.UseSkillKey(c.Request.Context(), model.HashToken(key))
	if err != nil {
		RespondErrorMsg(c, 503, "authorization backend unavailable")
		c.Abort()
		return
	}
	if !valid {
		RespondErrorMsg(c, 401, "invalid skill API key")
		c.Abort()
		return
	}
	switch c.Request.Method + " " + c.FullPath() {
	case "GET /admin/channel-additions",
		"POST /admin/channel-match",
		"GET /admin/channels",
		"GET /admin/channels/:id",
		"GET /admin/channels/:id/keys",
		"GET /admin/channel-groups",
		"GET /dashboard/stats",
		"GET /dashboard/logs",
		"POST /admin/channels",
		"POST /admin/channels/import",
		"POST /admin/channels/:id/test",
		"POST /admin/channels/:id/keys",
		"POST /admin/channels/:id/keys-restore-auto",
		"POST /admin/channels/batch-enabled",
		"POST /admin/channels/batch-clear-cooldowns",
		"POST /admin/channel-groups":
		c.Set("skillKey", true)
	default:
		RespondErrorMsg(c, 403, "not allowed with a skill API key")
		c.Abort()
	}
}

/**
 * @brief 仅对已通过运维路由白名单的请求跳过常规认证，不授予管理员身份。
 * @param next 非运维请求的认证中间件
 * @return 在 authorizeSkill 之后使用的认证分流中间件
 */
func withSkillKey(next gin.HandlerFunc) gin.HandlerFunc {
	return func(c *gin.Context) {
		if isSkill(c) {
			c.Next()
			return
		}
		next(c)
	}
}

/**
 * @brief 仅允许管理员网页会话管理运维密钥，明文只在插入成功时返回一次。
 * @param c 已验证的网页请求
 */
func (s *Server) handleSkillKeys(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	ctx := c.Request.Context()
	switch c.Request.Method {
	case http.MethodPost:
		var req struct {
			Name string `json:"name"`
		}
		if c.ShouldBindJSON(&req) != nil || strings.TrimSpace(req.Name) == "" || utf8.RuneCountInString(req.Name) > 100 {
			RespondErrorMsg(c, 400, "invalid skill key name")
			return
		}
		var b [48]byte
		_, _ = rand.Read(b[:])
		key := skillKeyPrefix + hex.EncodeToString(b[:32])
		k := model.SkillKey{ID: hex.EncodeToString(b[32:]), Name: strings.TrimSpace(req.Name), Mask: skillKeyPrefix + "***" + key[len(key)-3:], GeneratedAt: time.Now().Unix()}
		if err := s.store.CreateSkillKey(ctx, k, model.HashToken(key)); err != nil {
			RespondErrorMsg(c, 500, "cannot save skill key")
			return
		}
		RespondJSON(c, 200, struct {
			model.SkillKey
			Key string `json:"key"`
		}{k, key})
	case http.MethodDelete:
		if err := s.store.RevokeSkillKey(ctx, c.Param("id")); err != nil {
			RespondErrorMsg(c, 500, "cannot revoke skill key")
			return
		}
		RespondJSON(c, 200, gin.H{"ok": true})
	default:
		keys, err := s.store.ListSkillKeys(ctx)
		if err != nil {
			RespondErrorMsg(c, 500, "cannot list skill keys")
			return
		}
		RespondJSON(c, 200, keys)
	}
}

/**
 * @brief 新渠道不能超过现有最高优先级；空库以默认优先级零启动。
 * @param configs 当前全部渠道（含停用）
 * @return 优先级上限，保留全负数配置。
 */
func skillPriorityLimit(configs []*model.Config) int {
	limit := 0
	for i, cfg := range configs {
		if i == 0 || cfg.Priority > limit {
			limit = cfg.Priority
		}
	}
	return limit
}

/**
 * @brief 按字段构造运维视图，排除 URL、请求规则、账号和凭据。
 * @param ch 已补充运行状态的渠道
 * @return 渠道基本属性、模型名、冷却与到期时间。
 */
func skillChannel(ch ChannelWithCooldown) gin.H {
	names, count := ch.ModelPreview, ch.ModelCount
	if names == nil {
		names, count = channelRequestNames(ch.ModelEntries, len(ch.ModelEntries))
	}
	view := channelStatusView(ch)
	view["model_preview"], view["model_count"] = names, count
	return view
}

/**
 * @brief 巡检与运维列表共用状态白名单，不展开模型目录或地址。
 * @param ch 已补充运行状态的渠道
 * @return 不含凭据的渠道状态
 */
func channelStatusView(ch ChannelWithCooldown) gin.H {
	view := gin.H{
		"id": ch.ID, "name": ch.Name, "group_id": ch.GroupID, "group_name": ch.GroupName,
		"auth_type": ch.GetAuthType(), "enabled": ch.Enabled, "priority": ch.Priority,
		"effective_priority": ch.EffectivePriority, "success_rate": ch.SuccessRate,
		"cooldown_until": ch.CooldownUntil, "key_count": ch.KeyCount,
		"key_cooldowns": ch.KeyCooldowns, "model_cooldowns": ch.ModelCooldowns,
		"oauth_expires_at":                ch.OAuthExpiresAt,
		"codex_subscription_active_until": ch.CodexSubscriptionActiveUntil,
		"codex_requires_reauthorization":  ch.CodexRequiresReauthorization,
	}
	if ch.Reachability != nil {
		urls := make([]gin.H, 0, len(ch.Reachability.URLs))
		for _, u := range ch.Reachability.URLs {
			urls = append(urls, gin.H{"status": u.Status, "latency_ms": u.LatencyMS, "checked_at": u.CheckedAt, "consecutive_failures": u.ConsecutiveFailures})
		}
		view["reachability"] = gin.H{"urls": urls}
	}
	return view
}

/**
 * @brief 忽略渠道内已有及批内重复的 Key，并发索引冲突时整批失败。
 * @param c 包含 api_keys 字符串数组的请求
 * @note 仅执行 INSERT，成功后刷新渠道和密钥缓存。
 */
func (s *Server) appendChannelKeys(c *gin.Context) {
	id, err := ParseInt64Param(c, "id")
	var req struct {
		Keys []string `json:"api_keys"`
	}
	if err != nil || c.ShouldBindJSON(&req) != nil || len(req.Keys) == 0 {
		RespondErrorMsg(c, 400, "expected api_keys")
		return
	}
	ctx := c.Request.Context()
	cfg, err := s.store.GetConfig(ctx, id)
	if err != nil {
		RespondErrorMsg(c, 404, "channel not found")
		return
	}
	if !model.UsesAPIKeyCredentials(cfg.GetAuthType()) {
		RespondErrorMsg(c, 403, "API key channel required")
		return
	}
	keys, err := s.store.GetAPIKeys(ctx, id)
	if err != nil {
		RespondError(c, 500, err)
		return
	}
	next := 0
	seen := make(map[string]bool, len(keys)+len(req.Keys))
	for _, k := range keys {
		seen[k.APIKey] = true
		next = max(next, k.KeyIndex+1)
	}
	added := make([]*model.APIKey, 0, len(req.Keys))
	now := model.JSONTime{Time: time.Now()}
	for _, raw := range req.Keys {
		key := strings.TrimSpace(raw)
		if key == "" || strings.ContainsAny(key, " \r\n\t") || util.IsMaskedAPIKey(key) {
			RespondErrorMsg(c, 400, "invalid API key")
			return
		}
		if seen[key] {
			continue
		}
		seen[key] = true
		added = append(added, &model.APIKey{ChannelID: id, KeyIndex: next + len(added), APIKey: key, KeyStrategy: channelKeyStrategy(keys), CostMultiplier: 1, CreatedAt: now, UpdatedAt: now})
	}
	result := gin.H{"added": len(added), "duplicates": len(req.Keys) - len(added)}
	if len(added) == 0 {
		RespondJSON(c, 200, result)
		return
	}
	if err := s.store.CreateAPIKeysBatch(ctx, added); err != nil {
		RespondErrorMsg(c, 409, "cannot append keys")
		return
	}
	s.invalidateChannelRelatedCache(id)
	if cache := s.getChannelCache(); cache != nil {
		cache.RefreshChannelKeyCount(ctx, id)
	}
	RespondJSON(c, 200, result)
}

/**
 * @brief 运维测试不返回可能包含上游凭据的错误详情。
 * @param c 测试上下文
 * @param err 认证错误
 * @return 对当前身份安全的提示。
 */
func channelTestAuthError(c *gin.Context, err error) string {
	if isSkill(c) {
		return "credential unavailable"
	}
	return err.Error()
}
