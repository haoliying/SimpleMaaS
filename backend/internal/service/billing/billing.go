package billing

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/maas-platform/backend/internal/model"
	"github.com/maas-platform/backend/internal/repository"
	"github.com/redis/go-redis/v9"
)

// BillingService 计费服务
type BillingService struct {
	redis       *redis.Client
	keyRepo     *repository.ApiKeyRepo
	userRepo    *repository.UserRepo
	channelRepo *repository.ChannelRepo
	usageRepo   *repository.UsageRepo
}

func NewBillingService(
	redisClient *redis.Client,
	keyRepo *repository.ApiKeyRepo,
	userRepo *repository.UserRepo,
	channelRepo *repository.ChannelRepo,
	usageRepo *repository.UsageRepo,
) *BillingService {
	return &BillingService{
		redis:       redisClient,
		keyRepo:     keyRepo,
		userRepo:    userRepo,
		channelRepo: channelRepo,
		usageRepo:   usageRepo,
	}
}

// CalculateCost 根据模型价格和 Token 用量计算费用
func (b *BillingService) CalculateCost(modelName string, promptTokens, completionTokens int) float64 {
	inputPrice, outputPrice, found := b.channelRepo.GetPriceByModel(modelName)
	if !found {
		// 渠道未配置价格时的兜底单价（元/千 tokens）
		inputPrice, outputPrice = 0.002, 0.01
		if isExpensiveModel(modelName) {
			inputPrice, outputPrice = 0.05, 0.15
		}
	}

	inputCost := float64(promptTokens) * inputPrice / 1000.0
	outputCost := float64(completionTokens) * outputPrice / 1000.0
	return inputCost + outputCost
}

// isExpensiveModel 简单判断是否是高价位模型
func isExpensiveModel(name string) bool {
	expensive := []string{"gpt-4", "claude-3-opus", "claude-3.5", "gemini-2.5-pro", "o1", "o3"}
	for _, e := range expensive {
		if strings.Contains(name, e) {
			return true
		}
	}
	return false
}

// DeductAndLog 扣减配额并记录日志
func (b *BillingService) DeductAndLog(
	apiKeyID uint,
	userID uint,
	channelID uint,
	channelName string,
	modelName string,
	promptTokens, completionTokens int,
	status int,
	errorMsg string,
	totalTime int,
) (float64, error) {
	// 失败请求不计费
	var cost float64
	if status == 200 {
		cost = b.CalculateCost(modelName, promptTokens, completionTokens)
	}

	now := time.Now()

	// 1) 写入使用日志
	usageLog := &model.UsageLog{
		CreatedAt:        now,
		UserID:           userID,
		ApiKeyID:         apiKeyID,
		ChannelID:        channelID,
		ChannelName:      channelName,
		ModelName:        modelName,
		PromptTokens:     promptTokens,
		CompletionTokens: completionTokens,
		TotalTokens:      promptTokens + completionTokens,
		RequestTime:      now.Add(-time.Duration(totalTime) * time.Millisecond),
		ResponseTime:     now,
		TotalTime:        totalTime,
		Status:           status,
		ErrorMessage:     errorMsg,
		Cost:             cost,
	}

	if err := b.usageRepo.CreateLog(usageLog); err != nil {
		log.Printf("[billing] failed to create usage log: %v", err)
	}

	// 2) 成功才扣减
	if status != 200 {
		return cost, nil
	}

	// 3) 扣减 ApiKey 配额
	if err := b.keyRepo.AddUsedQuota(apiKeyID, cost); err != nil {
		log.Printf("[billing] failed to deduct key quota: %v", err)
	}

	// 4) 更新 Redis 实时计数（日消费）；Redis 不可用时跳过
	if b.redis != nil {
		ctx := context.Background()
		dateStr := now.Format("2006-01-02")

		keyDailyCost := fmt.Sprintf("%s%d:%s", model.KeyRealtimeDailyCost, apiKeyID, dateStr)
		b.redis.IncrByFloat(ctx, keyDailyCost, cost)
		b.redis.Expire(ctx, keyDailyCost, 48*time.Hour)

		keyDailyCount := fmt.Sprintf("%s%d:%s", model.KeyRealtimeDailyCount, apiKeyID, dateStr)
		b.redis.Incr(ctx, keyDailyCount)
		b.redis.Expire(ctx, keyDailyCount, 48*time.Hour)

		keyDailyUsed := fmt.Sprintf("%s%d:%s", model.KeyRealtimeDailyUsed, apiKeyID, dateStr)
		b.redis.IncrBy(ctx, keyDailyUsed, int64(promptTokens+completionTokens))
		b.redis.Expire(ctx, keyDailyUsed, 48*time.Hour)

		if userID > 0 {
			userDailyCost := fmt.Sprintf("%s%d:%s", model.KeyUserDailyCost, userID, dateStr)
			b.redis.IncrByFloat(ctx, userDailyCost, cost)
			b.redis.Expire(ctx, userDailyCost, 48*time.Hour)
		}
	}

	// 5) 用户配额更新
	if userID > 0 {
		user, err := b.userRepo.GetByID(userID)
		if err == nil {
			user.UsedQuota += cost
			b.userRepo.Update(user)
		}
	}

	return cost, nil
}

// CheckQuota 检查是否还够（用于请求前快速检查）
func (b *BillingService) CheckQuota(apiKeyID uint, userID uint, estimatedCost float64) error {
	// 检查 Key 总配额
	key, err := b.keyRepo.GetByID(apiKeyID)
	if err != nil {
		return err
	}
	if key.TotalQuota > 0 && key.UsedQuota+estimatedCost > key.TotalQuota {
		return errors.New("API Key 总配额不足")
	}

	// 检查用户总配额
	if userID > 0 {
		user, err := b.userRepo.GetByID(userID)
		if err == nil && user.Quota > 0 {
			if user.UsedQuota+estimatedCost > user.Quota {
				return errors.New("用户总配额不足")
			}
		}
	}

	return nil
}
