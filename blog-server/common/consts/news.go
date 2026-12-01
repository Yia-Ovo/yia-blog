package consts

import "time"

const (
	NewsSourceSeed                      = "bytedance-seed"
	NewsSourceBFL                       = "black-forest-labs"
	NewsSourceGitHubAI                  = "github-ai-projects"
	NewsSourceGitHubGo                  = "github-go-projects"
	NewsSourceGitHubNew                 = "github-new-projects"
	NewsSeedPage                        = "https://seed.bytedance.com/en/"
	NewsBFLPage                         = "https://bfl.ai/blog"
	NewsGitHubSearch                    = "https://api.github.com/search/repositories"
	NewsFormatRepository                = "repository"
	NewsViewProjects                    = "projects"
	NewsKindProject                     = "project"
	NewsFamilySeed                      = "bytedance"
	NewsFamilyBFL                       = "black-forest"
	NewsCategoryText                    = "text"
	NewsCategoryImage                   = "image"
	NewsCategoryVideo                   = "video"
	NewsCategoryAudio                   = "audio"
	NewsCategoryTool                    = "tool"
	NewsCategoryTutorial                = "tutorial"
	NewsCategoryProject                 = "project"
	NewsCategoryNewProject              = "new-project"
	NewsGitHubPageSize                  = 15
	NewsGitHubActiveWindow              = 30 * 24 * time.Hour
	NewsGitHubNewWindow                 = 90 * 24 * time.Hour
	NewsMaxProjectStars           int64 = 1_000_000_000
	NewsMaxLanguageRunes                = 40
	NewsFocusAnnouncementPriority       = 100
	NewsFocusUpdatePriority             = 90
	NewsFocusTutorialPriority           = 70
	NewsFocusOtherPriority              = 50
	NewsFocusSummaryBonus               = 5
	NewsFamilyClaude                    = "claude"
	NewsFamilyOpenAI                    = "openai"
	NewsFamilyGoogle                    = "google"
	NewsFamilyOpenSource                = "open-source"
	NewsSourceAnthropic                 = "anthropic"
	NewsSourceHuggingFace               = "huggingface"
	NewsAnthropicPage                   = "https://www.anthropic.com/news"
	NewsHuggingFaceFeed                 = "https://huggingface.co/blog/feed.xml"

	NewsFocusAttentionWindow = 21 * 24 * time.Hour

	NewsViewAll           = "all"
	NewsViewFocus         = "focus"
	NewsKindModel         = "model"
	NewsKindTool          = "tool"
	NewsKindTutorial      = "tutorial"
	NewsSourceAntigravity = "antigravity"
	NewsSourceDeepMind    = "deepmind"
	NewsSourceGoogleVideo = "youtube-google-dev"
	NewsAntigravityFeed   = "https://antigravity.google/blog/rss.xml"
	NewsDeepMindFeed      = "https://deepmind.google/blog/rss.xml"
	NewsGoogleVideoFeed   = "https://www.youtube.com/feeds/videos.xml?channel_id=UC_x5XG1OV2P6uZZ5FSM9Ttw"
	NewsTopicGo           = "go"
	NewsTopicAI           = "ai"
	NewsTopicEngineering  = "engineering"
	NewsFormatArticle     = "article"
	NewsFormatVideo       = "video"
	NewsSourceGitHub      = "github-engineering"
	NewsSourceKubernetes  = "kubernetes"
	NewsSourceCloudflare  = "cloudflare"
	NewsSourceYouTube     = "youtube-openai"
	NewsGitHubFeed        = "https://github.blog/engineering/feed/"
	NewsKubernetesFeed    = "https://kubernetes.io/feed.xml"
	NewsCloudflareFeed    = "https://blog.cloudflare.com/rss/"
	NewsYouTubeFeed       = "https://www.youtube.com/feeds/videos.xml?channel_id=UCXZCJLdBC09xxGZ6gcdrc6A"
	NewsSourceGo          = "go-blog"
	NewsSourceOpenAI      = "openai"
	NewsSourcePython      = "openai-python"
	NewsSourceNode        = "openai-node"
	NewsGoFeed            = "https://go.dev/blog/feed.atom"
	NewsOpenAIFeed        = "https://openai.com/news/rss.xml"
	NewsPythonFeed        = "https://github.com/openai/openai-python/releases.atom"
	NewsNodeFeed          = "https://github.com/openai/openai-node/releases.atom"
	NewsRefreshInterval   = time.Hour
	NewsStaleAfter        = 2 * time.Hour
	NewsFetchTimeout      = 15 * time.Second
	NewsRequestTimeout    = 3 * time.Second
	NewsMaxFeedBytes      = 2 << 20
	NewsMaxSnapshotBytes  = 2 << 20
	NewsMaxFeedEntries    = 1500
	NewsMaxSourceItems    = 30
	NewsPageSize          = 15
	NewsMaxTitleRunes     = 220
	NewsMaxSummaryRunes   = 240
)
