package repo

import (
	"blog-server/domain/do"
	domainrepo "blog-server/domain/repo"
	"blog-server/infra/convert"
	"context"
	"errors"
	"gorm.io/gorm"
)

// CreateArticle 通过领域对象调用旧持久化路径，SQL / 缓存编码保持原样。
func (r *articleMysqlRepo) CreateArticle(ctx context.Context, article *do.ArticleDO) error {
	value := convert.ArticleDOToModel(article)
	err := r.createArticleModel(ctx, value)
	if err == nil && article != nil {
		*article = *convert.ArticleModelToDO(value)
	}
	return err
}

// ListArticleByPage 通过领域对象调用旧持久化路径，SQL / 缓存编码保持原样。
func (r *articleMysqlRepo) ListArticleByPage(ctx context.Context, query *do.ArticleQuery) ([]*do.ArticleDO, int64, error) {
	values, total, err := r.listArticleByPageModel(ctx, query)
	return convert.ArticleModelsToDOs(values), total, err
}

// GetArticleById 通过领域对象调用旧持久化路径，SQL / 缓存编码保持原样。
func (r *articleMysqlRepo) GetArticleById(ctx context.Context, id uint64) (*do.ArticleDO, error) {
	value, err := r.getArticleByIdModel(ctx, id)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		err = domainrepo.ErrNotFound
	}
	return convert.ArticleModelToDO(value), err
}

// UpdateArticle 通过领域对象调用旧持久化路径，SQL / 缓存编码保持原样。
func (r *articleMysqlRepo) UpdateArticle(ctx context.Context, article *do.ArticleDO) error {
	return r.updateArticleModel(ctx, convert.ArticleDOToModel(article))
}

// GetArticleFromRedis 通过领域对象调用旧持久化路径，SQL / 缓存编码保持原样。
func (r *ArticleRedisRepo) GetArticleFromRedis(ctx context.Context, articleID uint64) (*do.ArticleDO, error) {
	value, err := r.getArticleFromRedisModel(ctx, articleID)
	return convert.ArticleModelToDO(value), err
}

// SetArticleToRedis 通过领域对象调用旧持久化路径，SQL / 缓存编码保持原样。
func (r *ArticleRedisRepo) SetArticleToRedis(ctx context.Context, articleID uint64, article *do.ArticleDO) error {
	return r.setArticleToRedisModel(ctx, articleID, convert.ArticleDOToModel(article))
}

// GetArticleListFromRedis 通过领域对象调用旧持久化路径，SQL / 缓存编码保持原样。
func (r *ArticleRedisRepo) GetArticleListFromRedis(ctx context.Context) ([]do.ArticleDO, error) {
	values, err := r.getArticleListFromRedisModel(ctx)
	return convert.ArticleModelValuesToDOs(values), err
}

// SetArticleListToRedis 通过领域对象调用旧持久化路径，SQL / 缓存编码保持原样。
func (r *ArticleRedisRepo) SetArticleListToRedis(ctx context.Context, articleList []do.ArticleDO) error {
	return r.setArticleListToRedisModel(ctx, convert.ArticleDOValuesToModels(articleList))
}
