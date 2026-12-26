package handler

import (
	"blog-server/api/dto"
	"blog-server/app/service"
	"blog-server/common"
	"blog-server/common/utils/convert"
	"github.com/gin-gonic/gin"
)

// Study 返回当前管理员对应项目的已保存云端接续快照。
func (h *AIHandler) Study(c *gin.Context) { h.study(c, false) }

// DeviceStudy 沿用配对设备凭据读取同一份云端接续快照。
func (h *AIHandler) DeviceStudy(c *gin.Context) { h.study(c, true) }

func (h *AIHandler) study(c *gin.Context, device bool) {
	ctx, cancel, id := aiRequest(c)
	defer cancel()
	var req dto.AIStudyQuery
	if c.ShouldBindQuery(&req) != nil {
		aiWrite(c, nil, common.ParamErr)
		return
	}
	var value interface{}
	if device {
		st, err := h.app.DeviceStudy(ctx, bridgeToken(c), req.OriginLinkID, req.StudyID)
		if err != nil {
			aiWrite(c, nil, err)
			return
		}
		value = convert.AIStudyMemoryToDTO(st, service.AISolModelName)
	} else {
		st, err := h.app.Study(ctx, id, req.OriginLinkID, req.StudyID)
		if err != nil {
			aiWrite(c, nil, err)
			return
		}
		value = convert.AIStudyMemoryToDTO(st, service.AISolModelName)
	}
	aiWrite(c, value, nil)
}

func (h *AIHandler) SaveStudy(c *gin.Context)       { h.saveStudy(c, false) }
func (h *AIHandler) DeviceSaveStudy(c *gin.Context) { h.saveStudy(c, true) }

// DeviceStudyTurn 上传设备已经完成的训练问答，不触发任何模型或电脑任务。
func (h *AIHandler) DeviceStudyTurn(c *gin.Context) {
	ctx, cancel, _ := aiSizedRequest(c, 128<<10)
	defer cancel()
	var req dto.AIStudyTurnReq
	if c.ShouldBindJSON(&req) != nil {
		aiWrite(c, nil, common.ParamErr)
		return
	}
	st, err := h.app.DeviceStudyTurn(ctx, bridgeToken(c), service.AIStudyTurnCommand{ExpectedRevision: *req.ExpectedRevision, OriginLinkID: req.OriginLinkID, StudyID: req.StudyID, RequestID: req.RequestID, ConversationID: req.ConversationID, Question: req.Question, Answer: req.Answer})
	if err != nil {
		aiWrite(c, nil, err)
		return
	}
	aiWrite(c, convert.AIStudyMemoryToDTO(st, service.AISolModelName), nil)
}

func (h *AIHandler) saveStudy(c *gin.Context, device bool) {
	ctx, cancel, id := aiSizedRequest(c, 6<<20)
	defer cancel()
	var req dto.AIStudySaveReq
	if c.ShouldBindJSON(&req) != nil {
		aiWrite(c, nil, common.ParamErr)
		return
	}
	cmd := service.AIStudySaveCommand{OriginLinkID: req.OriginLinkID, RequestID: req.RequestID, ExpectedRevision: *req.ExpectedRevision, Summary: req.Summary, Progress: req.Progress, PendingQuestion: req.PendingQuestion, Archive: req.Archive}
	cmd.StudyID = req.StudyID
	if device {
		st, err := h.app.DeviceSaveStudy(ctx, bridgeToken(c), cmd)
		if err != nil {
			aiWrite(c, nil, err)
			return
		}
		aiWrite(c, convert.AIStudyMemoryToDTO(st, service.AISolModelName), nil)
		return
	}
	st, err := h.app.SaveStudy(ctx, id, cmd)
	if err != nil {
		aiWrite(c, nil, err)
		return
	}
	aiWrite(c, convert.AIStudyMemoryToDTO(st, service.AISolModelName), nil)
}
