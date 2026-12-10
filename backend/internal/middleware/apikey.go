package middleware

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/maas-platform/backend/internal/model"
	"github.com/maas-platform/backend/internal/repository"
	"github.com/maas-platform/backend/internal/service/channel"
	"github.com/redis/go-redis/v9"
)

// ApiKeyContext Api Key 鉴权结果（存入 gin context）
type ApiKeyContext struct {
	ApiKey *model.ApiKey
	User   *model.User
	RawKey string
}

// HashApiKey 计算 Key 的 SHA-256 摘要
func HashApiKey(key string) string {
	h := sha256.Sum256([]byte(key))
	return hex.EncodeToString(h[:])
}

// ApiKeyAuth API Key 鉴权中间件（对外 /v1/* 接口），Redis 不可用时自动降级为仅查库
func ApiKeyAuth(rdb *redis.Client, keyRepo *repository.ApiKeyRepo, userRepo *repository.UserRepo) gin.HandlerFunc {
	return func(c *gin.Context) {
		rawKey := extractAPIKey(c)
		if rawKey == "" {
			abortAuth(c, http.StatusUnauthorized, "缺少 API Key", "invalid_api_key")
			return
		}

		keyHash := HashApiKey(rawKey)
		var apiKey *model.ApiKey

		if rdb != nil {
			if cached, err := rdb.Get(context.Background(), model.KeyApiKey+keyHash).Result(); err == nil && cached != "" {
				var k model.ApiKey
				if json.Unmarshal([]byte(cached), &k) == nil {
					apiKey = &k
				}
			}
		}

		if apiKey == nil {
			k, err := keyRepo.GetByHash(keyHash)
			if err != nil {
				abortAuth(c, http.StatusUnauthorized, "无效的 API Key", "invalid_api_key")
				return
			}
			apiKey = k
			if rdb != nil {
				if data, err := json.Marshal(apiKey); err == nil {
					rdb.Set(context.Background(), model.KeyApiKey+keyHash, data, 5*time.Minute)
				}
			}
		}

		if apiKey.Status != 1 {
			abortAuth(c, http.StatusUnauthorized, "API Key 已禁用", "disabled_api_key")
			return
		}
		if apiKey.ExpiredAt != nil && time.Now().After(*apiKey.ExpiredAt) {
			abortAuth(c, http.StatusUnauthorized, "API Key 已过期", "expired_api_key")
			return
		}

		user, err := userRepo.GetByID(apiKey.UserID)
		if err != nil || user.Status != 1 {
			abortAuth(c, http.StatusUnauthorized, "关联用户不存在或已禁用", "invalid_user")
			return
		}

		if apiKey.IPWhitelist != "" && !ipAllowed(apiKey.IPWhitelist, c.ClientIP()) {
			abortAuth(c, http.StatusForbidden, "IP 不在白名单内", "ip_not_allowed")
			return
		}

		c.Set("apiKeyContext", &ApiKeyContext{ApiKey: apiKey, User: user, RawKey: rawKey})
		c.Next()
	}
}

func extractAPIKey(c *gin.Context) string {
	if auth := c.GetHeader("Authorization"); auth != "" {
		parts := strings.SplitN(auth, " ", 2)
		if len(parts) == 2 && strings.EqualFold(parts[0], "bearer") {
			return strings.TrimSpace(parts[1])
		}
		return strings.TrimSpace(auth)
	}
	if k := c.GetHeader("apikey"); k != "" {
		return k
	}
	return c.GetHeader("api-key")
}

func ipAllowed(whitelist, ip string) bool {
	for _, allowed := range strings.Split(whitelist, ",") {
		allowed = strings.TrimSpace(allowed)
		if allowed == "*" || allowed == ip {
			return true
		}
	}
	return false
}

func abortAuth(c *gin.Context, status int, message, code string) {
	c.JSON(status, gin.H{
		"error": gin.H{"message": message, "type": "authentication_error", "code": code},
	})
	c.Abort()
}

// GetApiKeyContext 从 context 获取鉴权信息
func GetApiKeyContext(c *gin.Context) *ApiKeyContext {
	v, ok := c.Get("apiKeyContext")
	if !ok {
		return nil
	}
	akc, _ := v.(*ApiKeyContext)
	return akc
}

// QuotaCheck 配额预检查：Key 总额度 / Key 日限额 / 用户总额度
func QuotaCheck(rdb *redis.Client) gin.HandlerFunc {
	return func(c *gin.Context) {
		akc := GetApiKeyContext(c)
		if akc == nil {
			c.Abort()
			return
		}

		key, user := akc.ApiKey, akc.User

		if key.TotalQuota > 0 && key.UsedQuota >= key.TotalQuota {
			abortQuota(c, "API Key 配额已用完", "total_quota_exceeded")
			return
		}

		if key.DailyLimit > 0 && rdb != nil {
			costKey := fmt.Sprintf("%s%d:%s", model.KeyRealtimeDailyCost, key.ID, time.Now().Format("2006-01-02"))
			if used, err := rdb.Get(context.Background(), costKey).Float64(); err == nil && used >= key.DailyLimit {
				abortQuota(c, "API Key 今日限额已用完", "daily_limit_exceeded")
				return
			}
		}

		if user.Quota > 0 && user.UsedQuota >= user.Quota {
			abortQuota(c, "用户配额已用完", "user_quota_exceeded")
			return
		}

		c.Next()
	}
}

func abortQuota(c *gin.Context, message, code string) {
	c.JSON(http.StatusPaymentRequired, gin.H{
		"error": gin.H{"message": message, "type": "insufficient_quota", "code": code},
	})
	c.Abort()
}

// KeyRateLimit 按 Key 配置的 QPM / TPM 限流（Redis 原子计数）
func KeyRateLimit(rdb *redis.Client) gin.HandlerFunc {
	return func(c *gin.Context) {
		if rdb == nil {
			c.Next()
			return
		}
		akc := GetApiKeyContext(c)
		if akc == nil || akc.ApiKey == nil {
			c.Next()
			return
		}

		key := akc.ApiKey
		ctx := context.Background()
		keyID := strconv.FormatUint(uint64(key.ID), 10)
		window := time.Now().Format("2006-01-02-15-04")

		if key.QPM > 0 {
			qpmKey := model.KeyRatelimitQPM + keyID + ":" + window
			count, err := rdb.Incr(ctx, qpmKey).Result()
			if err == nil {
				if count == 1 {
					rdb.Expire(ctx, qpmKey, 2*time.Minute)
				}
				if count > int64(key.QPM) {
					abortRateLimit(c, fmt.Sprintf("QPM 超限（%d 次/分钟）", key.QPM))
					return
				}
			}
		}

		if key.TPM > 0 {
			estimated := estimateRequestTokens(c)
			tpmKey := model.KeyRatelimitTPM + keyID + ":" + window
			used, err := rdb.Get(ctx, tpmKey).Int64()
			if err == nil && used+int64(estimated) > int64(key.TPM) {
				abortRateLimit(c, fmt.Sprintf("TPM 超限（%d tokens/分钟）", key.TPM))
				return
			}
			rdb.IncrBy(ctx, tpmKey, int64(estimated))
			rdb.Expire(ctx, tpmKey, 2*time.Minute)
		}

		c.Next()
	}
}

// estimateRequestTokens 读取并恢复请求体，估算 prompt tokens
func estimateRequestTokens(c *gin.Context) int {
	if c.Request.Body == nil {
		return 0
	}
	body, err := io.ReadAll(c.Request.Body)
	c.Request.Body = io.NopCloser(bytes.NewBuffer(body))
	if err != nil || len(body) == 0 {
		return 0
	}
	return channel.EstimatePromptTokens(body)
}

func abortRateLimit(c *gin.Context, message string) {
	c.JSON(http.StatusTooManyRequests, gin.H{
		"error": gin.H{"message": message, "type": "rate_limit_exceeded", "code": "rate_limit_exceeded"},
	})
	c.Abort()
}
