package repo

import (
	"blog-server/common/consts"
	"blog-server/domain/do"
	"golang.org/x/net/html"
	"net/url"
	"strings"
	"time"
)

// parseAnthropicNews 只解析固定官方列表的叶子新闻卡片，不把导航或整页文字当新闻。
func parseAnthropicNews(body []byte) ([]do.NewsFeedEntry, error) {
	root, err := html.Parse(strings.NewReader(string(body)))
	if err != nil {
		return nil, errNewsFeed
	}
	base, _ := url.Parse(consts.NewsAnthropicPage)
	items := []do.NewsFeedEntry{}
	var walk func(*html.Node)
	walk = func(node *html.Node) {
		if node.Type == html.ElementNode && node.Data == "article" && !newsNestedArticle(node) {
			var heading, anchor *html.Node
			var find func(*html.Node)
			find = func(n *html.Node) {
				if heading == nil && n.Type == html.ElementNode && (n.Data == "h2" || n.Data == "h3") {
					for parent := n.Parent; parent != nil && parent != node; parent = parent.Parent {
						if parent.Type == html.ElementNode && parent.Data == "a" {
							heading = n
							anchor = parent
							break
						}
					}
				}
				for c := n.FirstChild; c != nil; c = c.NextSibling {
					find(c)
				}
			}
			find(node)
			if heading != nil && anchor != nil && len(items) < consts.NewsMaxFeedEntries {
				link := newsNodeAttr(anchor, "href")
				parsed, err := url.Parse(link)
				if err == nil && link != "" {
					var published time.Time
					summary := ""
					var fields func(*html.Node, bool)
					fields = func(n *html.Node, inHeader bool) {
						if n.Type == html.ElementNode && n.Data == "header" {
							inHeader = true
						}
						if n.Type == html.ElementNode && n.Data == "time" && published.IsZero() {
							value := newsNodeAttr(n, "datetime")
							if value == "" {
								value = newsNodeText(n)
							}
							published = anthropicDate(value)
						}
						if n.Type == html.ElementNode && n.Data == "p" && !inHeader && summary == "" {
							text := newsNodeText(n)
							if len(text) > 40 {
								summary = text
							}
						}
						for c := n.FirstChild; c != nil; c = c.NextSibling {
							fields(c, inHeader)
						}
					}
					fields(node, false)
					items = append(items, do.NewsFeedEntry{Title: newsNodeText(heading), URL: base.ResolveReference(parsed).String(), Summary: summary, PublishedAt: published})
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

func newsNestedArticle(node *html.Node) bool {
	for c := node.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == html.ElementNode && c.Data == "article" || newsNestedArticle(c) {
			return true
		}
	}
	return false
}
func newsNodeAttr(node *html.Node, key string) string {
	for _, a := range node.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}
func newsNodeText(node *html.Node) string {
	var text strings.Builder
	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode && (n.Data == "script" || n.Data == "style" || n.Data == "svg") {
			return
		}
		if n.Type == html.TextNode {
			text.WriteString(n.Data)
			text.WriteByte(' ')
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(node)
	return strings.Join(strings.Fields(text.String()), " ")
}
func anthropicDate(value string) time.Time {
	if result := newsDate(value); !result.IsZero() {
		return result
	}
	for _, layout := range []string{"Jan 2, 2006", "January 2, 2006", "2006-01-02"} {
		if result, err := time.Parse(layout, strings.TrimSpace(value)); err == nil {
			return result.UTC()
		}
	}
	return time.Time{}
}
