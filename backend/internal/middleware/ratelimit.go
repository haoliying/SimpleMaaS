package middleware

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/maas-platform/backend/internal/model"
	"github.com/redis/go-redis/v9"
)

// RateLimit 基于 Redis 的 QPM/TPM 限流
// qpm: 每分钟请求数限制，0=不限制
// tpm: 每分钟 Token 数限制，0=不限制
func RateLimit(rdb *redis.Client, qpm, tpm int) gin.HandlerFunc {
	return func(c *gin.Context) {
		akc := GetApiKeyContext(c)
		if akc == nil {
			c.Next()
			return
		}

		ctx := context.Background()
		keyID := strconv.FormatUint(uint64(akc.ApiKey.ID), 10)
		windowKey := time.Now().Format("2006-01-02-15-04")

		// 1) QPM 检查
		if qpm > 0 {
			qpmKey := model.KeyRatelimitQPM + keyID + ":" + windowKey
			count, err := rdb.Incr(ctx, qpmKey).Result()
			if err != nil {
				// Redis 出错则放行，不阻塞业务
				c.Next()
				return
			}
			if count == 1 {
				rdb.Expire(ctx, qpmKey, 2*time.Minute)
			}
			if count > int64(qpm) {
				c.JSON(http.StatusTooManyRequests, gin.H{
					"error": gin.H{
						"message": fmt.Sprintf("QPM 限流触发，当前限制 %d 次/分钟", qpm),
						"type":    "rate_limit_exceeded",
						"code":    "rate_limit_exceeded",
					},
				})
				c.Abort()
				return
			}
		}

		// 2) TPM 检查（仅在有预估 Token 时检查）
		if tpm > 0 {
			estimatedTokens, exists := c.Get("estimatedTokens")
			if exists {
				tpmKey := model.KeyRatelimitTPM + keyID + ":" + windowKey
				val, _ := rdb.Get(ctx, tpmKey).Int64()
				if val+int64(estimatedTokens.(int)) > int64(tpm) {
					c.JSON(http.StatusTooManyRequests, gin.H{
						"error": gin.H{
							"message": fmt.Sprintf("TPM 限流触发，当前限制 %d tokens/分钟", tpm),
							"type":    "rate_limit_exceeded",
							"code":    "rate_limit_exceeded",
						},
					})
					c.Abort()
					return
				}
				// 预占位（实际在响应完再精确更新）
				rdb.IncrBy(ctx, tpmKey, int64(estimatedTokens.(int)))
				rdb.Expire(ctx, tpmKey, 2*time.Minute)
			}
		}

		c.Next()
	}
}

// ConcurrentLimit 并发数限制
func ConcurrentLimit(rdb *redis.Client, maxConcurrent int) gin.HandlerFunc {
	return func(c *gin.Context) {
		akc := GetApiKeyContext(c)
		if akc == nil {
			c.Next()
			return
		}

		ctx := context.Background()
		keyID := strconv.FormatUint(uint64(akc.ApiKey.ID), 10)
		concKey := model.KeyRatelimitConcurrency + keyID

		count, err := rdb.Incr(ctx, concKey).Result()
		if err != nil {
			c.Next()
			return
		}

		// 设置过期防止泄漏
		rdb.Expire(ctx, concKey, 10*time.Minute)

		if count > int64(maxConcurrent) {
			rdb.Decr(ctx, concKey)
			c.JSON(http.StatusTooManyRequests, gin.H{
				"error": gin.H{
					"message": fmt.Sprintf("并发数限流，当前限制 %d", maxConcurrent),
					"type":    "rate_limit_exceeded",
					"code":    "concurrent_limit_exceeded",
				},
			})
			c.Abort()
			return
		}

		// 请求结束后递减
		c.Next()
		rdb.Decr(ctx, concKey)
	}
}
