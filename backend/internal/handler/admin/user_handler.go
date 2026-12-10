package admin

import (
	"strconv"

	"github.com/gin-gonic/gin"
	"github.com/maas-platform/backend/internal/model"
	"github.com/maas-platform/backend/internal/repository"
	"github.com/maas-platform/backend/pkg/response"
	"golang.org/x/crypto/bcrypt"
)

type UserHandler struct {
	userRepo *repository.UserRepo
}

func NewUserHandler(repo *repository.UserRepo) *UserHandler {
	return &UserHandler{userRepo: repo}
}

// List 用户列表（仅管理员）
func (h *UserHandler) List(c *gin.Context) {
	page, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	pageSize, _ := strconv.Atoi(c.DefaultQuery("page_size", "20"))

	users, total, err := h.userRepo.List(page, pageSize)
	if err != nil {
		response.InternalError(c, err.Error())
		return
	}

	response.OK(c, gin.H{
		"items":     users,
		"total":     total,
		"page":      page,
		"page_size": pageSize,
	})
}

// Create 创建用户
func (h *UserHandler) Create(c *gin.Context) {
	var req CreateUserRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "参数错误: "+err.Error())
		return
	}

	if h.userRepo.Exists(req.Username) {
		response.BadRequest(c, "用户名已存在")
		return
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(req.Password), bcrypt.DefaultCost)
	if err != nil {
		response.InternalError(c, "密码加密失败")
		return
	}

	user := &model.User{
		Username:     req.Username,
		PasswordHash: string(hash),
		Role:         req.Role,
		Quota:        req.Quota,
		Status:       1,
	}

	if err := h.userRepo.Create(user); err != nil {
		response.InternalError(c, "创建失败")
		return
	}

	// 不返回密码哈希
	user.PasswordHash = ""
	response.OK(c, user)
}

type CreateUserRequest struct {
	Username string  `json:"username" binding:"required"`
	Password string  `json:"password" binding:"required,min=6"`
	Role     string  `json:"role"`
	Quota    float64 `json:"quota"`
}

// Update 更新用户
func (h *UserHandler) Update(c *gin.Context) {
	id, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	user, err := h.userRepo.GetByID(uint(id))
	if err != nil {
		response.NotFound(c, "用户不存在")
		return
	}

	var req UpdateUserRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "参数错误")
		return
	}

	if req.Role != "" {
		user.Role = req.Role
	}
	if req.Status != 0 {
		user.Status = req.Status
	}
	if req.Quota != 0 {
		user.Quota = req.Quota
	}
	if req.Password != "" {
		hash, _ := bcrypt.GenerateFromPassword([]byte(req.Password), bcrypt.DefaultCost)
		user.PasswordHash = string(hash)
	}

	if err := h.userRepo.Update(user); err != nil {
		response.InternalError(c, "更新失败")
		return
	}

	user.PasswordHash = ""
	response.OK(c, user)
}

type UpdateUserRequest struct {
	Role     string  `json:"role"`
	Status   int     `json:"status"`
	Quota    float64 `json:"quota"`
	Password string  `json:"password"`
}

// Delete 删除用户（软删除）
func (h *UserHandler) Delete(c *gin.Context) {
	id, _ := strconv.ParseUint(c.Param("id"), 10, 64)
	// 软删除通过 gorm DeletedAt 自动处理
	user, err := h.userRepo.GetByID(uint(id))
	if err != nil {
		response.NotFound(c, "用户不存在")
		return
	}
	user.Status = 0 // 先禁用
	h.userRepo.Update(user)
	response.OK(c, nil)
}
