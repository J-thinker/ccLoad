package model

import (
	"errors"
	"strings"
	"time"
)

/**
 * @brief 渠道管理标签，不参与调度和计费。
 */
type ChannelGroup struct {
	ID           int64     `json:"id"`            ///< 分组编号
	Name         string    `json:"name"`          ///< 唯一名称
	Description  string    `json:"description"`   ///< 说明
	Color        string    `json:"color"`         ///< 预设色
	CreatedAt    time.Time `json:"created_at"`    ///< 创建时间
	UpdatedAt    time.Time `json:"updated_at"`    ///< 最后修改时间
	ChannelCount int       `json:"channel_count"` ///< 包括停用渠道
}

/**
 * @brief 统一空白和颜色格式，按各数据库共同容量校验。
 * @return 名称为空、字段过长或颜色不在预设内时返回错误。
 * @note 原地修改分组。
 */
func (g *ChannelGroup) Normalize() error {
	g.Name = strings.TrimSpace(g.Name)
	g.Description = strings.TrimSpace(g.Description)
	g.Color = strings.ToLower(strings.TrimSpace(g.Color))
	if g.Name == "" || len([]rune(g.Name)) > 191 || len([]rune(g.Description)) > 512 {
		return errors.New("name must be 1–191 characters and description at most 512 characters")
	}
	switch g.Color {
	case "":
		g.Color = "#64748b"
	case "#64748b", "#ef4444", "#f97316", "#f59e0b", "#22c55e", "#14b8a6", "#3b82f6", "#8b5cf6":
	default:
		return errors.New("color must be one of the preset values")
	}
	return nil
}

/**
 * @brief 分组写操作可预期的业务错误。
 */
var (
	ErrChannelGroupNotFound = errors.New("channel group not found")    ///< 分组不存在
	ErrChannelGroupNotEmpty = errors.New("channel group is not empty") ///< 仍有渠道引用
)
