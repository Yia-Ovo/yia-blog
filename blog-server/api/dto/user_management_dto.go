package dto

import "time"

// UserManagementListReq 使用绑定器支持的分页默认值，限制单页查询数量。
type UserManagementListReq struct {
	Page     int `form:"page,default=1" binding:"min=1"`
	PageSize int `form:"page_size,default=10" binding:"min=1,max=100"`
}

// UserManagementStatusReq 的 ID 是用户 ID；操作者不接受客户端提交。
type UserManagementStatusReq struct {
	ID     uint64 `json:"id" binding:"required"`
	Status *int   `json:"status" binding:"required,oneof=1 2"`
}

// UserManagementInfo 只返回管理账号状态需要的信息，不包含私有资料和鉴权字段。
type UserManagementInfo struct {
	ID          uint64     `json:"id"`
	NickName    string     `json:"nick_name"`
	Avatar      string     `json:"avatar"`
	Status      int        `json:"status"`
	CreateAt    time.Time  `json:"create_at"`
	LastLoginAt *time.Time `json:"last_login_at,omitempty"`
}

// UserManagementListResp 是超管用户管理列表的独立响应。
type UserManagementListResp struct {
	List     []UserManagementInfo `json:"list"`
	Total    int64                `json:"total"`
	Page     int                  `json:"page"`
	PageSize int                  `json:"page_size"`
}
