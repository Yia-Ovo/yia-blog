package handler

import (
	"blog-server/api/dto"
	"blog-server/app/service"
	"blog-server/common"
	"blog-server/common/utils/convert"
	"blog-server/domain/do"
	"github.com/gin-gonic/gin"
)

func (h *AIHandler) StudyHistory(c *gin.Context)       { h.studyHistory(c, false) }
func (h *AIHandler) DeviceStudyHistory(c *gin.Context) { h.studyHistory(c, true) }

func (h *AIHandler) studyHistory(c *gin.Context, device bool) {
	ctx, cancel, id := aiRequest(c)
	defer cancel()
	var req dto.AIStudyHistoryQuery
	if c.ShouldBindQuery(&req) != nil {
		aiWrite(c, nil, common.ParamErr)
		return
	}
	cmd := service.AIStudyHistoryCommand{OriginLinkID: req.OriginLinkID, StudyID: req.StudyID, Query: do.AIStudyHistoryQuery{QuestionNumber: req.QuestionNumber, RequestID: req.RequestID, Query: req.Query, Cursor: req.Cursor, Limit: req.Limit}}
	var value *do.AIStudyHistoryPage
	var err error
	if device {
		value, err = h.app.DeviceStudyHistory(ctx, bridgeToken(c), cmd)
	} else {
		value, err = h.app.StudyHistory(ctx, id, cmd)
	}
	aiWrite(c, convert.AIStudyHistoryToDTO(value), err)
}
