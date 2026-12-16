/*
 * @Author: Yia 1372594487@qq.com
 * @Date: 2026-02-02 02:21:26
 * @LastEditors: Yia 1372594487@qq.com
 * @LastEditTime: 2026-07-01 10:12:27
 * @FilePath: \yia-blog\blog-server\domain\repo\user_repo.go
 * @Description:
 *
 * Copyright (c) 2026 by Yia 1372594487@qq.com, All Rights Reserved.
 */
package repo

import (
	"blog-server/domain/do"
	"blog-server/infra/model"
	"context"
	"time"
)

type UserMysqlRepo interface {
	CreateUser(ctx context.Context, userModel *model.UserModel) error
	// 查询未命中返回 (nil, nil)，数据库故障返回非 nil error。
	FindUserByNickname(ctx context.Context, nickName string) (*model.UserModel, error)
	FindUserByID(ctx context.Context, userID uint64) (*model.UserModel, error)
	// FindUsersByIDs 批量查询未删除用户；未命中的 ID 不出现在结果中，空列表不查询。
	FindUsersByIDs(ctx context.Context, userIDs []uint64) ([]*model.UserModel, error)
	// ListUsers 分页查询未删除用户，只投影账号管理列表所需字段。
	ListUsers(ctx context.Context, page, pageSize int) ([]*do.UserDO, int64, error)
	// UpdateUserStatus 比对读取时的状态和令牌版本后更新状态，并原子递增令牌版本。
	// 目标已删除或被并发修改时返回 ErrNoRowsAffected。
	UpdateUserStatus(ctx context.Context, userID uint64, expectedStatus int, expectedTokenVersion uint64, status int) error
	// UpdateUserInfo 仅持久化已提供的资料列；目标已删除时返回 ErrNoRowsAffected。
	UpdateUserInfo(ctx context.Context, userID uint64, update *do.UserInfoUpdate) error
	UpdateLastLoginInfo(ctx context.Context, userID uint64, loginAt *time.Time) error
	UpdatePWD(ctx context.Context, userID uint64, password string) error
}

type UserRedisRepo interface {
	SetOnlineToken(ctx context.Context, userID uint64, token string, exp time.Duration) error
	DelUserOnlineToken(ctx context.Context, userID uint64, token string) error
	ClearUserAllOnlineToken(ctx context.Context, userID uint64) error
	AddTokenToBlackList(ctx context.Context, token string, exp time.Duration) error
	IsTokenBlacklisted(ctx context.Context, token string) (bool, error)
	GetUserFromRedis(ctx context.Context, userID uint64) (*model.UserModel, error)
	SetUserToRedis(ctx context.Context, userID uint64, user *model.UserModel) error
	DelUserFromRedis(ctx context.Context, userID uint64) error
	IsUserOnlineToken(ctx context.Context, userID uint64, token string) (bool, error)
}
