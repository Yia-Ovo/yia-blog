package service

import (
	"blog-server/domain/do"
	"blog-server/domain/repo"
	"blog-server/infra/model"
	"context"
	"strings"
	"testing"
)

type articleTitleRepo struct {
	repo.ArticleMysqlRepo
	created int
}

func (r *articleTitleRepo) CreateArticle(context.Context, *model.ArticleModel) error {
	r.created++
	return nil
}

func TestArticleTitleUnicodeLengthMatchesCreateAndUpdate(t *testing.T) {
	for _, tc := range []struct {
		name, title string
		allowed     bool
	}{
		{"ascii_128", strings.Repeat("a", 128), true},
		{"chinese_128", strings.Repeat("文", 128), true},
		{"emoji_128", strings.Repeat("😀", 128), true},
		{"mixed_128", strings.Repeat("文a😀", 42) + "文字", true},
		{"ascii_129", strings.Repeat("a", 129), false},
		{"chinese_129", strings.Repeat("文", 129), false},
		{"emoji_129", strings.Repeat("😀", 129), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := &articleTitleRepo{}
			err := NewArticleDomainService(r).CreateArticle(context.Background(), &do.ArticleCreate{Title: tc.title, Content: "body"})
			if (err == nil) != tc.allowed || (r.created == 1) != tc.allowed {
				t.Fatalf("create allowed=%v err=%v writes=%d", tc.allowed, err, r.created)
			}
			err = validateArticleUpdate(&do.ArticleDO{ID: 1, Title: tc.title})
			if (err == nil) != tc.allowed {
				t.Fatalf("update allowed=%v err=%v", tc.allowed, err)
			}
		})
	}
}
