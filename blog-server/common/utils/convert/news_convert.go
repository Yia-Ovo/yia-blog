package convert

import (
	"blog-server/api/dto"
	"blog-server/domain/do"
)

func NewsItemToDTO(item do.NewsItem) dto.NewsItemResp {
	result := dto.NewsItemResp{ID: item.ID, SourceID: item.SourceID, Topic: item.Topic, Title: item.Title, URL: item.URL, Summary: item.Summary, PublishedAt: item.PublishedAt}
	if item.Project != nil {
		result.Project = &dto.NewsProjectResp{Stars: item.Project.Stars, Language: item.Project.Language}
	}
	return result
}
