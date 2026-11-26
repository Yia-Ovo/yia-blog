package consts

import "time"

const (
	LearningMaxDocumentBytes = 2 << 20
	LearningMaxTotalBytes    = 32 << 20
	LearningMaxDocuments     = 2000
	LearningMaxQueryRunes    = 80
	LearningProgressMaxBytes = 1 << 20
	LearningIndexTTL         = time.Minute
)

// LearningRoots 仅开放学习目录，不允许客户端扩展到运维、简历或归档。
var LearningRoots = []string{".private/01-项目文档", ".private/02-面试资料", ".private/03-学习笔记", ".private/07-算法刷题"}
