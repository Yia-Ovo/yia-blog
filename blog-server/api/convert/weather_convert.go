package convert

import (
	"blog-server/api/dto"
	appresult "blog-server/app/result"
)

// WeatherLocationResultToDTO 在API边界投影结果，保留nil和集合语义。
func WeatherLocationResultToDTO(value *appresult.WeatherLocationResult) *dto.WeatherLocationResp {
	if value == nil {
		return nil
	}
	return &dto.WeatherLocationResp{
		City:    value.City,
		Region:  value.Region,
		Country: value.Country,
		Source:  value.Source,
	}
}

// WeatherLocationResultListToDTO 在API边界投影结果，保留nil和集合语义。
func WeatherLocationResultListToDTO(values []appresult.WeatherLocationResult) []dto.WeatherLocationResp {
	if values == nil {
		return nil
	}
	output := make([]dto.WeatherLocationResp, len(values))
	for index := range values {
		output[index] = *WeatherLocationResultToDTO(&values[index])
	}
	return output
}

// WeatherDataResultToDTO 在API边界投影结果，保留nil和集合语义。
func WeatherDataResultToDTO(value *appresult.WeatherDataResult) *dto.WeatherDataResp {
	if value == nil {
		return nil
	}
	return &dto.WeatherDataResp{
		Temperature: value.Temperature,
		Code:        value.Code,
		IsDay:       value.IsDay,
		Humidity:    value.Humidity,
		WindSpeed:   value.WindSpeed,
		Minimum:     value.Minimum,
		Maximum:     value.Maximum,
		UpdatedAt:   value.UpdatedAt,
	}
}

// WeatherDataResultListToDTO 在API边界投影结果，保留nil和集合语义。
func WeatherDataResultListToDTO(values []appresult.WeatherDataResult) []dto.WeatherDataResp {
	if values == nil {
		return nil
	}
	output := make([]dto.WeatherDataResp, len(values))
	for index := range values {
		output[index] = *WeatherDataResultToDTO(&values[index])
	}
	return output
}

// WeatherCurrentResultToDTO 在API边界投影结果，保留nil和集合语义。
func WeatherCurrentResultToDTO(value *appresult.WeatherCurrentResult) *dto.WeatherCurrentResp {
	if value == nil {
		return nil
	}
	return &dto.WeatherCurrentResp{
		Status:   value.Status,
		Location: WeatherLocationResultToDTO(value.Location),
		Weather:  WeatherDataResultToDTO(value.Weather),
		Stale:    value.Stale,
		Reason:   value.Reason,
	}
}

// WeatherCurrentResultListToDTO 在API边界投影结果，保留nil和集合语义。
func WeatherCurrentResultListToDTO(values []appresult.WeatherCurrentResult) []dto.WeatherCurrentResp {
	if values == nil {
		return nil
	}
	output := make([]dto.WeatherCurrentResp, len(values))
	for index := range values {
		output[index] = *WeatherCurrentResultToDTO(&values[index])
	}
	return output
}
