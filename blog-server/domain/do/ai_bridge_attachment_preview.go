package do

// AIBridgeAttachmentPreview 的字节仅供本次私人预览响应，不写回原文件或任务状态。
type AIBridgeAttachmentPreview struct {
	MediaType string
	Data      []byte
}

// AIBridgeAttachmentSlice 表示经过摘要与范围校验的附件下载片段或整文件字节。
type AIBridgeAttachmentSlice struct {
	Data    []byte
	Offset  int64
	Total   int64
	Partial bool
}

// AIBridgeMessageAttachments 是由原消息和附件任务核对得到的展示关联，不接受客户端提交。
type AIBridgeMessageAttachments struct {
	RequestID   string
	Attachments []AIBridgeAttachment
}
