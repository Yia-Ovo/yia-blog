package handler

import (
	"blog-server/api/dto"
	"blog-server/app/service"
	"blog-server/common"
	"blog-server/common/utils/convert"
	"io"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

// CloudSync 供电脑端 yia-link 在开机时只读拉取关机期间手机云端对话增量。
func (h *AIHandler) CloudSync(c *gin.Context) {
	ctx, cancel, _ := aiSizedRequest(c, 4096)
	defer cancel()
	var req dto.AICloudSyncReq
	if err := c.ShouldBindJSON(&req); err != nil && err != io.EOF {
		aiWrite(c, nil, common.ParamErr)
		return
	}
	var after time.Time
	if raw := strings.TrimSpace(req.After); raw != "" {
		parsed, err := time.Parse(time.RFC3339Nano, raw)
		if err != nil {
			aiWrite(c, nil, common.ParamErr.WithMsg("after 须为 RFC3339 时间格式"))
			return
		}
		after = parsed
	}
	view, err := h.app.CloudSync(ctx, bridgeToken(c), service.AICloudSyncCommand{
		Cursor: req.Cursor,
		After:  after,
		Limit:  req.Limit,
	})
	if err != nil {
		aiWrite(c, nil, err)
		return
	}
	resp := convert.AICloudSyncViewToDTO(view)
	aiWrite(c, resp, nil)
}
