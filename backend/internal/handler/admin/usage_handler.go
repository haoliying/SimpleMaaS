package admin

import (
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/maas-platform/backend/internal/middleware"
	"github.com/maas-platform/backend/internal/repository"
	"github.com/maas-platform/backend/pkg/response"
)

type UsageHandler struct {
	usageRepo *repository.UsageRepo
}

func NewUsageHandler(repo *repository.UsageRepo) *UsageHandler {
	return &UsageHandler{usageRepo: repo}
}

// ListLogs 调用日志列表
func (h *UsageHandler) ListLogs(c *gin.Context) {
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	pageSize, _ := strconv.Atoi(c.DefaultQuery("page_size", "20"))
	userID, _ := strconv.ParseUint(c.Query("user_id"), 10, 64)
	apiKeyID, _ := strconv.ParseUint(c.Query("api_key_id"), 10, 64)
	channelID, _ := strconv.ParseUint(c.Query("channel_id"), 10, 64)
	modelName := c.Query("model_name")
	status, _ := strconv.Atoi(c.DefaultQuery("status", "0"))
	startTimeStr := c.Query("start_time")
	endTimeStr := c.Query("end_time")

	var startTime, endTime *time.Time
	if startTimeStr != "" {
		if t, err := time.Parse(time.RFC3339, startTimeStr); err == nil {
			startTime = &t
		}
	}
	if endTimeStr != "" {
		if t, err := time.Parse(time.RFC3339, endTimeStr); err == nil {
			endTime = &t
		}
	}

	userCtx, _ := c.Get("user")
	u := userCtx.(middleware.JWTUser)

	if u.Role != "admin" {
		// 普通用户只能看自己的
		userID = uint64(u.ID)
	}

	logs, total, err := h.usageRepo.ListLogs(
		uint(userID), uint(apiKeyID), uint(channelID), modelName, status,
		startTime, endTime, page, pageSize,
	)
	if err != nil {
		response.InternalError(c, err.Error())
		return
	}

	response.OK(c, gin.H{
		"items":     logs,
		"total":     total,
		"page":      page,
		"page_size": pageSize,
	})
}

// TodaySummary 今日汇总
func (h *UsageHandler) TodaySummary(c *gin.Context) {
	userCtx, _ := c.Get("user")
	u := userCtx.(middleware.JWTUser)

	var userID uint = 0
	if u.Role != "admin" {
		userID = u.ID
	}

	summary, err := h.usageRepo.GetTodaySummary(userID)
	if err != nil {
		response.InternalError(c, err.Error())
		return
	}
	response.OK(c, summary)
}

// DailyStats 每日统计（支持时间范围）
func (h *UsageHandler) DailyStats(c *gin.Context) {
	days, _ := strconv.Atoi(c.DefaultQuery("days", "7"))
	if days <= 0 || days > 365 {
		days = 7
	}

	endDate := time.Now()
	startDate := endDate.AddDate(0, 0, -days+1)

	userID, _ := strconv.ParseUint(c.Query("user_id"), 10, 64)
	channelID, _ := strconv.ParseUint(c.Query("channel_id"), 10, 64)
	modelName := c.Query("model_name")

	userCtx, _ := c.Get("user")
	u := userCtx.(middleware.JWTUser)
	if u.Role != "admin" {
		userID = uint64(u.ID)
	}

	stats, err := h.usageRepo.GetDailyStats(startDate, endDate, uint(userID), uint(channelID), modelName)
	if err != nil {
		response.InternalError(c, err.Error())
		return
	}
	response.OK(c, stats)
}

// ModelStats 按模型统计
func (h *UsageHandler) ModelStats(c *gin.Context) {
	days, _ := strconv.Atoi(c.DefaultQuery("days", "7"))
	if days <= 0 || days > 365 {
		days = 7
	}

	endDate := time.Now()
	startDate := endDate.AddDate(0, 0, -days+1)

	userID, _ := strconv.ParseUint(c.Query("user_id"), 10, 64)
	userCtx, _ := c.Get("user")
	u := userCtx.(middleware.JWTUser)
	if u.Role != "admin" {
		userID = uint64(u.ID)
	}

	stats, err := h.usageRepo.GetModelStats(startDate, endDate, uint(userID))
	if err != nil {
		response.InternalError(c, err.Error())
		return
	}
	response.OK(c, stats)
}

// ChannelStats 按渠道统计
func (h *UsageHandler) ChannelStats(c *gin.Context) {
	days, _ := strconv.Atoi(c.DefaultQuery("days", "7"))
	if days <= 0 || days > 365 {
		days = 7
	}

	endDate := time.Now()
	startDate := endDate.AddDate(0, 0, -days+1)

	userID, _ := strconv.ParseUint(c.Query("user_id"), 10, 64)
	userCtx, _ := c.Get("user")
	u := userCtx.(middleware.JWTUser)
	if u.Role != "admin" {
		userID = uint64(u.ID)
	}

	stats, err := h.usageRepo.GetChannelStats(startDate, endDate, uint(userID))
	if err != nil {
		response.InternalError(c, err.Error())
		return
	}
	response.OK(c, stats)
}

// QuickOverview Dashboard 快捷总览
func (h *UsageHandler) QuickOverview(c *gin.Context) {
	userCtx, _ := c.Get("user")
	u := userCtx.(middleware.JWTUser)

	var userID uint = 0
	if u.Role != "admin" {
		userID = u.ID
	}

	today, _ := h.usageRepo.GetTodaySummary(userID)

	endDate := time.Now()
	last7Days, _ := h.usageRepo.GetDailyStats(endDate.AddDate(0, 0, -6), endDate, userID, 0, "")

	modelStats, _ := h.usageRepo.GetModelStats(endDate.AddDate(0, 0, -6), endDate, userID)

	response.OK(c, gin.H{
		"today":        today,
		"last_7_days":  last7Days,
		"models":       modelStats,
		"generated_at": time.Now().Format(time.RFC3339),
	})
}
