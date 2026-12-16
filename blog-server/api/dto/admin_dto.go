/*
 * @Author: Yia 1372594487@qq.com
 * @Date: 2026-01-26 07:44:28
 * @LastEditors: Yia 1372594487@qq.com
 * @LastEditTime: 2026-08-11 11:06:19
 * @FilePath: \yia-blog\blog-server\api\dto\admin_dto.go
 * @Description: 管理员请求&出参DTO
 */
package dto

import "time"

// ================= 入参Req ===================
// 管理员创建
type AdminCreateReq struct {
	AdminName string `json:"admin_name" binding:"required,min=1,max=16"`
	Password  string `json:"password" binding:"required,min=6,max=20"`
	Role      *int   `json:"role" binding:"required,oneof=1"` // 只创建普通管理员，不开放系统所有者角色分配
}

// 管理员登录
type AdminLoginReq struct {
	AdminName string `json:"admin_name" binding:"required,min=1,max=16"`
	Password  string `json:"password" binding:"required,min=6,max=20"`
}

// 修改密码
type AdminUpdatePWDReq struct {
	OldPassword string `json:"old_password" binding:"required,min=6,max=20"`
	NewPassword string `json:"new_password" binding:"required,min=6,max=20"`
}

// AdminUpdateInfoReq 只允许修改个人资料，权限与密码字段不接受客户端提交。
// nil 表示保留原值；Avatar/Email/Remark 可用空字符串清空，AdminName 不允许为空。
type AdminUpdateInfoReq struct {
	AdminName *string `json:"admin_name,omitempty" binding:"omitempty,min=1,max=16"`
	Avatar    *string `json:"avatar,omitempty"`
	Email     *string `json:"email,omitempty"`
	Remark    *string `json:"remark,omitempty"`
}

// AdminUpdateRoleReq 变更管理员角色请求。
// ID 是被操作对象，操作者从鉴权态取、不接受客户端提交。
// Role 用 *int 区分未传；仅接受普通管理员角色1，系统所有者不由本接口生成。
// 状态变更请走 /updateStatus，本接口只改角色。
type AdminUpdateRoleReq struct {
	ID   uint64 `json:"id" binding:"required"`
	Role *int   `json:"role" binding:"required,oneof=1"`
}

// 根据名称查询
type AdminFindInfoReq struct {
	AdminName string `form:"admin_name" query:"admin_name" binding:"required,min=1,max=16"`
}

// 列表请求
type AdminListReq struct {
	Page     int `form:"page,default=1" binding:"min=1"`
	PageSize int `form:"page_size,default=10" binding:"min=1,max=100"`
}

// 修改管理员状态请求
type AdminStatusReq struct {
	ID     uint64 `json:"id" binding:"required"`
	Status *int   `json:"status" binding:"required,oneof=0 1"`
}

// 重置管理员密码请求
type AdminResetPWDReq struct {
	ID          uint64 `json:"id" binding:"required"`
	NewPassword string `json:"new_password" binding:"required,min=6,max=20"`
}

// ================= 出参 ===================
// AdminBaseDTO：基础管理员字段【被详情、登录信息共用】
type AdminBaseDTO struct {
	ID           uint64   `json:"id"`
	AdminName    string   `json:"admin_name"`
	Avatar       string   `json:"avatar"`
	Role         int      `json:"role"`
	Status       int      `json:"status"`
	TokenVersion uint64   `json:"-"`
	Email        string   `json:"email"`
	Remark       string   `json:"remark"`
	Permissions  []string `json:"permissions"`
	ArticleScope string   `json:"article_scope"`
	IsOwner      bool     `json:"is_owner"`
}

// AdminInfoData 管理员完整详情
type AdminInfoData struct {
	AdminBaseDTO
	LastLoginAt *time.Time `json:"last_login_at,omitempty"`
	CreateAt    time.Time  `json:"create_at"`
	UpdateAt    time.Time  `json:"update_at"`
}

// AdminLoginResp 登录返回结构体（和 user 完全一致）
type AdminLoginResp struct {
	Token  string       `json:"token"`
	Expire string       `json:"expire"`
	Data   AdminBaseDTO `json:"data"`
}

// 列表返回
type AdminListResp struct {
	List     []AdminInfoData `json:"list"`
	Total    int64           `json:"total"`
	Page     int             `json:"page"`
	PageSize int             `json:"page_size"`
}

// AdminRoleAuditData 只展示操作和角色/状态快照，不包含密码或令牌。
type AdminRoleAuditData struct {
	ID           uint64    `json:"id"`
	OperatorID   uint64    `json:"operator_id"`
	TargetID     uint64    `json:"target_id"`
	Action       string    `json:"action"`
	BeforeRole   int       `json:"before_role"`
	AfterRole    int       `json:"after_role"`
	BeforeStatus int       `json:"before_status"`
	AfterStatus  int       `json:"after_status"`
	CreateAt     time.Time `json:"create_at"`
}

type AdminRoleAuditListResp struct {
	List     []AdminRoleAuditData `json:"list"`
	Total    int64                `json:"total"`
	Page     int                  `json:"page"`
	PageSize int                  `json:"page_size"`
}
