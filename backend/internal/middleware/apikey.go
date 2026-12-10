package middleware

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/maas-platform/backend/internal/model"
	"github.com/maas-platform/backend/internal/repository"
	"github.com/redis/go-redis/v9"
)

// ApiKey鉴权结果（存入 context）
type ApiKeyContext struct {
	ApiKey  *model.ApiKey
	User    *model.User
	RawKey  string // 完整 key（仅本次请求有效）
}

// 生成 key hash 用于存储
func HashApiKey(key string) string {
	h := sha256.Sum256([]byte(key))
	return hex.EncodeToString(h[:])
}

// ApiKeyAuth API Key 鉴权中间件（对外 /v1/* 接口用）
func ApiKeyAuth(rdb *redis.Client, keyRepo *repository.ApiKeyRepo, userRepo *repository.UserRepo) gin.HandlerFunc {
	return func(c *gin.Context) {
		// 多种方式传 key: Authorization Bearer / Authorization 直接 / apikey header
		var rawKey string

		authHeader := c.GetHeader("Authorization")
		if authHeader != "" {
			parts := strings.SplitN(authHeader, " ", 2)
			if len(parts) == 2 && strings.ToLower(parts[0]) == "bearer" {
				rawKey = parts[1]
			} else {
				rawKey = authHeader
			}
		} else if k := c.GetHeader("apikey"); k != "" {
			rawKey = k
		} else if k := c.GetHeader("api-key"); k != "" {
			rawKey = k
		}

		if rawKey == "" {
			c.JSON(http.StatusUnauthorized, gin.H{
				"error": gin.H{"message": "缺少 API Key", "type": "authentication_error", "code": "invalid_api_key"},
			})
			c.Abort()
			return
		}

		keyHash := HashApiKey(rawKey)

		// 1) 先查 Redis 缓存
		ctx := context.Background()
		cachedKey, err := rdb.Get(ctx, model.KeyApiKey+keyHash).Result()
		var apiKey *model.ApiKey

		if err == nil && cachedKey != "" {
			// 反序列化
			var k model.ApiKey
			if jsonErr := json.Unmarshal([]byte(cachedKey), &k); jsonErr == nil {
				apiKey = &k
			}
		}

		// 2) Redis 没有，查数据库
		if apiKey == nil {
			apiKey, err = keyRepo.GetByHash(keyHash)
			if err != nil {
				c.JSON(http.StatusUnauthorized, gin.H{
					"error": gin.H{"message": "无效的 API Key", "type": "authentication_error", "code": "invalid_api_key"},
				})
				c.Abort()
				return
			}

			// 写入 Redis 缓存（5分钟）
			if keyJSON, jsonErr := json.Marshal(apiKey); jsonErr == nil {
				rdb.Set(ctx, model.KeyApiKey+keyHash, keyJSON, 5*time.Minute)
			}
		}

		// 3) 检查状态
		if apiKey.Status != 1 {
			c.JSON(http.StatusUnauthorized, gin.H{
				"error": gin.H{"message": "API Key 已禁用", "type": "authentication_error", "code": "disabled_api_key"},
			})
			c.Abort()
			return
		}

		// 4) 检查过期
		if apiKey.ExpiredAt != nil && time.Now().After(*apiKey.ExpiredAt) {
			c.JSON(http.StatusUnauthorized, gin.H{
				"error": gin.H{"message": "API Key 已过期", "type": "authentication_error", "code": "expired_api_key"},
			})
			c.Abort()
			return
		}

		// 5) 检查用户状态
		user, err := userRepo.GetByID(apiKey.UserID)
		if err != nil || user.Status != 1 {
			c.JSON(http.StatusUnauthorized, gin.H{
				"error": gin.H{"message": "关联用户不存在或已禁用", "type": "authentication_error"},
			})
			c.Abort()
			return
		}

		// 6) 检查 IP 白名单
		if apiKey.IPWhitelist != "" {
			ip := c.ClientIP()
			allowed := false
			for _, allowedIP := range strings.Split(apiKey.IPWhitelist, ",") {
				allowedIP = strings.TrimSpace(allowedIP)
				if allowedIP == ip || allowedIP == "*" {
					allowed = true
					break
				}
			}
			if !allowed {
				c.JSON(http.StatusForbidden, gin.H{
					"error": gin.H{"message": "IP 不在白名单内", "type": "access_denied"},
				})
				c.Abort()
				return
			}
		}

		// 存入 context
		c.Set("apiKeyContext", &ApiKeyContext{
			ApiKey: apiKey,
			User:   user,
			RawKey: rawKey,
		})
		c.Next()
	}
}

// GetApiKeyContext 从 context 获取 ApiKeyContext
func GetApiKeyContext(c *gin.Context) *ApiKeyContext {
	v, ok := c.Get("apiKeyContext")
	if !ok {
		return nil
	}
	return v.(*ApiKeyContext)
}

// QuotaCheck 配额检查中间件（进入代理前检查）
func QuotaCheck() gin.HandlerFunc {
	return func(c *gin.Context) {
		akc := GetApiKeyContext(c)
		if akc == nil {
			c.Abort()
			return
		}

		key := akc.ApiKey
		user := akc.User

		// 检查 Key 总配额
		if key.TotalQuota > 0 && key.UsedQuota >= key.TotalQuota {
			c.JSON(http.StatusPaymentRequired, gin.H{
				"error": gin.H{"message": "API Key 配额已用完", "type": "quota_exceeded", "code": "total_quota_exceeded"},
			})
			c.Abort()
			return
		}

		// 检查 Key 日限额（Redis 实时值）
		if key.DailyLimit > 0 {
			ctx := context.Background()
			dateKey := fmt.Sprintf("%s%s:%s", model.KeyRealtimeDailyCost, strconv.FormatUint(uint64(key.ID), 10),
				time.Now().Format("2006-01-02"))
			todayCost, _ := c.Get("redisDailyCost")

			// 如果没有预先估算，跳过（代理层会精确检查）
			if todayCost != nil {
				if cost, ok := todayCost.(float64); ok && cost >= key.DailyLimit {
					c.JSON(http.StatusPaymentRequired, gin.H{
						"error": gin.H{"message": "今日限额已用完", "type": "quota_exceeded", "code": "daily_limit_exceeded"},
					})
					c.Abort()
					return
				}
			}
			_ = ctx
			_ = dateKey
		}

		// 检查用户总配额
		if user.Quota > 0 && user.UsedQuota >= user.Quota {
			c.JSON(http.StatusPaymentRequired, gin.H{
				"error": gin.H{"message": "用户配额已用完", "type": "quota_exceeded"},
			})
			c.Abort()
			return
		}

		c.Next()
	}
}
