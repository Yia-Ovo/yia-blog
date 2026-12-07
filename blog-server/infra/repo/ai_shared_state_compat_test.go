package repo

import (
	"blog-server/common/consts"
	"blog-server/domain/do"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestAIStateRewritePreservesDeployedSharedConversation(t *testing.T) {
	directory := t.TempDir()
	path := filepath.Join(directory, "admin-42.json")
	// 生产共享版本仍为Version 3；升级不能忽略其已有字段后再写回丢失绑定。
	legacy := `{"version":3,"admin_id":42,"private_knowledge":true,"memory":"项目笔记","day":"2026-12-03","requests":1,"conversations":[{"id":"shared-legacy-chat","shared_record_id":"shared-go-interview","model_key":"gemini","context_mode":"project","title":"三端面试","messages":[{"id":"shared-old-answer","role":"assistant","content":"已有答复","status":"completed"}]}]}`
	if err := os.WriteFile(path, []byte(legacy), 0600); err != nil {
		t.Fatal(err)
	}
	err := NewAIStateFileRepo(directory).Update(context.Background(), 42, func(state *do.AIState) error {
		if len(state.Conversations) != 1 || state.Conversations[0].SharedRecordID != consts.AISharedRecordID || state.Conversations[0].ModelKey != consts.AIModelGemini {
			t.Fatal("deployed conversation bindings were not loaded")
		}
		state.Requests++
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	saved, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var wire struct {
		Version       int    `json:"version"`
		Memory        string `json:"memory"`
		Requests      int    `json:"requests"`
		Conversations []struct {
			SharedRecordID string `json:"shared_record_id"`
			ModelKey       string `json:"model_key"`
			ContextMode    string `json:"context_mode"`
			Messages       []struct {
				Content string `json:"content"`
			} `json:"messages"`
		} `json:"conversations"`
	}
	if err := json.Unmarshal(saved, &wire); err != nil {
		t.Fatal(err)
	}
	if wire.Version != 3 || wire.Memory != "项目笔记" || wire.Requests != 2 || len(wire.Conversations) != 1 {
		t.Fatal("state metadata changed during compatible update")
	}
	conversation := wire.Conversations[0]
	if conversation.SharedRecordID != consts.AISharedRecordID || conversation.ModelKey != consts.AIModelGemini || conversation.ContextMode != consts.AIContextProject || len(conversation.Messages) != 1 || conversation.Messages[0].Content != "已有答复" {
		t.Fatal("state rewrite lost deployed shared binding or history")
	}
}
