package repo

import (
	"blog-server/domain/do"
	"context"
)

// ArticleMysqlRepo 文章MySQL仓储接口
type ArticleMysqlRepo interface {
	// CreateArticle 创建文章
	CreateArticle(ctx context.Context, articleModel *do.ArticleDO) error
	// ListArticleByPage 文章分页查询
	ListArticleByPage(ctx context.Context, query *do.ArticleQuery) ([]*do.ArticleDO, int64, error)
	// GetArticleById 根据ID查询文章
	GetArticleById(ctx context.Context, id uint64) (*do.ArticleDO, error)
	// DeleteArticle 删除文章（软删除）
	DeleteArticle(ctx context.Context, id uint64) error
	// UpdateArticle 更新文章
	UpdateArticle(ctx context.Context, articleModel *do.ArticleDO) error
}

// ArticleAdminScopedWriter 在持久化时再次限制管理员作者，防止领域检查后的并发归属变化。
type ArticleAdminScopedWriter interface {
	UpdateAdminArticle(ctx context.Context, adminID uint64, article *do.ArticleDO) error
	DeleteAdminArticle(ctx context.Context, adminID, articleID uint64) error
}

// ArticleRedisRepo 文章Redis仓储接口
type ArticleRedisRepo interface {
	// GetArticleFromRedis 从Redis获取单个文章信息
	GetArticleFromRedis(ctx context.Context, articleID uint64) (*do.ArticleDO, error)
	// SetArticleToRedis 将单个文章写入Redis
	SetArticleToRedis(ctx context.Context, articleID uint64, article *do.ArticleDO) error
	// DelArticleFromRedis 删除单个文章缓存
	DelArticleFromRedis(ctx context.Context, articleID uint64) error

	// GetArticleListFromRedis 从Redis获取文章列表
	GetArticleListFromRedis(ctx context.Context) ([]do.ArticleDO, error)
	// SetArticleListToRedis 将文章列表写入Redis
	SetArticleListToRedis(ctx context.Context, articleList []do.ArticleDO) error
	// DelArticleListFromRedis 删除文章列表缓存
	DelArticleListFromRedis(ctx context.Context) error
}
