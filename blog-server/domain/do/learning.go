package do

import "time"

// LearningDocument 是私有资料副本；ID 是路径摘要，Revision 是正文摘要。
type LearningDocument struct {
	ID, Path, Title, Category, Format, Revision, Content string
	UpdatedAt                                            time.Time
}

// LearningPosition 按正文版本保存阅读位置；Percent 是0到100，不代表已掌握。
type LearningPosition struct {
	DocumentID, Revision string
	Percent              int
	Completed            bool
	UpdatedAt            time.Time
}

type LearningState struct {
	AdminID   uint64
	Positions map[string]LearningPosition
}
