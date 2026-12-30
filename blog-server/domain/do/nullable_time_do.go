package do

import (
	"bytes"
	"encoding/json"
	"time"
)

// NullableTime 保留可空时间的有效性与原始值，不让领域对象依赖 ORM。
// JSON 保持旧软删除字段的 null / RFC3339 时间格式，兼容既有缓存。
type NullableTime struct {
	Time  time.Time
	Valid bool
}

func (value NullableTime) MarshalJSON() ([]byte, error) {
	if !value.Valid {
		return []byte("null"), nil
	}
	return json.Marshal(value.Time)
}

func (value *NullableTime) UnmarshalJSON(data []byte) error {
	if bytes.Equal(bytes.TrimSpace(data), []byte("null")) {
		value.Time, value.Valid = time.Time{}, false
		return nil
	}
	err := json.Unmarshal(data, &value.Time)
	value.Valid = err == nil
	return err
}
