package convert

import (
	"blog-server/api/dto"
	appresult "blog-server/app/result"
)

// NewsItemResultToDTO 在API边界投影结果，保留nil和集合语义。
func NewsItemResultToDTO(value *appresult.NewsItemResult) *dto.NewsItemResp {
	if value == nil {
		return nil
	}
	return &dto.NewsItemResp{
		Categories:  value.Categories,
		Project:     NewsProjectResultToDTO(value.Project),
		Family:      value.Family,
		Kind:        value.Kind,
		ID:          value.ID,
		SourceID:    value.SourceID,
		Topic:       value.Topic,
		Title:       value.Title,
		URL:         value.URL,
		Summary:     value.Summary,
		PublishedAt: value.PublishedAt,
	}
}

// NewsItemResultListToDTO 在API边界投影结果，保留nil和集合语义。
func NewsItemResultListToDTO(values []appresult.NewsItemResult) []dto.NewsItemResp {
	if values == nil {
		return nil
	}
	output := make([]dto.NewsItemResp, len(values))
	for index := range values {
		output[index] = *NewsItemResultToDTO(&values[index])
	}
	return output
}

// NewsProjectResultToDTO 在API边界投影结果，保留nil和集合语义。
func NewsProjectResultToDTO(value *appresult.NewsProjectResult) *dto.NewsProjectResp {
	if value == nil {
		return nil
	}
	return &dto.NewsProjectResp{
		Stars:    value.Stars,
		Language: value.Language,
	}
}

// NewsProjectResultListToDTO 在API边界投影结果，保留nil和集合语义。
func NewsProjectResultListToDTO(values []appresult.NewsProjectResult) []dto.NewsProjectResp {
	if values == nil {
		return nil
	}
	output := make([]dto.NewsProjectResp, len(values))
	for index := range values {
		output[index] = *NewsProjectResultToDTO(&values[index])
	}
	return output
}

// NewsSourceResultToDTO 在API边界投影结果，保留nil和集合语义。
func NewsSourceResultToDTO(value *appresult.NewsSourceResult) *dto.NewsSourceResp {
	if value == nil {
		return nil
	}
	return &dto.NewsSourceResp{
		Format:      value.Format,
		ID:          value.ID,
		Name:        value.Name,
		Topic:       value.Topic,
		URL:         value.URL,
		LastSuccess: value.LastSuccess,
		Stale:       value.Stale,
	}
}

// NewsSourceResultListToDTO 在API边界投影结果，保留nil和集合语义。
func NewsSourceResultListToDTO(values []appresult.NewsSourceResult) []dto.NewsSourceResp {
	if values == nil {
		return nil
	}
	output := make([]dto.NewsSourceResp, len(values))
	for index := range values {
		output[index] = *NewsSourceResultToDTO(&values[index])
	}
	return output
}

// NewsListResultToDTO 在API边界投影结果，保留nil和集合语义。
func NewsListResultToDTO(value *appresult.NewsListResult) *dto.NewsListResp {
	if value == nil {
		return nil
	}
	return &dto.NewsListResp{
		List:       NewsItemResultListToDTO(value.List),
		Sources:    NewsSourceResultListToDTO(value.Sources),
		Total:      value.Total,
		Page:       value.Page,
		Pages:      value.Pages,
		CheckedAt:  value.CheckedAt,
		Refreshing: value.Refreshing,
	}
}

// NewsListResultListToDTO 在API边界投影结果，保留nil和集合语义。
func NewsListResultListToDTO(values []appresult.NewsListResult) []dto.NewsListResp {
	if values == nil {
		return nil
	}
	output := make([]dto.NewsListResp, len(values))
	for index := range values {
		output[index] = *NewsListResultToDTO(&values[index])
	}
	return output
}
