package service

import (
	"blog-server/common"
	"blog-server/common/consts"
	"blog-server/domain/do"
	"time"
	"unicode/utf8"
)

// PrepareFork 固定可信原文版本，按完整问答选择近期记录，不在消息中间截断。
func (s *AIDomainService) PrepareFork(access do.AIAccess, id, key string, source *do.AIImportedThread, now time.Time, options []do.AIModelOption) (*do.AIForkSnapshot, error) {
	if err := s.ActiveImportedThread(source, access, true); err != nil {
		return nil, err
	}
	if !aiIDPattern.MatchString(id) {
		return nil, common.ParamErr
	}
	valid := false
	for _, option := range options {
		if option.ID == key {
			valid = true
		}
	}
	if !valid {
		return nil, common.ParamErr
	}
	copy := *source
	if source.Archived != nil {
		flag := *source.Archived
		copy.Archived = &flag
	}
	copy.Messages = make([]do.AIMessage, 0, len(source.Messages))
	for _, message := range source.Messages {
		if !utf8.ValidString(message.Content) || (message.Role != consts.AIRoleUser && message.Role != consts.AIRoleAssistant) {
			return nil, common.ParamErr
		}
		copy.Messages = append(copy.Messages, do.AIMessage{ID: message.ID, Role: message.Role, Content: message.Content, CreateAt: message.CreateAt, Status: consts.AIStatusCompleted})
	}
	digest, err := do.AIForkDigest(copy)
	if err != nil {
		return nil, err
	}
	start, budget := len(copy.Messages), 6000
	for start > 0 {
		begin := start - 1
		for begin > 0 && copy.Messages[begin].Role != consts.AIRoleUser {
			begin--
		}
		size := 0
		for _, message := range copy.Messages[begin:start] {
			size += utf8.RuneCountInString(message.Content)
		}
		if size > budget || len(copy.Messages)-begin > 12 {
			break
		}
		budget -= size
		start = begin
	}
	return &do.AIForkSnapshot{AdminID: access.AdminID, ID: id, ModelKey: key, Digest: digest, CreatedAt: now, Source: copy, Messages: append([]do.AIMessage(nil), copy.Messages[start:]...)}, nil
}

// ValidateForkBinding 从任何用例入口都核对快照归属、来源和当前目录权限。
func (s *AIDomainService) ValidateForkBinding(access do.AIAccess, snapshot *do.AIForkSnapshot, importID string, active map[string]bool) error {
	if snapshot == nil || snapshot.AdminID != access.AdminID || snapshot.Source.ID != importID {
		return common.PermissionErr
	}
	return s.ImportedConversationAccess(do.AIConversation{OriginImportID: importID}, access, active)
}

func (s *AIDomainService) ValidateForkPlan(snapshot *do.AIForkSnapshot, importID, key string) error {
	if snapshot == nil || snapshot.Source.ID != importID || snapshot.ModelKey != key {
		return common.ParamErr
	}
	return nil
}

func (s *AIDomainService) SeedFork(state *do.AIState, access do.AIAccess, id, notes string, snapshot *do.AIForkSnapshot, requestedModel string) error {
	if snapshot == nil || snapshot.AdminID != access.AdminID || state.AdminID != access.AdminID {
		return common.PermissionErr
	}
	if !utf8.ValidString(notes) || utf8.RuneCountInString(notes) > 2000 {
		return common.ParamErr
	}
	if err := s.ActiveImportedThread(&snapshot.Source, access, true); err != nil {
		return err
	}
	if existing, err := s.Conversation(state, access.AdminID, id); err == nil {
		if existing.ForkSnapshotID != snapshot.ID || existing.ForkNotes != notes || existing.OriginImportID != snapshot.Source.ID {
			return common.ParamErr.WithMsg("接续版本或说明已变化，请新建聊天。")
		}
		return nil
	}
	if !aiIDPattern.MatchString(id) || len(state.Conversations) >= consts.AIMaxConversations {
		return common.ParamErr
	}
	if requestedModel == "" {
		requestedModel = consts.AIModelDefault
	}
	if requestedModel != snapshot.ModelKey {
		return common.ParamErr
	}
	state.PrivateKnowledge = true
	state.Conversations = append(state.Conversations, do.AIConversation{ID: id, Title: snapshot.Source.Title, OriginImportID: snapshot.Source.ID, ForkSnapshotID: snapshot.ID, ForkNotes: notes, ContextMode: consts.AIContextProject, UpdateAt: snapshot.CreatedAt, Messages: append([]do.AIMessage(nil), snapshot.Messages...)})
	return nil
}
