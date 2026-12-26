package service

import (
 "blog-server/common"
 "blog-server/common/consts"
 "blog-server/domain/do"
 "strings"
 "time"
)

// CancelMessageTurn 只改变明确关联的待完成轮次；原始问题保留以便追溯。
func (s *AIDomainService) CancelMessageTurn(state *do.AIState, access do.AIAccess, conversationID, messageID, action, partial string, started bool, now time.Time) (string, error) {
 if action != "stop" && action != "withdraw" { return "", common.ParamErr }
 c, err := s.Conversation(state, access.AdminID, conversationID)
 if err != nil { return "", err }
 if _, err = s.ContextMode(access, c.ContextMode); err != nil { return "", err }
 requestID := ""
 for _, m := range c.Messages {
  if m.ID == messageID { requestID = m.RequestID; break }
 }
 if requestID == "" { return "", common.ParamErr.WithMsg("消息不存在。") }
 assistant := -1
 for i := range c.Messages {
  if c.Messages[i].RequestID == requestID && c.Messages[i].Role == consts.AIRoleAssistant { assistant = i; break }
 }
 if assistant < 0 { return "", common.ParamErr.WithMsg("该消息没有可停止的回复。") }
 reply := &c.Messages[assistant]
 if reply.Status == consts.AIStatusCancelled { return requestID, nil }
 if reply.Status != consts.AIStatusPending { return "", common.ParamErr.WithMsg("回复已结束，可重新编辑为新提问。") }
 if action == "withdraw" && started { return "", common.ParamErr.WithMsg("回复已开始，请使用停止生成。") }
 reply.Status = consts.AIStatusCancelled
 reply.Content = strings.TrimSpace(partial)
 if reply.Content == "" { reply.Content = "已停止生成；原始问题与记录保留。" }
 if action == "withdraw" {
  reply.Content = "尚未开始生成，已撤回。"
  for i := range c.Messages {
   if c.Messages[i].RequestID == requestID && c.Messages[i].Role == consts.AIRoleUser { c.Messages[i].Status = consts.AIStatusWithdrawn }
  }
 }
 c.UpdateAt = now
 return requestID, nil
}
