package convert

import (
	"blog-server/api/dto"
	appresult "blog-server/app/result"
)

// DailyAppearanceResultToDTO 在API边界投影结果，保留nil和集合语义。
func DailyAppearanceResultToDTO(value *appresult.DailyAppearanceResult) *dto.DailyAppearanceResp {
	if value == nil {
		return nil
	}
	return &dto.DailyAppearanceResp{
		Date:         value.Date,
		ImageURL:     value.ImageURL,
		ServerTime:   value.ServerTime,
		NextChangeAt: value.NextChangeAt,
	}
}

// DailyAppearanceResultListToDTO 在API边界投影结果，保留nil和集合语义。
func DailyAppearanceResultListToDTO(values []appresult.DailyAppearanceResult) []dto.DailyAppearanceResp {
	if values == nil {
		return nil
	}
	output := make([]dto.DailyAppearanceResp, len(values))
	for index := range values {
		output[index] = *DailyAppearanceResultToDTO(&values[index])
	}
	return output
}
