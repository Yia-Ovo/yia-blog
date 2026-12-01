package service

import (
	"blog-server/common/consts"
	"blog-server/domain/do"
	"testing"
	"time"
)

func TestNewsMultimodalClassificationAndFilters(t *testing.T) {
	s := NewNewsDomainService()
	for _, c := range []struct{ title, category string }{{"Introducing Seedance 2.5", "video"}, {"Introducing Seedream 5.5", "image"}, {"Introducing Seed Audio 1.5", "audio"}, {"How to use Veo for video generation", "video"}, {"Introducing Claude Opus", "text"}, {"FLUX video upscale", "video"}} {
		item := do.NewsItem{Title: c.title, SourceID: consts.NewsSourceSeed}
		if !newsHasCategory(s.Categories(item), c.category) {
			t.Fatal(c, s.Categories(item))
		}
	}
	items, states := []do.NewsItem{}, []do.NewsSourceState{}
	for _, source := range s.Sources() {
		states = append(states, do.NewsSourceState{ID: source.ID})
		if source.ID == consts.NewsSourceSeed {
			items = s.Normalize(source, []do.NewsFeedEntry{{Title: "Introducing Seedance", URL: "https://seed.bytedance.com/en/blog/seedance", PublishedAt: time.Now()}, {Title: "Seed recruitment for global talents", URL: "https://seed.bytedance.com/en/blog/jobs", PublishedAt: time.Now()}}, time.Now())
		}
	}
	page, err := s.Page(do.NewsSnapshot{Version: 1, Items: items, Sources: states}, "", 1, consts.NewsViewFocus, consts.NewsFamilySeed, consts.NewsCategoryVideo)
	if err != nil || page.Total != 1 || len(page.Items) != 1 {
		t.Fatal(page, err)
	}
	if _, err := s.Page(do.NewsSnapshot{}, "", 1, "focus", "", "unknown"); err == nil {
		t.Fatal("invalid category")
	}
}

func TestNewsProjectsRankingDedupAndSnapshotRecovery(t *testing.T) {
	s := NewNewsDomainService()
	snapshot := do.NewsSnapshot{Version: 1, CheckedAt: time.Now()}
	for _, source := range s.Sources() {
		snapshot.Sources = append(snapshot.Sources, do.NewsSourceState{ID: source.ID})
		if source.ID == consts.NewsSourceGitHubAI || source.ID == consts.NewsSourceGitHubNew {
			entries := []do.NewsFeedEntry{{Title: "acme/agent", URL: "https://github.com/acme/agent", PublishedAt: time.Now(), Project: &do.NewsProject{Stars: 500, Language: "Go"}}}
			if source.ID == consts.NewsSourceGitHubAI {
				entries = append(entries, do.NewsFeedEntry{Title: "acme/tool", URL: "https://github.com/acme/tool", PublishedAt: time.Now().Add(-time.Hour), Project: &do.NewsProject{Stars: 1000}})
			}
			snapshot.Items = append(snapshot.Items, s.Normalize(source, entries, time.Now())...)
		}
	}
	if _, ok := s.RestoreSnapshot(snapshot); !ok {
		t.Fatal("cross-query duplicate cannot restore")
	}
	page, err := s.Page(snapshot, "", 1, consts.NewsViewProjects)
	if err != nil || page.Total != 2 || page.Items[0].Title != "acme/tool" {
		t.Fatal(page, err)
	}
	newPage, err := s.Page(snapshot, "", 1, "projects", "", "new-project")
	if err != nil || newPage.Total != 1 {
		t.Fatal(newPage, err)
	}
	focus, _ := s.Page(snapshot, "", 1, "focus")
	if focus.Total != 0 {
		t.Fatal("projects mixed into news", focus)
	}
	snapshot.Items[0].Project.Stars = -1
	if s.ValidateSnapshot(snapshot) {
		t.Fatal("invalid stats accepted")
	}
	for _, link := range []string{"https://github.com.evil/acme/repo", "https://github.com/acme/repo/issues", "https://github.com/acme/../login"} {
		if _, ok := NewsArticleURL(consts.NewsSourceGitHubAI, link); ok {
			t.Fatal(link)
		}
	}
}
