package do

// AIBridgeAttachmentPreview 的字节仅供本次私人预览响应，不写回原文件或任务状态。
type AIBridgeAttachmentPreview struct {
	MediaType string
	Data      []byte
}

// AIBridgeMessageAttachments 是由原消息和附件任务核对得到的展示关联，不接受客户端提交。
type AIBridgeMessageAttachments struct {
	RequestID   string
	Attachments []AIBridgeAttachment
}
