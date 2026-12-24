package app

import (
	"context"
	"errors"
	"log"
	"net/http"
	"time"

	"ccLoad/internal/model"

	"github.com/gin-gonic/gin"
)

/**
 * @brief 列出渠道分组。
 * @param c 管理员请求上下文
 */
func (s *Server) HandleListChannelGroups(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 10*time.Second)
	defer cancel()

	groups, err := s.store.ListChannelGroups(ctx)
	if err != nil {
		log.Print("[ERROR] 列出渠道分组失败: " + err.Error())
		RespondError(c, http.StatusInternalServerError, err)
		return
	}
	if groups == nil {
		groups = []*model.ChannelGroup{}
	}
	RespondJSON(c, http.StatusOK, gin.H{"groups": groups})
}

/**
 * @brief 区分分组编辑时的缺省字段与显式清空。
 */
type channelGroupRequest struct {
	Name        *string `json:"name"`        ///< 唯一名称
	Description *string `json:"description"` ///< 说明
	Color       *string `json:"color"`       ///< 预设色
}

/**
 * @brief 合并可选字段并规范化，不改写原分组。
 * @param req 提交的变更
 * @param existing 现有分组，创建时为 nil
 * @return 合并后的分组。
 * @return 名称、说明或颜色不合法时返回错误。
 */
func buildChannelGroupFromRequest(req channelGroupRequest, existing *model.ChannelGroup) (*model.ChannelGroup, error) {
	group := &model.ChannelGroup{}
	if existing != nil {
		clone := *existing
		group = &clone
	}
	if req.Name != nil {
		group.Name = *req.Name
	}
	if req.Description != nil {
		group.Description = *req.Description
	}
	if req.Color != nil {
		group.Color = *req.Color
	}
	return group, group.Normalize()
}

/**
 * @brief 创建渠道分组。
 * @param c 管理员请求上下文
 */
func (s *Server) HandleCreateChannelGroup(c *gin.Context) {
	var req channelGroupRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		RespondErrorMsg(c, http.StatusBadRequest, err.Error())
		return
	}
	group, err := buildChannelGroupFromRequest(req, nil)
	if err != nil {
		RespondErrorMsg(c, http.StatusBadRequest, err.Error())
		return
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), 10*time.Second)
	defer cancel()
	if err := s.store.CreateChannelGroup(ctx, group); err != nil {
		log.Print("[ERROR] 创建渠道分组失败: " + err.Error())
		RespondError(c, http.StatusInternalServerError, err)
		return
	}

	RespondJSON(c, http.StatusOK, group)
}

/**
 * @brief 更新渠道分组。
 * @param c 管理员请求上下文
 */
func (s *Server) HandleUpdateChannelGroup(c *gin.Context) {
	id, err := ParseInt64Param(c, "id")
	if err != nil {
		RespondErrorMsg(c, http.StatusBadRequest, "invalid group id")
		return
	}

	var req channelGroupRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		RespondErrorMsg(c, http.StatusBadRequest, err.Error())
		return
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), 10*time.Second)
	defer cancel()
	existing, err := s.store.GetChannelGroup(ctx, id)
	if err != nil {
		if !errors.Is(err, model.ErrChannelGroupNotFound) {
			RespondError(c, http.StatusInternalServerError, err)
			return
		}
		RespondErrorMsg(c, http.StatusNotFound, "channel group not found")
		return
	}
	group, err := buildChannelGroupFromRequest(req, existing)
	if err != nil {
		RespondErrorMsg(c, http.StatusBadRequest, err.Error())
		return
	}

	if err := s.store.UpdateChannelGroup(ctx, group); err != nil {
		log.Print("[ERROR] 更新渠道分组失败: " + err.Error())
		RespondError(c, http.StatusInternalServerError, err)
		return
	}

	RespondJSON(c, http.StatusOK, group)
}

/**
 * @brief 删除空渠道分组。
 * @param c 管理员请求上下文
 */
func (s *Server) HandleDeleteChannelGroup(c *gin.Context) {
	id, err := ParseInt64Param(c, "id")
	if err != nil {
		RespondErrorMsg(c, http.StatusBadRequest, "invalid group id")
		return
	}

	ctx, cancel := context.WithTimeout(c.Request.Context(), 10*time.Second)
	defer cancel()
	if err := s.store.DeleteChannelGroup(ctx, id); err != nil {
		if errors.Is(err, model.ErrChannelGroupNotFound) {
			RespondErrorMsg(c, http.StatusNotFound, err.Error())
			return
		}
		if errors.Is(err, model.ErrChannelGroupNotEmpty) {
			RespondErrorMsg(c, http.StatusBadRequest, "channel group is not empty")
			return
		}
		log.Print("[ERROR] 删除渠道分组失败: " + err.Error())
		RespondError(c, http.StatusInternalServerError, err)
		return
	}

	RespondJSON(c, http.StatusOK, gin.H{"id": id})
}

/**
 * @brief 仅在当前页包含分组时加载显示信息，不改变路由配置快照。
 * @param ctx 请求上下文
 * @param cfgs 当前页或导出范围
 * @return 分组索引，无分组返回 nil
 * @return 目录读取失败时透传存储错误
 */
func (s *Server) channelGroupIndex(ctx context.Context, cfgs []*model.Config) (map[int64]*model.ChannelGroup, error) {
	for _, cfg := range cfgs {
		if cfg.GroupID == 0 {
			continue
		}
		groups, err := s.store.ListChannelGroups(ctx)
		if err != nil {
			return nil, err
		}
		index := make(map[int64]*model.ChannelGroup, len(groups))
		for _, g := range groups {
			index[g.ID] = g
		}
		return index, nil
	}
	return nil, nil
}
