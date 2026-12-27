package service

import (
	"blog-server/config"
	"blog-server/domain/do"
	infrarepo "blog-server/infra/repo"
	"context"
	"crypto/sha256"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/goccy/go-yaml"
)

// TestAICloudChatRealSolSmoke 仅显式开启时调用真实 Sol；账号和存储均为隔离测试数据。
func TestAICloudChatRealSolSmoke(t *testing.T) {
	if os.Getenv("YIA_REAL_SOL_SMOKE") != "1" {
		t.Skip("real Sol check is explicitly opt-in")
	}
	var cfg config.GlobalConfig
	if path := os.Getenv("YIA_REAL_SOL_CONFIG"); path != "" {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal("real Sol configuration could not be read")
		}
		if yaml.Unmarshal(raw, &cfg) != nil {
			t.Fatal("real Sol configuration could not be parsed")
		}
	}
	ai := cfg.AI.Effective()
	if base := os.Getenv("YIA_REAL_SOL_BASE_URL"); base != "" {
		ai.BaseURL = base
	}
	if ai.APIKey == "" || ai.BaseURL == "" {
		t.Skip("real Sol credentials are not configured")
	}
	app, _, directory, links := newStudyTestApp(t)
	app.provider = nil // 真实验证只有 Sol，不能由合成模型伪造成功。
	app.ConfigureSol(infrarepo.NewAIResponsesRepo(ai.BaseURL, ai.APIKey, AISolModelName), AISolModelName)
	seedStudy(t, app, links[0])
	token := studyDeviceToken(t, app)
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Second)
	defer cancel()
	opened, err := app.DeviceOpenCloudChat(ctx, token, AICloudChatOpenCommand{OriginLinkID: links[0], StudyID: "gx-police-ai-exam", ModelKey: "sol"})
	if err != nil {
		t.Fatal("real Sol cloud chat could not open")
	}
	requestID := "real_sol_smoke_request01"
	question := "这是公考训练通道连接核验。只回复：Sol训练通道已连接。不要出题或修改训练进度。"
	started := time.Now()
	if _, err := app.DeviceSendCloudChat(ctx, token, AISendCommand{OriginLinkID: links[0], ConversationID: opened.Conversation.ID, RequestID: requestID, Content: question, ModelKey: "sol"}); err != nil {
		t.Fatal("real Sol request could not be accepted")
	}
	var answer string
	var actualModel string
	for {
		c, err := app.DeviceCloudChatConversation(ctx, token, links[1], opened.Conversation.ID)
		if err != nil {
			t.Fatal("real Sol result could not be checked")
		}
		for _, m := range c.Messages {
			if m.RequestID == requestID && m.Role == "assistant" {
				if m.Status == "failed" {
					t.Fatal("real Sol channel returned a classified failure")
				}
				if m.Status == "completed" {
					answer, actualModel = m.Content, m.ModelKey
				}
			}
		}
		if answer != "" {
			break
		}
		select {
		case <-ctx.Done():
			t.Fatal("real Sol answer was not confirmed before deadline")
		case <-time.After(200 * time.Millisecond):
		}
	}
	if actualModel != "sol" {
		t.Fatal("real answer was not from the selected Sol route")
	}
	// 等待自动存档收尾，模型回复与服务器保存分别核验。
	var event do.AIStudyTurn
	confirmed := false
	for i := 0; i < 30 && !confirmed; i++ {
		_ = filepath.WalkDir(directory, func(path string, entry os.DirEntry, err error) error {
			if err == nil && !entry.IsDir() && entry.Name() == requestID+".json" && filepath.Base(filepath.Dir(path)) == "events" {
				raw, e := os.ReadFile(path)
				if e == nil && json.Unmarshal(raw, &event) == nil {
					confirmed = event.Question == question && event.Answer == answer
				}
			}
			return nil
		})
		if !confirmed {
			time.Sleep(100 * time.Millisecond)
		}
	}
	if !confirmed {
		t.Fatal("real Sol answer was not saved as a complete original event")
	}
	hash := sha256.Sum256([]byte(answer))
	t.Logf("REAL_SOL_REPLY_AND_ORIGINAL_SAVE_CONFIRMED model=%s answer_bytes=%d sha256=%x elapsed_ms=%d production_writes=0", AISolModelName, len(answer), hash, time.Since(started).Milliseconds())
}
