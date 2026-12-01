package repo

import (
	"blog-server/common/consts"
	"blog-server/domain/do"
	"context"
	"encoding/xml"
	"errors"
	"io"
	"mime"
	"net/http"
	"strings"
	"time"

	"golang.org/x/net/html"
)

var errNewsFeed = errors.New("official news feed unavailable")

type NewsHTTPRepo struct{ client *http.Client }

func NewNewsHTTPRepo() *NewsHTTPRepo {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.MaxConnsPerHost = 2
	transport.ResponseHeaderTimeout = consts.NewsFetchTimeout
	return &NewsHTTPRepo{client: &http.Client{Timeout: consts.NewsFetchTimeout, Transport: transport,
		CheckRedirect: func(*http.Request, []*http.Request) error { return errNewsFeed }}}
}

func (r *NewsHTTPRepo) Fetch(ctx context.Context, source do.NewsSource) ([]do.NewsFeedEntry, error) {
	// 即使未来其他入口调用，也不能把 FeedURL 变成任意 URL 的服务器代理。
	endpoint := map[string]string{consts.NewsSourceGo: consts.NewsGoFeed, consts.NewsSourceOpenAI: consts.NewsOpenAIFeed,
		consts.NewsSourcePython: consts.NewsPythonFeed, consts.NewsSourceNode: consts.NewsNodeFeed,
		consts.NewsSourceGitHub: consts.NewsGitHubFeed, consts.NewsSourceKubernetes: consts.NewsKubernetesFeed,
		consts.NewsSourceCloudflare: consts.NewsCloudflareFeed, consts.NewsSourceYouTube: consts.NewsYouTubeFeed,
		consts.NewsSourceAntigravity: consts.NewsAntigravityFeed, consts.NewsSourceDeepMind: consts.NewsDeepMindFeed,
		consts.NewsSourceGoogleVideo: consts.NewsGoogleVideoFeed,
		consts.NewsSourceAnthropic:   consts.NewsAnthropicPage, consts.NewsSourceHuggingFace: consts.NewsHuggingFaceFeed}[source.ID]
	if source.ID == consts.NewsSourceSeed {
		endpoint = consts.NewsSeedPage
	}
	if source.ID == consts.NewsSourceBFL {
		endpoint = consts.NewsBFLPage
	}
	githubEndpoint, github := newsGitHubEndpoint(source.ID, time.Now())
	if github {
		endpoint = consts.NewsGitHubSearch
	}
	if endpoint == "" || source.FeedURL != endpoint {
		return nil, errNewsFeed
	}
	if github {
		endpoint = githubEndpoint
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, errNewsFeed
	}
	request.Header.Set("User-Agent", "yia-blog/1.0 (official RSS/Atom reader)")
	request.Header.Set("Accept", "application/atom+xml, application/rss+xml, application/xml, text/xml")
	htmlSource := source.ID == consts.NewsSourceAnthropic || source.ID == consts.NewsSourceSeed || source.ID == consts.NewsSourceBFL
	if htmlSource {
		request.Header.Set("Accept", "text/html")
		request.Header.Set("User-Agent", "Mozilla/5.0 (compatible; yia-blog/1.0)")
	}
	if github {
		request.Header.Set("Accept", "application/vnd.github+json")
		request.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	}
	response, err := r.client.Do(request)
	if err != nil {
		return nil, errNewsFeed
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, errNewsFeed
	}
	mediaType, _, err := mime.ParseMediaType(response.Header.Get("Content-Type"))
	validType := mediaType == "application/atom+xml" || mediaType == "application/rss+xml" || mediaType == "application/xml" || mediaType == "text/xml"
	if htmlSource {
		validType = mediaType == "text/html"
	}
	if github {
		validType = mediaType == "application/json"
	}
	if err != nil || !validType {
		return nil, errNewsFeed
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, consts.NewsMaxFeedBytes+1))
	if err != nil || len(body) > consts.NewsMaxFeedBytes {
		return nil, errNewsFeed
	}
	if source.ID == consts.NewsSourceAnthropic {
		return parseAnthropicNews(body)
	}
	if source.ID == consts.NewsSourceSeed || source.ID == consts.NewsSourceBFL {
		return parseCreativeNews(body, source.ID)
	}
	if github {
		return parseGitHubProjects(body)
	}
	return parseNewsFeed(body)
}

type newsAtomText struct {
	Type  string `xml:"type,attr"`
	Text  string `xml:",chardata"`
	Inner string `xml:",innerxml"`
}

func (v newsAtomText) value() string {
	if v.Type == "xhtml" {
		return v.Inner
	}
	return v.Text
}

type newsXMLItem struct {
	MediaGroup struct {
		Description string `xml:"description"`
	} `xml:"group"`
	Title newsAtomText `xml:"title"`
	Links []struct {
		Href string `xml:"href,attr"`
		Rel  string `xml:"rel,attr"`
		Text string `xml:",chardata"`
	} `xml:"link"`
	Description string       `xml:"description"`
	Summary     newsAtomText `xml:"summary"`
	Content     newsAtomText `xml:"content"`
	Published   string       `xml:"published"`
	Updated     string       `xml:"updated"`
	PubDate     string       `xml:"pubDate"`
	Categories  []struct {
		Term string `xml:"term,attr"`
		Text string `xml:",chardata"`
	} `xml:"category"`
}

// parseNewsFeed 使用 token 流限制条目数；不解析外部实体或执行订阅中的 HTML。
func parseNewsFeed(body []byte) ([]do.NewsFeedEntry, error) {
	decoder := xml.NewDecoder(strings.NewReader(string(body)))
	items := []do.NewsFeedEntry{}
	root := ""
	depth := 0
	for {
		token, err := decoder.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, errNewsFeed
		}
		switch value := token.(type) {
		case xml.StartElement:
			depth++
			if depth == 1 {
				if root != "" || (value.Name.Local != "rss" && value.Name.Local != "feed") {
					return nil, errNewsFeed
				}
				root = value.Name.Local
			}
			if (root == "rss" && depth == 3 && value.Name.Local == "item") || (root == "feed" && depth == 2 && value.Name.Local == "entry") {
				if len(items) >= consts.NewsMaxFeedEntries {
					return nil, errNewsFeed
				}
				var item newsXMLItem
				if decoder.DecodeElement(&item, &value) != nil {
					return nil, errNewsFeed
				}
				depth--
				link := ""
				for _, candidate := range item.Links {
					if root == "rss" {
						link = strings.TrimSpace(candidate.Text)
						break
					}
					if candidate.Href != "" && (candidate.Rel == "" || candidate.Rel == "alternate") {
						link = candidate.Href
						break
					}
				}
				summary := item.Description
				if root == "feed" {
					summary = item.Summary.value()
					if summary == "" {
						summary = item.Content.value()
					}
					if summary == "" {
						summary = item.MediaGroup.Description
					}
				}
				date := item.Published
				if date == "" {
					date = item.Updated
				}
				if root == "rss" {
					date = item.PubDate
				}
				categories := []string{}
				for _, category := range item.Categories {
					term := category.Term
					if term == "" {
						term = category.Text
					}
					categories = append(categories, term)
				}
				items = append(items, do.NewsFeedEntry{Title: newsPlainText(item.Title.value()), URL: link, Summary: newsPlainText(summary), PublishedAt: newsDate(date), Categories: categories})
			}
		case xml.EndElement:
			depth--
		}
	}
	if root == "" || depth != 0 || len(items) == 0 {
		return nil, errNewsFeed
	}
	return items, nil
}

func newsDate(value string) time.Time {
	for _, layout := range []string{time.RFC3339Nano, time.RFC1123Z, time.RFC1123, time.RFC822Z, time.RFC822} {
		if result, err := time.Parse(layout, strings.TrimSpace(value)); err == nil {
			return result
		}
	}
	return time.Time{}
}

func newsPlainText(value string) string {
	root, err := html.Parse(strings.NewReader(value))
	if err != nil {
		return ""
	}
	var result strings.Builder
	var walk func(*html.Node)
	walk = func(node *html.Node) {
		if node.Type == html.ElementNode {
			switch node.Data {
			case "script", "style", "iframe", "svg", "object":
				return
			}
			result.WriteByte(' ')
		}
		if node.Type == html.TextNode {
			result.WriteString(node.Data)
		}
		for child := node.FirstChild; child != nil; child = child.NextSibling {
			walk(child)
		}
		if node.Type == html.ElementNode {
			result.WriteByte(' ')
		}
	}
	walk(root)
	return strings.Join(strings.Fields(result.String()), " ")
}
