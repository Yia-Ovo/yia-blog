package convert_test

import (
	apiconvert "blog-server/api/convert"
	"blog-server/api/dto"
	"blog-server/app/result"
	legacy "blog-server/common/utils/convert"
	"blog-server/domain/do"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func assertAIJSON(t *testing.T, actual, expected any) {
	t.Helper()
	got, err := json.Marshal(actual)
	if err != nil {
		t.Fatal(err)
	}
	want, err := json.Marshal(expected)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(want) {
		t.Fatalf("HTTP contract changed\ngot: %s\nwant: %s", got, want)
	}
}

func TestAIApplicationResultsKeepHTTPContract(t *testing.T) {
	at := time.Date(2026, 1, 2, 3, 4, 5, 6, time.UTC)
	conversation := do.AIConversation{ID: "synthetic-chat", Title: "原文 中文", ContextMode: "project", ModelKey: "sol",
		StudyID: "synthetic-study", OriginLinkID: "synthetic-link", OriginLinkProjectID: "synthetic-project", OriginLinkUpdatedAt: at,
		ForkSnapshotID: "synthetic-fork", ForkNotes: "原说明", SharedRecordID: "synthetic-shared", OriginImportID: "synthetic-import", UpdateAt: at,
		Messages: []do.AIMessage{{ID: "user", RequestID: "request", Role: "user", Content: "完整问题", CreateAt: at, Sources: []do.AISource{},
			Attachments: []do.AIAttachment{{Name: "原文.txt", MediaType: "text/plain", Data: "附件原文"}}},
			{ID: "answer", RequestID: "request", ModelKey: "sol", Role: "assistant", Content: "完整回答", Status: "completed", CreateAt: at,
				Sources: []do.AISource{{Path: "source", Line: 7, Excerpt: "原文", UpdatedAt: at}}}}}
	t.Run("conversation with origin, original text and attachments", func(t *testing.T) {
		value := result.AIConversationFromDO(conversation, true)
		assertAIJSON(t, apiconvert.AIResultToDTO(&value), legacy.AIConversationToDTO(conversation, true))
	})
	t.Run("overview and model choices", func(t *testing.T) {
		value := result.AIOverview{ForkSnapshots: true, Model: "synthetic-sol", Memory: "通用原文", ProjectMemory: "项目原文", DailyLimit: 50, Used: 3,
			KnowledgeDocuments: 2, PrivateKnowledgeEnabled: true, WebSearchEnabled: true, Models: []result.AIModelOption{{ID: "sol", Name: "Sol", Model: "synthetic-sol"}},
			Conversations: []result.AIConversation{result.AIConversationFromDO(conversation, false)}}
		expected := dto.AIOverview{ForkSnapshots: true, Model: "synthetic-sol", Memory: "通用原文", ProjectMemory: "项目原文", DailyLimit: 50, Used: 3,
			KnowledgeDocuments: 2, PrivateKnowledgeEnabled: true, WebSearchEnabled: true, Models: []dto.AIModelOption{{ID: "sol", Name: "Sol", Model: "synthetic-sol"}},
			Conversations: []dto.AIConversation{legacy.AIConversationToDTO(conversation, false)}}
		assertAIJSON(t, apiconvert.AIResultToDTO(&value), expected)
	})
	t.Run("bridge attachments exclude private storage fields", func(t *testing.T) {
		job := do.AIBridgeJob{ID: "synthetic-job", ThreadID: "synthetic-thread", Content: "原问题", Status: "completed", Answer: "原回答", CreatedAt: at, UpdatedAt: at, ReviewedAt: &at,
			Attachments: []do.AIBridgeAttachment{{ID: "synthetic-attachment", Name: "图片.png", MediaType: "image/png", Size: 9, SHA256: "digest", AdminID: 99, ThreadID: "private-thread", JobID: "private-job"}}}
		value := result.AIBridgeJobFromDO(job)
		assertAIJSON(t, apiconvert.AIResultToDTO(&value), legacy.AIBridgeJobToDTO(job))
		body, _ := json.Marshal(apiconvert.AIResultToDTO(value))
		if strings.Contains(string(body), "private-thread") || strings.Contains(string(body), "private-job") {
			t.Fatal("private storage fields entered HTTP response")
		}
	})
	t.Run("nil and empty imported catalogs remain distinct", func(t *testing.T) {
		var missing []result.AIImportedThread
		assertAIJSON(t, apiconvert.AIResultToDTO(missing), []dto.AIImportedThread(nil))
		assertAIJSON(t, apiconvert.AIResultToDTO([]result.AIImportedThread{}), []dto.AIImportedThread{})
		var pointer *result.AIConversation
		assertAIJSON(t, apiconvert.AIResultToDTO(pointer), (*dto.AIConversation)(nil))
	})
	t.Run("worker and code job keep distinct disclosure", func(t *testing.T) {
		source := do.AICodeJob{ID: "synthetic-code", Prompt: "需求", ContextMode: "project", Status: "review", Summary: "结果", Context: "private-model-context", Lease: "private-lease", CreatedAt: at, UpdatedAt: at}
		value := result.AICodeJobFromDO(source)
		assertAIJSON(t, apiconvert.AIResultToDTO(value), legacy.AICodeJobToDTO(source))
		body, _ := json.Marshal(apiconvert.AIResultToDTO(value))
		if strings.Contains(string(body), "private-model-context") || strings.Contains(string(body), "private-lease") {
			t.Fatal("code job disclosed executor-only state")
		}
	})
}
