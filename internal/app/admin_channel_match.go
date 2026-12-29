package app

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"ccLoad/internal/model"

	"github.com/gin-gonic/gin"
)

/**
 * @brief 普通渠道匹配按站点和完整路径区分租户，不将精确转发端点当作基础地址。
 * @param raw 已配置地址或待匹配的基础地址
 * @return 规范化地址；无效时为空
 * @return 仅含协议、主机与端口的命名依据，不暴露路径凭据
 */
func channelMatchURL(raw string) (string, string) {
	u, err := url.Parse(raw)
	if err != nil || u.User != nil || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") || strings.ContainsAny(raw, "?#") {
		return "", ""
	}
	host := strings.ToLower(u.Host)
	if u.Scheme == "https" {
		host = strings.TrimSuffix(host, ":443")
	} else {
		host = strings.TrimSuffix(host, ":80")
	}
	origin := u.Scheme + "://" + host
	path := strings.TrimSuffix(strings.TrimRight(u.EscapedPath(), "/"), "/v1")
	return origin + strings.TrimRight(path, "/"), origin
}

/**
 * @brief 批量定位普通渠道，仅返回命中输入的零基下标，含停用渠道及停用 Key。
 * @param c POST 的 JSON 含 urls、api_keys 字符串数组；凭据不进入查询串
 * @note 不展开模型目录；任一快照读取失败时拒绝提供可能导致误建的部分结果。
 */
func (s *Server) handleChannelMatch(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	var req struct {
		URLs []string `json:"urls"`     ///< 已去重的基础地址
		Keys []string `json:"api_keys"` ///< 已去重的明文输入，仅用于精确比较
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 4<<20)
	if c.ShouldBindJSON(&req) != nil || len(req.URLs)+len(req.Keys) == 0 {
		RespondErrorMsg(c, 400, "expected urls or api_keys")
		return
	}
	urls, keys := map[string]int{}, map[string]int{}
	for i, raw := range req.URLs {
		base, _ := channelMatchURL(raw)
		if _, ok := urls[base]; ok || base == "" {
			RespondErrorMsg(c, 400, "invalid or repeated URL")
			return
		}
		urls[base] = i
	}
	for i, key := range req.Keys {
		if _, ok := keys[key]; ok || strings.TrimSpace(key) == "" {
			RespondErrorMsg(c, 400, "invalid or repeated key")
			return
		}
		keys[key] = i
	}
	ctx := c.Request.Context()
	cfgs, err := s.store.ListConfigsForHealth(ctx, "")
	if err != nil {
		RespondErrorMsg(c, 500, "cannot read channels")
		return
	}
	var stored map[int64][]*model.APIKey
	if len(keys) > 0 {
		stored, err = s.store.GetAllAPIKeys(ctx)
		if err != nil {
			RespondErrorMsg(c, 500, "cannot read keys")
			return
		}
	}
	used := make(map[string]bool, len(cfgs))
	rows := make([]gin.H, 0)
	for _, cfg := range cfgs {
		used[strings.ToLower(strings.TrimSpace(cfg.Name))] = true
		if cfg.GetAuthType() != model.AuthTypeAPIKey {
			continue
		}
		ui, ki := []int{}, []int{}
		for _, entry := range cfg.URLs {
			base, _ := channelMatchURL(entry.URL)
			if i, ok := urls[base]; ok && !entry.Exact {
				ui = append(ui, i)
			}
		}
		for _, key := range stored[cfg.ID] {
			if i, ok := keys[key.APIKey]; ok {
				ki = append(ki, i)
			}
		}
		if len(ui)+len(ki) > 0 {
			rows = append(rows, gin.H{"id": cfg.ID, "name": cfg.Name, "priority": cfg.Priority, "enabled": cfg.Enabled, "group_id": cfg.GroupID, "url_indexes": ui, "key_indexes": ki})
		}
	}
	// 仅用主机生成建议名，不能把可能含凭据的路径写入渠道名。
	names := make([]string, len(req.URLs))
	next := map[string]int{}
	for i, raw := range req.URLs {
		_, origin := channelMatchURL(raw)
		_, host, _ := strings.Cut(origin, "://")
		host = host[:min(175, len(host))]
		name := host
		for used[name] {
			next[host]++
			name = fmt.Sprintf("%s (%d)", host, next[host]+1)
		}
		names[i], used[name] = name, true
	}
	RespondJSON(c, 200, gin.H{"suggested_names": names, "url_count": len(urls), "key_count": len(keys), "matches": rows})
}
