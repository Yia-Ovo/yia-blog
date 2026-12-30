package result

import (
	"blog-server/domain/do"
)

// NewsItemFromDO 投影领域资料为独立用例结果。
func NewsItemFromDO(item do.NewsItem) NewsItemResult {
	result := NewsItemResult{ID: item.ID, SourceID: item.SourceID, Topic: item.Topic, Title: item.Title, URL: item.URL, Summary: item.Summary, PublishedAt: item.PublishedAt}
	if item.Project != nil {
		result.Project = &NewsProjectResult{Stars: item.Project.Stars, Language: item.Project.Language}
	}
	return result
}
