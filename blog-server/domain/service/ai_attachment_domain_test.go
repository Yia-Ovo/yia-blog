package service

import (
	"blog-server/common/consts"
	"blog-server/domain/do"
	"bytes"
	"encoding/base64"
	"image"
	"image/png"
	"strings"
	"testing"
	"time"
)

func TestAIAttachmentValidationAndImageNormalization(t *testing.T) {
	s := NewAIDomainService(nil, do.AIAccessPolicy{}, 50)
	var data bytes.Buffer
	if err := png.Encode(&data, image.NewRGBA(image.Rect(0, 0, 4, 4))); err != nil {
		t.Fatal(err)
	}
	data.WriteString("unused-private-metadata")
	photo := do.AIAttachment{Name: "截图.png", MediaType: "image/png", Data: base64.StdEncoding.EncodeToString(data.Bytes())}
	files, err := s.NormalizeAttachments([]do.AIAttachment{photo})
	if err != nil || len(files) != 1 || files[0].MediaType != "image/jpeg" {
		t.Fatalf("image rejected: %v", err)
	}
	clean, _ := base64.StdEncoding.DecodeString(files[0].Data)
	if bytes.Contains(clean, []byte("unused-private-metadata")) {
		t.Fatal("metadata retained")
	}
	for name, file := range map[string]do.AIAttachment{
		"path":          {Name: "../a.txt", MediaType: "text/plain", Data: "test"},
		"binary":        {Name: "a.go", MediaType: "text/plain", Data: "text\x00binary"},
		"invalid utf8":  {Name: "a.txt", MediaType: "text/plain", Data: string([]byte{0xff})},
		"pdf":           {Name: "a.pdf", MediaType: "text/plain", Data: "%PDF"},
		"text limit":    {Name: "a.md", MediaType: "text/plain", Data: strings.Repeat("字", 8001)},
		"fake image":    {Name: "a.jpg", MediaType: "image/jpeg", Data: base64.StdEncoding.EncodeToString([]byte("not an image"))},
		"mime mismatch": {Name: "a.jpg", MediaType: "image/jpeg", Data: photo.Data},
		"url":           {Name: "a.png", MediaType: "image/png", Data: "https://example.invalid/image"},
		"image bytes":   {Name: "a.png", MediaType: "image/png", Data: strings.Repeat("a", base64.StdEncoding.EncodedLen(consts.AIImageMaxBytes)+4)},
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := s.NormalizeAttachments([]do.AIAttachment{file}); err == nil {
				t.Fatal("invalid attachment accepted")
			}
		})
	}
	file := do.AIAttachment{Name: "a.go", MediaType: "text/plain", Data: strings.Repeat("字", 7000)}
	if _, err := s.NormalizeAttachments([]do.AIAttachment{file, file}); err == nil {
		t.Fatal("combined text budget exceeded")
	}
	if _, err := s.NormalizeAttachments([]do.AIAttachment{photo, photo, photo, photo}); err == nil {
		t.Fatal("count exceeded")
	}
	var large bytes.Buffer
	_ = png.Encode(&large, image.NewRGBA(image.Rect(0, 0, 2049, 1)))
	photo.Data = base64.StdEncoding.EncodeToString(large.Bytes())
	if _, err := s.NormalizeAttachments([]do.AIAttachment{photo}); err == nil {
		t.Fatal("dimension limit bypassed")
	}
}

func TestAIAttachmentOnlyDedupeOwnershipAndCapacity(t *testing.T) {
	s := NewAIDomainService(nil, do.AIAccessPolicy{}, 50)
	state := &do.AIState{AdminID: 2}
	access := do.AIAccess{AdminID: 2}
	files := []do.AIAttachment{{Name: "main.go", MediaType: "text/plain", Data: "package main"}}
	now := time.Now()
	c, created, err := s.PrepareContextTurn(state, access, "conversation-00001", "request-000000001", "", now, consts.AIContextGeneral, files)
	if err != nil || !created || c.Title != "main.go" || len(c.Messages[0].Attachments) != 1 {
		t.Fatalf("file-only rejected: %v", err)
	}
	if _, created, err := s.PrepareContextTurn(state, access, c.ID, "request-000000001", "", now, consts.AIContextGeneral, files); err != nil || created || state.Requests != 1 {
		t.Fatalf("dedupe: %v", err)
	}
	changed := []do.AIAttachment{{Name: "main.go", MediaType: "text/plain", Data: "package changed"}}
	if _, _, err := s.PrepareContextTurn(state, access, c.ID, "request-000000001", "", now, consts.AIContextGeneral, changed); err == nil {
		t.Fatal("changed attachment reused request")
	}
	if _, _, err := s.PrepareContextTurn(state, do.AIAccess{AdminID: 1}, c.ID, "request-000000002", "read", now, consts.AIContextGeneral, files); err == nil {
		t.Fatal("cross-account upload")
	}
	c.Messages[0].Attachments[0].Data = strings.Repeat("x", consts.AIAttachmentStateMaxBytes)
	if err := s.CheckAttachmentCapacity(state, files); err == nil {
		t.Fatal("state budget bypass")
	}
	if err := s.CheckAttachmentCapacity(state, nil); err != nil {
		t.Fatal("text blocked by attachment budget")
	}
	if err := s.DeleteConversation(state, 2, c.ID); err == nil {
		t.Fatal("pending conversation deleted")
	}
	s.ExpirePending(state, now.Add(consts.AILeaseDuration))
	if err := s.DeleteConversation(state, 2, c.ID); err != nil {
		t.Fatal(err)
	}
	if err := s.CheckAttachmentCapacity(state, files); err != nil {
		t.Fatal("capacity not released")
	}
}
