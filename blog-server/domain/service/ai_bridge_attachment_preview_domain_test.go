package service

import (
	"blog-server/common/consts"
	"blog-server/domain/do"
	"blog-server/infra/model"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"strings"
	"testing"
	"time"
)

func bridgePreviewFixture(t *testing.T) (*AIDomainService, *model.AdminModel, *do.AIBridgeState, *do.AIImportedThread, do.AIBridgeAttachment, []byte, time.Time) {
	t.Helper()
	admin := &model.AdminModel{ID: 1, Role: consts.AdminRoleSuper, Status: consts.AdminStatusEnabled, TokenVersion: 9}
	s := NewAIDomainService(aiTestAdminDomain(aiAdminRepo{admin: admin}), do.AIAccessPolicy{AllowAllAdmins: true, PrivateKnowledgeAdminIDs: []uint64{1}}, 50)
	now := time.Now()
	var buffer bytes.Buffer
	bitmap := image.NewNRGBA(image.Rect(0, 0, 641, 321))
	bitmap.Set(10, 10, color.NRGBA{R: 250, G: 160, B: 10, A: 255})
	if err := png.Encode(&buffer, bitmap); err != nil {
		t.Fatal(err)
	}
	data := buffer.Bytes()
	hash := sha256.Sum256(data)
	file := do.AIBridgeAttachment{ID: "attachment-preview1", AdminID: 1, ThreadID: "thread-00000000001", JobID: "request-preview001", Name: "same.png", MediaType: "image/png", Size: int64(len(data)), SHA256: hex.EncodeToString(hash[:]), CreatedAt: now, ExpiresAt: now.Add(time.Hour)}
	st := &do.AIBridgeState{AdminID: 1, Attachments: []do.AIBridgeAttachment{file}, Jobs: []do.AIBridgeJob{{ID: file.JobID, ThreadID: file.ThreadID, Content: "read this image", Executor: consts.AIBridgeExecutorDesktop, Status: consts.AIBridgeCompleted, Attachments: []do.AIBridgeAttachment{file}}}}
	thread := &do.AIImportedThread{AdminID: 1, ID: file.ThreadID, Title: "original", Workspace: "yia-blog", UpdatedAt: now, Archived: unarchivedImportFlag(), CatalogUpdatedAt: now, Messages: []do.AIMessage{{ID: "existing", Role: consts.AIRoleUser, Content: "existing"}}}
	return s, admin, st, thread, file, data, now
}

func TestBridgeAttachmentPreviewDomainCurrentOwnerAndRetainedBinding(t *testing.T) {
	s, _, st, imported, file, _, now := bridgePreviewFixture(t)
	// 解绑后的原历史仍然属于当前超管；状态没有在线设备、设备列表或执行租约。
	if got, err := s.BridgeAttachmentForPreview(context.Background(), st, 1, imported, file.ID, now); err != nil || got != file {
		t.Fatalf("current owner historical preview: %+v %v", got, err)
	}
	for _, sample := range []struct {
		name   string
		mutate func(*AIDomainService, *model.AdminModel, *do.AIBridgeState, *do.AIImportedThread)
	}{
		{"ordinary admin", func(_ *AIDomainService, a *model.AdminModel, _ *do.AIBridgeState, _ *do.AIImportedThread) {
			a.Role = consts.AdminRoleNormal
		}},
		{"disabled admin", func(_ *AIDomainService, a *model.AdminModel, _ *do.AIBridgeState, _ *do.AIImportedThread) {
			a.Status = consts.AdminStatusDisabled
		}},
		{"super without private ownership", func(s *AIDomainService, _ *model.AdminModel, _ *do.AIBridgeState, _ *do.AIImportedThread) {
			s.policy.PrivateKnowledgeAdminIDs = nil
		}},
		{"other state owner", func(_ *AIDomainService, _ *model.AdminModel, st *do.AIBridgeState, _ *do.AIImportedThread) {
			st.AdminID = 2
		}},
		{"other imported owner", func(_ *AIDomainService, _ *model.AdminModel, _ *do.AIBridgeState, thread *do.AIImportedThread) {
			thread.AdminID = 2
		}},
		{"other imported workspace", func(_ *AIDomainService, _ *model.AdminModel, _ *do.AIBridgeState, thread *do.AIImportedThread) {
			thread.Workspace = "other"
		}},
		{"other imported thread", func(_ *AIDomainService, _ *model.AdminModel, _ *do.AIBridgeState, thread *do.AIImportedThread) {
			thread.ID = "thread-other-00001"
		}},
		{"expired live file", func(_ *AIDomainService, _ *model.AdminModel, st *do.AIBridgeState, _ *do.AIImportedThread) {
			st.Attachments[0].ExpiresAt = time.Time{}
		}},
		{"missing live file", func(_ *AIDomainService, _ *model.AdminModel, st *do.AIBridgeState, _ *do.AIImportedThread) {
			st.Attachments = nil
		}},
		{"missing job", func(_ *AIDomainService, _ *model.AdminModel, st *do.AIBridgeState, _ *do.AIImportedThread) {
			st.Jobs = nil
		}},
		{"unbound file", func(_ *AIDomainService, _ *model.AdminModel, st *do.AIBridgeState, _ *do.AIImportedThread) {
			st.Attachments[0].JobID = ""
		}},
		{"foreign live owner", func(_ *AIDomainService, _ *model.AdminModel, st *do.AIBridgeState, _ *do.AIImportedThread) {
			st.Attachments[0].AdminID = 2
		}},
		{"foreign job thread", func(_ *AIDomainService, _ *model.AdminModel, st *do.AIBridgeState, _ *do.AIImportedThread) {
			st.Jobs[0].ThreadID = "thread-other-00001"
		}},
		{"snapshot hash changed", func(_ *AIDomainService, _ *model.AdminModel, st *do.AIBridgeState, _ *do.AIImportedThread) {
			st.Jobs[0].Attachments[0].SHA256 = strings.Repeat("f", 64)
		}},
		{"snapshot job changed", func(_ *AIDomainService, _ *model.AdminModel, st *do.AIBridgeState, _ *do.AIImportedThread) {
			st.Jobs[0].Attachments[0].JobID = "request-other-001"
		}},
		{"duplicate live ID", func(_ *AIDomainService, _ *model.AdminModel, st *do.AIBridgeState, _ *do.AIImportedThread) {
			st.Attachments = append(st.Attachments, st.Attachments[0])
		}},
		{"duplicate job ID", func(_ *AIDomainService, _ *model.AdminModel, st *do.AIBridgeState, _ *do.AIImportedThread) {
			validJob := st.Jobs[0]
			st.Jobs[0].Attachments = nil
			st.Jobs = append(st.Jobs, validJob)
		}},
		{"API job", func(_ *AIDomainService, _ *model.AdminModel, st *do.AIBridgeState, _ *do.AIImportedThread) {
			st.Jobs[0].Executor = consts.AIBridgeExecutorAPI
		}},
	} {
		t.Run(sample.name, func(t *testing.T) {
			s, admin, st, imported, file, _, now := bridgePreviewFixture(t)
			sample.mutate(s, admin, st, imported)
			if _, err := s.BridgeAttachmentForPreview(context.Background(), st, 1, imported, file.ID, now); err == nil {
				t.Fatal("invalid authorization/binding served historical preview")
			}
		})
	}
}

func TestBridgeAttachmentPreviewImageBudgetsAndOriginalIdentity(t *testing.T) {
	s, _, _, _, file, data, _ := bridgePreviewFixture(t)
	for _, original := range []bool{false, true} {
		got, err := s.BridgeAttachmentImagePreview(context.Background(), file, data, original)
		if err != nil || got.MediaType != "image/png" {
			t.Fatalf("valid PNG preview: %v", err)
		}
		if original {
			if !bytes.Equal(got.Data, data) {
				t.Fatal("original preview changed bytes")
			}
		} else {
			config, format, err := image.DecodeConfig(bytes.NewReader(got.Data))
			if err != nil || format != "png" || config.Width != 320 || config.Height != 160 {
				t.Fatal("thumbnail dimensions/format", config, format, err)
			}
		}
	}
	var jpegBytes bytes.Buffer
	if err := jpeg.Encode(&jpegBytes, image.NewRGBA(image.Rect(0, 0, 480, 120)), nil); err != nil {
		t.Fatal(err)
	}
	jpegFile := file
	jpegFile.MediaType, jpegFile.Name = "image/jpeg", "same.jpg"
	jpegFile.Size = int64(jpegBytes.Len())
	jpegHash := sha256.Sum256(jpegBytes.Bytes())
	jpegFile.SHA256 = hex.EncodeToString(jpegHash[:])
	got, err := s.BridgeAttachmentImagePreview(context.Background(), jpegFile, jpegBytes.Bytes(), false)
	if err != nil || got.MediaType != "image/jpeg" {
		t.Fatal("valid JPEG rejected", err)
	}
	for _, sample := range []string{"SVG", "MIME spoof", "corrupt bytes", "corrupt body", "hash mismatch", "oversize edge", "oversize pixels"} {
		t.Run(sample, func(t *testing.T) {
			copyFile := file
			copyData := append([]byte(nil), data...)
			switch sample {
			case "SVG":
				copyFile.MediaType = "image/svg+xml"
				copyData = []byte(`<svg onload="alert(1)"/>`)
			case "MIME spoof":
				copyFile.MediaType = "image/jpeg"
			case "corrupt bytes":
				copyData[0] = 0
			case "corrupt body":
				copyData = copyData[:40]
			case "hash mismatch":
				copyFile.SHA256 = strings.Repeat("f", 64)
			case "oversize edge", "oversize pixels":
				w, h := uint32(8193), uint32(1)
				if sample == "oversize pixels" {
					w, h = 4096, 4097
				}
				binary.BigEndian.PutUint32(copyData[16:20], w)
				binary.BigEndian.PutUint32(copyData[20:24], h)
				binary.BigEndian.PutUint32(copyData[29:33], crc32.ChecksumIEEE(copyData[12:29]))
			}
			copyFile.Size = int64(len(copyData))
			if sample != "hash mismatch" {
				hash := sha256.Sum256(copyData)
				copyFile.SHA256 = hex.EncodeToString(hash[:])
			}
			for _, original := range []bool{false, true} {
				if _, err := s.BridgeAttachmentImagePreview(context.Background(), copyFile, copyData, original); err == nil {
					t.Fatal("unsafe/invalid image served")
				}
			}
		})
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := s.BridgeAttachmentImagePreview(ctx, file, data, false); err == nil {
		t.Fatal("cancelled preview succeeded")
	}
}

func TestBridgeAttachmentPreviewDisplayVariantDownscalesOpaqueAndPreservesAlpha(t *testing.T) {
	s, _, _, _, file, _, _ := bridgePreviewFixture(t)
	if v, err := s.ResolveBridgeAttachmentPreviewVariant("", false); err != nil || v != consts.AIBridgeAttachmentPreviewThumb {
		t.Fatalf("default thumb variant: %q %v", v, err)
	}
	if v, err := s.ResolveBridgeAttachmentPreviewVariant("", true); err != nil || v != consts.AIBridgeAttachmentPreviewOriginal {
		t.Fatalf("default original variant: %q %v", v, err)
	}
	if v, err := s.ResolveBridgeAttachmentPreviewVariant("display", false); err != nil || v != consts.AIBridgeAttachmentPreviewDisplay {
		t.Fatalf("explicit display variant: %q %v", v, err)
	}
	if _, err := s.ResolveBridgeAttachmentPreviewVariant("invalid", false); err == nil {
		t.Fatal("invalid variant accepted")
	}

	// 构造高分辨率不透明摄影/截屏质感 PNG（带局部平滑纹理与伪随机细节），display 档应缩至 1600px 并转 JPEG 显著减重。
	opaque := image.NewNRGBA(image.Rect(0, 0, 2000, 1200))
	var seed uint32 = 0x12345678
	for y := 0; y < 1200; y++ {
		for x := 0; x < 2000; x++ {
			seed = seed*1664525 + 1013904223
			noise := int((seed >> 24) & 31)
			r := uint8(min(255, x*220/2000+noise))
			g := uint8(min(255, y*220/1200+noise))
			b := uint8(min(255, ((x+y)*180/3200)+noise))
			opaque.SetNRGBA(x, y, color.NRGBA{R: r, G: g, B: b, A: 255})
		}
	}
	var rawOpaque bytes.Buffer
	if err := png.Encode(&rawOpaque, opaque); err != nil {
		t.Fatal(err)
	}
	opaqueFile := file
	opaqueFile.Size = int64(rawOpaque.Len())
	opaqueSum := sha256.Sum256(rawOpaque.Bytes())
	opaqueFile.SHA256 = hex.EncodeToString(opaqueSum[:])

	got, err := s.BridgeAttachmentImagePreviewVariant(context.Background(), opaqueFile, rawOpaque.Bytes(), consts.AIBridgeAttachmentPreviewDisplay)
	if err != nil {
		t.Fatalf("opaque display preview: %v", err)
	}
	if got.MediaType != "image/jpeg" {
		t.Fatalf("expected opaque PNG display preview to encode as JPEG, got %s", got.MediaType)
	}
	if len(got.Data) >= len(rawOpaque.Bytes())/2 {
		t.Fatalf("expected display preview to shrink large PNG significantly: raw=%d display=%d", len(rawOpaque.Bytes()), len(got.Data))
	}
	cfg, fmtName, err := image.DecodeConfig(bytes.NewReader(got.Data))
	if err != nil || fmtName != "jpeg" || cfg.Width != 1600 || cfg.Height != 960 {
		t.Fatalf("unexpected display dimensions: %+v %s %v", cfg, fmtName, err)
	}

	// 含半透明像素的 PNG 必须保留 image/png，不丢失透明通道。
	alphaImg := image.NewNRGBA(image.Rect(0, 0, 1800, 900))
	alphaImg.SetNRGBA(10, 10, color.NRGBA{R: 255, G: 0, B: 0, A: 120})
	var rawAlpha bytes.Buffer
	if err := png.Encode(&rawAlpha, alphaImg); err != nil {
		t.Fatal(err)
	}
	alphaFile := file
	alphaFile.Size = int64(rawAlpha.Len())
	alphaSum := sha256.Sum256(rawAlpha.Bytes())
	alphaFile.SHA256 = hex.EncodeToString(alphaSum[:])
	gotAlpha, err := s.BridgeAttachmentImagePreviewVariant(context.Background(), alphaFile, rawAlpha.Bytes(), consts.AIBridgeAttachmentPreviewDisplay)
	if err != nil || gotAlpha.MediaType != "image/png" {
		t.Fatalf("transparent PNG should stay image/png: media=%s err=%v", gotAlpha.MediaType, err)
	}
}

func previewLegacyText(job do.AIBridgeJob, root string) string {
	text := job.Content + "\n\n手机附件已原样保存到电脑，可按本条问题使用下列文件：\n"
	var lines []string
	for _, file := range job.Attachments {
		label := strings.NewReplacer("[", `\[`, "]", `\]`).Replace(file.Name)
		lines = append(lines, "- ["+label+"](<"+root+"/.private/bridge-attachments/"+bridgeShortID(job.ID)+"/"+bridgeShortID(file.ID)+"/payload/"+file.Name+">)")
	}
	return text + strings.Join(lines, "\n")
}

func TestImportedBridgeAttachmentsStableIDAndStrictLegacyAssociation(t *testing.T) {
	s, _, st, imported, _, _, _ := bridgePreviewFixture(t)
	job := &st.Jobs[0]
	second := job.Attachments[0]
	second.ID = "attachment-preview2"
	second.Name = "same[2].png"
	job.Attachments = append(job.Attachments, second)
	legacy := previewLegacyText(*job, "D:/develop/yia-blog")
	for _, sample := range []string{"stable ID", "exact legacy", "wrong question", "wrong job hash", "wrong file hash", "missing file", "different root", "relative root", "assistant", "ambiguous legacy"} {
		t.Run(sample, func(t *testing.T) {
			thread := *imported
			message := do.AIMessage{ID: "sent-user", Role: consts.AIRoleUser, Content: legacy}
			switch sample {
			case "stable ID":
				message.RequestID, message.Content = job.ID, "content redacted in exported history"
			case "wrong question":
				message.Content = strings.Replace(legacy, job.Content, "other prompt", 1)
			case "wrong job hash":
				message.Content = strings.ReplaceAll(legacy, bridgeShortID(job.ID), strings.Repeat("0", 16))
			case "wrong file hash":
				message.Content = strings.ReplaceAll(legacy, bridgeShortID(second.ID), strings.Repeat("0", 16))
			case "missing file":
				message.Content = strings.Join(strings.Split(legacy, "\n")[:4], "\n")
			case "different root":
				message.Content = strings.Replace(legacy, "D:/develop/yia-blog/.private", "D:/other/.private", 1)
			case "relative root":
				message.Content = previewLegacyText(*job, "relative")
			case "assistant":
				message.Role = consts.AIRoleAssistant
			}
			thread.Messages = []do.AIMessage{message}
			if sample == "ambiguous legacy" {
				duplicate := message
				duplicate.ID = "copied-user"
				thread.Messages = append(thread.Messages, duplicate)
			}
			got, err := s.ImportedBridgeMessageAttachments(context.Background(), st, 1, &thread, []do.AIMessage{message})
			if err != nil {
				t.Fatal(err)
			}
			want := sample == "stable ID" || sample == "exact legacy"
			if (len(got) == 1) != want {
				t.Fatalf("association=%+v want=%v", got, want)
			}
			if want && (got[message.ID].RequestID != job.ID || len(got[message.ID].Attachments) != 2) {
				t.Fatal("association lost job/files")
			}
		})
	}
	duplicateIDs := *imported
	duplicateIDs.Messages = []do.AIMessage{{ID: "one", RequestID: job.ID, Role: "user", Content: "one"}, {ID: "two", RequestID: job.ID, Role: "user", Content: "two"}}
	if _, err := s.ImportedBridgeMessageAttachments(context.Background(), st, 1, &duplicateIDs, duplicateIDs.Messages); err == nil {
		t.Fatal("duplicate client IDs accepted")
	}
}
