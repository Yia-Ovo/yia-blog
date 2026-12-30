package result

import "time"

// DailyAppearanceResult 是独立用例结果；HTTP响应由API层投影。
type DailyAppearanceResult struct {
	Date         string    `json:"date"`
	ImageURL     string    `json:"image_url"`
	ServerTime   time.Time `json:"server_time"`
	NextChangeAt time.Time `json:"next_change_at"`
}
