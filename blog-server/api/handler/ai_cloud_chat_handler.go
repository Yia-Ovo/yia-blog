package handler

import (
	"blog-server/api/dto"
	"blog-server/app/service"
	"blog-server/common"
	"blog-server/common/consts"
	"blog-server/common/utils/convert"
	"github.com/gin-gonic/gin"
)

func (h *AIHandler) OpenCloudChat(c *gin.Context)       { h.openCloudChat(c, false) }
func (h *AIHandler) DeviceOpenCloudChat(c *gin.Context) { h.openCloudChat(c, true) }

func (h *AIHandler) openCloudChat(c *gin.Context, device bool) {
	ctx, cancel, id := aiRequest(c)
	defer cancel()
	var req dto.AICloudChatOpenReq
	if c.ShouldBindJSON(&req) != nil {
		aiWrite(c, nil, common.ParamErr)
		return
	}
	cmd := service.AICloudChatOpenCommand{OriginLinkID: req.OriginLinkID, StudyID: req.StudyID, ConversationID: req.ConversationID, ModelKey: req.ModelKey}
	if device {
		value, err := h.app.DeviceOpenCloudChat(ctx, bridgeToken(c), cmd)
		aiWrite(c, convert.AICloudChatToDTO(value), err)
	} else {
		value, err := h.app.OpenCloudChat(ctx, id, cmd)
		aiWrite(c, convert.AICloudChatToDTO(value), err)
	}
}

func (h *AIHandler) SelectCloudChatModel(c *gin.Context)       { h.selectCloudChatModel(c, false) }
func (h *AIHandler) DeviceSelectCloudChatModel(c *gin.Context) { h.selectCloudChatModel(c, true) }

func (h *AIHandler) selectCloudChatModel(c *gin.Context, device bool) {
	ctx, cancel, id := aiRequest(c)
	defer cancel()
	var req dto.AICloudChatModelReq
	if c.ShouldBindJSON(&req) != nil {
		aiWrite(c, nil, common.ParamErr)
		return
	}
	cmd := service.AICloudChatModelCommand{OriginLinkID: req.OriginLinkID, ConversationID: req.ConversationID, ModelKey: req.ModelKey}
	if device {
		value, err := h.app.DeviceSelectCloudChatModel(ctx, bridgeToken(c), cmd)
		aiWrite(c, convert.AICloudChatConversationToDTO(value), err)
	} else {
		value, err := h.app.SelectCloudChatModel(ctx, id, cmd)
		aiWrite(c, convert.AICloudChatConversationToDTO(value), err)
	}
}

func (h *AIHandler) DeviceCloudChatConversation(c *gin.Context) {
	ctx, cancel, _ := aiRequest(c)
	defer cancel()
	var req dto.AICloudChatConversationQuery
	if c.ShouldBindQuery(&req) != nil {
		aiWrite(c, nil, common.ParamErr)
		return
	}
	value, err := h.app.DeviceCloudChatConversation(ctx, bridgeToken(c), req.OriginLinkID, req.ID)
	aiWrite(c, convert.AICloudChatConversationToDTO(value), err)
}

func (h *AIHandler) DeviceSendCloudChat(c *gin.Context) {
	ctx, cancel, _ := aiSizedRequest(c, consts.AISendMaxBytes)
	defer cancel()
	var req dto.AICloudChatSendReq
	if c.ShouldBindJSON(&req) != nil {
		aiWrite(c, nil, common.ParamErr)
		return
	}
	// 设备云端聊天只接收纯问答；不开放导入路径或本机工具执行入口。
	cmd := service.AISendCommand{OriginLinkID: req.OriginLinkID, StudyID: req.StudyID, ConversationID: req.ConversationID, RequestID: req.RequestID, Content: req.Content, ModelKey: req.ModelKey}
	value, err := h.app.DeviceSendCloudChat(ctx, bridgeToken(c), cmd)
	aiWrite(c, convert.AICloudChatConversationToDTO(value), err)
}
