package repository

import (
	"github.com/maas-platform/backend/internal/model"
	"gorm.io/gorm"
)

type ApiKeyRepo struct {
	db *gorm.DB
}

func NewApiKeyRepo(db *gorm.DB) *ApiKeyRepo {
	return &ApiKeyRepo{db: db}
}

func (r *ApiKeyRepo) GetByID(id uint) (*model.ApiKey, error) {
	var key model.ApiKey
	if err := r.db.First(&key, id).Error; err != nil {
		return nil, err
	}
	return &key, nil
}

func (r *ApiKeyRepo) GetByHash(keyHash string) (*model.ApiKey, error) {
	var key model.ApiKey
	if err := r.db.Where("key_hash = ?", keyHash).First(&key).Error; err != nil {
		return nil, err
	}
	return &key, nil
}

func (r *ApiKeyRepo) List(userID uint, page, pageSize int) ([]model.ApiKey, int64, error) {
	var keys []model.ApiKey
	var total int64

	q := r.db.Model(&model.ApiKey{})
	if userID > 0 {
		q = q.Where("user_id = ?", userID)
	}
	q.Count(&total)

	offset := (page - 1) * pageSize
	err := q.Order("id desc").Offset(offset).Limit(pageSize).Find(&keys).Error
	return keys, total, err
}

func (r *ApiKeyRepo) Create(key *model.ApiKey) error {
	return r.db.Create(key).Error
}

func (r *ApiKeyRepo) Update(key *model.ApiKey) error {
	return r.db.Save(key).Error
}

func (r *ApiKeyRepo) Delete(id uint) error {
	return r.db.Delete(&model.ApiKey{}, id).Error
}

// AddUsedQuota 增加已使用配额（原子操作）
func (r *ApiKeyRepo) AddUsedQuota(id uint, amount float64) error {
	return r.db.Model(&model.ApiKey{}).
		Where("id = ?", id).
		UpdateColumn("used_quota", gorm.Expr("used_quota + ?", amount)).Error
}
