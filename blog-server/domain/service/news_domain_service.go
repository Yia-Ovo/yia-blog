package service

import (
	"blog-server/common"
	"blog-server/common/consts"
	"blog-server/domain/do"
	"crypto/sha256"
	"fmt"
	"net/url"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

type NewsDomainService struct{}

func NewNewsDomainService() *NewsDomainService { return &NewsDomainService{} }

func (s *NewsDomainService) Sources() []do.NewsSource {
	return []do.NewsSource{
		{ID: consts.NewsSourceGo, Name: "Go Blog", Topic: consts.NewsTopicGo, HomeURL: "https://go.dev/blog/", FeedURL: consts.NewsGoFeed, Format: consts.NewsFormatArticle},
		{ID: consts.NewsSourceOpenAI, Name: "OpenAI", Topic: consts.NewsTopicAI, HomeURL: "https://openai.com/news/", FeedURL: consts.NewsOpenAIFeed, Format: consts.NewsFormatArticle},
		{ID: consts.NewsSourcePython, Name: "OpenAI Python SDK", Topic: consts.NewsTopicAI, HomeURL: "https://github.com/openai/openai-python/releases", FeedURL: consts.NewsPythonFeed, Format: consts.NewsFormatArticle},
		{ID: consts.NewsSourceNode, Name: "OpenAI Node SDK", Topic: consts.NewsTopicAI, HomeURL: "https://github.com/openai/openai-node/releases", FeedURL: consts.NewsNodeFeed, Format: consts.NewsFormatArticle},
		{ID: consts.NewsSourceGitHub, Name: "GitHub Engineering", Topic: consts.NewsTopicEngineering, HomeURL: "https://github.blog/engineering/", FeedURL: consts.NewsGitHubFeed, Format: consts.NewsFormatArticle},
		{ID: consts.NewsSourceKubernetes, Name: "Kubernetes Blog", Topic: consts.NewsTopicEngineering, HomeURL: "https://kubernetes.io/blog/", FeedURL: consts.NewsKubernetesFeed, Format: consts.NewsFormatArticle},
		{ID: consts.NewsSourceCloudflare, Name: "Cloudflare Engineering", Topic: consts.NewsTopicEngineering, HomeURL: "https://blog.cloudflare.com/", FeedURL: consts.NewsCloudflareFeed, Format: consts.NewsFormatArticle},
		{ID: consts.NewsSourceYouTube, Name: "OpenAI · YouTube", Topic: consts.NewsTopicAI, HomeURL: "https://www.youtube.com/@OpenAI", FeedURL: consts.NewsYouTubeFeed, Format: consts.NewsFormatVideo},
		{ID: consts.NewsSourceAntigravity, Name: "Google Antigravity", Topic: consts.NewsTopicAI, HomeURL: "https://antigravity.google/blog", FeedURL: consts.NewsAntigravityFeed, Format: consts.NewsFormatArticle},
		{ID: consts.NewsSourceDeepMind, Name: "Google DeepMind", Topic: consts.NewsTopicAI, HomeURL: "https://deepmind.google/blog/", FeedURL: consts.NewsDeepMindFeed, Format: consts.NewsFormatArticle},
		{ID: consts.NewsSourceGoogleVideo, Name: "Google for Developers · YouTube", Topic: consts.NewsTopicAI, HomeURL: "https://www.youtube.com/@GoogleDevelopers", FeedURL: consts.NewsGoogleVideoFeed, Format: consts.NewsFormatVideo},
		{ID: consts.NewsSourceAnthropic, Name: "Anthropic / Claude", Topic: consts.NewsTopicAI, HomeURL: consts.NewsAnthropicPage, FeedURL: consts.NewsAnthropicPage, Format: consts.NewsFormatArticle},
		{ID: consts.NewsSourceHuggingFace, Name: "Hugging Face", Topic: consts.NewsTopicAI, HomeURL: "https://huggingface.co/blog", FeedURL: consts.NewsHuggingFaceFeed, Format: consts.NewsFormatArticle},
		{ID: consts.NewsSourceSeed, Name: "ByteDance Seed", Topic: consts.NewsTopicAI, HomeURL: consts.NewsSeedPage, FeedURL: consts.NewsSeedPage, Format: consts.NewsFormatArticle},
		{ID: consts.NewsSourceBFL, Name: "Black Forest Labs / FLUX", Topic: consts.NewsTopicAI, HomeURL: consts.NewsBFLPage, FeedURL: consts.NewsBFLPage, Format: consts.NewsFormatArticle},
		{ID: consts.NewsSourceGitHubAI, Name: "GitHub · AI", Topic: consts.NewsTopicAI, HomeURL: "https://github.com/topics/ai", FeedURL: consts.NewsGitHubSearch, Format: consts.NewsFormatRepository},
		{ID: consts.NewsSourceGitHubGo, Name: "GitHub · Go", Topic: consts.NewsTopicGo, HomeURL: "https://github.com/topics/go", FeedURL: consts.NewsGitHubSearch, Format: consts.NewsFormatRepository},
		{ID: consts.NewsSourceGitHubNew, Name: "GitHub · New AI Projects", Topic: consts.NewsTopicAI, HomeURL: "https://github.com/topics/ai", FeedURL: consts.NewsGitHubSearch, Format: consts.NewsFormatRepository},
	}
}

// NewsArticleURL 约束文章的 HTTPS 主机与路径，去掉跟踪参数和 fragment 后用于去重。
func NewsArticleURL(sourceID, raw string) (string, bool) {
	if len(raw) > 2048 {
		return "", false
	}
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" || u.Opaque != "" {
		return "", false
	}
	if sourceID == consts.NewsSourceYouTube || sourceID == consts.NewsSourceGoogleVideo {
		query, err := url.ParseQuery(u.RawQuery)
		values := query["v"]
		if err != nil || (u.Host != "www.youtube.com" && u.Host != "youtube.com") || u.Path != "/watch" || len(values) != 1 || !newsVideoID(values[0]) {
			return "", false
		}
		u.Host = "www.youtube.com"
		u.RawQuery = url.Values{"v": []string{values[0]}}.Encode()
		u.Fragment, u.RawFragment, u.RawPath = "", "", ""
		return u.String(), true
	}
	valid := false
	switch sourceID {
	case consts.NewsSourceSeed:
		valid = u.Host == "seed.bytedance.com" && strings.HasPrefix(u.Path, "/en/blog/")
	case consts.NewsSourceBFL:
		valid = u.Host == "bfl.ai" && strings.HasPrefix(u.Path, "/blog/")
	case consts.NewsSourceGitHubAI, consts.NewsSourceGitHubGo, consts.NewsSourceGitHubNew:
		valid = u.Host == "github.com" && newsRepositoryPath(u.Path)
	case consts.NewsSourceGo:
		valid = u.Host == "go.dev" && strings.HasPrefix(u.Path, "/blog/")
	case consts.NewsSourceOpenAI:
		valid = u.Host == "openai.com" && strings.HasPrefix(u.Path, "/index/")
	case consts.NewsSourcePython:
		valid = u.Host == "github.com" && strings.HasPrefix(u.Path, "/openai/openai-python/releases/tag/")
	case consts.NewsSourceNode:
		valid = u.Host == "github.com" && strings.HasPrefix(u.Path, "/openai/openai-node/releases/tag/")
	case consts.NewsSourceAntigravity:
		valid = u.Host == "antigravity.google" && strings.HasPrefix(u.Path, "/blog/")
	case consts.NewsSourceDeepMind:
		valid = u.Host == "deepmind.google" && strings.HasPrefix(u.Path, "/blog/")
	case consts.NewsSourceAnthropic:
		slug := strings.Trim(u.Path, "/")
		valid = u.Host == "www.anthropic.com" && (strings.HasPrefix(u.Path, "/news/") || strings.HasPrefix(u.Path, "/research/") || strings.HasPrefix(slug, "claude-") && !strings.Contains(slug, "/"))
	case consts.NewsSourceHuggingFace:
		valid = u.Host == "huggingface.co" && strings.HasPrefix(u.Path, "/blog/")
	case consts.NewsSourceGitHub:
		valid = u.Host == "github.blog" && strings.HasPrefix(u.Path, "/engineering/")
	case consts.NewsSourceKubernetes:
		valid = u.Host == "kubernetes.io" && strings.HasPrefix(u.Path, "/blog/")
	case consts.NewsSourceCloudflare:
		slug := strings.Trim(u.Path, "/")
		valid = u.Host == "blog.cloudflare.com" && slug != "" && !strings.Contains(slug, "/")
	}
	for _, part := range strings.Split(u.Path, "/") {
		if part == "." || part == ".." {
			valid = false
		}
	}
	if !valid || strings.ContainsAny(u.Path, "\\\x00\r\n") {
		return "", false
	}
	u.RawQuery, u.Fragment, u.RawFragment, u.RawPath = "", "", "", ""
	return u.String(), true
}

func newsVideoID(id string) bool {
	if len(id) != 11 {
		return false
	}
	for _, c := range id {
		if !(c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '_' || c == '-') {
			return false
		}
	}
	return true
}

func newsCloudflareTechnical(entry do.NewsFeedEntry) bool {
	accepted := false
	for _, category := range entry.Categories {
		switch strings.ToLower(strings.TrimSpace(category)) {
		case "public policy", "politics", "elections", "athenian project", "cloudflare for campaigns", "project galileo", "government":
			return false
		case "engineering", "infrastructure", "performance", "developers", "developer platform", "workers", "ai", "machine learning", "open source", "cryptography", "research", "networking", "deep dive", "testing":
			accepted = true
		}
	}
	return accepted
}

func newsVideoTechnical(entry do.NewsFeedEntry) bool {
	title := strings.ToLower(entry.Title)
	for _, word := range []string{"years of", "birthday", "celebrat", "election", "government", "weapon", "politic"} {
		if strings.Contains(title, word) {
			return false
		}
	}
	for _, word := range []string{"gpt", "codex", "api", "model", "coding", "agent", "research", "reasoning", "developer", "engineering", "demo", "how "} {
		if strings.Contains(title, word) {
			return true
		}
	}
	return false
}

func newsText(value string, maximum int) string {
	if !utf8.ValidString(value) {
		return ""
	}
	value = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && !unicode.IsSpace(r) {
			return -1
		}
		return r
	}, value)
	value = strings.Join(strings.Fields(value), " ")
	runes := []rune(value)
	if len(runes) > maximum {
		value = string(runes[:maximum-1]) + "…"
	}
	return value
}

func newsTechnical(entry do.NewsFeedEntry) bool {
	// OpenAI 混合资讯仅接受明确技术分类；不依据正文关键词放行无分类商业故事。
	allowed := false
	product := false
	for _, category := range entry.Categories {
		switch strings.ToLower(strings.TrimSpace(category)) {
		case "company", "global affairs", "story", "startup", "ai adoption", "intelligence age":
			return false
		case "research", "engineering", "api", "release", "science":
			allowed = true
		case "product":
			product = true
		}
	}
	title := strings.ToLower(entry.Title)
	for _, word := range []string{"politic", "election", "partnership", "acquisition", "government", "pornograph", "weapon", "terroris"} {
		if strings.Contains(title, word) {
			return false
		}
	}
	if product {
		for _, word := range []string{"gpt", "codex", "model", "api", "reasoning", "sora"} {
			if strings.Contains(title, word) {
				allowed = true
			}
		}
	}
	return allowed
}

// Normalize 对每个来源的候选做归属、日期和技术范围校验，再取最新条目。
func (s *NewsDomainService) Normalize(source do.NewsSource, entries []do.NewsFeedEntry, now time.Time) []do.NewsItem {
	trusted := false
	for _, declared := range s.Sources() {
		if source == declared {
			trusted = true
		}
	}
	items := []do.NewsItem{}
	if !trusted {
		return items
	}
	seen := map[string]bool{}
	for _, entry := range entries {
		link, valid := NewsArticleURL(source.ID, entry.URL)
		title := newsText(entry.Title, consts.NewsMaxTitleRunes)
		if !valid || title == "" || seen[link] || entry.PublishedAt.IsZero() || entry.PublishedAt.After(now.Add(24*time.Hour)) {
			continue
		}
		if source.ID == consts.NewsSourceOpenAI && !newsTechnical(entry) {
			continue
		}
		if source.ID == consts.NewsSourceCloudflare && !newsCloudflareTechnical(entry) {
			continue
		}
		if source.ID == consts.NewsSourceYouTube && !newsVideoTechnical(entry) {
			continue
		}
		if source.ID == consts.NewsSourceGoogleVideo && !newsContains(strings.ToLower(entry.Title), "gemini", "antigravity", "gemma") {
			continue
		}
		if source.ID == consts.NewsSourceAnthropic && !newsAnthropicTechnical(entry.Title) {
			continue
		}
		if (source.ID == consts.NewsSourceSeed || source.ID == consts.NewsSourceBFL) && !newsCreativeTechnical(entry.Title) {
			continue
		}
		project, ok := newsProject(entry.Project, source.ID)
		if !ok || project != nil && title != strings.TrimPrefix(link, "https://github.com/") {
			continue
		}
		seen[link] = true
		items = append(items, do.NewsItem{ID: fmt.Sprintf("%x", sha256.Sum256([]byte(link))), SourceID: source.ID, Topic: source.Topic,
			Title: title, URL: link, Summary: newsText(entry.Summary, consts.NewsMaxSummaryRunes), PublishedAt: entry.PublishedAt.UTC(), Project: project})
	}
	newsSort(items)
	if len(items) > consts.NewsMaxSourceItems {
		items = items[:consts.NewsMaxSourceItems]
	}
	return items
}

func newsSort(items []do.NewsItem) {
	sort.Slice(items, func(i, j int) bool {
		if items[i].PublishedAt.Equal(items[j].PublishedAt) {
			return items[i].ID < items[j].ID
		}
		return items[i].PublishedAt.After(items[j].PublishedAt)
	})
}

// ValidateSnapshot 不信任读盘中的主机或长度；无效版本/条目拒绝进入公开缓存。
func (s *NewsDomainService) ValidateSnapshot(snapshot do.NewsSnapshot) bool {
	if snapshot.Version != 1 || len(snapshot.Items) > len(s.Sources())*consts.NewsMaxSourceItems || len(snapshot.Sources) > len(s.Sources()) {
		return false
	}
	states := map[string]bool{}
	for _, state := range snapshot.Sources {
		known := false
		for _, source := range s.Sources() {
			if state.ID == source.ID {
				known = true
			}
		}
		if !known || states[state.ID] {
			return false
		}
		states[state.ID] = true
	}
	seen := map[string]bool{}
	counts := map[string]int{}
	for _, item := range snapshot.Items {
		link, ok := NewsArticleURL(item.SourceID, item.URL)
		key := item.SourceID + "\x00" + link
		project, projectOK := newsProject(item.Project, item.SourceID)
		if !projectOK || (project != nil && (*project != *item.Project || item.Title != strings.TrimPrefix(link, "https://github.com/"))) || !ok || !states[item.SourceID] || link != item.URL || seen[key] || item.PublishedAt.IsZero() || item.Title == "" || newsText(item.Title, consts.NewsMaxTitleRunes) != item.Title || newsText(item.Summary, consts.NewsMaxSummaryRunes) != item.Summary {
			return false
		}
		known := false
		for _, source := range s.Sources() {
			if item.SourceID == source.ID && item.Topic == source.Topic {
				known = true
			}
		}
		if !known || item.ID != fmt.Sprintf("%x", sha256.Sum256([]byte(link))) {
			return false
		}
		seen[key] = true
		counts[item.SourceID]++
		if counts[item.SourceID] > consts.NewsMaxSourceItems {
			return false
		}
	}
	return true
}

// RestoreSnapshot 扩展来源时保留旧条目和成功时间，并按当前声明补齐缺失来源。
func (s *NewsDomainService) RestoreSnapshot(snapshot do.NewsSnapshot) (do.NewsSnapshot, bool) {
	if !s.ValidateSnapshot(snapshot) {
		return do.NewsSnapshot{}, false
	}
	states := make([]do.NewsSourceState, 0, len(s.Sources()))
	for _, source := range s.Sources() {
		state := do.NewsSourceState{ID: source.ID}
		for _, old := range snapshot.Sources {
			if old.ID == source.ID {
				state = old
				break
			}
		}
		states = append(states, state)
	}
	snapshot.Sources = states
	return snapshot, true
}

func (s *NewsDomainService) Page(snapshot do.NewsSnapshot, topic string, page int, views ...string) (do.NewsPage, error) {
	view := consts.NewsViewAll
	if len(views) > 3 {
		return do.NewsPage{}, common.ParamErr
	}
	if len(views) >= 1 && views[0] != "" {
		view = views[0]
	}
	family := ""
	if len(views) >= 2 {
		family = views[1]
	}
	category := ""
	if len(views) == 3 {
		category = views[2]
	}
	if !newsCategoryValid(category) {
		return do.NewsPage{}, common.ParamErr
	}
	if family != "" && family != consts.NewsFamilyClaude && family != consts.NewsFamilyOpenAI && family != consts.NewsFamilyGoogle && family != consts.NewsFamilyOpenSource && family != consts.NewsFamilySeed && family != consts.NewsFamilyBFL {
		return do.NewsPage{}, common.ParamErr
	}
	if view != consts.NewsViewAll && view != consts.NewsViewFocus && view != consts.NewsViewProjects {
		return do.NewsPage{}, common.ParamErr
	}
	if (topic != "" && topic != consts.NewsTopicGo && topic != consts.NewsTopicAI && topic != consts.NewsTopicEngineering) || page < 1 || page > 1000 {
		return do.NewsPage{}, common.ParamErr
	}
	items := []do.NewsItem{}
	seen := map[string]bool{}
	for _, item := range snapshot.Items {
		if newsIsProjectSource(item.SourceID) && item.Project == nil {
			continue
		}
		if (topic == "" || item.Topic == topic) && (view != consts.NewsViewFocus || newsFocusEligible(item)) && (view != consts.NewsViewProjects || newsIsProjectSource(item.SourceID)) && (family == "" || s.Family(item.SourceID) == family) && (category == "" || newsHasCategory(s.Categories(item), category)) && !seen[item.URL] {
			items = append(items, item)
			seen[item.URL] = true
		}
	}
	newsSort(items)
	if view == consts.NewsViewFocus {
		items = s.focusOrder(items, snapshot.CheckedAt)
	}
	if view == consts.NewsViewProjects {
		sort.SliceStable(items, func(i, j int) bool { return items[i].Project.Stars > items[j].Project.Stars })
	}
	result := do.NewsPage{Total: len(items), Page: page, Pages: (len(items) + consts.NewsPageSize - 1) / consts.NewsPageSize, Items: []do.NewsItem{}}
	start := (page - 1) * consts.NewsPageSize
	if start < len(items) {
		end := start + consts.NewsPageSize
		if end > len(items) {
			end = len(items)
		}
		result.Items = items[start:end]
	}
	return result, nil
}

func newsContains(value string, words ...string) bool {
	for _, word := range words {
		if strings.Contains(value, word) {
			return true
		}
	}
	return false
}

// DiscoveryKind 按内容特征分组选读，不使用特定厂商的优先级。
func (s *NewsDomainService) DiscoveryKind(item do.NewsItem) string {
	if newsIsProjectSource(item.SourceID) {
		return consts.NewsKindProject
	}
	title := strings.ToLower(item.Title)
	if strings.HasPrefix(item.SourceID, "youtube-") || newsContains(title, "how ", "guide", "tutorial", "tips", "benchmark", "cookbook", "best practices") {
		return consts.NewsKindTutorial
	}
	if !strings.Contains(title, "claude code") && newsContains(title, "gemini", "gpt", "opus", "sonnet", "haiku", "mythos", "fable", "gemma", "genie", "llama", "qwen", "deepseek", "mistral", "model", "olmicro", "olmo", "granite", "seedance", "seedream", "seed audio", "flux", "sora", "veo", "kling", "video", "image", "audio") {
		return consts.NewsKindModel
	}
	return consts.NewsKindTool
}

func newsAnthropicTechnical(title string) bool {
	title = strings.ToLower(title)
	if newsContains(title, "initial public offering", "ipo", "partnership", "government", "public benefit", "policy", "office", "barclays", "invests", "roadshow") {
		return false
	}
	return newsContains(title, "claude", "opus", "sonnet", "haiku", "mythos", "fable", "agent", "skills", "model", "coding", "distillation")
}

// Family 表示来源方向，Hugging Face 社区文章不被伪装成模型厂商公告。
func (s *NewsDomainService) Family(sourceID string) string {
	switch sourceID {
	case consts.NewsSourceAnthropic:
		return consts.NewsFamilyClaude
	case consts.NewsSourceOpenAI, consts.NewsSourceYouTube, consts.NewsSourcePython, consts.NewsSourceNode:
		return consts.NewsFamilyOpenAI
	case consts.NewsSourceAntigravity, consts.NewsSourceDeepMind, consts.NewsSourceGoogleVideo:
		return consts.NewsFamilyGoogle
	case consts.NewsSourceHuggingFace, consts.NewsSourceGitHubAI, consts.NewsSourceGitHubGo, consts.NewsSourceGitHubNew:
		return consts.NewsFamilyOpenSource
	case consts.NewsSourceSeed:
		return consts.NewsFamilySeed
	case consts.NewsSourceBFL:
		return consts.NewsFamilyBFL
	}
	return ""
}

func newsFocusEligible(item do.NewsItem) bool {
	if newsIsProjectSource(item.SourceID) {
		return false
	}
	if item.SourceID == consts.NewsSourcePython || item.SourceID == consts.NewsSourceNode {
		return false
	}
	if item.Topic == consts.NewsTopicAI {
		if item.SourceID == consts.NewsSourceYouTube {
			return newsContains(strings.ToLower(item.Title), "codex", "coding", "model", "agent", "demo", "research")
		}
		return true
	}
	return newsContains(strings.ToLower(item.Title), "gpt", "claude", "gemini", "llm", " ai ", "ai ", "agent", "machine learning", "artificial intelligence")
}

func newsFocusScore(item do.NewsItem, reference time.Time) int {
	if !reference.IsZero() && item.PublishedAt.Before(reference.Add(-consts.NewsFocusAttentionWindow)) {
		return 0
	}
	title := strings.ToLower(item.Title)
	s := NewNewsDomainService()
	kind := s.DiscoveryKind(item)
	score := consts.NewsFocusOtherPriority
	if kind == consts.NewsKindModel && newsContains(title, "introducing", "announcing", "release", "available", "launch", "new model") {
		score = consts.NewsFocusAnnouncementPriority
	} else if kind == consts.NewsKindTool && newsContains(title, "introducing", "new", "release", "update", "bringing", "mcp", "plugin", "skills") {
		score = consts.NewsFocusUpdatePriority
	} else if kind == consts.NewsKindTutorial {
		score = consts.NewsFocusTutorialPriority
	}
	if item.Summary != "" {
		score += consts.NewsFocusSummaryBonus
	}
	return score
}

// focusOrder 按本栏关注方向排序，并先呈现模型/工具/教程各一条；不声称是外部热度排名。
func (s *NewsDomainService) focusOrder(items []do.NewsItem, reference time.Time) []do.NewsItem {
	if reference.IsZero() && len(items) > 0 {
		reference = items[0].PublishedAt
	}
	sort.SliceStable(items, func(i, j int) bool { return newsFocusScore(items[i], reference) > newsFocusScore(items[j], reference) })
	result := make([]do.NewsItem, 0, len(items))
	chosen := map[string]bool{}
	for _, kind := range []string{consts.NewsKindModel, consts.NewsKindTool, consts.NewsKindTutorial} {
		for _, item := range items {
			if s.DiscoveryKind(item) == kind {
				result = append(result, item)
				chosen[item.ID] = true
				break
			}
		}
	}
	for _, item := range items {
		if !chosen[item.ID] {
			result = append(result, item)
		}
	}
	return result
}
