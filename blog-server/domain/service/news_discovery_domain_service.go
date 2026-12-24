package service

import (
	"blog-server/common/consts"
	"blog-server/domain/do"
	"strings"
)

func newsIsProjectSource(id string) bool {
	return id == consts.NewsSourceGitHubAI || id == consts.NewsSourceGitHubGo || id == consts.NewsSourceGitHubNew
}

func newsRepositoryPath(path string) bool {
	parts := strings.Split(strings.TrimPrefix(path, "/"), "/")
	if len(parts) != 2 {
		return false
	}
	for _, part := range parts {
		if part == "" || part == "." || part == ".." || len(part) > 100 {
			return false
		}
		for _, c := range part {
			if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_' || c == '.') {
				return false
			}
		}
	}
	return true
}

func newsProject(value *do.NewsProject, sourceID string) (*do.NewsProject, bool) {
	if !newsIsProjectSource(sourceID) {
		return nil, value == nil
	}
	if value == nil || value.Stars < 0 || value.Stars > consts.NewsMaxProjectStars {
		return nil, false
	}
	return &do.NewsProject{Stars: value.Stars, Language: newsText(value.Language, consts.NewsMaxLanguageRunes)}, true
}

func newsCreativeTechnical(title string) bool {
	title = strings.ToLower(title)
	if newsContains(title, "recruit", "talent", "co-founder", "g7", "advisor", "policy", "government", "weapon", "pornograph") {
		return false
	}
	return newsContains(title, "seedance", "seedream", "seed audio", "seed audio-visual", "flux", "model", "generation", "editing")
}

func newsCategoryValid(category string) bool {
	return category == "" || newsHasCategory([]string{consts.NewsCategoryText, consts.NewsCategoryImage, consts.NewsCategoryVideo, consts.NewsCategoryAudio, consts.NewsCategoryTool, consts.NewsCategoryTutorial, consts.NewsCategoryProject, consts.NewsCategoryNewProject}, category)
}

func newsHasCategory(categories []string, category string) bool {
	for _, value := range categories {
		if value == category {
			return true
		}
	}
	return false
}

// Categories 按公开标题/短摘要识别内容方向；同一教程可以同时属于图像或视频，不代表模型能力测评。
func (s *NewsDomainService) Categories(item do.NewsItem) []string {
	if newsIsProjectSource(item.SourceID) {
		values := []string{consts.NewsCategoryProject}
		if item.SourceID == consts.NewsSourceGitHubNew {
			values = append(values, consts.NewsCategoryNewProject)
		}
		return values
	}
	title, text := strings.ToLower(item.Title), strings.ToLower(item.Title+" "+item.Summary)
	values := []string{}
	if newsContains(title, "seedance", "sora", "veo", "kling", "video", "world model") || newsContains(text, "text-to-video", "video generation", "video model") {
		values = append(values, consts.NewsCategoryVideo)
	}
	if newsContains(title, "seedream", "image", "imagen", "stable diffusion", "dall-e") || newsContains(text, "text-to-image", "image generation", "image editing") || strings.Contains(title, "flux") && !newsContains(title, "video", "action") {
		values = append(values, consts.NewsCategoryImage)
	}
	if newsContains(title, "audio", "speech", "voice", "tts", "whisper", "music") {
		values = append(values, consts.NewsCategoryAudio)
	}
	kind := s.DiscoveryKind(item)
	if kind == consts.NewsKindTool {
		values = append(values, consts.NewsCategoryTool)
	}
	if kind == consts.NewsKindTutorial {
		values = append(values, consts.NewsCategoryTutorial)
	}
	if kind == consts.NewsKindModel && len(values) == 0 && newsContains(text, "claude", "opus", "sonnet", "haiku", "gpt", "gemini", "qwen", "deepseek", "llama", "gemma", "mistral", "olmo", "olmicro", "granite", "language model", "reasoning") {
		values = append(values, consts.NewsCategoryText)
	}
	return values
}
