package do

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"time"
)

// AIForkSnapshot 固定原聊天文字版本；Messages是完整问答选段，Source保留可核对原文。
type AIForkSnapshot struct {
	AdminID              uint64
	ID, ModelKey, Digest string
	CreatedAt            time.Time
	Source               AIImportedThread
	Messages             []AIMessage
}

// AIForkDigest 只绑定原始文字和来源元信息。
func AIForkDigest(source AIImportedThread) (string, error) {
	type text struct {
		ID, Role, Content string
		CreateAt          time.Time
	}
	value := struct {
		ID, Title, Workspace        string
		UpdatedAt, CatalogUpdatedAt time.Time
		Archived                    *bool
		Messages                    []text
	}{ID: source.ID, Title: source.Title, Workspace: source.Workspace, UpdatedAt: source.UpdatedAt, CatalogUpdatedAt: source.CatalogUpdatedAt, Archived: source.Archived, Messages: []text{}}
	for _, m := range source.Messages {
		value.Messages = append(value.Messages, text{m.ID, m.Role, m.Content, m.CreateAt})
	}
	bytes, err := json.Marshal(value)
	if err != nil {
		return "", err
	}
	hash := sha256.Sum256(bytes)
	return hex.EncodeToString(hash[:]), nil
}
