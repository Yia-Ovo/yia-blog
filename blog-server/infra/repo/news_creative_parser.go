package repo

import (
	"blog-server/common/consts"
	"blog-server/domain/do"
	"net/url"
	"strings"
	"time"

	"golang.org/x/net/html"
)

// parseCreativeNews 只读取固定官方页面内带标题与真实日期的链接卡片，跳过导航、招聘和无日期介绍。
func parseCreativeNews(body []byte, sourceID string) ([]do.NewsFeedEntry, error) {
	baseURL, prefix := consts.NewsSeedPage, "/en/blog/"
	if sourceID == consts.NewsSourceBFL {
		baseURL, prefix = consts.NewsBFLPage, "/blog/"
	} else if sourceID != consts.NewsSourceSeed {
		return nil, errNewsFeed
	}
	base, _ := url.Parse(baseURL)
	root, err := html.Parse(strings.NewReader(string(body)))
	if err != nil {
		return nil, errNewsFeed
	}
	items, seen := []do.NewsFeedEntry{}, map[string]bool{}
	var walk func(*html.Node)
	walk = func(node *html.Node) {
		if node.Type == html.ElementNode && node.Data == "a" {
			href := newsNodeAttr(node, "href")
			parsed, parseErr := url.Parse(href)
			if parseErr == nil && href != "" {
				link := base.ResolveReference(parsed)
				if link.Host == base.Host && strings.HasPrefix(link.Path, prefix) && !seen[link.String()] && len(items) < consts.NewsMaxFeedEntries {
					title, summary := "", ""
					var published time.Time
					var fields func(*html.Node)
					fields = func(n *html.Node) {
						if n.Type == html.ElementNode {
							if title == "" && (n.Data == "h2" || n.Data == "h3") {
								title = newsNodeText(n)
							}
							if summary == "" && n.Data == "p" {
								summary = newsNodeText(n)
							}
							if published.IsZero() && n.Data == "time" {
								published = anthropicDate(newsNodeAttr(n, "datetime"))
								if published.IsZero() {
									published = anthropicDate(newsNodeText(n))
								}
							}
							if published.IsZero() && n.Data == "span" {
								published = anthropicDate(newsNodeText(n))
							}
						}
						for c := n.FirstChild; c != nil; c = c.NextSibling {
							fields(c)
						}
					}
					fields(node)
					if title != "" && !published.IsZero() {
						seen[link.String()] = true
						items = append(items, do.NewsFeedEntry{Title: title, Summary: summary, URL: link.String(), PublishedAt: published})
					}
				}
			}
		}
		for c := node.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(root)
	if len(items) == 0 {
		return nil, errNewsFeed
	}
	return items, nil
}
