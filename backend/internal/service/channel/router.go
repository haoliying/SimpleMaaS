package channel

import (
	"math/rand"
	"sync"

	"github.com/maas-platform/backend/internal/model"
)

// Router 渠道路由器
// 按模型名称找到可用渠道，支持加权轮询
type Router struct {
	channelRepo ChannelRepository

	// 每个模型的渠道轮询计数（按权重）
	roundRobin map[string]int
	mu         sync.Mutex
}

// ChannelRepository 抽象接口（解耦）
type ChannelRepository interface {
	GetChannelsByModel(modelName string) ([]model.Channel, error)
}

func NewRouter(repo ChannelRepository) *Router {
	return &Router{
		channelRepo: repo,
		roundRobin:  make(map[string]int),
	}
}

// PickChannel 根据模型名选择一个渠道
// 策略：
//  1. 按模型查可用渠道
//  2. 加权轮询（优先权重高的）
//  3. 如果只有一个，直接返回
func (r *Router) PickChannel(modelName string, excludeIDs ...uint) (*model.Channel, error) {
	channels, err := r.channelRepo.GetChannelsByModel(modelName)
	if err != nil {
		return nil, err
	}

	if len(channels) == 0 {
		return nil, ErrNoAvailableChannel
	}

	if len(channels) == 1 {
		if !containsID(channels[0].ID, excludeIDs) {
			return &channels[0], nil
		}
		return nil, ErrNoAvailableChannel
	}

	// 过滤排除的
	var available []model.Channel
	for _, c := range channels {
		if !containsID(c.ID, excludeIDs) {
			available = append(available, c)
		}
	}
	if len(available) == 0 {
		return nil, ErrNoAvailableChannel
	}

	if len(available) == 1 {
		return &available[0], nil
	}

	// 加权轮询
	r.mu.Lock()
	defer r.mu.Unlock()

	key := modelName
	if r.roundRobin[key] >= len(available) {
		r.roundRobin[key] = 0
	}

	// 先按权重构造候选列表
	weightedList := make([]*model.Channel, 0)
	for i := range available {
		w := available[i].Weight
		if w <= 0 {
			w = 1
		}
		for j := 0; j < w; j++ {
			weightedList = append(weightedList, &available[i])
		}
	}

	if len(weightedList) == 0 {
		// 随机选一个
		return &available[rand.Intn(len(available))], nil
	}

	pick := weightedList[r.roundRobin[key]%len(weightedList)]
	r.roundRobin[key]++
	return pick, nil
}

func containsID(id uint, list []uint) bool {
	for _, x := range list {
		if x == id {
			return true
		}
	}
	return false
}
