package handler

import (
	"blog-server/api/dto"
	"blog-server/app/service"
	"blog-server/common"
	"blog-server/common/utils/convert"
	"github.com/gin-gonic/gin"
)

// InputStatus returns the exact input receipt without executing or reviewing it.
func (h *AIProjectLinkHandler) InputStatus(c *gin.Context) {
	ctx, cancel, _ := projectLinkRequest(c, 4096)
	defer cancel()
	var req dto.AIProjectLinkInputStatusReq
	if c.ShouldBindJSON(&req) != nil {
		projectLinkWrite(c, nil, common.ParamErr)
		return
	}
	input, err := h.app.InputStatus(ctx, service.AIProjectLinkInputStatusCommand{
		Token: projectLinkDeviceToken(c), LinkID: req.LinkID, RequestID: req.RequestID,
		InstanceID: req.InstanceID, SwitchEpoch: req.SwitchEpoch,
	})
	if err != nil {
		projectLinkWrite(c, nil, err)
		return
	}
	view := convert.AIProjectLinkInputToDTO(*input)
	projectLinkWrite(c, &view, nil)
}
