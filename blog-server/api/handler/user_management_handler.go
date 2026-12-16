package handler

import (
	"blog-server/api/dto"
	appsvc "blog-server/app/service"
	"blog-server/common"
	"blog-server/common/consts"
	"blog-server/common/gin/response"
	"context"
	"time"

	"github.com/gin-gonic/gin"
)

// UserManagementHandler 处理超管用户账号管理的 HTTP 输入输出。
type UserManagementHandler struct {
	app *appsvc.UserManagementAppService
}

// NewUserManagementHandler 绑定用户账号管理应用服务。
func NewUserManagementHandler(app *appsvc.UserManagementAppService) *UserManagementHandler {
	return &UserManagementHandler{app: app}
}

// ListUsers GET /api/blog/v1/admin/users，操作者来自管理员鉴权态。
func (h *UserManagementHandler) ListUsers(c *gin.Context) {
	operatorID, ok := userManagementOperatorID(c)
	if !ok {
		return
	}
	var req dto.UserManagementListReq
	if err := c.ShouldBindQuery(&req); err != nil {
		response.WriteResp(c, nil, common.ParamErr.WithMsg("分页参数不合法"))
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 3*time.Second)
	defer cancel()
	result, err := h.app.ListUsers(ctx, appsvc.ListUsersCommand{OperatorID: operatorID, Page: req.Page, PageSize: req.PageSize})
	if err != nil {
		writeUserManagementError(c, err)
		return
	}
	list := make([]dto.UserManagementInfo, 0, len(result.List))
	for _, user := range result.List {
		if user == nil {
			continue
		}
		list = append(list, dto.UserManagementInfo{
			ID: user.ID, NickName: user.NickName, Avatar: user.Avatar, Status: user.Status,
			CreateAt: user.CreateAt, LastLoginAt: user.LastLoginAt,
		})
	}
	response.WriteResp(c, &dto.UserManagementListResp{List: list, Total: result.Total, Page: result.Page, PageSize: result.PageSize}, common.OK)
}

// UpdateUserStatus POST /api/blog/v1/admin/users/status。
func (h *UserManagementHandler) UpdateUserStatus(c *gin.Context) {
	operatorID, ok := userManagementOperatorID(c)
	if !ok {
		return
	}
	var req dto.UserManagementStatusReq
	if err := c.ShouldBindJSON(&req); err != nil {
		response.WriteResp(c, nil, common.ParamErr.WithMsg("用户账号状态参数不合法"))
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 3*time.Second)
	defer cancel()
	err := h.app.UpdateUserStatus(ctx, appsvc.UpdateUserStatusCommand{OperatorID: operatorID, UserID: req.ID, Status: *req.Status})
	if err != nil {
		writeUserManagementError(c, err)
		return
	}
	response.WriteResp(c, nil, common.OK)
}

func userManagementOperatorID(c *gin.Context) (uint64, bool) {
	value, exists := c.Get(consts.AdminIDKey)
	id, ok := value.(uint64)
	if !exists || !ok || id == 0 {
		response.WriteResp(c, nil, common.LoginNotLoginErr.WithMsg("请先完成管理员登录"))
		return 0, false
	}
	return id, true
}

func writeUserManagementError(c *gin.Context, err error) {
	if errno, ok := err.(common.Errno); ok {
		response.WriteResp(c, nil, errno)
		return
	}
	response.WriteResp(c, nil, common.ServerErr)
}
