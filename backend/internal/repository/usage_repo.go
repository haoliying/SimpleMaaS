package repository

import (
	"time"

	"github.com/maas-platform/backend/internal/model"
	"gorm.io/gorm"
)

type UsageRepo struct {
	db *gorm.DB
}

func NewUsageRepo(db *gorm.DB) *UsageRepo {
	return &UsageRepo{db: db}
}

func (r *UsageRepo) CreateLog(log *model.UsageLog) error {
	return r.db.Create(log).Error
}

func (r *UsageRepo) ListLogs(userID, apiKeyID, channelID uint, modelName string, status int, startTime, endTime *time.Time, page, pageSize int) ([]model.UsageLog, int64, error) {
	var logs []model.UsageLog
	var total int64

	q := r.db.Model(&model.UsageLog{})
	if userID > 0 {
		q = q.Where("user_id = ?", userID)
	}
	if apiKeyID > 0 {
		q = q.Where("api_key_id = ?", apiKeyID)
	}
	if channelID > 0 {
		q = q.Where("channel_id = ?", channelID)
	}
	if modelName != "" {
		q = q.Where("model_name = ?", modelName)
	}
	// status: 0=全部，-1=失败，其他=精确匹配
	if status == -1 {
		q = q.Where("status <> ?", 200)
	} else if status > 0 {
		q = q.Where("status = ?", status)
	}
	if startTime != nil {
		q = q.Where("created_at >= ?", *startTime)
	}
	if endTime != nil {
		q = q.Where("created_at <= ?", *endTime)
	}

	q.Count(&total)
	offset := (page - 1) * pageSize
	err := q.Order("id desc").Offset(offset).Limit(pageSize).Find(&logs).Error
	return logs, total, err
}

// 统计聚合查询
type DailyStats struct {
	Date             time.Time `json:"date"`
	RequestCount     int       `json:"request_count"`
	TotalTokens      int       `json:"total_tokens"`
	PromptTokens     int       `json:"prompt_tokens"`
	CompletionTokens int       `json:"completion_tokens"`
	Cost             float64   `json:"cost"`
	SuccessRate      float64   `json:"success_rate"`
}

// GetDailyStats 获取每日统计
func (r *UsageRepo) GetDailyStats(startDate, endDate time.Time, userID, channelID uint, modelName string) ([]DailyStats, error) {
	var stats []DailyStats

	q := r.db.Model(&model.UsageLog{}).
		Select(`DATE(created_at) as date,
			COUNT(*) as request_count,
			SUM(total_tokens) as total_tokens,
			SUM(prompt_tokens) as prompt_tokens,
			SUM(completion_tokens) as completion_tokens,
			SUM(cost) as cost,
			ROUND(SUM(CASE WHEN status = 200 THEN 1 ELSE 0 END) * 100.0 / COUNT(*), 2) as success_rate`).
		Where("created_at >= ? AND created_at < ?", startDate, endDate.AddDate(0, 0, 1)).
		Group("DATE(created_at)").
		Order("date asc")

	if userID > 0 {
		q = q.Where("user_id = ?", userID)
	}
	if channelID > 0 {
		q = q.Where("channel_id = ?", channelID)
	}
	if modelName != "" {
		q = q.Where("model_name = ?", modelName)
	}

	err := q.Scan(&stats).Error
	return stats, err
}

// GetModelStats 按模型统计
type ModelStats struct {
	ModelName    string  `json:"model_name"`
	RequestCount int     `json:"request_count"`
	TotalTokens  int     `json:"total_tokens"`
	Cost         float64 `json:"cost"`
}

func (r *UsageRepo) GetModelStats(startDate, endDate time.Time, userID uint) ([]ModelStats, error) {
	var stats []ModelStats

	q := r.db.Model(&model.UsageLog{}).
		Select(`model_name,
			COUNT(*) as request_count,
			SUM(total_tokens) as total_tokens,
			SUM(cost) as cost`).
		Where("created_at >= ? AND created_at < ?", startDate, endDate.AddDate(0, 0, 1)).
		Group("model_name").
		Order("request_count desc")

	if userID > 0 {
		q = q.Where("user_id = ?", userID)
	}

	err := q.Scan(&stats).Error
	return stats, err
}

// GetChannelStats 按渠道统计
type ChannelStats struct {
	ChannelID    uint    `json:"channel_id"`
	ChannelName  string  `json:"channel_name"`
	RequestCount int     `json:"request_count"`
	TotalTokens  int     `json:"total_tokens"`
	Cost         float64 `json:"cost"`
	SuccessRate  float64 `json:"success_rate"`
}

func (r *UsageRepo) GetChannelStats(startDate, endDate time.Time, userID uint) ([]ChannelStats, error) {
	var stats []ChannelStats

	q := r.db.Model(&model.UsageLog{}).
		Select(`channel_id,
			MAX(channel_name) as channel_name,
			COUNT(*) as request_count,
			SUM(total_tokens) as total_tokens,
			SUM(cost) as cost,
			ROUND(SUM(CASE WHEN status = 200 THEN 1 ELSE 0 END) * 100.0 / COUNT(*), 2) as success_rate`).
		Where("created_at >= ? AND created_at < ?", startDate, endDate.AddDate(0, 0, 1)).
		Group("channel_id").
		Order("request_count desc")

	if userID > 0 {
		q = q.Where("user_id = ?", userID)
	}

	err := q.Scan(&stats).Error
	return stats, err
}

// GetTodaySummary 今日汇总
type TodaySummary struct {
	RequestCount     int     `json:"request_count"`
	SuccessCount     int     `json:"success_count"`
	TotalTokens      int     `json:"total_tokens"`
	PromptTokens     int     `json:"prompt_tokens"`
	CompletionTokens int     `json:"completion_tokens"`
	TotalTime        int64   `json:"total_time"`
	Cost             float64 `json:"cost"`
	AvgTime          float64 `json:"avg_time"`
}

func (r *UsageRepo) GetTodaySummary(userID uint) (*TodaySummary, error) {
	today := time.Now().Truncate(24 * time.Hour)
	tomorrow := today.Add(24 * time.Hour)

	var s TodaySummary
	q := r.db.Model(&model.UsageLog{}).
		Where("created_at >= ? AND created_at < ?", today, tomorrow)

	if userID > 0 {
		q = q.Where("user_id = ?", userID)
	}

	err := q.Select(`
		COUNT(*) as request_count,
		SUM(CASE WHEN status = 200 THEN 1 ELSE 0 END) as success_count,
		SUM(total_tokens) as total_tokens,
		SUM(prompt_tokens) as prompt_tokens,
		SUM(completion_tokens) as completion_tokens,
		SUM(total_time) as total_time,
		SUM(cost) as cost
	`).Scan(&s).Error

	if err != nil {
		return nil, err
	}
	if s.RequestCount > 0 {
		s.AvgTime = float64(s.TotalTime) / float64(s.RequestCount)
	}
	return &s, nil
}
