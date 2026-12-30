package repo

import (
	"blog-server/domain/do"
	"blog-server/infra/convert"
	"context"
)

// CreateComment 通过领域对象调用旧持久化路径，SQL / 缓存编码保持原样。
func (r *commentMysqlRepo) CreateComment(ctx context.Context, commentModel *do.CommentDO) error {
	value := convert.CommentDOToModel(commentModel)
	err := r.createCommentModel(ctx, value)
	if err == nil && commentModel != nil {
		*commentModel = *convert.CommentModelToDO(value)
	}
	return err
}

// GetCommentByID 通过领域对象调用旧持久化路径，SQL / 缓存编码保持原样。
func (r *commentMysqlRepo) GetCommentByID(ctx context.Context, commentID uint64) (*do.CommentDO, error) {
	value, err := r.getCommentByIDModel(ctx, commentID)
	return convert.CommentModelToDO(value), err
}

// ListCommentByPage 通过领域对象调用旧持久化路径，SQL / 缓存编码保持原样。
func (r *commentMysqlRepo) ListCommentByPage(ctx context.Context, query *do.CommentQuery) ([]*do.CommentDO, int64, error) {
	values, total, err := r.listCommentByPageModel(ctx, query)
	return convert.CommentModelsToDOs(values), total, err
}
