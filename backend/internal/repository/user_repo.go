package repository

import (
	"errors"

	"github.com/maas-platform/backend/internal/model"
	"gorm.io/gorm"
)

type UserRepo struct {
	db *gorm.DB
}

func NewUserRepo(db *gorm.DB) *UserRepo {
	return &UserRepo{db: db}
}

func (r *UserRepo) GetByID(id uint) (*model.User, error) {
	var user model.User
	if err := r.db.First(&user, id).Error; err != nil {
		return nil, err
	}
	return &user, nil
}

func (r *UserRepo) GetByUsername(username string) (*model.User, error) {
	var user model.User
	if err := r.db.Where("username = ?", username).First(&user).Error; err != nil {
		return nil, err
	}
	return &user, nil
}

func (r *UserRepo) Create(user *model.User) error {
	return r.db.Create(user).Error
}

func (r *UserRepo) Update(user *model.User) error {
	return r.db.Save(user).Error
}

func (r *UserRepo) List(page, pageSize int) ([]model.User, int64, error) {
	var users []model.User
	var total int64

	r.db.Model(&model.User{}).Count(&total)
	offset := (page - 1) * pageSize
	err := r.db.Order("id desc").Offset(offset).Limit(pageSize).Find(&users).Error

	return users, total, err
}

func (r *UserRepo) Exists(username string) bool {
	var count int64
	r.db.Model(&model.User{}).Where("username = ?", username).Count(&count)
	return count > 0
}

// InitDefaultAdmin 初始化默认管理员
func (r *UserRepo) InitDefaultAdmin(username, passwordHash string) error {
	if r.Exists(username) {
		return nil
	}
	admin := &model.User{
		Username:     username,
		PasswordHash: passwordHash,
		Role:         "admin",
		Status:       1,
	}
	return r.db.Create(admin).Error
}

var ErrNotFound = errors.New("record not found")
