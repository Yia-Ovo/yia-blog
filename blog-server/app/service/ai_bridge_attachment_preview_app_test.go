package service

import (
	"blog-server/common/consts"
	"blog-server/domain/do"
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestBridgeAttachmentPreviewAppRefreshPreservesRawAndQueue(t *testing.T) {
	app, admins, state, files, token, stateDirectory := attachmentTestApp(t)
	ctx := context.Background()
	var imageBytes bytes.Buffer
	bitmap := image.NewNRGBA(image.Rect(0, 0, 640, 320))
	bitmap.Set(12, 10, color.NRGBA{R: 252, G: 40, B: 10, A: 255})
	if err := png.Encode(&imageBytes, bitmap); err != nil {
		t.Fatal(err)
	}
	data := imageBytes.Bytes()
	command := AIBridgeAttachmentCommand{AdminID: 1, ID: "attachment-history1", ThreadID: "thread-00000000001", Name: "sent.png", MediaType: "image/png", Data: data}
	file, err := app.UploadBridgeAttachment(ctx, command)
	if err != nil {
		t.Fatal(err)
	}
	job, err := app.SendBridge(ctx, 1, "request-history01", command.ThreadID, "read this image", []string{file.ID})
	if err != nil {
		t.Fatal(err)
	}
	thread := do.AIImportedThread{ID: command.ThreadID, Title: "original", Workspace: "yia-blog", UpdatedAt: time.Now(), Archived: unarchivedImportFlag(), CatalogUpdatedAt: time.Now(), Messages: []do.AIMessage{{ID: "existing", Role: "user", Content: "existing"}, {ID: "native-user", RequestID: job.ID, Role: "user", Content: job.Content}, {ID: "native-assistant", Role: "assistant", Content: "reply"}}}
	if err := app.SyncBridgeThread(ctx, token, thread); err != nil {
		t.Fatal(err)
	}
	if err := app.RevokeBridge(ctx, 1); err != nil {
		t.Fatal(err)
	}
	admins.version++
	// 重新构造 App，模拟刷新/服务重启，关联和原图都必须从持久记录恢复。
	reloaded := NewAIAppService(app.domain, nil, nil, nil, true, "", 50, app.imports)
	reloaded.ConfigureBridge(state)
	reloaded.ConfigureBridgeAttachments(files)
	path := filepath.Join(stateDirectory, "admin-1.json")
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		result, err := reloaded.ImportedThread(ctx, 1, command.ThreadID, 0)
		if err != nil || len(result.Messages) != 3 {
			t.Fatalf("imported refresh: %+v %v", result, err)
		}
		message := result.Messages[1]
		if message.ID != "native-user" || message.ClientRequestID != job.ID || len(message.BridgeAttachments) != 1 || message.BridgeAttachments[0] != *file || len(message.Attachments) != 0 || len(result.Messages[2].BridgeAttachments) != 0 {
			t.Fatalf("message attachment association: %+v", message)
		}
		for _, original := range []bool{false, true} {
			preview, err := reloaded.PreviewBridgeAttachment(ctx, AIBridgeAttachmentPreviewCommand{AdminID: 1, ThreadID: command.ThreadID, AttachmentID: file.ID, Original: original})
			if err != nil || preview.MediaType != "image/png" {
				t.Fatalf("historical preview after revoke/password update: %v", err)
			}
			if original && !bytes.Equal(preview.Data, data) {
				t.Fatal("original bytes changed")
			}
			if !original {
				config, _, err := image.DecodeConfig(bytes.NewReader(preview.Data))
				if err != nil || config.Width != 320 || config.Height != 160 {
					t.Fatal("thumbnail dimensions", err)
				}
			}
		}
		displayPreview, err := reloaded.PreviewBridgeAttachment(ctx, AIBridgeAttachmentPreviewCommand{AdminID: 1, ThreadID: command.ThreadID, AttachmentID: file.ID, Variant: consts.AIBridgeAttachmentPreviewDisplay})
		if err != nil || (displayPreview.MediaType != "image/png" && displayPreview.MediaType != "image/jpeg") || len(displayPreview.Data) == 0 {
			t.Fatalf("display preview failed: %s %d %v", displayPreview.MediaType, len(displayPreview.Data), err)
		}
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("preview/import refresh mutated queue, state or quota", err)
	}
	var stored do.AIBridgeAttachment
	if err := state.Update(ctx, 1, func(st *do.AIBridgeState) error {
		stored = st.Attachments[0]
		if len(st.Jobs) != 1 || st.Requests != 1 {
			t.Fatal("preview created job or charged quota")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	raw, err := files.Read(ctx, 1, stored)
	if err != nil || !bytes.Equal(raw, data) {
		t.Fatal("preview changed private stored original", err)
	}
	for _, id := range []uint64{0, 2, 3} {
		if _, err := reloaded.PreviewBridgeAttachment(ctx, AIBridgeAttachmentPreviewCommand{AdminID: id, ThreadID: command.ThreadID, AttachmentID: file.ID}); err == nil {
			t.Fatal("unapproved owner read preview")
		}
	}
	if err := state.Update(ctx, 1, func(st *do.AIBridgeState) error {
		st.Attachments[0].ExpiresAt = time.Now().Add(-time.Second)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := reloaded.PreviewBridgeAttachment(ctx, AIBridgeAttachmentPreviewCommand{AdminID: 1, ThreadID: command.ThreadID, AttachmentID: file.ID}); err == nil {
		t.Fatal("expired preview succeeded")
	}
	result, err := reloaded.ImportedThread(ctx, 1, command.ThreadID, 0)
	if err != nil || len(result.Messages[1].BridgeAttachments) != 1 {
		t.Fatal("expired file lost metadata caption fallback", err)
	}
	encoded, err := json.Marshal(result)
	if err != nil || bytes.Contains(encoded, data) || bytes.Contains(encoded, []byte(`"data"`)) || bytes.Contains(encoded, []byte(".bin")) || bytes.Contains(encoded, []byte("admin-1")) {
		t.Fatal("import response leaked bytes or private storage path", err)
	}
	admins.status = consts.AdminStatusDisabled
	if _, err := reloaded.PreviewBridgeAttachment(ctx, AIBridgeAttachmentPreviewCommand{AdminID: 1, ThreadID: command.ThreadID, AttachmentID: file.ID}); err == nil {
		t.Fatal("disabled owner read preview")
	}
}

func TestBridgeAttachmentPreviewAppLegacyMetadataAndMissingRawFallback(t *testing.T) {
	app, _, state, files, token, _ := attachmentTestApp(t)
	ctx := context.Background()
	var imageBytes bytes.Buffer
	if err := png.Encode(&imageBytes, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	command := AIBridgeAttachmentCommand{AdminID: 1, ID: "attachment-legacy1", ThreadID: "thread-00000000001", Name: "legacy.png", MediaType: "image/png", Data: imageBytes.Bytes()}
	file, err := app.UploadBridgeAttachment(ctx, command)
	if err != nil {
		t.Fatal(err)
	}
	job, err := app.SendBridge(ctx, 1, "request-legacy001", command.ThreadID, "old sent image", []string{file.ID})
	if err != nil {
		t.Fatal(err)
	}
	shortHash := func(value string) string { return bridgeHash(value)[:16] }
	content := job.Content + "\n\n手机附件已原样保存到电脑，可按本条问题使用下列文件：\n- [legacy.png](<D:/develop/yia-blog/.private/bridge-attachments/" + shortHash(job.ID) + "/" + shortHash(file.ID) + "/payload/legacy.png>)"
	if err := app.SyncBridgeThread(ctx, token, do.AIImportedThread{ID: command.ThreadID, Title: "old snapshot", Workspace: "yia-blog", UpdatedAt: time.Now(), Messages: []do.AIMessage{{ID: "old-native-user", Role: "user", Content: content}}}); err != nil {
		t.Fatal(err)
	}
	result, err := app.ImportedThread(ctx, 1, command.ThreadID, 0)
	if err != nil || result.Messages[0].ClientRequestID != job.ID || len(result.Messages[0].BridgeAttachments) != 1 {
		t.Fatal("old imported snapshot not enriched", err)
	}
	if err := files.Delete(ctx, 1, file.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := app.PreviewBridgeAttachment(ctx, AIBridgeAttachmentPreviewCommand{AdminID: 1, ThreadID: command.ThreadID, AttachmentID: file.ID}); err == nil {
		t.Fatal("missing raw file served preview")
	}
	if err := state.Update(ctx, 1, func(st *do.AIBridgeState) error {
		if len(st.Jobs) != 1 || st.Requests != 1 {
			t.Fatal("failed preview changed queue/quota")
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
