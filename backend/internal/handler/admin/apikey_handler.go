package admin

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"math/big"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/maas-platform/backend/internal/middleware"
	"github.com/maas-platform/backend/internal/model"
	"github.com/maas-platform/backend/internal/repository"
	"github.com/maas-platform/backend/pkg/response"
	"gorm.io/gorm"
)

type ApiKeyHandler struct {
	keyRepo  *repository.ApiKeyRepo
	userRepo *repository.UserRepo
}

func NewApiKeyHandler(keyRepo *repository.ApiKeyRepo, userRepo *repository.UserRepo) *ApiKeyHandler {
	return &ApiKeyHandler{keyRepo: keyRepo, userRepo: userRepo}
}

// List 列表
func (h *ApiKeyHandler) List(c *gin.Context) {
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	pageSize, _ := strconv.Atoi(c.DefaultQuery("page_size", "20"))

	userCtx, _ := c.Get("user")
	u := userCtx.(middleware.JWTUser)

	var keys []model.ApiKey
	var total int64
	var err error

	if u.Role == "admin" {
		keys, total, err = h.keyRepo.List(0, page, pageSize)
	} else {
		keys, total, err = h.keyRepo.List(u.ID, page, pageSize)
	}

	if err != nil {
		response.InternalError(c, err.Error())
		return
	}

	response.OK(c, gin.H{
		"items":     keys,
		"total":     total,
		"page":      page,
		"page_size": pageSize,
	})
}

// Create 创建
func (h *ApiKeyHandler) Create(c *gin.Context) {
	var req CreateKeyRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "参数错误")
		return
	}

	userCtx, _ := c.Get("user")
	u := userCtx.(middleware.JWTUser)

	// 只有管理员能给其他用户创建
	targetUserID := u.ID
	if req.UserID != 0 && u.Role == "admin" {
		targetUserID = req.UserID
	}

	// 生成随机 Key
	rawKey := generateApiKey()
	keyHash := hashApiKey(rawKey)

	expiredAt := req.ExpiredAt
	if req.ExpiredDays > 0 {
		t := time.Now().AddDate(0, 0, req.ExpiredDays)
		expiredAt = &t
	}

	key := &model.ApiKey{
		Name:         req.Name,
		UserID:       targetUserID,
		KeyHash:      keyHash,
		KeyPrefix:    rawKey[:12],
		Status:       1,
		TotalQuota:   req.TotalQuota,
		DailyLimit:   req.DailyLimit,
		QPM:          req.QPM,
		TPM:          req.TPM,
		ModelsFilter: req.ModelsFilter,
		IPWhitelist:  req.IPWhitelist,
		ExpiredAt:    expiredAt,
	}

	if err := h.keyRepo.Create(key); err != nil {
		response.InternalError(c, "创建失败: "+err.Error())
		return
	}

	// 返回完整 Key（只在创建时显示一次）
	response.OK(c, gin.H{
		"id":         key.ID,
		"key":        rawKey, // 唯一一次展示
		"key_prefix": key.KeyPrefix,
		"message":    "请立即保存此 Key，关闭后将无法再次查看",
	})
}

type CreateKeyRequest struct {
	Name         string     `json:"name"`
	UserID       uint       `json:"user_id"`
	TotalQuota   float64    `json:"total_quota"`
	DailyLimit   float64    `json:"daily_limit"`
	QPM          int        `json:"qpm"`
	TPM          int        `json:"tpm"`
	ExpiredDays  int        `json:"expired_days"`
	ExpiredAt    *time.Time `json:"expired_at"`
	ModelsFilter string     `json:"models_filter"`
	IPWhitelist  string     `json:"ip_whitelist"`
}

// Update 更新
func (h *ApiKeyHandler) Update(c *gin.Context) {
	id, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	key, err := h.keyRepo.GetByID(uint(id))
	if err != nil {
		response.NotFound(c, "Key 不存在")
		return
	}

	var update UpdateKeyRequest
	if err := c.ShouldBindJSON(&update); err != nil {
		response.BadRequest(c, "参数错误")
		return
	}

	if update.Name != "" {
		key.Name = update.Name
	}
	if update.Status != 0 {
		key.Status = update.Status
	}
	if update.TotalQuota != 0 {
		key.TotalQuota = update.TotalQuota
	}
	if update.DailyLimit != 0 {
		key.DailyLimit = update.DailyLimit
	}
	if update.QPM != nil {
		key.QPM = *update.QPM
	}
	if update.TPM != nil {
		key.TPM = *update.TPM
	}
	key.ModelsFilter = update.ModelsFilter
	key.IPWhitelist = update.IPWhitelist
	if update.ExpiredAt != nil {
		key.ExpiredAt = update.ExpiredAt
	}

	if err := h.keyRepo.Update(key); err != nil {
		response.InternalError(c, "更新失败")
		return
	}
	response.OK(c, key)
}

type UpdateKeyRequest struct {
	Name         string     `json:"name"`
	Status       int        `json:"status"`
	TotalQuota   float64    `json:"total_quota"`
	DailyLimit   float64    `json:"daily_limit"`
	QPM          *int       `json:"qpm"`
	TPM          *int       `json:"tpm"`
	ModelsFilter string     `json:"models_filter"`
	IPWhitelist  string     `json:"ip_whitelist"`
	ExpiredAt    *time.Time `json:"expired_at"`
}

// Delete 删除
func (h *ApiKeyHandler) Delete(c *gin.Context) {
	id, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	if err := h.keyRepo.Delete(uint(id)); err != nil {
		response.InternalError(c, "删除失败")
		return
	}
	response.OK(c, nil)
}

// ResetKey 重置 Key（生成新值，废弃旧 Key）
func (h *ApiKeyHandler) ResetKey(c *gin.Context) {
	id, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	key, err := h.keyRepo.GetByID(uint(id))
	if err != nil {
		response.NotFound(c, "Key 不存在")
		return
	}

	rawKey := generateApiKey()
	key.KeyHash = hashApiKey(rawKey)
	key.KeyPrefix = rawKey[:12]

	if err := h.keyRepo.Update(key); err != nil {
		response.InternalError(c, "重置失败")
		return
	}

	response.OK(c, gin.H{
		"key":     rawKey,
		"message": "请立即保存此 Key，关闭后将无法再次查看",
	})
}

// ============================================================================
// Key 生成工具
// ============================================================================

func generateApiKey() string {
	// 格式: maas-xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx
	const charset = "abcdefghijklmnopqrstuvwxyz0123456789"
	b := make([]byte, 32)
	for i := range b {
		n, _ := rand.Int(rand.Reader, big.NewInt(int64(len(charset))))
		b[i] = charset[n.Int64()]
	}
	return "maas-" + string(b)
}

func hashApiKey(key string) string {
	h := sha256.Sum256([]byte(key))
	return hex.EncodeToString(h[:])
}

// 引用 middleware 避免 unused import
var _ = middleware.HashApiKey
var _ = gorm.ErrRecordNotFound
