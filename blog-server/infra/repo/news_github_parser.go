package repo

import (
	"blog-server/common/consts"
	"blog-server/domain/do"
	"encoding/json"
	"net/url"
	"strconv"
	"time"
)

// newsGitHubEndpoint 的查询由服务器固定，累计 Star 排序只用于近期活跃/新建项目，不代表官方 Trending。
func newsGitHubEndpoint(sourceID string, now time.Time) (string, bool) {
	query := ""
	switch sourceID {
	case consts.NewsSourceGitHubAI:
		query = "topic:ai archived:false fork:false stars:>100 pushed:>=" + now.Add(-consts.NewsGitHubActiveWindow).UTC().Format("2006-01-02")
	case consts.NewsSourceGitHubGo:
		query = "language:Go archived:false fork:false stars:>100 pushed:>=" + now.Add(-consts.NewsGitHubActiveWindow).UTC().Format("2006-01-02")
	case consts.NewsSourceGitHubNew:
		query = "topic:ai archived:false fork:false stars:>20 created:>=" + now.Add(-consts.NewsGitHubNewWindow).UTC().Format("2006-01-02")
	default:
		return "", false
	}
	return consts.NewsGitHubSearch + "?" + url.Values{"q": {query}, "sort": {"stars"}, "order": {"desc"}, "per_page": {strconv.Itoa(consts.NewsGitHubPageSize)}}.Encode(), true
}

func parseGitHubProjects(body []byte) ([]do.NewsFeedEntry, error) {
	var response struct {
		Incomplete bool `json:"incomplete_results"`
		Items      []struct {
			Name        string    `json:"full_name"`
			URL         string    `json:"html_url"`
			Description string    `json:"description"`
			Language    string    `json:"language"`
			Stars       int64     `json:"stargazers_count"`
			Pushed      time.Time `json:"pushed_at"`
			Private     bool      `json:"private"`
			Archived    bool      `json:"archived"`
			Fork        bool      `json:"fork"`
		} `json:"items"`
	}
	if json.Unmarshal(body, &response) != nil || response.Incomplete || len(response.Items) > consts.NewsGitHubPageSize {
		return nil, errNewsFeed
	}
	items := []do.NewsFeedEntry{}
	for _, entry := range response.Items {
		if entry.Name == "" || entry.URL != "https://github.com/"+entry.Name || entry.Private || entry.Archived || entry.Fork || entry.Pushed.IsZero() {
			continue
		}
		items = append(items, do.NewsFeedEntry{Title: entry.Name, URL: entry.URL, Summary: newsPlainText(entry.Description), PublishedAt: entry.Pushed, Project: &do.NewsProject{Stars: entry.Stars, Language: entry.Language}})
	}
	if len(items) == 0 {
		return nil, errNewsFeed
	}
	return items, nil
}
