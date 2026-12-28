package app

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/gin-gonic/gin"

	"ccLoad/internal/model"
)

/**
 * @brief 管理员离线迁移文件；凭据只在此格式中明文出现。
 */
type migrationFile struct {
	Version  int                `json:"version"`  ///< 不兼容版本拒绝导入。
	Channels []migrationChannel `json:"channels"` ///< 有序渠道。
}

/**
 * @brief 独立携带普通 API 不序列化的凭证，分组按名称迁移。
 */
type migrationChannel struct {
	Config     *model.Config  `json:"config"`                     ///< 完整渠道配置。
	GroupName  string         `json:"group_name,omitempty"`       ///< 分组名。
	Credential string         `json:"oauth_credential,omitempty"` ///< OAuth 或管理账户封套。
	Keys       []migrationKey `json:"api_keys"`                   ///< 有序密钥。
}

/**
 * @brief 迁移时保留自动停用状态所需的计数器。
 */
type migrationKey struct {
	model.APIKey          ///< 包含权限、倍率、冷却及备注。
	CredentialStrikes int `json:"credential_strikes"` ///< 认证失败次数。
	ForbiddenStrikes  int `json:"forbidden_strikes"`  ///< 禁止访问次数。
}

/**
 * @brief 按记录校验，格式错误不向报告回显原文。
 * @param c 文件请求
 * @param raw 上传的原始内容
 */
func (s *Server) importMigrationJSON(c *gin.Context, raw []byte) {
	var file migrationFile
	if json.Unmarshal(raw, &file) != nil || file.Version != 1 || len(file.Channels) == 0 {
		RespondErrorMsg(c, 400, "无效的渠道迁移文件或版本")
		return
	}
	summary := ChannelImportSummary{Rows: make([]channelImportRow, len(file.Channels))}
	var channels []*model.ChannelWithKeys
	var indices []int
	for i, src := range file.Channels {
		row := &summary.Rows[i]
		row.Line = i + 1
		ch := src.validate(isSkill(c))
		if ch == nil {
			row.Status = "failed"
			row.Error = "invalid channel"
			summary.Skipped++
			continue
		}
		channels = append(channels, ch)
		indices = append(indices, i)
	}
	s.runMigration(c, raw, channels, indices, &summary)
}

/**
 * @brief 按管理端相同规则校验 JSON，忽略来源库主键。
 * @param skill 是否为受限身份
 * @return 规范化后待合并的记录；非法配置或越权时为 nil
 * @note 原地规范化输入配置。
 */
func (src migrationChannel) validate(skill bool) *model.ChannelWithKeys {
	cfg := src.Config
	if cfg == nil {
		return nil
	}
	cfg.ID, cfg.GroupID, cfg.KeyCount = 0, 0, 0
	cfg.Name = strings.TrimSpace(cfg.Name)
	cfg.AuthType = model.NormalizeAuthType(cfg.AuthType)
	if cfg.AuthType == "" || cfg.CostMultiplier < 0 || cfg.DailyCostLimit < 0 || skill && (cfg.AuthType != model.AuthTypeAPIKey || src.Credential != "") {
		return nil
	}
	group := model.ChannelGroup{Name: src.GroupName}
	if group.Name != "" && group.Normalize() != nil {
		return nil
	}
	cfg.OAuthCredential = src.Credential
	if cfg.UsesOAuth() {
		if len(src.Keys) != 0 {
			return nil
		}
		if _, err := normalizeCSVImportOAuthCredential(cfg.AuthType, src.Credential); err != nil {
			return nil
		}
	} else if src.Credential != "" {
		if _, err := model.ParseChannelManagementEnvelope(src.Credential); cfg.AuthType != model.AuthTypeAPIKey || err != nil {
			return nil
		}
	}
	if cfg.NormalizeScheduledCheckSchedule() != nil || cfg.NormalizeReachabilitySettings(cfg.AuthType) != nil {
		return nil
	}
	req := ChannelRequest{
		Name:                          cfg.Name,
		AuthType:                      cfg.AuthType,
		URLs:                          cfg.URLs,
		Models:                        cfg.ModelEntries,
		Weight:                        &cfg.Weight,
		RPMLimit:                      cfg.RPMLimit,
		MaxConcurrency:                cfg.MaxConcurrency,
		SameChannelRetries:            cfg.SameChannelRetries,
		ProtocolTransformMode:         cfg.ProtocolTransformMode,
		ScheduledCheckModel:           cfg.ScheduledCheckModel,
		ScheduledCheckEnabled:         cfg.ScheduledCheckEnabled,
		ScheduledCheckStartTime:       &cfg.ScheduledCheckStartTime,
		ScheduledCheckIntervalMinutes: &cfg.ScheduledCheckIntervalMinutes,
		ReachabilityEnabled:           &cfg.ReachabilityEnabled,
		ReachabilityIntervalMinutes:   &cfg.ReachabilityIntervalMinutes,
		CustomRequestRules:            cfg.CustomRequestRules,
		CooldownDetectionRules:        cfg.CooldownDetectionRules,
		ProxyURL:                      cfg.ProxyURL,
		AvailableTimeStart:            cfg.AvailableTimeStart,
		AvailableTimeEnd:              cfg.AvailableTimeEnd,
	}
	ch := &model.ChannelWithKeys{Config: cfg, GroupName: group.Name}
	for _, srcKey := range src.Keys {
		k := srcKey.APIKey
		k.ID, k.ChannelID = 0, 0
		k.APIKey = strings.TrimSpace(k.APIKey)
		k.CredentialStrikes, k.ForbiddenStrikes = srcKey.CredentialStrikes, srcKey.ForbiddenStrikes
		if k.KeyStrategy == "" {
			k.KeyStrategy = model.KeyStrategySequential
		}
		if k.APIKey == "" || !model.IsValidKeyStrategy(k.KeyStrategy) || k.CredentialStrikes < 0 || k.CredentialStrikes > 3 || k.ForbiddenStrikes < 0 || k.ForbiddenStrikes > 3 {
			return nil
		}
		req.APIKeys = append(req.APIKeys, ChannelAPIKeyRequest{
			APIKey:          k.APIKey,
			Note:            k.Note,
			AllowedModels:   k.AllowedModels,
			DetectedModels:  k.DetectedModels,
			ModelScopeEmpty: k.ModelScopeEmpty,
			Priority:        &k.Priority,
			Weight:          &k.Weight,
			CostMultiplier:  &k.CostMultiplier,
		})
		ch.APIKeys = append(ch.APIKeys, k)
	}
	if req.validateChannel(!skill) != nil {
		return nil
	}
	cfg.URLs, cfg.ModelEntries, cfg.ProtocolTransformMode = req.URLs, req.Models, req.ProtocolTransformMode
	cfg.ProxyURL = req.ProxyURL
	for i, k := range req.APIKeys {
		ch.APIKeys[i].AllowedModels = k.AllowedModels
		ch.APIKeys[i].DetectedModels = k.DetectedModels
	}
	return ch
}

/**
 * @brief 比较地址集合和认证身份；无账号标识时只相信相同凭据。
 * @param a 目标配置
 * @param b 来源配置
 * @return 是否允许合并
 */
func sameMigrationTarget(a, b *model.Config) bool {
	if a.GetAuthType() != b.GetAuthType() {
		return false
	}
	x, y := a.GetURLs(), b.GetURLs()
	slices.Sort(x)
	slices.Sort(y)
	if !slices.Equal(x, y) {
		return false
	}
	if !a.UsesOAuth() || a.OAuthCredential == b.OAuthCredential {
		return true
	}
	var left, right map[string]json.RawMessage
	if json.Unmarshal([]byte(a.OAuthCredential), &left) != nil || json.Unmarshal([]byte(b.OAuthCredential), &right) != nil {
		return false
	}
	known := false
	for _, field := range []string{"site", "base_url", "enterprise_id", "project_id", "oauth_type", "account_id", "account_uuid", "user_id", "uid", "sub", "email", "email_address"} {
		v := string(left[field])
		if v != string(right[field]) {
			return false
		}
		switch field {
		case "account_id", "account_uuid", "user_id", "uid", "sub", "email", "email_address":
			known = known || v != "" && v != `""` && v != "null"
		}
	}
	return known
}

/**
 * @brief 每个目标只建立一次索引，文件内重复行也复用同一计划。
 */
type migrationTarget struct {
	change *model.ChannelWithKeys                        ///< 仅含新增 Key 和最终模型目录。
	models map[model.ModelEntryIdentity]model.ModelEntry ///< 按模型和重定向目标区分变体。
	keys   map[string]model.APIKey                       ///< 不按导出时的索引匹配。
	next   int                                           ///< 最大目标索引加一。
	queued bool                                          ///< 同一目标只写入一次。
}

/**
 * @brief 建立增量工作副本，保留原始快照供事务复核。
 * @param ch 已初始化的创建或追加计划
 * @return 索引后的目标
 */
func newMigrationTarget(ch *model.ChannelWithKeys) *migrationTarget {
	t := &migrationTarget{change: ch, models: map[model.ModelEntryIdentity]model.ModelEntry{}, keys: map[string]model.APIKey{}}
	for _, k := range ch.ExpectedKeys {
		t.keys[k.APIKey] = *k
		t.next = max(t.next, k.KeyIndex+1)
	}
	for _, m := range ch.Config.ModelEntries {
		t.models[m.Identity()] = m
	}
	return t
}

/**
 * @brief 只比较持久配置，不返回任何配置值。
 * @param dst 目标配置
 * @param src 来源配置
 * @return 有差异的字段名
 */
func migrationConflicts(dst, src *model.ChannelWithKeys) []string {
	var fields []string
	a, b := reflect.ValueOf(dst.Config).Elem(), reflect.ValueOf(src.Config).Elem()
	for i := 0; i < a.NumField(); i++ {
		name, _, _ := strings.Cut(a.Type().Field(i).Tag.Get("json"), ",")
		switch name {
		case "", "-", "id", "name", "models", "group_id", "key_count", "created_at", "updated_at":
			continue
		}
		if _, present := src.CSVColumns[name]; src.CSVColumns != nil && !present {
			continue
		}
		if !reflect.DeepEqual(a.Field(i).Interface(), b.Field(i).Interface()) {
			fields = append(fields, name)
		}
	}
	if _, ok := src.CSVColumns["group_name"]; (ok || src.CSVColumns == nil) && dst.GroupName != src.GroupName {
		fields = append(fields, "group_name")
	}
	if _, ok := src.CSVColumns["oauth_credential"]; (ok || src.CSVColumns == nil) && dst.Config.OAuthCredential != src.Config.OAuthCredential {
		fields = append(fields, "oauth_credential")
	}
	return fields
}

/**
 * @brief 已存在的 Key 永不更新；受限身份不能追加模型。
 * @param src 已校验记录
 * @param row 只写差异数量和字段名
 * @param skill 是否受限
 * @note 追加到目标工作副本，不修改持久快照。
 */
func (t *migrationTarget) merge(src *model.ChannelWithKeys, row *channelImportRow, skill bool) {
	dst := t.change
	if row.Status == "merge" && !skill {
		row.Conflicts = migrationConflicts(dst, src)
	}
	keyConflict, modelConflict := false, false
	for _, k := range src.APIKeys {
		if old, ok := t.keys[k.APIKey]; ok {
			k.ID, k.ChannelID, k.KeyIndex, k.CreatedAt, k.UpdatedAt = old.ID, old.ChannelID, old.KeyIndex, old.CreatedAt, old.UpdatedAt
			if src.CSVColumns != nil {
				// CSV 无法表达的运行态不属于配置冲突。
				k.Note, k.Disabled, k.CooldownUntil, k.CooldownDurationMs = old.Note, old.Disabled, old.CooldownUntil, old.CooldownDurationMs
				k.CredentialStrikes, k.ForbiddenStrikes, k.AutoDisabled = old.CredentialStrikes, old.ForbiddenStrikes, old.AutoDisabled
				if _, ok := src.CSVColumns["api_key_allowed_models"]; !ok {
					k.AllowedModels = old.AllowedModels
				}
				if _, ok := src.CSVColumns["api_key_detected_models"]; !ok {
					k.DetectedModels = old.DetectedModels
				}
				if _, ok := src.CSVColumns["api_key_model_scope_auto"]; !ok {
					k.ModelScopeAuto = old.ModelScopeAuto
				}
				if _, ok := src.CSVColumns["api_key_model_scope_empty"]; !ok {
					k.ModelScopeEmpty = old.ModelScopeEmpty
				}
				if _, ok := src.CSVColumns["api_key_cost_multipliers"]; !ok {
					k.CostMultiplier = old.CostMultiplier
				}
				if _, ok := src.CSVColumns["api_key_priorities"]; !ok {
					k.Priority = old.Priority
				}
				if _, ok := src.CSVColumns["api_key_weights"]; !ok {
					k.Weight = old.Weight
				}
				if _, ok := src.CSVColumns["key_strategy"]; !ok {
					k.KeyStrategy = old.KeyStrategy
				}
			}
			keyConflict = keyConflict || !reflect.DeepEqual(k, old)
			continue
		}
		k.KeyIndex = t.next
		t.next++
		t.keys[k.APIKey] = k
		dst.APIKeys = append(dst.APIKeys, k)
		row.AddedKeys++
	}
	if skill && row.Status == "merge" {
		return
	}
	for _, m := range src.Config.ModelEntries {
		id := m.Identity()
		if old, ok := t.models[id]; ok {
			modelConflict = modelConflict || !old.Equal(m)
			continue
		}
		t.models[id] = m
		dst.Config.ModelEntries = append(dst.Config.ModelEntries, m)
		row.AddedModels++
	}
	if !skill && keyConflict {
		row.Conflicts = append(row.Conflicts, "api_keys")
	}
	if !skill && modelConflict {
		row.Conflicts = append(row.Conflicts, "models")
	}
}

/**
 * @brief 签名绑定文件、权限、改名和目标快照；进程重启后需要重新预览。
 */
var migrationSecret = []byte(rand.Text())

/**
 * @brief 预览和确认共用规划过程，确认时从库中重读并比较签名。
 * @param c 导入请求，携带可选的改名表和预览签名
 * @param raw 原始上传内容
 * @param channels 已解析的来源记录
 * @param indices 来源记录对应的报告下标
 * @param summary 含解析错误的逐行报告
 * @note 仅确认时写入，一个批次一个事务。
 */
func (s *Server) runMigration(c *gin.Context, raw []byte, channels []*model.ChannelWithKeys, indices []int, summary *ChannelImportSummary) {
	ctx := c.Request.Context()
	skill := isSkill(c)
	var renames map[int]string
	if v := c.PostForm("renames"); v != "" && (json.Unmarshal([]byte(v), &renames) != nil || skill && len(renames) > 0) {
		RespondErrorMsg(c, 400, "无效的改名请求")
		return
	}
	cfgs, err := s.store.ListConfigs(ctx)
	if err != nil {
		RespondErrorMsg(c, 500, "读取渠道失败")
		return
	}
	keys, err := s.store.GetAllAPIKeys(ctx)
	if err != nil {
		RespondErrorMsg(c, 500, "读取密钥失败")
		return
	}
	sources, err := s.store.MigrationSources(ctx)
	if err != nil {
		RespondErrorMsg(c, 500, "读取来源失败")
		return
	}
	groups, err := s.channelGroupIndex(ctx, cfgs)
	if err != nil {
		RespondErrorMsg(c, 500, "读取分组失败")
		return
	}
	sig := hmac.New(sha256.New, migrationSecret)
	sig.Write(raw)
	enc := json.NewEncoder(sig)
	_ = enc.Encode(skill)
	_ = enc.Encode(renames)
	limit := skillPriorityLimit(cfgs)
	if skill {
		_ = enc.Encode(limit)
		summary.Errors = nil
		for i := range summary.Rows {
			if summary.Rows[i].Error != "" {
				summary.Rows[i].Error = "invalid channel"
			}
		}
	}
	names := map[string]*model.Config{}
	aliases := map[string][]*model.Config{}
	targets := map[string]*migrationTarget{}
	for _, cfg := range cfgs {
		names[cfg.Name] = cfg
		if source := sources[cfg.ID]; source != "" {
			aliases[source] = append(aliases[source], cfg)
		}
	}
	reserved := map[string]bool{}
	for _, src := range channels {
		reserved[src.Config.Name] = true
	}
	var batch []*model.ChannelWithKeys
	for i, src := range channels {
		row := &summary.Rows[indices[i]]
		cfg := src.Config
		name := cfg.Name
		row.Reason = ""
		row.Name = name
		if utf8.RuneCountInString(name) > 191 || strings.ContainsAny(name, "\x00\r\n") || skill && (cfg.GetAuthType() != model.AuthTypeAPIKey || cfg.OAuthCredential != "") {
			row.Status = "failed"
			row.Error = "invalid channel"
			summary.Skipped++
			continue
		}
		if skill {
			cfg.Priority = min(cfg.Priority, limit)
		}
		if src.ChannelManagementCheckinSet && cfg.OAuthCredential != "" && !cfg.UsesOAuth() {
			env, e := model.ParseChannelManagementEnvelope(cfg.OAuthCredential)
			if e != nil {
				RespondErrorMsg(c, 400, "无效管理账户")
				return
			}
			env.Settings.DailyCheckinEnabled = src.ChannelManagementCheckinEnabled
			env.Settings.DailyCheckinTime = src.ChannelManagementCheckinTime
			cfg.OAuthCredential, e = env.Marshal()
			if e != nil {
				RespondErrorMsg(c, 400, "无效签到设置")
				return
			}
		}
		existing := names[name]
		row.Status = "create"
		if existing == nil && !skill {
			for _, candidate := range aliases[name] {
				if sameMigrationTarget(candidate, cfg) {
					existing = candidate
					break
				}
			}
		}
		if existing != nil && !sameMigrationTarget(existing, cfg) {
			if skill {
				row.Status = "duplicate"
				row.Reason = "duplicateName"
				summary.Skipped++
				continue
			}
			_ = enc.Encode(existing)
			_ = enc.Encode(existing.OAuthCredential)
			existing = nil
			for _, candidate := range aliases[name] {
				if sameMigrationTarget(candidate, cfg) {
					existing = candidate
					break
				}
			}
			if existing == nil {
				row.Status = "rename"
				cfg.Enabled = false
				proposed, custom := renames[row.Line]
				if !custom {
					for n := 2; ; n++ {
						suffix := fmt.Sprintf(" (%d)", n)
						base := []rune(name)
						proposed = string(base[:min(len(base), 191-len(suffix))]) + suffix
						if names[proposed] == nil && !reserved[proposed] {
							break
						}
					}
				}
				proposed = strings.TrimSpace(proposed)
				if proposed == "" || utf8.RuneCountInString(proposed) > 191 || strings.ContainsAny(proposed, "\x00\r\n") || names[proposed] != nil || reserved[proposed] {
					RespondErrorMsg(c, 400, "新名称无效或已占用")
					return
				}
				cfg.Name = proposed
			}
		}
		var target *migrationTarget
		if existing == nil {
			next := cfg.Clone()
			next.ModelEntries = nil
			next.ID, next.GroupID = 0, 0
			change := &model.ChannelWithKeys{Config: next, GroupName: src.GroupName, CreateOnly: true}
			if row.Status == "rename" {
				change.MigrationSource = name
				aliases[name] = append(aliases[name], next)
			}
			names[next.Name] = next
			target = newMigrationTarget(change)
			targets[next.Name] = target
		} else {
			row.Status = "merge"
			target = targets[existing.Name]
			if target == nil {
				change := &model.ChannelWithKeys{Config: existing.Clone(), Expected: existing, ExpectedKeys: keys[existing.ID], CreateOnly: true}
				if g := groups[existing.GroupID]; g != nil {
					change.GroupName = g.Name
				}
				_ = enc.Encode(existing)
				_ = enc.Encode(existing.OAuthCredential)
				_ = enc.Encode(change.GroupName)
				_ = enc.Encode(change.ExpectedKeys)
				for _, k := range change.ExpectedKeys {
					_ = enc.Encode([2]int{k.CredentialStrikes, k.ForbiddenStrikes})
				}
				target = newMigrationTarget(change)
				targets[existing.Name] = target
			}
		}
		row.Target = target.change.Config.Name
		target.merge(src, row, skill)
		if row.Status == "merge" && row.AddedKeys+row.AddedModels == 0 {
			summary.Skipped++
			continue
		}
		if !target.queued {
			batch = append(batch, target.change)
			target.queued = true
			if target.change.Expected == nil {
				summary.Created++
			} else {
				summary.Updated++
			}
		}
	}
	summary.Processed = len(summary.Rows)
	_ = enc.Encode(summary.Rows)
	revision := hex.EncodeToString(sig.Sum(nil))
	if c.PostForm("revision") == "" {
		summary.Revision = revision
		RespondJSON(c, 200, summary)
		return
	}
	if !hmac.Equal([]byte(c.PostForm("revision")), []byte(revision)) {
		RespondErrorMsg(c, 409, "渠道已变化，请重新预览")
		return
	}
	if len(batch) > 0 {
		var created []*model.ChannelWithKeys
		for _, ch := range batch {
			if ch.Expected == nil {
				created = append(created, ch)
			}
		}
		if err := s.prepareCSVImportOAuthCredentials(ctx, created); err != nil {
			migrationFailure(c, 400, "OAuth 凭证校验失败", summary)
			return
		}
		if _, _, err := s.persistCSVImport(ctx, batch); err != nil {
			migrationFailure(c, 409, "迁移未提交，请重新预览", summary)
			return
		}
		s.InvalidateChannelListCache()
		s.InvalidateAllAPIKeysCache()
		s.invalidateCooldownCache()
	}
	RespondJSON(c, 200, summary)
}

/**
 * @brief 整批失败时清零写入计数并保留逐行定位。
 * @param c 请求上下文
 * @param status HTTP 错误码
 * @param message 不含凭据的错误说明
 * @param summary 本次计划
 */
func migrationFailure(c *gin.Context, status int, message string, summary *ChannelImportSummary) {
	summary.Created, summary.Updated = 0, 0
	summary.Errors = append(summary.Errors, message)
	for i := range summary.Rows {
		r := &summary.Rows[i]
		if r.Target != "" {
			r.Status, r.Reason = "failed", "notCommitted"
		}
	}
	RespondErrorWithData(c, status, message, summary)
}
