/*
 * @Author: Yia 1372594487@qq.com
 * @Date: 2026-05-07 03:12:33
 * @LastEditors: Yia 1372594487@qq.com
 * @LastEditTime: 2026-07-09 08:12:12
 * @FilePath: \yia-blog\blog-server\domain\do\article_do.go
 * @Description:
 *
 * Copyright (c) 2026 by Yia 1372594487@qq.com, All Rights Reserved.
 */
/*
 * @Author: Yia 1372594487@qq.com
 * @Date: 2026-05-07 00:00:00
 * @LastEditors: Yia 1372594487@qq.com
 * @LastEditTime: 2026-05-07 03:13:41
 * @FilePath: \yia-blog\blog-server\domain\do\article_do.go
 * @Description: 文章领域 DO 对象
 *
 * Copyright (c) 2026 by Yia 1372594487@qq.com, All Rights Reserved.
 */
package do

import "time"

// ArticleDO 文章领域对象
type ArticleDO struct {
	ID            uint64
	UserID        uint64
	AdminID       uint64
	Title         string
	Cover         string
	Summary       string
	Content       string
	CategoryID    uint64
	TagIDs        string
	Status        int
	Sort          int
	Views         uint64
	Likes         int
	Comments      int
	IsTop         int
	CommentStatus int
	PublishAt     *time.Time
	CreateAt      time.Time
	UpdateAt      time.Time
}

// ArticleCreate 文章创建入参，作者身份来自鉴权，计数和主键由服务端维护。
// CommentStatus 为 nil 时默认允许，指向 0 时明确关闭评论。
type ArticleCreate struct {
	UserID        uint64
	AdminID       uint64
	Title         string
	Cover         string
	Summary       string
	Content       string
	CategoryID    uint64
	TagIDs        string
	Status        int
	Sort          int
	IsTop         int
	CommentStatus *int
	PublishAt     *time.Time
}

// ArticleQuery 文章分页查询条件
type ArticleQuery struct {
	ExcludeIDs []uint64 `json:",omitempty"` // 排除指定文章；领域校验上限、正数并去重排序，供计数、列表及缓存共用。
	PageNum    int
	PageSize   int
	Title      string  // 文章标题模糊查询
	CategoryID *uint64 // 分类ID
	Status     *int    // 文章状态
	IsTop      *int    // 是否置顶
	UserID     *uint64 // 本人管理列表的作者范围，由领域根据当前身份设置，不接受 HTTP 参数绑定。
	AdminID    *uint64 // 管理员作者筛选；与用户作者属于不同命名空间。
}
