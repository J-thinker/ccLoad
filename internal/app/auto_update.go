package app

import (
	"log"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"ccLoad/internal/version"
)

const (
	defaultAutoUpdateIntervalHours = 12
	defaultAutoUpdateChannel       = version.ReleaseChannelStable
	autoUpdateIntervalSettingKey   = "auto_update_interval_hours"
	autoUpdateChannelSettingKey    = "auto_update_channel"
)

func normalizeAutoUpdateIntervalHours(hours int) int {
	if hours == 0 {
		return 0
	}
	if _, ok := settingDurationFromInt64(int64(hours), time.Hour); !ok {
		log.Printf("[WARN] 无效的 auto_update_interval_hours=%v，已使用默认值 %d", hours, defaultAutoUpdateIntervalHours)
		return defaultAutoUpdateIntervalHours
	}
	return hours
}

/**
 * @brief 启动统一更新管理器，间隔为零时只接受手动检查
 * @note 服务初始化时调用一次；没有重启回调时仅检查版本
 */
func (s *Server) StartUpdateManager() {
	autoUpdateIntervalHours := normalizeAutoUpdateIntervalHours(
		s.configService.GetInt(autoUpdateIntervalSettingKey, defaultAutoUpdateIntervalHours),
	)
	restart := s.restartFuncSnapshot()
	if restart == nil {
		log.Print("[WARN] 重启函数为空，仅启动版本检查")
	}

	// interval=0 时关闭后台定时检查，但仍保留管理器供手动检测按钮触发完整更新流程。
	var interval time.Duration
	if autoUpdateIntervalHours > 0 {
		interval, _ = settingDurationFromInt64(int64(autoUpdateIntervalHours), time.Hour)
	}
	s.startUpdateManager(
		interval,
		s.configuredReleaseChannel(),
		restart,
	)
}

func (s *Server) configuredReleaseChannel() version.ReleaseChannel {
	value := s.configService.GetString(autoUpdateChannelSettingKey, string(defaultAutoUpdateChannel))
	channel, err := version.ParseReleaseChannel(value)
	if err != nil {
		log.Printf("[WARN] 无效的 auto_update_channel=%q，使用 stable: %v", value, err)
		return defaultAutoUpdateChannel
	}
	return channel
}

func (s *Server) startUpdateManager(interval time.Duration, channel version.ReleaseChannel, restart func()) {
	manager, err := version.NewUpdateManager(version.UpdateManagerOptions{
		Interval:       interval,
		Channel:        channel,
		ApplyUpdates:   restart != nil,
		ActiveRequests: s.activeRequestCount,
		Restart:        restart,
	})
	if err != nil {
		log.Printf("[WARN] 更新管理器未启动: %v", err)
		return
	}
	s.updateManager = manager
	if interval > 0 {
		s.wg.Go(func() {
			manager.Run(s.baseCtx)
		})
	} else {
		log.Printf("[INFO] 版本检查已禁用（auto_update_interval_hours=0），仅支持设置页手动检测")
		return
	}
	log.Printf("[INFO] 更新管理器已启用，渠道: %s，检测间隔: %v，自动应用: %t", channel, interval, restart != nil)
}

/**
 * @brief 按已生效的渠道检查并安装更新，等待空闲后重启
 * @param c 管理员请求上下文
 * @note 与定时检查共用服务生命周期和更新锁
 */
func (s *Server) HandleManualUpdate(c *gin.Context) {
	if s.updateManager == nil {
		RespondErrorMsg(c, http.StatusServiceUnavailable, "update manager is not available")
		return
	}
	if err := s.updateManager.CheckNow(s.baseCtx); err != nil {
		RespondErrorMsg(c, http.StatusBadGateway, err.Error())
		return
	}
	RespondJSON(c, http.StatusOK, s.updateManager.State())
}

func (s *Server) activeRequestCount() int {
	// 自动更新关心的是所有已经进入代理处理流程的客户端请求，包含仍在等待
	// Responses 会话锁的请求。activeRequests 只表示已经开始的上游尝试，不能
	// 再拿来判断服务是否空闲。
	return len(s.concurrencySem)
}

/**
 * @brief 返回管理端实时更新进度，按需只读查询发布信息
 * @param c 管理员请求上下文，refresh=1 时允许查询更新源
 * @note 不缓存安装错误及重启状态，不触发安装
 */
func (s *Server) HandleUpdateStatus(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	var state version.UpdateState
	if s.updateManager != nil {
		if c.Query("refresh") == "1" {
			s.updateManager.Preview(c.Request.Context())
		}
		state = s.updateManager.State()
	}
	RespondJSON(c, http.StatusOK, gin.H{"version": version.Version, "state": state})
}
