package model

import (
	"context"
	"fmt"
	"log"
	"time"

	"github.com/maas-platform/backend/internal/config"
	"github.com/redis/go-redis/v9"
)

// InitRedis 初始化 Redis 连接
func InitRedis(cfg *config.RedisConfig) (*redis.Client, error) {
	rdb := redis.NewClient(&redis.Options{
		Addr:     cfg.Addr(),
		Password: cfg.Password,
		DB:       cfg.DB,
		PoolSize: 20,
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	if err := rdb.Ping(ctx).Err(); err != nil {
		return nil, fmt.Errorf("redis ping: %w", err)
	}

	log.Println("[redis] Redis connected successfully")
	return rdb, nil
}

// RedisKey 统一管理 Redis Key 命名
const (
	// ApiKey 前缀
	KeyApiKey       = "maas:apikey:valid:"  // api_key → ApiKey JSON hash
	KeyApiKeyPrefix = "maas:apikey:prefix:" // key_prefix → full key hash

	// 限流前缀
	KeyRatelimitQPM         = "maas:ratelimit:qpm:"         // per key qpm
	KeyRatelimitTPM         = "maas:ratelimit:tpm:"         // per key tpm
	KeyRatelimitConcurrency = "maas:ratelimit:concurrency:" // 并发数

	// 实时统计前缀
	KeyRealtimeDailyCost  = "maas:realtime:daily_cost:"  // per key 今日消费
	KeyRealtimeDailyCount = "maas:realtime:daily_count:" // per key 今日调用
	KeyRealtimeDailyUsed  = "maas:realtime:daily_used:"  // per key 今日 Token

	// 渠道健康
	KeyChannelHealth = "maas:channel:health:" // channel_id → last_check_result

	// 用户日消费
	KeyUserDailyCost = "maas:user:daily_cost:"
)
