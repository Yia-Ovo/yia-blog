package result

import "time"

// WeatherLocationResult 是独立用例结果；HTTP响应由API层投影。
type WeatherLocationResult struct {
	City    string `json:"city"`
	Region  string `json:"region"`
	Country string `json:"country"`
	Source  string `json:"source"`
}

// WeatherDataResult 是独立用例结果；HTTP响应由API层投影。
type WeatherDataResult struct {
	Temperature float64   `json:"temperature"`
	Code        int       `json:"code"`
	IsDay       bool      `json:"is_day"`
	Humidity    float64   `json:"humidity"`
	WindSpeed   float64   `json:"wind_speed"`
	Minimum     float64   `json:"minimum"`
	Maximum     float64   `json:"maximum"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// WeatherCurrentResult 是独立用例结果；HTTP响应由API层投影。
type WeatherCurrentResult struct {
	Status   string                 `json:"status"`
	Location *WeatherLocationResult `json:"location"`
	Weather  *WeatherDataResult     `json:"weather"`
	Stale    bool                   `json:"stale"`
	Reason   string                 `json:"reason,omitempty"`
}
