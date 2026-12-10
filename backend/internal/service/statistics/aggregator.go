package statistics

import (
	"context"
	"log"
	"time"

	"gorm.io/gorm"
)

// Aggregator 把 usage_logs 明细按天聚合进 usage_stats_daily，供看板快速查询
type Aggregator struct {
	db *gorm.DB
}

func NewAggregator(db *gorm.DB) *Aggregator {
	return &Aggregator{db: db}
}

// Run 启动后台聚合循环（每 interval 聚合最近两天，重复执行幂等）
func (a *Aggregator) Run(ctx context.Context, interval time.Duration) {
	if interval <= 0 {
		interval = 5 * time.Minute
	}
	if err := a.runOnce(); err != nil {
		log.Printf("[aggregator] initial aggregation failed: %v", err)
	}

	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			log.Println("[aggregator] stopped")
			return
		case <-ticker.C:
			if err := a.runOnce(); err != nil {
				log.Printf("[aggregator] aggregation failed: %v", err)
			}
		}
	}
}

func (a *Aggregator) runOnce() error {
	today := time.Now().Truncate(24 * time.Hour)
	if err := a.AggregateDate(today); err != nil {
		return err
	}
	return a.AggregateDate(today.AddDate(0, 0, -1))
}

// AggregateDate 聚合指定自然日（UTC 存储，日界按服务器本地时区切分）
func (a *Aggregator) AggregateDate(day time.Time) error {
	start := day
	end := day.AddDate(0, 0, 1)

	const stmt = `
INSERT INTO usage_stats_daily
    (date, user_id, channel_id, model_name, request_count, success_count,
     prompt_tokens, completion_tokens, total_tokens, cost, revenue)
SELECT
    DATE(created_at) AS date,
    user_id,
    channel_id,
    model_name,
    COUNT(*) AS request_count,
    SUM(CASE WHEN status = 200 THEN 1 ELSE 0 END) AS success_count,
    COALESCE(SUM(prompt_tokens), 0),
    COALESCE(SUM(completion_tokens), 0),
    COALESCE(SUM(total_tokens), 0),
    COALESCE(SUM(cost), 0),
    COALESCE(SUM(cost), 0)
FROM usage_logs
WHERE created_at >= ? AND created_at < ?
GROUP BY DATE(created_at), user_id, channel_id, model_name
ON CONFLICT (date, user_id, channel_id, model_name) DO UPDATE SET
    request_count = EXCLUDED.request_count,
    success_count = EXCLUDED.success_count,
    prompt_tokens = EXCLUDED.prompt_tokens,
    completion_tokens = EXCLUDED.completion_tokens,
    total_tokens = EXCLUDED.total_tokens,
    cost = EXCLUDED.cost,
    revenue = EXCLUDED.revenue`

	return a.db.Exec(stmt, start, end).Error
}
