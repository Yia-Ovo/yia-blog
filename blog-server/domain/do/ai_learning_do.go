package do

import "time"

// AIProjectLinkContinuation 只包含已授权的原项目历史参考资料。
type AIProjectLinkContinuation struct {
	AdminID                                                                 uint64
	LinkID, ProjectID, WorkspaceID, Engine, NativeSessionID, Title, Context string
	UpdatedAt                                                               time.Time
	Messages                                                                []AIMessage
}

// AILearningRecord 是用户确认的学习记录，独立于模型上下文窗口保存。
type AILearningRecord struct {
	ID, ConversationID, Question, Answer, Correction, NextStep string
	Score                                                      *int
	ReviewAt                                                   *time.Time
	UpdatedAt                                                  time.Time
}
