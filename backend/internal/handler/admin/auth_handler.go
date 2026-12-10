package admin

import (
	"errors"
	"log"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	"github.com/maas-platform/backend/internal/config"
	"github.com/maas-platform/backend/internal/middleware"
	"github.com/maas-platform/backend/internal/model"
	"github.com/maas-platform/backend/internal/repository"
	"github.com/maas-platform/backend/pkg/response"
	"golang.org/x/crypto/bcrypt"
)

type AuthHandler struct {
	userRepo *repository.UserRepo
	cfg      *config.JWTConfig
}

func NewAuthHandler(userRepo *repository.UserRepo, cfg *config.JWTConfig) *AuthHandler {
	return &AuthHandler{userRepo: userRepo, cfg: cfg}
}

type LoginRequest struct {
	Username string `json:"username" binding:"required"`
	Password string `json:"password" binding:"required"`
}

type LoginResponse struct {
	Token    string `json:"token"`
	UserID   uint   `json:"user_id"`
	Username string `json:"username"`
	Role     string `json:"role"`
}

// Login 登录
func (h *AuthHandler) Login(c *gin.Context) {
	var req LoginRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "参数错误")
		return
	}

	user, err := h.userRepo.GetByUsername(req.Username)
	if err != nil {
		response.Unauthorized(c, "用户名或密码错误")
		return
	}

	if user.Status != 1 {
		response.Forbidden(c, "账号已禁用")
		return
	}

	if err := bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(req.Password)); err != nil {
		response.Unauthorized(c, "用户名或密码错误")
		return
	}

	// 生成 JWT
	token, err := middleware.GenerateToken(&middleware.JWTUser{
		ID:       user.ID,
		Username: user.Username,
		Role:     user.Role,
	}, h.cfg)
	if err != nil {
		response.InternalError(c, "Token 生成失败")
		return
	}

	response.OK(c, LoginResponse{
		Token:    token,
		UserID:   user.ID,
		Username: user.Username,
		Role:     user.Role,
	})
}

// CurrentUser 获取当前登录用户信息
func (h *AuthHandler) CurrentUser(c *gin.Context) {
	user, ok := c.Get("user")
	if !ok {
		response.Unauthorized(c, "未登录")
		return
	}
	u := user.(middleware.JWTUser)
	response.OK(c, u)
}

// ChangePassword 修改密码
type ChangePasswordRequest struct {
	OldPassword string `json:"old_password" binding:"required"`
	NewPassword string `json:"new_password" binding:"required,min=6"`
}

func (h *AuthHandler) ChangePassword(c *gin.Context) {
	var req ChangePasswordRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		response.BadRequest(c, "参数错误")
		return
	}

	userCtx := c.GetUint("userID")
	_ = userCtx // 我们从 context 的 user 对象取
	userAny, _ := c.Get("user")
	u := userAny.(middleware.JWTUser)

	user, err := h.userRepo.GetByID(u.ID)
	if err != nil {
		response.InternalError(c, "用户不存在")
		return
	}

	if err := bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(req.OldPassword)); err != nil {
		response.BadRequest(c, "原密码错误")
		return
	}

	hash, _ := bcrypt.GenerateFromPassword([]byte(req.NewPassword), bcrypt.DefaultCost)
	user.PasswordHash = string(hash)

	if err := h.userRepo.Update(user); err != nil {
		response.InternalError(c, "更新失败")
		return
	}

	response.OK(c, nil)
}

// InitializeDefaultAdmin 初始化默认管理员（首次启动时）
func InitializeDefaultAdmin(userRepo *repository.UserRepo, username, password string) {
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		log.Printf("[auth] failed to hash default admin password: %v", err)
		return
	}
	if err := userRepo.InitDefaultAdmin(username, string(hash)); err != nil {
		log.Printf("[auth] failed to create default admin: %v", err)
		return
	}
	log.Printf("[auth] default admin '%s' initialized", username)
}

// TokenValid 检查 token 是否有效（JWT 工具函数）
func TokenValid(tokenStr string, secret string) (*middleware.JWTUser, error) {
	token, err := jwt.Parse(tokenStr, func(t *jwt.Token) (interface{}, error) {
		if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, errors.New("unexpected signing method")
		}
		return []byte(secret), nil
	})
	if err != nil || !token.Valid {
		return nil, err
	}
	claims, ok := token.Claims.(jwt.MapClaims)
	if !ok {
		return nil, errors.New("invalid claims")
	}
	return &middleware.JWTUser{
		ID:       uint(claims["id"].(float64)),
		Username: claims["username"].(string),
		Role:     claims["role"].(string),
	}, nil
}

// 引用 model 避免 unused import 警告
var _ = model.User{}
