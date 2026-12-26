package handler

import (
	"blog-server/api/dto"
	"blog-server/common"
	"blog-server/common/utils/convert"
	"blog-server/domain/do"
	"github.com/gin-gonic/gin"
)

func (h *AIHandler) ListLearning(c *gin.Context) {
	ctx, cancel, id := aiRequest(c)
	defer cancel()
	var req dto.AILearningQuery
	if c.ShouldBindQuery(&req) != nil {
		aiWrite(c, nil, common.ParamErr)
		return
	}
	records, err := h.app.ListLearning(ctx, id, req.ConversationID)
	if err != nil {
		aiWrite(c, nil, err)
		return
	}
	result := dto.AILearningView{Records: make([]dto.AILearningRecord, 0, len(records))}
	for _, record := range records {
		result.Records = append(result.Records, convert.AILearningRecordToDTO(record))
	}
	aiWrite(c, result, nil)
}
func (h *AIHandler) SaveLearning(c *gin.Context) {
	ctx, cancel, id := aiSizedRequest(c, 256<<10)
	defer cancel()
	var req dto.AILearningRecord
	if c.ShouldBindJSON(&req) != nil {
		aiWrite(c, nil, common.ParamErr)
		return
	}
	record := do.AILearningRecord{ID: req.ID, ConversationID: req.ConversationID, Question: req.Question, Answer: req.Answer, Correction: req.Correction, Score: req.Score, NextStep: req.NextStep, ReviewAt: req.ReviewAt}
	saved, err := h.app.SaveLearning(ctx, id, record)
	if err != nil {
		aiWrite(c, nil, err)
		return
	}
	aiWrite(c, convert.AILearningRecordToDTO(*saved), nil)
}
func (h *AIHandler) DeleteLearning(c *gin.Context) {
	ctx, cancel, id := aiRequest(c)
	defer cancel()
	var req dto.AILearningDeleteReq
	if c.ShouldBindJSON(&req) != nil {
		aiWrite(c, nil, common.ParamErr)
		return
	}
	aiWrite(c, nil, h.app.DeleteLearning(ctx, id, req.ID))
}
