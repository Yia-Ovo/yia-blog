package handler

import (
	"blog-server/api/dto"
	"blog-server/app/service"
	"blog-server/common"
	"github.com/gin-gonic/gin"
)

type LearningHandler struct{ app *service.LearningAppService }

func NewLearningHandler(app *service.LearningAppService) *LearningHandler {
	return &LearningHandler{app: app}
}

func (h *LearningHandler) List(c *gin.Context) {
	ctx, cancel, id := aiRequest(c)
	defer cancel()
	v, err := h.app.List(ctx, id, c.Query("q"))
	aiWrite(c, v, err)
}

func (h *LearningHandler) Document(c *gin.Context) {
	ctx, cancel, id := aiRequest(c)
	defer cancel()
	v, err := h.app.Document(ctx, id, c.Query("id"))
	aiWrite(c, v, err)
}

func (h *LearningHandler) SaveProgress(c *gin.Context) {
	ctx, cancel, id := aiSizedRequest(c, 4096)
	defer cancel()
	var req dto.LearningProgressReq
	if c.ShouldBindJSON(&req) != nil {
		aiWrite(c, nil, common.ParamErr)
		return
	}
	aiWrite(c, nil, h.app.SaveProgress(ctx, service.LearningProgressCommand{AdminID: id, ID: req.ID, Revision: req.Revision, Percent: req.Percent, Completed: req.Completed}))
}
