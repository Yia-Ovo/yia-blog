package repo

import (
	"blog-server/domain/do"
	"context"
	"errors"
)

var ErrAIBridgeAttachmentNotFound = errors.New("bridge attachment not found")

// AIBridgeAttachmentRepo 仅按已验证的账号和附件 ID 存取原字节，文件名不能决定磁盘路径。
// 同一 ID 的 Put 不覆盖既有内容；Read 重新核对声明大小与 SHA256。
type AIBridgeAttachmentRepo interface {
	Put(context.Context, uint64, do.AIBridgeAttachment, []byte) error
	Read(context.Context, uint64, do.AIBridgeAttachment) ([]byte, error)
	Delete(context.Context, uint64, string) error
	Prune(context.Context, uint64, do.AIBridgeAttachmentCleanup) error
}
