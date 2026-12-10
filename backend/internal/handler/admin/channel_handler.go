package admin

import (
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/maas-platform/backend/internal/model"
	"github.com/maas-platform/backend/internal/repository"
	"github.com/maas-platform/backend/internal/service/channel"
	"github.com/maas-platform/backend/pkg/response"
)

type ChannelHandler struct {
	channelRepo *repository.ChannelRepo
}

func NewChannelHandler(repo *repository.ChannelRepo) *ChannelHandler {
	return &ChannelHandler{channelRepo: repo}
}

// maskKey 掩码显示上游密钥，避免明文下发到前端
func maskKey(key string) string {
	if len(key) <= 8 {
		if key == "" {
			return ""
		}
		return "****"
	}
	return key[:6] + "****" + key[len(key)-4:]
}

// List 渠道列表
func (h *ChannelHandler) List(c *gin.Context) {
	channels, err := h.channelRepo.List()
	if err != nil {
		response.InternalError(c, err.Error())
		return
	}
	for i := range channels {
		channels[i].APIKey = maskKey(channels[i].APIKey)
	}
	response.OK(c, channels)
}

// Create 创建渠道
func (h *ChannelHandler) Create(c *gin.Context) {
	var ch model.Channel
	if err := c.ShouldBindJSON(&ch); err != nil {
		response.BadRequest(c, "参数错误: "+err.Error())
		return
	}

	if err := h.channelRepo.Create(&ch); err != nil {
		response.InternalError(c, "创建失败: "+err.Error())
		return
	}
	response.OK(c, ch)
}

// Update 更新渠道
func (h *ChannelHandler) Update(c *gin.Context) {
	id, _ := strconv.ParseUint(c.Param("id"), 10, 64)

	ch, err := h.channelRepo.GetByID(uint(id))
	if err != nil {
		response.NotFound(c, "渠道不存在")
		return
	}

	var update model.Channel
	if err := c.ShouldBindJSON(&update); err != nil {
		response.BadRequest(c, "参数错误")
		return
	}

	// 不允许修改 ID 和 CreateAt
	update.ID = ch.ID
	update.CreatedAt = ch.CreatedAt
	// 前端回传的是掩码时，保留原密钥
	if update.APIKey == "" || strings.Contains(update.APIKey, "****") {
		update.APIKey = ch.APIKey
	}

	if err := h.channelRepo.Update(&update); err != nil {
		response.InternalError(c, "更新失败")
		return
	}
	update.APIKey = maskKey(update.APIKey)
	response.OK(c, update)
}

// Delete 删除渠道
func (h *ChannelHandler) Delete(c *gin.Context) {
	id, _ := strconv.ParseUint(c.Param("id"), 10, 64)

	// 同时删除关联的模型
	h.channelRepo.DeleteModelsByChannel(uint(id))

	if err := h.channelRepo.Delete(uint(id)); err != nil {
		response.InternalError(c, "删除失败")
		return
	}
	response.OK(c, nil)
}

// Test 测试渠道连通性
func (h *ChannelHandler) Test(c *gin.Context) {
	id, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	ch, err := h.channelRepo.GetByID(uint(id))
	if err != nil {
		response.NotFound(c, "渠道不存在")
		return
	}

	if err := channel.TestChannelConnection(ch); err != nil {
		response.Fail(c, 500, "渠道连接失败: "+err.Error())
		return
	}
	response.OK(c, gin.H{"message": "渠道连接成功"})
}

// Get 获取单个渠道
func (h *ChannelHandler) Get(c *gin.Context) {
	id, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	ch, err := h.channelRepo.GetByID(uint(id))
	if err != nil {
		response.NotFound(c, "渠道不存在")
		return
	}
	ch.APIKey = maskKey(ch.APIKey)
	response.OK(c, ch)
}

// ============================================================================
// 渠道模型管理
// ============================================================================

func (h *ChannelHandler) ListModels(c *gin.Context) {
	id, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	models, err := h.channelRepo.GetModels(uint(id))
	if err != nil {
		response.InternalError(c, err.Error())
		return
	}
	response.OK(c, models)
}

func (h *ChannelHandler) AddModel(c *gin.Context) {
	id, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	var cm model.ChannelModel
	if err := c.ShouldBindJSON(&cm); err != nil {
		response.BadRequest(c, "参数错误")
		return
	}
	cm.ChannelID = uint(id)

	if err := h.channelRepo.CreateModel(&cm); err != nil {
		response.InternalError(c, "创建失败")
		return
	}
	response.OK(c, cm)
}

func (h *ChannelHandler) UpdateModel(c *gin.Context) {
	modelID, _ := strconv.ParseUint(c.Param("model_id"), 10, 64)
	var cm model.ChannelModel
	if err := c.ShouldBindJSON(&cm); err != nil {
		response.BadRequest(c, "参数错误")
		return
	}
	cm.ID = uint(modelID)

	if err := h.channelRepo.UpdateModel(&cm); err != nil {
		response.InternalError(c, "更新失败")
		return
	}
	response.OK(c, cm)
}

func (h *ChannelHandler) DeleteModel(c *gin.Context) {
	modelID, _ := strconv.ParseUint(c.Param("model_id"), 10, 64)
	if err := h.channelRepo.DeleteModel(uint(modelID)); err != nil {
		response.InternalError(c, "删除失败")
		return
	}
	response.OK(c, nil)
}
