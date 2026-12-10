package repository

import (
	"github.com/maas-platform/backend/internal/model"
	"gorm.io/gorm"
)

type ChannelRepo struct {
	db *gorm.DB
}

func NewChannelRepo(db *gorm.DB) *ChannelRepo {
	return &ChannelRepo{db: db}
}

func (r *ChannelRepo) GetByID(id uint) (*model.Channel, error) {
	var ch model.Channel
	if err := r.db.First(&ch, id).Error; err != nil {
		return nil, err
	}
	return &ch, nil
}

func (r *ChannelRepo) List() ([]model.Channel, error) {
	var channels []model.Channel
	err := r.db.Order("id desc").Find(&channels).Error
	return channels, err
}

func (r *ChannelRepo) ListAvailable() ([]model.Channel, error) {
	var channels []model.Channel
	// status = 1(启用) 或 2(自动)
	err := r.db.Where("status IN ?", []int{1, 2}).Find(&channels).Error
	return channels, err
}

func (r *ChannelRepo) Create(ch *model.Channel) error {
	return r.db.Create(ch).Error
}

func (r *ChannelRepo) Update(ch *model.Channel) error {
	return r.db.Save(ch).Error
}

func (r *ChannelRepo) Delete(id uint) error {
	return r.db.Delete(&model.Channel{}, id).Error
}

// GetModels 获取某个渠道绑定的模型
func (r *ChannelRepo) GetModels(channelID uint) ([]model.ChannelModel, error) {
	var models []model.ChannelModel
	err := r.db.Where("channel_id = ? AND enabled = ?", channelID, true).Find(&models).Error
	return models, err
}

// ListModels 获取所有启用的渠道-模型绑定
func (r *ChannelRepo) ListModels() ([]model.ChannelModel, error) {
	var models []model.ChannelModel
	err := r.db.Where("enabled = ?", true).Find(&models).Error
	return models, err
}

// GetChannelsByModel 根据模型名获取可用渠道（按权重排序）
func (r *ChannelRepo) GetChannelsByModel(modelName string) ([]model.Channel, error) {
	var channels []model.Channel
	err := r.db.
		Table("channels").
		Joins("JOIN channel_models ON channel_models.channel_id = channels.id").
		Where("channel_models.model_name = ? AND channel_models.enabled = ? AND channels.status IN ?",
			modelName, true, []int{1, 2}).
		Order("channels.weight desc").
		Find(&channels).Error
	return channels, err
}

func (r *ChannelRepo) CreateModel(cm *model.ChannelModel) error {
	return r.db.Create(cm).Error
}

// GetPriceByModel 查询模型价格（优先取已启用渠道下的配置）
func (r *ChannelRepo) GetPriceByModel(modelName string) (inputPrice, outputPrice float64, found bool) {
	var cm model.ChannelModel
	err := r.db.
		Table("channel_models").
		Joins("JOIN channels ON channels.id = channel_models.channel_id AND channels.deleted_at IS NULL").
		Where("channel_models.model_name = ? AND channel_models.enabled = ? AND channels.status IN ?",
			modelName, true, []int{1, 2}).
		Select("channel_models.id, channel_models.input_price, channel_models.output_price").
		Limit(1).
		Scan(&cm).Error
	if err != nil || cm.ID == 0 {
		return 0, 0, false
	}
	return cm.InputPrice, cm.OutputPrice, true
}

func (r *ChannelRepo) UpdateModel(cm *model.ChannelModel) error {
	return r.db.Save(cm).Error
}

func (r *ChannelRepo) DeleteModel(id uint) error {
	return r.db.Delete(&model.ChannelModel{}, id).Error
}

func (r *ChannelRepo) DeleteModelsByChannel(channelID uint) error {
	return r.db.Where("channel_id = ?", channelID).Delete(&model.ChannelModel{}).Error
}
