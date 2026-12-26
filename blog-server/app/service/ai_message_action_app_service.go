package service

import (
	"blog-server/common"
	"blog-server/common/consts"
	"blog-server/domain/do"
	"context"
	"strconv"
	"strings"
	"time"
)

type aiGenerationControl struct {
	ctx     context.Context
	cancel  context.CancelFunc
	started bool // generationMu 保护，与撤回决策串行。
}

func generationKey(adminID uint64, conversationID, requestID string) string {
	return strconv.FormatUint(adminID, 10) + "/" + conversationID + "/" + requestID
}

func (s *AIAppService) registerGeneration(adminID uint64, conversationID, requestID string) *aiGenerationControl {
	ctx, cancel := context.WithTimeout(context.Background(), consts.AIGenerationTimeout)
	control := &aiGenerationControl{ctx: ctx, cancel: cancel}
	s.generationMu.Lock()
	defer s.generationMu.Unlock()
	if s.generations == nil {
		s.generations = make(map[string]*aiGenerationControl)
	}
	s.generations[generationKey(adminID, conversationID, requestID)] = control
	return control
}

// startGenerationStream 与取消串行核对持久状态，防止已取消轮次迟到启动活跃流。
func (s *AIAppService) startGenerationStream(control *aiGenerationControl, adminID uint64, conversationID, requestID, modelKey string) {
	s.generationMu.Lock()
	defer s.generationMu.Unlock()
	if control.ctx.Err() != nil {
		return
	}
	pending := false
	err := s.states.Update(control.ctx, adminID, func(state *do.AIState) error {
		conversation, err := s.domain.Conversation(state, adminID, conversationID)
		if err != nil {
			return err
		}
		for _, message := range conversation.Messages {
			if message.RequestID == requestID && message.Role == consts.AIRoleAssistant {
				pending = message.Status == consts.AIStatusPending
				break
			}
		}
		return nil
	})
	if err != nil || !pending {
		control.cancel()
		return
	}
	if s.streamHub != nil {
		s.streamHub.Start(adminID, conversationID, requestID, modelKey)
	}
}

func (s *AIAppService) beginGeneration(control *aiGenerationControl, access do.AIAccess, conversationID, requestID string) bool {
	s.generationMu.Lock()
	defer s.generationMu.Unlock()
	if control.ctx.Err() != nil {
		return false
	}
	pending := false
	err := s.update(control.ctx, access, func(state *do.AIState) error {
		conversation, err := s.domain.Conversation(state, access.AdminID, conversationID)
		if err != nil {
			return err
		}
		for _, message := range conversation.Messages {
			if message.RequestID == requestID && message.Role == consts.AIRoleAssistant && message.Status == consts.AIStatusPending {
				pending = true
				break
			}
		}
		return nil
	})
	if err != nil || !pending {
		control.cancel()
		return false
	}
	control.started = true
	return true
}

func (s *AIAppService) finishGeneration(adminID uint64, conversationID, requestID string, control *aiGenerationControl) {
	control.cancel()
	s.generationMu.Lock()
	defer s.generationMu.Unlock()
	key := generationKey(adminID, conversationID, requestID)
	if s.generations[key] == control {
		delete(s.generations, key)
	}
}

// AIMessageActionCommand 不接受模型凭据或外部执行器指令。
type AIMessageActionCommand struct {
	AdminID                           uint64
	ConversationID, MessageID, Action string
}

// MessageAction 先持久化取消，再取消当前生成上下文；迟到回复不会覆盖已取消状态。
func (s *AIAppService) MessageAction(ctx context.Context, cmd AIMessageActionCommand) (*do.AIConversation, error) {
	if err := validateMessageAction(cmd); err != nil {
		return nil, err
	}
	access, err := s.access(ctx, cmd.AdminID)
	if err != nil {
		return nil, err
	}
	activeImports, err := s.activeImportIDs(ctx, access)
	if err != nil {
		return nil, err
	}
	var result do.AIConversation
	s.generationMu.Lock()
	defer s.generationMu.Unlock()
	var control *aiGenerationControl
	var requestID string
	changed := false
	streamInitialized := false
	err = s.update(ctx, access, func(state *do.AIState) error {
		c, e := s.domain.Conversation(state, access.AdminID, cmd.ConversationID)
		if e != nil {
			return e
		}
		if e = s.domain.ImportedConversationAccess(*c, access, activeImports); e != nil {
			return e
		}
		for _, message := range c.Messages {
			if message.ID == cmd.MessageID {
				requestID = message.RequestID
				break
			}
		}
		control = s.generations[generationKey(cmd.AdminID, cmd.ConversationID, requestID)]
		for _, message := range c.Messages {
			if message.RequestID == requestID && message.Role == consts.AIRoleAssistant {
				changed = message.Status == consts.AIStatusPending
				break
			}
		}
		started := control == nil || control.started
		partial := ""
		if s.streamHub != nil {
			sub, snap, subErr := s.streamHub.Subscribe(cmd.AdminID, cmd.ConversationID)
			if subErr == nil {
				sub.Close()
				if snap.RequestID == requestID {
					streamInitialized = true
					partial = snap.Content
				}
			}
		}
		requestID, e = s.domain.CancelMessageTurn(state, access, cmd.ConversationID, cmd.MessageID, cmd.Action, partial, started, time.Now())
		if e != nil {
			return e
		}
		result = *c
		result.Messages = append([]do.AIMessage(nil), c.Messages...)
		for i := range result.Messages {
			result.Messages[i].Attachments = append([]do.AIAttachment(nil), c.Messages[i].Attachments...)
			result.Messages[i].Sources = append([]do.AISource(nil), c.Messages[i].Sources...)
		}
		return nil
	})
	if err != nil {
		return nil, aiStorageError(err)
	}
	if changed && control != nil {
		control.cancel()
	}
	if changed && s.streamHub != nil {
		// 取消可先于生成协程启动；先绑定空流，已有订阅者也必须收到一次终态。
		if !streamInitialized {
			s.streamHub.Start(cmd.AdminID, cmd.ConversationID, requestID, result.ModelKey)
		}
		s.streamHub.Finish(cmd.AdminID, cmd.ConversationID, requestID, "", false, "已停止生成。")
	}
	return &result, nil
}

func validateMessageAction(cmd AIMessageActionCommand) error {
	if strings.TrimSpace(cmd.ConversationID) == "" || strings.TrimSpace(cmd.MessageID) == "" || (cmd.Action != "stop" && cmd.Action != "withdraw") {
		return common.ParamErr
	}
	return nil
}
