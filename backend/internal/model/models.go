package model

import (
	"time"

	"gorm.io/gorm"
)

// User 用户表
type User struct {
	ID           uint           `gorm:"primaryKey" json:"id"`
	Username     string         `gorm:"uniqueIndex;size:64;not null" json:"username"`
	PasswordHash string         `gorm:"size:128;not null" json:"-"`
	Role         string         `gorm:"size:32;default:user" json:"role"` // admin / user
	Quota        float64        `gorm:"default:0" json:"quota"`           // 总配额
	UsedQuota    float64        `gorm:"default:0" json:"used_quota"`      // 已使用
	Status       int            `gorm:"default:1" json:"status"`          // 1启用 0禁用
	CreatedAt    time.Time      `json:"created_at"`
	UpdatedAt    time.Time      `json:"updated_at"`
	DeletedAt    gorm.DeletedAt `gorm:"index" json:"-"`
}

func (User) TableName() string { return "users" }

// ChannelType 渠道类型枚举
type ChannelType string

const (
	ChannelTypeOpenAI   ChannelType = "openai"   // OpenAI 官方
	ChannelTypeAzure    ChannelType = "azure"    // Azure OpenAI
	ChannelTypeClaude   ChannelType = "claude"   // Anthropic Claude
	ChannelTypeGemini   ChannelType = "gemini"   // Google Gemini
	ChannelTypeBedrock  ChannelType = "bedrock"  // AWS Bedrock
	ChannelTypeQwen     ChannelType = "qwen"     // 阿里通义
	ChannelTypeDeepSeek ChannelType = "deepseek" // DeepSeek
	ChannelTypeKimi     ChannelType = "kimi"     // Moonshot Kimi
	ChannelTypeDoubao   ChannelType = "doubao"   // 豆包
	ChannelTypeERNIE    ChannelType = "ernie"    // 文心一言
	ChannelTypeGLM      ChannelType = "glm"      // 智谱 GLM
	ChannelTypeGroq     ChannelType = "groq"     // Groq
	ChannelTypeMistral  ChannelType = "mistral"  // Mistral
	ChannelTypeCustom   ChannelType = "custom"   // 自定义 (OpenAI 兼容)
)

// Channel 渠道表（模型提供商接入点）
type Channel struct {
	ID        uint           `gorm:"primaryKey" json:"id"`
	Name      string         `gorm:"size:128;not null" json:"name"`
	Type      ChannelType    `gorm:"size:32;index;not null" json:"type"`
	APIKey    string         `gorm:"size:512;not null" json:"api_key"`
	BaseURL   string         `gorm:"size:256" json:"base_url"`      // 自定义 base_url
	Status    int            `gorm:"default:1;index" json:"status"` // 1启用 0禁用 2自动
	Weight    int            `gorm:"default:1" json:"weight"`       // 负载均衡权重
	Group     string         `gorm:"size:64;index;default:default" json:"group"`
	TestModel string         `gorm:"size:128" json:"test_model"` // 用于健康检查的模型
	Remark    string         `gorm:"size:512" json:"remark"`
	CreatedAt time.Time      `json:"created_at"`
	UpdatedAt time.Time      `json:"updated_at"`
	DeletedAt gorm.DeletedAt `gorm:"index" json:"-"`
}

func (Channel) TableName() string { return "channels" }

// ChannelModel 渠道-模型绑定（价格配置）
type ChannelModel struct {
	ID          uint    `gorm:"primaryKey" json:"id"`
	ChannelID   uint    `gorm:"index;not null" json:"channel_id"`
	ModelName   string  `gorm:"size:128;index;not null" json:"model_name"`
	ModelType   string  `gorm:"size:32;index" json:"model_type"` // chat / embedding / image / audio
	InputPrice  float64 `gorm:"default:0" json:"input_price"`    // 每 1k input tokens 的价格(元)
	OutputPrice float64 `gorm:"default:0" json:"output_price"`   // 每 1k output tokens 的价格(元)
	Enabled     bool    `gorm:"default:true" json:"enabled"`
}

func (ChannelModel) TableName() string { return "channel_models" }

// ApiKey 平台 API Key（给最终用户用的）
type ApiKey struct {
	ID           uint           `gorm:"primaryKey" json:"id"`
	Name         string         `gorm:"size:128" json:"name"`
	UserID       uint           `gorm:"index;not null" json:"user_id"`
	KeyHash      string         `gorm:"size:128;uniqueIndex;not null" json:"-"`
	KeyPrefix    string         `gorm:"size:16;index" json:"key_prefix"` // 前 8 位用于展示
	Status       int            `gorm:"default:1;index" json:"status"`   // 1启用 0禁用
	TotalQuota   float64        `gorm:"default:0" json:"total_quota"`    // 总配额(元), 0=无限制
	UsedQuota    float64        `gorm:"default:0" json:"used_quota"`
	DailyLimit   float64        `gorm:"default:0" json:"daily_limit"` // 日限额, 0=无限制
	DailyUsed    float64        `gorm:"default:0" json:"daily_used"`
	QPM          int            `gorm:"default:0" json:"qpm"`           // 每分钟请求数限制, 0=不限制
	TPM          int            `gorm:"default:0" json:"tpm"`           // 每分钟 Token 限制, 0=不限制
	ModelsFilter string         `gorm:"type:text" json:"models_filter"` // 可访问模型白名单(JSON数组), 空=全部
	IPWhitelist  string         `gorm:"type:text" json:"ip_whitelist"`  // IP 白名单, 空=全部
	ExpiredAt    *time.Time     `gorm:"index" json:"expired_at"`
	CreatedAt    time.Time      `json:"created_at"`
	UpdatedAt    time.Time      `json:"updated_at"`
	DeletedAt    gorm.DeletedAt `gorm:"index" json:"-"`
}

func (ApiKey) TableName() string { return "api_keys" }

// UsageLog 调用日志表（大表，按月份分区）
type UsageLog struct {
	ID               uint      `gorm:"primaryKey" json:"id"`
	CreatedAt        time.Time `gorm:"index" json:"created_at"`
	UserID           uint      `gorm:"index" json:"user_id"`
	ApiKeyID         uint      `gorm:"index" json:"api_key_id"`
	ChannelID        uint      `gorm:"index" json:"channel_id"`
	ChannelName      string    `gorm:"size:128" json:"channel_name"`
	ModelName        string    `gorm:"size:128;index" json:"model_name"`
	PromptTokens     int       `json:"prompt_tokens"`
	CompletionTokens int       `json:"completion_tokens"`
	TotalTokens      int       `json:"total_tokens"`
	RequestTime      time.Time `json:"request_time"`
	ResponseTime     time.Time `json:"response_time"`
	TotalTime        int       `json:"total_time"`          // ms
	Status           int       `gorm:"index" json:"status"` // 200成功 其他失败
	ErrorMessage     string    `gorm:"size:512" json:"error_message"`
	Cost             float64   `json:"cost"` // 本次费用(元)
}

func (UsageLog) TableName() string { return "usage_logs" }

// UsageStatsDaily 每日使用统计聚合表
type UsageStatsDaily struct {
	Date             time.Time `gorm:"primaryKey;type:date" json:"date"`
	UserID           uint      `gorm:"primaryKey" json:"user_id"`
	ChannelID        uint      `gorm:"primaryKey" json:"channel_id"`
	ModelName        string    `gorm:"primaryKey;size:128" json:"model_name"`
	RequestCount     int       `gorm:"default:0" json:"request_count"`
	SuccessCount     int       `gorm:"default:0" json:"success_count"`
	PromptTokens     int       `gorm:"default:0" json:"prompt_tokens"`
	CompletionTokens int       `gorm:"default:0" json:"completion_tokens"`
	TotalTokens      int       `gorm:"default:0" json:"total_tokens"`
	Cost             float64   `gorm:"default:0" json:"cost"`
	Revenue          float64   `gorm:"default:0" json:"revenue"`
}

func (UsageStatsDaily) TableName() string { return "usage_stats_daily" }
