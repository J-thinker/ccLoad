package app

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"

	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"ccLoad/internal/accioauth"
	"ccLoad/internal/anthropicauth"
	"ccLoad/internal/antigravityauth"
	"ccLoad/internal/codebuddyauth"
	"ccLoad/internal/codexauth"
	"ccLoad/internal/cooldown"
	"ccLoad/internal/cursorauth"
	"ccLoad/internal/loomyauth"
	"ccLoad/internal/model"
	"ccLoad/internal/qoderauth"
	"ccLoad/internal/util"
	"ccLoad/internal/vertexauth"
	"ccLoad/internal/xaiauth"
	"ccLoad/internal/zaiauth"

	"github.com/bytedance/sonic"
	"github.com/gin-gonic/gin"
)

// parseChannelIDsQuery 解析 ids=1,2,3 形式的渠道筛选参数。
// 空参数返回 nil（不过滤）；含非法 ID 时直接报错，避免静默导出到错误的集合。
func parseChannelIDsQuery(raw string) (map[int64]struct{}, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil, nil
	}
	ids := make(map[int64]struct{})
	for part := range strings.SplitSeq(raw, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		id, err := strconv.ParseInt(part, 10, 64)
		if err != nil || id <= 0 {
			return nil, fmt.Errorf("invalid channel id: %s", part)
		}
		ids[id] = struct{}{}
	}
	if len(ids) == 0 {
		return nil, fmt.Errorf("ids cannot be empty")
	}
	return ids, nil
}

/**
 * @brief 导出管理员可导入的渠道配置和完整凭据。
 * @param c 管理请求与响应上下文，ids 可限制范围，省略时按列表条件筛选。
 * @note 处理 GET /admin/channels/export，响应含私有凭据。
 */
func (s *Server) HandleExportChannelsJSON(c *gin.Context) {
	selectedIDs, err := parseChannelIDsQuery(c.Query("ids"))
	if err != nil {
		RespondError(c, http.StatusBadRequest, err)
		return
	}

	cfgs, err := s.store.ListConfigs(c.Request.Context())
	if err != nil {
		RespondError(c, http.StatusInternalServerError, err)
		return
	}
	now := time.Now()
	cooldowns := s.loadChannelCooldownSnapshot(c.Request.Context(), cfgs, now)
	// 批量查询所有API Keys，消除 N+1
	allAPIKeys, err := s.store.GetAllAPIKeys(c.Request.Context())
	if err != nil {
		RespondErrorMsg(c, 500, "读取渠道凭据失败")
		return
	}

	cfgs = applyChannelListFilters(cfgs, c, cooldowns, now, allAPIKeys)
	if selectedIDs != nil {
		cfgs = filterConfigs(cfgs, func(cfg *model.Config) bool {
			_, selected := selectedIDs[cfg.ID]
			return selected
		})
	}

	groups, err := s.channelGroupIndex(c.Request.Context(), cfgs)
	if err != nil {
		RespondError(c, http.StatusInternalServerError, err)
		return
	}
	file := migrationFile{Version: 1, Channels: make([]migrationChannel, 0, len(cfgs))}
	for _, cfg := range cfgs {
		row := migrationChannel{Config: cfg, Credential: cfg.OAuthCredential}
		if group := groups[cfg.GroupID]; group != nil {
			row.GroupName = group.Name
		}
		for _, key := range allAPIKeys[cfg.ID] {
			row.Keys = append(row.Keys, migrationKey{APIKey: *key, CredentialStrikes: key.CredentialStrikes, ForbiddenStrikes: key.ForbiddenStrikes})
		}
		file.Channels = append(file.Channels, row)
	}
	c.Header("Content-Disposition", `attachment; filename="channels-`+now.Format("20060102-150405")+`.json"`)
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, file)
}

/**
 * @brief 通过 POST /admin/channels/import 预览或确认 JSON 和 CSV 迁移。
 * @param c 包含 file 表单文件的 HTTP 上下文；返回导入统计或验证、存储错误。
 * @details 单 Key 粘贴保留独立的去重语义。
 * @note 成功后失效渠道相关缓存；ZAI JWT 的落库与授权恢复串行发布。
 */
func (s *Server) HandleImportChannels(c *gin.Context) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 64<<20)
	fileHeader, err := c.FormFile("file")
	if err != nil {
		RespondErrorMsg(c, http.StatusBadRequest, "缺少上传文件")
		return
	}

	src, err := fileHeader.Open()
	if err != nil {
		RespondError(c, http.StatusInternalServerError, err)
		return
	}
	defer func() { _ = src.Close() }()

	raw, err := io.ReadAll(src)
	if err != nil {
		RespondErrorMsg(c, 400, "读取文件失败")
		return
	}
	raw = bytes.TrimPrefix(raw, []byte("\xef\xbb\xbf"))
	if bytes.HasPrefix(bytes.TrimSpace(raw), []byte("{")) {
		s.importMigrationJSON(c, raw)
		return
	}
	reader := csv.NewReader(bytes.NewReader(raw))
	reader.TrimLeadingSpace = true

	headerRow, err := reader.Read()
	if err == io.EOF {
		RespondErrorMsg(c, http.StatusBadRequest, "CSV内容为空")
		return
	}
	if err != nil {
		RespondError(c, http.StatusBadRequest, err)
		return
	}

	format := c.Query("paste")
	paste := format == "keys"
	var priorityLimit int
	columnIndex := buildCSVColumnIndex(headerRow)
	required := []string{"name", "urls"}
	for _, key := range required {
		if _, ok := columnIndex[key]; !ok {
			RespondErrorMsg(c, http.StatusBadRequest, fmt.Sprintf("缺少必需列: %s", key))
			return
		}
	}
	_, hasModelEntriesJSON := columnIndex["model_entries_json"]
	_, hasModels := columnIndex["models"]
	_, hasRedirects := columnIndex["model_redirects"]
	_, hasLegacyPricing := columnIndex["model_pricing"]
	if hasModelEntriesJSON && (hasModels || hasRedirects || hasLegacyPricing) {
		RespondErrorMsg(c, http.StatusBadRequest, "model_entries_json cannot be combined with legacy model columns")
		return
	}
	if !hasModelEntriesJSON && !hasModels {
		RespondErrorMsg(c, http.StatusBadRequest, "缺少必需列: models 或 model_entries_json")
		return
	}

	existingSchedulesByName := make(map[string]*model.Config)
	existingAPIKeysByName := make(map[string][]*model.APIKey)
	if paste {
		existingConfigs, err := s.store.ListConfigs(c.Request.Context())
		if err != nil {
			RespondErrorMsg(c, 500, "读取渠道失败")
			return
		}
		priorityLimit = skillPriorityLimit(existingConfigs)
		allKeys, err := s.store.GetAllAPIKeys(c.Request.Context())
		if err != nil {
			RespondErrorMsg(c, 500, "读取渠道失败")
			return
		}
		for _, cfg := range existingConfigs {
			existingSchedulesByName[cfg.Name] = cfg
			existingAPIKeysByName[cfg.Name] = allKeys[cfg.ID]
		}
	}
	seenKeys := make(map[[2]string]bool)
	if format == "keys" {
		for name, keys := range existingAPIKeysByName {
			for _, url := range existingSchedulesByName[name].GetURLs() {
				for _, key := range keys {
					seenKeys[[2]string{url, key.APIKey}] = true
				}
			}
		}
	}
	summary := ChannelImportSummary{}
	var validRows []int
	lineNo := 1

	// 批量收集有效记录,最后一次性导入(减少数据库往返)
	validChannels := make([]*model.ChannelWithKeys, 0, 100) // 预分配容量,减少扩容

	for {
		record, err := reader.Read()
		if err == io.EOF {
			break
		}
		lineNo++
		if parseErr, ok := err.(*csv.ParseError); ok {
			lineNo = parseErr.StartLine
		} else if len(record) > 0 {
			lineNo, _ = reader.FieldPos(0)
		}
		if format == "keys" {
			lineNo--
		} // 虚拟 CSV 多一行表头。
		summary.Rows = append(summary.Rows, channelImportRow{Line: lineNo, Status: "failed"})
		result := &summary.Rows[len(summary.Rows)-1]
		if err != nil {
			result.Error = err.Error()
			if !paste {
				summary.Errors = append(summary.Errors, fmt.Sprintf("第%d行读取失败: %v", lineNo, err))
			}
			summary.Skipped++
			continue
		}

		channel, errMsg, skip := parseChannelImportRow(record, columnIndex, lineNo)
		if skip {
			if errMsg == "" {
				result.Status = "empty"
			} else {
				errMsg = safeCSVImportError(errMsg, record, columnIndex)
				if isSkill(c) {
					errMsg = "invalid channel"
				}
				result.Error = strings.TrimSpace(strings.TrimPrefix(errMsg, fmt.Sprintf("第%d行", lineNo)))
				if !paste {
					summary.Errors = append(summary.Errors, errMsg)
				}
			}
			summary.Skipped++
			continue
		}

		if paste {
			if channel.Config.OAuthCredential != "" {
				result.Status = "invalidKey"
				summary.Skipped++
				continue
			}
			if isSkill(c) {
				channel.Config.Priority = min(channel.Config.Priority, priorityLimit)
			}
			s.createPastedChannel(c.Request.Context(), channel, result, existingSchedulesByName, seenKeys)
			if result.Status == "created" {
				summary.Created++
			} else {
				summary.Skipped++
			}
			continue
		}
		// 事务成功前不得把待提交的行标为成功。
		result.Reason = "notCommitted"
		validRows = append(validRows, len(summary.Rows)-1)
		validChannels = append(validChannels, channel)
	}

	if !paste {
		s.runMigration(c, raw, validChannels, validRows, &summary)
		return
	}
	summary.Processed = len(summary.Rows)
	if summary.Created > 0 {
		s.InvalidateChannelListCache()
		s.InvalidateAllAPIKeysCache()
		s.invalidateCooldownCache()
	}
	RespondJSON(c, http.StatusOK, summary)
}

/**
 * @brief 清除 CSV 校验错误中的本行密钥及 OAuth 字段。
 * @param message 解析器返回的错误
 * @param record 当前行
 * @param columns 规范列索引
 * @return 不携带凭证的错误提示
 */
func safeCSVImportError(message string, record []string, columns map[string]int) string {
	var raw []byte
	if i, ok := columns["oauth_credential"]; ok && i < len(record) {
		raw = []byte(record[i])
	}
	if i, ok := columns["api_key"]; ok && i < len(record) {
		for _, key := range util.ParseAPIKeys(record[i]) {
			if key != "" {
				message = strings.ReplaceAll(message, key, "[redacted]")
			}
		}
	}
	result := oauthCredentialImportResult{Error: message}
	sanitizeImportResult(&result, raw)
	return result.Error
}

/**
 * @brief 逐条新建粘贴的 API Key 渠道；同名渠道及同地址重复单 Key 不覆盖。
 * @param ctx 导入请求上下文。
 * @param channel 已由 CSV 解析器校验的记录。
 * @param result 初始状态为失败的行结果。
 * @param existing 同名渠道索引，成功后登记。
 * @param seenKeys 单 Key 模式下已导入的地址和 Key。
 */
func (s *Server) createPastedChannel(ctx context.Context, channel *model.ChannelWithKeys, result *channelImportRow, existing map[string]*model.Config, seenKeys map[[2]string]bool) {
	cfg := channel.Config
	if cfg.GetAuthType() != model.AuthTypeAPIKey || len(channel.APIKeys) == 0 {
		result.Status, result.Reason = "invalidKey", "requiresKey"
		return
	}
	if len(channel.APIKeys) != 1 || len(cfg.URLs) != 1 || strings.ContainsAny(channel.APIKeys[0].APIKey, " \r\n\t") {
		result.Status, result.Reason = "invalidKey", "singleKey"
		return
	}
	pair := [2]string{cfg.URLs[0].RuntimeURL(), channel.APIKeys[0].APIKey}
	if existing[cfg.Name] != nil || seenKeys[pair] {
		result.Status, result.Reason = "duplicate", "duplicateName"
		if seenKeys[pair] {
			result.Reason = "duplicateKey"
		}
		return
	}
	channel.CreateOnly = true
	if _, _, err := s.persistCSVImport(ctx, []*model.ChannelWithKeys{channel}); err != nil {
		result.Error = "import failed"
		return
	}
	result.Status = "created"
	existing[cfg.Name] = cfg
	seenKeys[pair] = true
}

/**
 * @brief 批量落库已验证的 CSV 渠道，ZAI 授权发布与普通登录使用同一写入顺序。
 * @param ctx 导入上下文。
 * @param channels 已验证的渠道及凭证，成功时存储会回填渠道 ID。
 * @return 新建渠道数；失败为零。
 * @return 更新渠道数；失败为零。
 * @return ZAI 凭证解析或批量存储失败时返回错误。
 * @note 仅含 ZAI JWT 的批次占用授权锁；事务失败不发布授权、不清理冷却。
 */
func (s *Server) persistCSVImport(ctx context.Context, channels []*model.ChannelWithKeys) (int, int, error) {
	credentials := make(map[int]*zaiauth.Credential)
	for i, channel := range channels {
		if channel == nil || channel.Expected != nil || channel.Config == nil || !channel.Config.Enabled || !channel.Config.UsesZAIOAuth() {
			continue
		}
		credential, err := zaiauth.ParseCredential([]byte(channel.Config.OAuthCredential))
		if err != nil {
			return 0, 0, err
		}
		if credential.JWTToken != "" {
			credentials[i] = credential
		}
	}
	if len(credentials) > 0 {
		zaiChannelCreateMu.Lock()
		defer zaiChannelCreateMu.Unlock()
	}
	created, updated, err := s.store.ImportChannelBatch(ctx, channels)
	if err != nil {
		return 0, 0, err
	}
	// 同名/同 ID 的后续行可覆盖前行，只发布事务最终保留的 JWT，按最终行顺序处理重复账号。
	lastRows := make(map[int64]int)
	for i, channel := range channels {
		if channel != nil && channel.Config != nil {
			lastRows[channel.Config.ID] = i
		}
	}
	for i, channel := range channels {
		if credential := credentials[i]; credential != nil && lastRows[channel.Config.ID] == i {
			s.zaiStart.reauthorize(credential)
		}
	}
	return created, updated, nil
}

/**
 * @brief 只解析来源 CSV，不按名称借用目标配置；冲突由迁移计划处理。
 * @param record 当前行的单元格。
 * @param columnIndex 列名到单元格下标的映射。
 * @param lineNo 含表头的原始行号。
 * @return 待保存的渠道和 Key，跳过时返回 nil。
 * @return 解析失败时返回原因，空行或成功时为空。
 * @return 空行或非法行返回 true。
 */
func parseChannelImportRow(record []string, columnIndex map[string]int, lineNo int) (channel *model.ChannelWithKeys, errMsg string, skip bool) {
	if isCSVRecordEmpty(record) {
		return nil, "", true
	}

	fetch := func(key string) string {
		idx, ok := columnIndex[key]
		if !ok || idx >= len(record) {
			return ""
		}
		return strings.TrimSpace(record[idx])
	}

	name := fetch("name")
	apiKey := fetch("api_key")
	apiKeyAllowedModelsRaw := fetch("api_key_allowed_models")
	apiKeyDetectedModelsRaw := fetch("api_key_detected_models")
	apiKeyCostMultipliersRaw := fetch("api_key_cost_multipliers")
	apiKeyPrioritiesRaw := fetch("api_key_priorities")
	apiKeyWeightsRaw := fetch("api_key_weights")
	apiKeyModelScopeEmptyRaw := fetch("api_key_model_scope_empty")
	apiKeyModelScopeAutoRaw := fetch("api_key_model_scope_auto")
	rawAuthType := fetch("auth_type")
	oauthCredential := fetch("oauth_credential")
	rawManagementCheckinEnabled := fetch("management_daily_checkin_enabled")
	managementCheckinTime := fetch("management_daily_checkin_time")
	_, managementCheckinEnabledColumn := columnIndex["management_daily_checkin_enabled"]
	_, managementCheckinTimeColumn := columnIndex["management_daily_checkin_time"]
	managementCheckinSet := managementCheckinEnabledColumn || managementCheckinTimeColumn
	urlsRaw := fetch("urls")
	modelsRaw := fetch("models")
	modelEntriesJSONRaw := fetch("model_entries_json")
	modelRedirectsRaw := fetch("model_redirects")
	modelPricingRaw := fetch("model_pricing")
	rawProtocolTransformMode := fetch("protocol_transform_mode")
	keyStrategy := fetch("key_strategy")

	authType := model.NormalizeAuthType(rawAuthType)
	if authType == "" {
		return nil, fmt.Sprintf("第%d行认证类型无效: %s", lineNo, rawAuthType), true
	}

	var missing []string
	if name == "" {
		missing = append(missing, "name")
	}
	if model.UsesAPIKeyCredentials(authType) && apiKey == "" {
		missing = append(missing, "api_key")
	}
	if !model.UsesAPIKeyCredentials(authType) && oauthCredential == "" {
		missing = append(missing, "oauth_credential")
	}
	if urlsRaw == "" {
		missing = append(missing, "urls")
	}
	_, hasModelEntriesJSON := columnIndex["model_entries_json"]
	if hasModelEntriesJSON && modelEntriesJSONRaw == "" {
		missing = append(missing, "model_entries_json")
	} else if !hasModelEntriesJSON && modelsRaw == "" && authType != model.AuthTypeZAIOAuth {
		missing = append(missing, "models")
	}
	if len(missing) > 0 {
		return nil, fmt.Sprintf("第%d行缺少必填字段: %s", lineNo, strings.Join(missing, ", ")), true
	}
	if authType == model.AuthTypeAPIKey && oauthCredential != "" {
		envelope, err := model.ParseChannelManagementEnvelope(oauthCredential)
		if err != nil {
			return nil, fmt.Sprintf("第%d行 API Key 渠道管理账号无效: %v", lineNo, err), true
		}
		oauthCredential, err = envelope.Marshal()
		if err != nil {
			return nil, fmt.Sprintf("第%d行 API Key 渠道管理账号无效: %v", lineNo, err), true
		}
	}
	if authType == model.AuthTypeSystemOne && oauthCredential != "" {
		return nil, fmt.Sprintf("第%d行 System One 渠道不能包含 OAuth 凭证", lineNo), true
	}
	if !model.UsesAPIKeyCredentials(authType) && apiKey != "" {
		return nil, fmt.Sprintf("第%d行 OAuth 渠道不能包含 API Key", lineNo), true
	}
	managementCheckinEnabled := false
	if rawManagementCheckinEnabled != "" {
		var ok bool
		managementCheckinEnabled, ok = parseImportEnabled(rawManagementCheckinEnabled)
		if !ok {
			return nil, fmt.Sprintf("第%d行 management_daily_checkin_enabled 格式错误: %s", lineNo, rawManagementCheckinEnabled), true
		}
	}
	if managementCheckinTime != "" {
		parsed, err := time.Parse("15:04", managementCheckinTime)
		if err != nil || parsed.Format("15:04") != managementCheckinTime {
			return nil, fmt.Sprintf("第%d行 management_daily_checkin_time 格式错误: %s", lineNo, managementCheckinTime), true
		}
	}
	if managementCheckinEnabled && managementCheckinTime == "" {
		return nil, fmt.Sprintf("第%d行 management_daily_checkin_time 不能为空", lineNo), true
	}
	if authType != model.AuthTypeAPIKey && (rawManagementCheckinEnabled != "" || managementCheckinTime != "") {
		return nil, fmt.Sprintf("第%d行 OAuth 渠道不能包含管理账号设置", lineNo), true
	}
	if !model.UsesAPIKeyCredentials(authType) {
		var err error
		oauthCredential, err = normalizeCSVImportOAuthCredential(authType, oauthCredential)
		if err != nil {
			return nil, fmt.Sprintf("第%d行 OAuth 凭证无效: %v", lineNo, err), true
		}
	}

	var urls model.ChannelURLs
	if err := sonic.Unmarshal([]byte(urlsRaw), &urls); err != nil {
		return nil, fmt.Sprintf("第%d行 urls JSON无效: %v", lineNo, err), true
	}
	urls, err := validateChannelURLConfigs(urls, authType)
	if err != nil {
		return nil, fmt.Sprintf("第%d行URL无效: %v", lineNo, err), true
	}

	protocolTransformMode := model.NormalizeProtocolTransformMode(rawProtocolTransformMode)
	if protocolTransformMode == "" {
		return nil, fmt.Sprintf("第%d行 protocol_transform_mode 无效: %s", lineNo, rawProtocolTransformMode), true
	}

	// 验证Key使用策略(可选字段,默认sequential)
	if keyStrategy == "" {
		keyStrategy = model.KeyStrategySequential // 默认值
	} else if !model.IsValidKeyStrategy(keyStrategy) {
		return nil, fmt.Sprintf("第%d行Key使用策略无效: %s(仅支持sequential/round_robin)", lineNo, keyStrategy), true
	}
	var models []string
	if !hasModelEntriesJSON {
		models = parseImportModels(modelsRaw)
		if len(models) == 0 && authType != model.AuthTypeZAIOAuth {
			return nil, fmt.Sprintf("第%d行模型格式无效", lineNo), true
		}
	}

	// 解析模型重定向(可选字段)
	var modelRedirects map[string]string
	if modelRedirectsRaw != "" && modelRedirectsRaw != "{}" {
		if err := sonic.Unmarshal([]byte(modelRedirectsRaw), &modelRedirects); err != nil {
			return nil, fmt.Sprintf("第%d行模型重定向格式错误: %v", lineNo, err), true
		}
	}

	priority := 0
	if pRaw := fetch("priority"); pRaw != "" {
		p, err := strconv.Atoi(pRaw)
		if err != nil {
			return nil, fmt.Sprintf("第%d行优先级格式错误: %v", lineNo, err), true
		}
		priority = p
	}

	rpmLimit := 0
	if rpmRaw := fetch("rpm_limit"); rpmRaw != "" {
		parsed, err := strconv.Atoi(rpmRaw)
		if err != nil || parsed < 0 {
			return nil, fmt.Sprintf("第%d行RPM限制格式错误: %s", lineNo, rpmRaw), true
		}
		rpmLimit = parsed
	}

	maxConcurrency := 0
	if raw := fetch("max_concurrency"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 0 {
			return nil, fmt.Sprintf("第%d行并发限制格式错误: %s", lineNo, raw), true
		}
		maxConcurrency = parsed
	}

	enabled := true
	if eRaw := fetch("enabled"); eRaw != "" {
		if val, ok := parseImportEnabled(eRaw); ok {
			enabled = val
		} else {
			return nil, fmt.Sprintf("第%d行启用状态格式错误: %s", lineNo, eRaw), true
		}
	}

	scheduledCheckEnabled := false
	if raw := fetch("scheduled_check_enabled"); raw != "" {
		if val, ok := parseImportEnabled(raw); ok {
			scheduledCheckEnabled = val
		} else {
			return nil, fmt.Sprintf("第%d行定时检测开关格式错误: %s", lineNo, raw), true
		}
	}

	interval, start := model.DefaultScheduledCheckIntervalMinutes, model.DefaultScheduledCheckStartTime
	if _, present := columnIndex["scheduled_check_interval_minutes"]; present {
		parsed, err := strconv.Atoi(fetch("scheduled_check_interval_minutes"))
		if err != nil {
			return nil, fmt.Sprintf("第%d行 scheduled_check_interval_minutes 必须为 1–1440 的整数分钟", lineNo), true
		}
		interval = parsed
	}
	if _, present := columnIndex["scheduled_check_start_time"]; present {
		start = fetch("scheduled_check_start_time")
	}

	sameChannelRetries := 0
	if _, present := columnIndex["same_channel_retries"]; present {
		sameChannelRetries = 0
		if raw := fetch("same_channel_retries"); raw != "" {
			parsed, err := strconv.Atoi(raw)
			if err != nil || parsed < 0 || parsed > model.MaxSameChannelRetries {
				return nil, fmt.Sprintf("第%d行 same_channel_retries 必须为 0–%d 的整数: %s", lineNo, model.MaxSameChannelRetries, raw), true
			}
			sameChannelRetries = parsed
		}
	}
	weight := 0
	if _, present := columnIndex["weight"]; present {
		weight = 0
		if raw := fetch("weight"); raw != "" {
			parsed, err := strconv.Atoi(raw)
			if err != nil || parsed < 0 || parsed > model.MaxRoutingWeight {
				return nil, fmt.Sprintf("第%d行 weight 必须为 0–%d 的整数: %s", lineNo, model.MaxRoutingWeight, raw), true
			}
			weight = parsed
		}
	}
	if err := model.ValidateScheduledCheckSchedule(interval, start); err != nil {
		return nil, fmt.Sprintf("第%d行: %v", lineNo, err), true
	}
	reachabilityEnabled, reachabilityMinutes := false, model.DefaultReachabilityIntervalMinutes
	if _, present := columnIndex["reachability_enabled"]; present {
		reachabilityEnabled = false
		if raw := fetch("reachability_enabled"); raw != "" {
			var ok bool
			reachabilityEnabled, ok = parseImportEnabled(raw)
			if !ok {
				return nil, fmt.Sprintf("第%d行 reachability_enabled 格式错误: %s", lineNo, raw), true
			}
		}
	}
	if _, present := columnIndex["reachability_interval_minutes"]; present {
		var err error
		reachabilityMinutes, err = strconv.Atoi(fetch("reachability_interval_minutes"))
		if err != nil {
			return nil, fmt.Sprintf("第%d行 reachability_interval_minutes 必须为 1–1440 的整数分钟", lineNo), true
		}
	}
	if err := model.ValidateReachabilitySettings(authType, reachabilityEnabled, reachabilityMinutes); err != nil {
		return nil, fmt.Sprintf("第%d行: %v", lineNo, err), true
	}

	scheduledCheckModel := fetch("scheduled_check_model")
	var cooldownDetectionRules *model.CooldownDetectionRules
	if raw := fetch("cooldown_detection_rules"); raw != "" {
		var parsed model.CooldownDetectionRules
		if err := sonic.Unmarshal([]byte(raw), &parsed); err != nil {
			return nil, fmt.Sprintf("第%d行 cooldown_detection_rules JSON无效: %v", lineNo, err), true
		}
		if err := cooldown.NormalizeCooldownDetectionRules(&parsed); err != nil {
			return nil, fmt.Sprintf("第%d行 cooldown_detection_rules 无效: %v", lineNo, err), true
		}
		if parsed.IsEmpty() {
			cooldownDetectionRules = nil
		} else {
			cooldownDetectionRules = &parsed
		}
	}

	retryOtherKeysOnFailure := false
	if raw := fetch("retry_other_keys_on_failure"); raw != "" {
		val, ok := parseImportEnabled(raw)
		if !ok {
			return nil, fmt.Sprintf("第%d行 retry_other_keys_on_failure 格式错误: %s", lineNo, raw), true
		}
		retryOtherKeysOnFailure = val
	}

	oauthQuotaPassthrough := false
	if raw := fetch("oauth_quota_passthrough"); raw != "" {
		val, ok := parseImportEnabled(raw)
		if !ok {
			return nil, fmt.Sprintf("第%d行 oauth_quota_passthrough 格式错误: %s", lineNo, raw), true
		}
		oauthQuotaPassthrough = val
	}
	websockets := false
	if raw := fetch("websockets"); raw != "" {
		val, ok := parseImportEnabled(raw)
		if !ok {
			return nil, fmt.Sprintf("第%d行 websockets 格式错误: %s", lineNo, raw), true
		}
		websockets = val
	}

	// 构建模型条目（合并models和modelRedirects）
	modelEntries := make([]model.ModelEntry, 0, len(models))
	if hasModelEntriesJSON {
		if err := json.Unmarshal([]byte(modelEntriesJSONRaw), &modelEntries); err != nil {
			return nil, fmt.Sprintf("第%d行 model_entries_json 无效: %v", lineNo, err), true
		}
		// null 解码成功但不是模型数组；空数组只允许尚未发放套餐的 ZAI 账号。
		if modelEntries == nil || (len(modelEntries) == 0 && authType != model.AuthTypeZAIOAuth) {
			return nil, fmt.Sprintf("第%d行 model_entries_json 必须是非空模型数组", lineNo), true
		}
	} else {
		for _, m := range models {
			entry := model.ModelEntry{Model: m}
			if redirect, ok := modelRedirects[m]; ok {
				entry.RedirectModel = redirect
			}
			modelEntries = append(modelEntries, entry)
		}
		if _, hasPrice := columnIndex["model_pricing"]; hasPrice {
			if err := applyImportedModelPricing(modelEntries, modelPricingRaw); err != nil {
				return nil, fmt.Sprintf("第%d行 model_pricing 无效: %v", lineNo, err), true
			}
		}
	}
	if normalized, err := model.ValidateModelEntries(modelEntries); err != nil {
		return nil, fmt.Sprintf("第%d行模型条目无效: %v", lineNo, err), true
	} else {
		modelEntries = normalized
	}
	if scheduledCheckModel != "" {
		declared := false
		for _, entry := range modelEntries {
			if entry.Model == scheduledCheckModel {
				declared = true
				break
			}
		}
		if !declared {
			return nil, fmt.Sprintf("第%d行 scheduled_check_model 无效: %s", lineNo, scheduledCheckModel), true
		}
	}

	// 构建渠道配置
	// CSV 中的 id 只在导出实例内有意义，跨库导入必须按渠道名称匹配。
	cfg := &model.Config{
		Name:                          name,
		AuthType:                      authType,
		OAuthCredential:               oauthCredential,
		Websockets:                    websockets,
		OAuthQuotaPassthrough:         oauthQuotaPassthrough,
		URLs:                          urls,
		Priority:                      priority,
		RPMLimit:                      rpmLimit,
		MaxConcurrency:                maxConcurrency,
		CostMultiplier:                1,
		ModelEntries:                  modelEntries,
		ProtocolTransformMode:         protocolTransformMode,
		Enabled:                       enabled,
		ScheduledCheckEnabled:         scheduledCheckEnabled,
		ScheduledCheckModel:           scheduledCheckModel,
		ScheduledCheckIntervalMinutes: interval,
		ScheduledCheckStartTime:       start,
		ReachabilityEnabled:           reachabilityEnabled,
		ReachabilityIntervalMinutes:   reachabilityMinutes,
		CooldownDetectionRules:        cooldownDetectionRules,
		RetryOtherKeysOnFailure:       retryOtherKeysOnFailure,
		SameChannelRetries:            sameChannelRetries,
		Weight:                        weight,
	}

	// 解析并构建API Keys
	apiKeyList := util.ParseAPIKeys(apiKey)
	apiKeyAllowedModels := make([][]string, len(apiKeyList))
	apiKeyDetectedModels := make([][]string, len(apiKeyList))
	apiKeyModelScopeEmpty := make([]bool, len(apiKeyList))
	if apiKeyDetectedModelsRaw != "" {
		if err := sonic.Unmarshal([]byte(apiKeyDetectedModelsRaw), &apiKeyDetectedModels); err != nil {
			return nil, fmt.Sprintf("第%d行 api_key_detected_models 无效: %v", lineNo, err), true
		}
		if len(apiKeyDetectedModels) != len(apiKeyList) {
			return nil, fmt.Sprintf("第%d行 api_key_detected_models 数量必须与 api_key 一致", lineNo), true
		}
	}
	if apiKeyAllowedModelsRaw != "" {
		if err := sonic.Unmarshal([]byte(apiKeyAllowedModelsRaw), &apiKeyAllowedModels); err != nil {
			return nil, fmt.Sprintf("第%d行 api_key_allowed_models 无效: %v", lineNo, err), true
		}
		if len(apiKeyAllowedModels) != len(apiKeyList) {
			return nil, fmt.Sprintf("第%d行 api_key_allowed_models 数量必须与 api_key 一致", lineNo), true
		}
	}
	if apiKeyModelScopeEmptyRaw != "" {
		if err := sonic.Unmarshal([]byte(apiKeyModelScopeEmptyRaw), &apiKeyModelScopeEmpty); err != nil {
			return nil, fmt.Sprintf("第%d行 api_key_model_scope_empty 无效: %v", lineNo, err), true
		}
		if len(apiKeyModelScopeEmpty) != len(apiKeyList) {
			return nil, fmt.Sprintf("第%d行 api_key_model_scope_empty 数量必须与 api_key 一致", lineNo), true
		}
	}
	apiKeyModelScopeAuto := make([]bool, len(apiKeyList))
	_, hasAPIKeyModelScopeAutoColumn := columnIndex["api_key_model_scope_auto"]
	if hasAPIKeyModelScopeAutoColumn && apiKeyModelScopeAutoRaw != "" {
		if err := sonic.Unmarshal([]byte(apiKeyModelScopeAutoRaw), &apiKeyModelScopeAuto); err != nil {
			return nil, fmt.Sprintf("第%d行 api_key_model_scope_auto 无效: %v", lineNo, err), true
		}
		if len(apiKeyModelScopeAuto) != len(apiKeyList) {
			return nil, fmt.Sprintf("第%d行 api_key_model_scope_auto 数量必须与 api_key 一致", lineNo), true
		}
	}
	apiKeyCostMultipliers := make([]float64, len(apiKeyList))
	for i := range apiKeyCostMultipliers {
		apiKeyCostMultipliers[i] = 1
	}
	if apiKeyCostMultipliersRaw != "" {
		if err := sonic.Unmarshal([]byte(apiKeyCostMultipliersRaw), &apiKeyCostMultipliers); err != nil {
			return nil, fmt.Sprintf("第%d行 api_key_cost_multipliers 无效: %v", lineNo, err), true
		}
		if len(apiKeyCostMultipliers) != len(apiKeyList) {
			return nil, fmt.Sprintf("第%d行 api_key_cost_multipliers 数量必须与 api_key 一致", lineNo), true
		}
		for i, multiplier := range apiKeyCostMultipliers {
			if math.IsNaN(multiplier) || math.IsInf(multiplier, 0) || multiplier < 0 {
				return nil, fmt.Sprintf("第%d行 api_key_cost_multipliers[%d] 无效: %v", lineNo, i, multiplier), true
			}
		}
	}
	apiKeyPriorities := make([]int, len(apiKeyList))
	if apiKeyPrioritiesRaw != "" {
		var submittedPriorities []*int
		if err := sonic.Unmarshal([]byte(apiKeyPrioritiesRaw), &submittedPriorities); err != nil {
			return nil, fmt.Sprintf("第%d行 api_key_priorities 无效: %v", lineNo, err), true
		}
		if len(submittedPriorities) != len(apiKeyList) {
			return nil, fmt.Sprintf("第%d行 api_key_priorities 数量必须与 api_key 一致", lineNo), true
		}
		for i, priority := range submittedPriorities {
			if priority == nil || *priority < -99999 || *priority > 9999999 {
				return nil, fmt.Sprintf("第%d行 api_key_priorities[%d] 必须为 -99999～9999999 之间的整数", lineNo, i), true
			}
			apiKeyPriorities[i] = *priority
		}
	}
	apiKeyWeights := make([]int, len(apiKeyList))
	if apiKeyWeightsRaw != "" {
		var submittedWeights []*int
		if err := sonic.Unmarshal([]byte(apiKeyWeightsRaw), &submittedWeights); err != nil {
			return nil, fmt.Sprintf("第%d行 api_key_weights 无效: %v", lineNo, err), true
		}
		if len(submittedWeights) != len(apiKeyList) {
			return nil, fmt.Sprintf("第%d行 api_key_weights 数量必须与 api_key 一致", lineNo), true
		}
		for i, w := range submittedWeights {
			if w == nil || *w < 0 || *w > model.MaxRoutingWeight {
				return nil, fmt.Sprintf("第%d行 api_key_weights[%d] 必须为 0–%d 的整数", lineNo, i, model.MaxRoutingWeight), true
			}
			apiKeyWeights[i] = *w
		}
	}
	canonicalModels := make(map[string]string, len(modelEntries))
	for _, entry := range modelEntries {
		canonicalModels[strings.ToLower(model.RoutingModelName(entry.Model))] = model.RoutingModelName(entry.Model)
	}
	apiKeys := make([]model.APIKey, len(apiKeyList))

	for i, key := range apiKeyList {
		allowedModels, err := normalizeAPIKeyAllowedModels(apiKeyAllowedModels[i], canonicalModels)
		if err != nil {
			return nil, fmt.Sprintf("第%d行 api_key_allowed_models[%d] 无效: %v", lineNo, i, err), true
		}
		encodedAllowedModels, err := sonic.Marshal(allowedModels)
		if err != nil {
			return nil, fmt.Sprintf("第%d行 api_key_allowed_models[%d] 无效: %v", lineNo, i, err), true
		}
		if len(encodedAllowedModels) > maxAPIKeyAllowedModelsJSONLength {
			return nil, fmt.Sprintf("第%d行 api_key_allowed_models[%d] 过长（最多 %d 字节）", lineNo, i, maxAPIKeyAllowedModelsJSONLength), true
		}
		detectedModels := normalizeDetectedModels(apiKeyDetectedModels[i])
		encodedDetectedModels, err := sonic.Marshal(detectedModels)
		if err != nil {
			return nil, fmt.Sprintf("第%d行 api_key_detected_models[%d] 无效: %v", lineNo, i, err), true
		}
		if len(encodedDetectedModels) > maxAPIKeyAllowedModelsJSONLength {
			return nil, fmt.Sprintf("第%d行 api_key_detected_models[%d] 过长（最多 %d 字节）", lineNo, i, maxAPIKeyAllowedModelsJSONLength), true
		}
		if apiKeyModelScopeEmpty[i] && len(allowedModels) != 0 {
			return nil, fmt.Sprintf("第%d行 api_key_model_scope_empty[%d] 要求 allowed_models 为空", lineNo, i), true
		}
		apiKeys[i] = model.APIKey{
			KeyIndex:        i,
			APIKey:          key,
			AllowedModels:   allowedModels,
			DetectedModels:  detectedModels,
			ModelScopeEmpty: apiKeyModelScopeEmpty[i],
			Disabled:        apiKeyModelScopeEmpty[i],
			ModelScopeAuto:  apiKeyModelScopeAuto[i],
			KeyStrategy:     keyStrategy,
			CostMultiplier:  apiKeyCostMultipliers[i],
			Priority:        apiKeyPriorities[i],
			Weight:          apiKeyWeights[i],
		}
	}

	groupName := fetch("group_name")
	if groupName != "" {
		if err := (&model.ChannelGroup{Name: groupName}).Normalize(); err != nil {
			return nil, fmt.Sprintf("第%d行 group_name: %v", lineNo, err), true
		}
	}
	return &model.ChannelWithKeys{
		CSVColumns:                      columnIndex,
		GroupName:                       groupName,
		Config:                          cfg,
		APIKeys:                         apiKeys,
		ChannelManagementCheckinSet:     managementCheckinSet,
		ChannelManagementCheckinEnabled: managementCheckinEnabled,
		ChannelManagementCheckinTime:    managementCheckinTime,
	}, "", false
}

/**
 * @brief 校验并归一 CSV 导入的提供商私有凭证。
 * @param authType 渠道认证类型。
 * @param raw 待解析的私有凭证 JSON 文本。
 * @return 规范 JSON；校验失败时为空字符串。
 * @return 不支持的类型、无效凭证或序列化失败时返回错误；成功返回 nil。
 * @note 仅校验格式并保留凭证内的业务状态；覆盖已有渠道前由公共导入流程验证凭证可用性。
 */
func normalizeCSVImportOAuthCredential(authType, raw string) (string, error) {
	switch authType {
	case model.AuthTypeGeminiOAuth:
		var cred geminiCredential
		if json.Unmarshal([]byte(raw), &cred) != nil || cred.Email == "" || cred.RefreshToken == "" {
			return "", errors.New("invalid Gemini credential")
		}
		return raw, nil
	case model.AuthTypeLoomySession:
		credential, err := loomyauth.ParseCredential([]byte(raw))
		if err != nil {
			return "", err
		}
		return credential.JSON()
	case model.AuthTypeAccioOAuth:
		credential, err := accioauth.ParseCredential([]byte(raw))
		if err != nil {
			return "", err
		}
		return credential.JSON()
	case model.AuthTypeQoderOAuth:
		credential, err := qoderauth.ParseCredential([]byte(raw))
		if err != nil {
			return "", err
		}
		credential.UnavailableWindow = 0
		return credential.JSON()
	case model.AuthTypeCodeBuddyOAuth:
		credential, err := codebuddyauth.ParseCredential([]byte(raw))
		if err != nil {
			return "", err
		}
		copyCodeBuddySchedule(credential, &codebuddyauth.Credential{})
		return credential.JSON()
	case model.AuthTypeCodexOAuth:
		credential, err := codexauth.ParseCredential([]byte(raw))
		if err != nil {
			return "", err
		}
		return credential.JSON()
	case model.AuthTypeAntigravityOAuth:
		credential, err := antigravityauth.ParseCredential([]byte(raw))
		if err != nil {
			return "", err
		}
		return credential.JSON()
	case model.AuthTypeXAIOAuth:
		credential, err := xaiauth.ParseCredential([]byte(raw))
		if err != nil {
			return "", err
		}
		return credential.JSON()
	case model.AuthTypeAnthropicOAuth:
		credential, err := anthropicauth.ParseCredential([]byte(raw))
		if err != nil {
			return "", err
		}
		return credential.JSON()
	case model.AuthTypeZAIOAuth:
		credential, err := zaiauth.ParseCredential([]byte(raw))
		if err != nil {
			return "", err
		}
		return credential.JSON()
	case model.AuthTypeCursorOAuth:
		credential, err := cursorauth.ParseCredential([]byte(raw))
		if err != nil {
			return "", err
		}
		return credential.JSON()
	case model.AuthTypeVertexOAuth:
		credential, err := vertexauth.ParseCredential([]byte(raw))
		if err != nil {
			return "", err
		}
		return credential.JSON()
	default:
		return "", fmt.Errorf("unsupported auth_type %q", authType)
	}
}

// prepareCSVImportOAuthCredentials validates every Vertex credential and every
// credential that would overwrite an existing OAuth channel. Network I/O happens before
// ImportChannelBatch opens its transaction; a failed or indeterminate probe
// leaves the complete batch untouched.
func (s *Server) prepareCSVImportOAuthCredentials(
	ctx context.Context,
	channels []*model.ChannelWithKeys,
) error {
	hasOAuth := false
	for _, channel := range channels {
		if channel != nil && channel.Config != nil && channel.Config.UsesOAuth() {
			hasOAuth = true
			break
		}
	}
	if !hasOAuth {
		return nil
	}

	existingConfigs, err := s.store.ListConfigs(ctx)
	if err != nil {
		return fmt.Errorf("query existing channels before OAuth validation: %w", err)
	}
	existingByName := make(map[string]*model.Config, len(existingConfigs))
	for _, cfg := range existingConfigs {
		if cfg != nil {
			existingByName[cfg.Name] = cfg
		}
	}

	for _, channel := range channels {
		if channel == nil || channel.Config == nil || !channel.Config.UsesOAuth() {
			continue
		}
		imported := channel.Config
		existing := existingByName[imported.Name]
		if existing == nil {
			if !imported.UsesVertexOAuth() {
				continue
			}
			existing = imported
		} else if existing.GetAuthType() != imported.GetAuthType() {
			continue
		}
		credential, err := s.validateCSVImportOAuthCredential(ctx, existing, imported)
		if err != nil {
			return fmt.Errorf("validate imported OAuth credential for channel %s: %w", imported.Name, err)
		}
		imported.OAuthCredential = credential
	}
	return nil
}

/**
 * @brief 在 CSV 覆盖渠道前验证导入凭证可用性，避免失效凭证替换现有配置。
 * @param ctx 导入请求上下文，取消时停止上游校验。
 * @param existing 已有渠道，提供校验所需的代理策略与原凭证；首次验证 Vertex 时为导入配置。
 * @param imported 待导入的渠道及已通过格式校验的凭证。
 * @return 验证或刷新后的凭证 JSON；失败时为空字符串。
 * @return 凭证无效、上游校验失败、提供商不支持或序列化失败时返回错误；成功返回 nil。
 * @note 可能请求上游或刷新令牌，但不写本地渠道；调用方须在批量写入事务前完成校验。
 */
func (s *Server) validateCSVImportOAuthCredential(
	ctx context.Context,
	existing *model.Config,
	imported *model.Config,
) (string, error) {
	client := s.getClientForChannel(existing)
	switch imported.GetAuthType() {
	case model.AuthTypeLoomySession:
		credential, err := loomyauth.ParseCredential([]byte(imported.OAuthCredential))
		if err != nil {
			return "", err
		}
		service := s.loomyClient(existing)
		if _, err := service.FetchModels(ctx, credential.Session); err != nil {
			return "", err
		}
		return credential.JSON()
	case model.AuthTypeAccioOAuth:
		credential, err := accioauth.ParseCredential([]byte(imported.OAuthCredential))
		if err != nil {
			return "", err
		}
		current, err := accioauth.ParseCredential([]byte(existing.OAuthCredential))
		if err != nil {
			return "", err
		}
		if !accioIdentityMatches(current, credential) {
			return "", errors.New("accio imported account does not match existing channel")
		}
		service := *s.accioService
		service.Client = client
		credential, err = validateAccioImport(ctx, &service, credential)
		if err != nil {
			return "", err
		}
		return credential.JSON()
	case model.AuthTypeQoderOAuth:
		credential, err := qoderauth.ParseCredential([]byte(imported.OAuthCredential))
		if err != nil {
			return "", err
		}
		current, err := qoderauth.ParseCredential([]byte(existing.OAuthCredential))
		if err != nil {
			return "", err
		}
		if !qoderIdentityMatches(current, credential) {
			return "", errors.New("qoder imported account does not match existing channel")
		}
		service := *s.qoderService
		service.Client = client
		credential, err = service.CompleteIdentity(ctx, credential)
		if err != nil {
			return "", err
		}
		credential.UnavailableWindow = current.UnavailableWindow
		return credential.JSON()
	case model.AuthTypeCodeBuddyOAuth:
		credential, err := codebuddyauth.ParseCredential([]byte(imported.OAuthCredential))
		if err != nil {
			return "", err
		}
		current, err := codebuddyauth.ParseCredential([]byte(existing.OAuthCredential))
		if err != nil {
			return "", err
		}
		if !codeBuddyIdentityMatches(current, credential) {
			return "", errors.New("CodeBuddy imported account does not match existing channel")
		}
		if credential.RefreshToken != "" {
			service := *s.codeBuddyService
			service.Client = client
			credential, err = service.Refresh(ctx, credential)
			if err != nil {
				return "", err
			}
		} else if credential.AccessToken != current.AccessToken {
			return "", errors.New("cannot validate replacement CodeBuddy token without refresh_token")
		}
		copyCodeBuddySchedule(credential, current)
		return credential.JSON()
	case model.AuthTypeCodexOAuth:
		credential, err := codexauth.ParseCredential([]byte(imported.OAuthCredential))
		if err != nil {
			return "", err
		}
		service := s.codexService
		if service == nil {
			service = codexauth.NewService(client)
		} else {
			clone := *service
			clone.Client = client
			service = &clone
		}
		completed, err := completeImportedCodexCredential(ctx, service, credential, s.store)
		if err != nil {
			return "", err
		}
		return completed.JSON()

	case model.AuthTypeAntigravityOAuth:
		credential, err := antigravityauth.ParseCredential([]byte(imported.OAuthCredential))
		if err != nil {
			return "", err
		}
		service := s.antigravityService
		if service == nil {
			service = antigravityauth.NewService(client)
		} else {
			clone := *service
			clone.Client = client
			service = &clone
		}
		completed, err := service.CompleteCredential(ctx, credential)
		if err != nil {
			return "", err
		}
		return completed.JSON()

	case model.AuthTypeXAIOAuth:
		credential, err := xaiauth.ParseCredential([]byte(imported.OAuthCredential))
		if err != nil {
			return "", err
		}
		baseURL := xaiauth.CLIBaseURL
		if urls := imported.GetURLs(); len(urls) > 0 {
			baseURL = urls[0]
		}
		completed, err := completeXAICredential(ctx, xaiauth.NewService(client), client, credential, baseURL)
		if err != nil {
			return "", err
		}
		return completed.JSON()

	case model.AuthTypeAnthropicOAuth:
		credential, err := anthropicauth.ParseCredential([]byte(imported.OAuthCredential))
		if err != nil {
			return "", err
		}
		service := s.anthropicService
		if service == nil {
			service = anthropicauth.NewService(client)
		} else {
			clone := *service
			clone.Client = client
			service = &clone
		}
		refreshed := false
		needsRefresh, err := credential.NeedsRefresh(time.Now(), anthropicauth.CredentialRefreshLead)
		if err != nil {
			return "", err
		}
		if needsRefresh {
			credential, err = refreshCSVImportAnthropicCredential(ctx, service, credential)
			if err != nil {
				return "", err
			}
			refreshed = true
		}
		baseURL := anthropicauth.DefaultUpstreamURL
		if urls := imported.GetURLs(); len(urls) > 0 {
			baseURL = urls[0]
		}
		_, _, probeErr := requestAnthropicUsage(ctx, client, credential, baseURL)
		if probeErr != nil && !refreshed && oauthUsageCredentialRejected(probeErr) {
			credential, err = refreshCSVImportAnthropicCredential(ctx, service, credential)
			if err != nil {
				return "", err
			}
			_, _, probeErr = requestAnthropicUsage(ctx, client, credential, baseURL)
		}
		if probeErr != nil {
			return "", probeErr
		}
		return credential.JSON()

	case model.AuthTypeZAIOAuth:
		return s.validateImportedZAICredential(ctx, existing, imported.OAuthCredential)

	case model.AuthTypeCursorOAuth:
		credential, err := cursorauth.ParseCredential([]byte(imported.OAuthCredential))
		if err != nil {
			return "", err
		}
		service := s.cursorUsageService(existing)
		if _, err := requestCursorUsage(ctx, service, credential.AccessToken); err != nil {
			if credential.APIKey == "" {
				return "", err
			}
			pair, exchangeErr := service.ExchangeAPIKey(ctx, credential.APIKey)
			if exchangeErr != nil {
				return "", exchangeErr
			}
			credential, exchangeErr = credential.MergeRefresh(&cursorauth.Credential{
				AccessToken: pair.AccessToken, RefreshToken: pair.RefreshToken,
				LastRefresh: time.Now().UTC().Format(time.RFC3339),
			})
			if exchangeErr != nil {
				return "", exchangeErr
			}
			if _, probeErr := requestCursorUsage(ctx, service, credential.AccessToken); probeErr != nil {
				return "", probeErr
			}
		}
		return credential.JSON()

	case model.AuthTypeVertexOAuth:
		credential, err := vertexauth.ParseCredential([]byte(imported.OAuthCredential))
		if err != nil {
			return "", err
		}
		if _, err := credential.MintAccessToken(ctx, client, time.Now()); err != nil {
			return "", err
		}
		return credential.JSON()

	default:
		return "", fmt.Errorf("unsupported auth_type %q", imported.GetAuthType())
	}
}

func refreshCSVImportAnthropicCredential(
	ctx context.Context,
	service *anthropicauth.Service,
	credential *anthropicauth.Credential,
) (*anthropicauth.Credential, error) {
	refreshed, err := service.Refresh(ctx, credential.RefreshToken)
	if err != nil {
		return nil, err
	}
	return credential.MergeRefresh(refreshed)
}

func oauthUsageCredentialRejected(err error) bool {
	var statusErr *oauthUsageHTTPStatusError
	return errors.As(err, &statusErr) &&
		(statusErr.statusCode == http.StatusUnauthorized || statusErr.statusCode == http.StatusForbidden)
}

// ==================== CSV辅助函数 ====================

// buildCSVColumnIndex 构建CSV列索引映射
func buildCSVColumnIndex(header []string) map[string]int {
	index := make(map[string]int, len(header))
	for i, col := range header {
		norm := normalizeCSVHeader(col)
		if norm == "" {
			continue
		}
		index[norm] = i
	}
	return index
}

// applyImportedModelPricing 解析 model_pricing 列并写入对应模型条目；键必须是本行 models 中的模型。
func applyImportedModelPricing(entries []model.ModelEntry, raw string) error {
	if raw == "" || raw == "{}" {
		return nil
	}
	var byModel map[string]json.RawMessage
	if err := json.Unmarshal([]byte(raw), &byModel); err != nil {
		return fmt.Errorf("JSON 无效: %w", err)
	}
	indexByModel := make(map[string]int, len(entries))
	for i, entry := range entries {
		indexByModel[entry.Model] = i
	}
	for modelName, rawPricing := range byModel {
		index, ok := indexByModel[modelName]
		if !ok {
			return fmt.Errorf("模型 %q 不在 models 中", modelName)
		}
		decoder := json.NewDecoder(bytes.NewReader(rawPricing))
		decoder.DisallowUnknownFields()
		var pricing util.CustomModelPrice
		if err := decoder.Decode(&pricing); err != nil {
			return fmt.Errorf("模型 %q: %w", modelName, err)
		}
		entry := entries[index]
		entry.Pricing = &pricing
		if err := entry.Validate(); err != nil {
			return fmt.Errorf("模型 %q: %w", modelName, err)
		}
		entries[index] = entry
	}
	return nil
}

// normalizeCSVHeader 规范化CSV列名
func normalizeCSVHeader(name string) string {
	trimmed := strings.TrimSpace(name)
	trimmed = strings.TrimPrefix(trimmed, "\ufeff")
	lower := strings.ToLower(trimmed)
	switch lower {
	case "apikey", "api-key", "api key":
		return "api_key"
	case "model", "model_list", "model(s)":
		return "models"
	case "model_redirect", "model-redirects", "modelredirects", "redirects":
		return "model_redirects"
	case "key_strategy", "key-strategy", "keystrategy", "策略", "使用策略":
		return "key_strategy"
	case "rpm-limit", "rpmlimit", "rpm limit":
		return "rpm_limit"
	case "max-concurrency", "maxconcurrency", "max concurrency", "concurrency", "concurrency_limit", "concurrency-limit":
		return "max_concurrency"
	case "scheduled-check-enabled", "scheduledcheckenabled", "scheduled check enabled":
		return "scheduled_check_enabled"
	case "scheduled-check-model", "scheduledcheckmodel", "scheduled check model":
		return "scheduled_check_model"
	case "scheduled-check-interval-minutes", "scheduledcheckintervalminutes", "scheduled check interval minutes":
		return "scheduled_check_interval_minutes"
	case "scheduled-check-start-time", "scheduledcheckstarttime", "scheduled check start time":
		return "scheduled_check_start_time"
	case "management-daily-checkin-enabled", "managementdailycheckinenabled", "management daily checkin enabled":
		return "management_daily_checkin_enabled"
	case "management-daily-checkin-time", "managementdailycheckintime", "management daily checkin time":
		return "management_daily_checkin_time"
	case "status":
		return "enabled"
	default:
		return lower
	}
}

// isCSVRecordEmpty 检查CSV记录是否为空
func isCSVRecordEmpty(record []string) bool {
	for _, cell := range record {
		if strings.TrimSpace(cell) != "" {
			return false
		}
	}
	return true
}

// parseImportModels 解析CSV中的模型列表
func parseImportModels(raw string) []string {
	if raw == "" {
		return nil
	}
	splitter := func(r rune) bool {
		switch r {
		case ',', ';', '|', '\n', '\r', '\t':
			return true
		default:
			return false
		}
	}
	parts := strings.FieldsFunc(raw, splitter)
	if len(parts) == 0 {
		return nil
	}
	out := make([]string, 0, len(parts))
	seen := make(map[string]struct{}, len(parts))
	for _, p := range parts {
		clean := strings.TrimSpace(p)
		if clean == "" {
			continue
		}
		if _, exists := seen[clean]; exists {
			continue
		}
		seen[clean] = struct{}{}
		out = append(out, clean)
	}
	return out
}

// parseImportEnabled 解析CSV中的启用状态
func parseImportEnabled(raw string) (bool, bool) {
	return util.ParseBool(raw)
}
