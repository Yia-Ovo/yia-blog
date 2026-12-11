package service

import (
	"blog-server/common/consts"
	"blog-server/domain/do"
	"testing"
	"time"
)

func unarchivedImportFlag() *bool { active := false; return &active }

func TestImportedArchiveDomainRejectsUnknownAndArchivedAcrossEntrypoints(t *testing.T) {
	s := &AIDomainService{}
	access := do.AIAccess{AdminID: 1, PrivateKnowledge: true}
	now := time.Now()
	for _, status := range []string{"unknown", "archived", "active"} {
		t.Run(status, func(t *testing.T) {
			value := do.AIImportedThread{AdminID: 1, ID: "import-thread-0001", Title: "原聊天", Workspace: "yia-blog", UpdatedAt: now, Messages: []do.AIMessage{{ID: "message-1", Role: consts.AIRoleUser, Content: "原问题"}}}
			if status != "unknown" {
				archived := status == "archived"
				value.Archived, value.CatalogUpdatedAt = &archived, now
			}
			active, err := s.ActiveImportedThreads([]do.AIImportedThread{value}, access)
			if err != nil || (len(active) == 1) != (status == "active") {
				t.Fatalf("visibility: %+v %v", active, err)
			}
			_, _, err = s.ImportedPage(&value, access, 0)
			if (err == nil) != (status == "active") {
				t.Fatal("detail bypassed archive rule")
			}
			state := &do.AIState{AdminID: 1}
			if err := s.SeedImportedConversation(state, access, "web-copy-000000001", &value); (err == nil) != (status == "active") {
				t.Fatal("web copy bypassed archive rule")
			}
		})
	}
	value := do.AIImportedThread{AdminID: 1, ID: "import-thread-0001", Title: "原聊天", Workspace: "yia-blog", UpdatedAt: now, Archived: unarchivedImportFlag()}
	if s.ValidateImportedThread(&value, access, false) == nil {
		t.Fatal("archive metadata without observation time accepted")
	}
	value.Archived, value.CatalogUpdatedAt = nil, now
	if s.ValidateImportedThread(&value, access, false) == nil {
		t.Fatal("observation time without archive metadata accepted")
	}
	copy := do.AIConversation{OriginImportID: value.ID}
	if s.ImportedConversationVisible(copy, nil) || s.ImportedConversationAccess(copy, access, nil) == nil {
		t.Fatal("unknown origin remained visible or accessible")
	}
	if err := s.ValidateImportCatalog(access, []do.AIImportCatalogEntry{{ID: value.ID}, {ID: value.ID}}, now); err == nil {
		t.Fatal("duplicate catalog identity accepted")
	}
}

func TestActiveImportedMetadataIsolatesInvalidFormatWithoutRelaxingOwnership(t *testing.T) {
	s := &AIDomainService{}
	access := do.AIAccess{AdminID: 1, PrivateKnowledge: true}
	now := time.Now()
	valid := do.AIImportedThread{AdminID: 1, ID: "metadata-domain-001", Title: "原聊天", Workspace: "yia-blog", UpdatedAt: now, Archived: unarchivedImportFlag(), CatalogUpdatedAt: now}
	for _, field := range []string{"title", "workspace", "archive", "identity"} {
		t.Run(field, func(t *testing.T) {
			invalid := valid
			switch field {
			case "title":
				invalid.Title = ""
			case "workspace":
				invalid.Workspace = "other-project"
			case "archive":
				invalid.CatalogUpdatedAt = time.Time{}
			case "identity":
				invalid.ID = "../../other"
			}
			list, err := s.ActiveImportedThreads([]do.AIImportedThread{invalid, valid}, access)
			if err != nil || len(list) != 1 || list[0].ID != valid.ID {
				t.Fatalf("invalid metadata blocked valid import or became active: %+v %v", list, err)
			}
			if err := s.ActiveImportedThread(&invalid, access, false); err == nil {
				t.Fatal("invalid target became accessible")
			}
		})
	}
	foreign := valid
	foreign.AdminID = 2
	if _, err := s.ActiveImportedThreads([]do.AIImportedThread{valid, foreign}, access); err == nil {
		t.Fatal("foreign owner was silently accepted")
	}
	access.PrivateKnowledge = false
	if _, err := s.ActiveImportedThreads([]do.AIImportedThread{valid}, access); err == nil {
		t.Fatal("private metadata exposed to denied account")
	}
}
