package do

import "time"

type AIImportCatalogEntry struct {
	ID       string
	Archived bool
}

// AIImportedThread 是站主授权同步的 Codex 文字记录，不包含工具输出或系统指令。
type AIImportedThread struct {
	AdminID              uint64
	ID, Title, Workspace string
	UpdatedAt            time.Time
	// Archived 为 nil 表示旧副本没有可信目录状态，不能自动作为未归档会话。
	Archived         *bool
	CatalogUpdatedAt time.Time
	Messages         []AIMessage
}
