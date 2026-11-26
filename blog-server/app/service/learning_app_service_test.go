package service

import (
	"blog-server/domain/do"
	"blog-server/domain/repo"
	domain "blog-server/domain/service"
	"blog-server/infra/model"
	infra "blog-server/infra/repo"
	"context"
	"strings"
	"testing"
)

type learningAdmins struct {
	repo.AdminMysqlRepo
	disabled bool
}

func (r *learningAdmins) FindAdminByID(_ context.Context, id uint64) (*model.AdminModel, error) {
	status := 1
	if r.disabled {
		status = 0
	}
	role := 0
	if id == 2 {
		role = 1
	}
	return &model.AdminModel{ID: id, Role: role, Status: status}, nil
}

type learningDocuments struct {
	calls  int
	values []do.LearningDocument
}

func (r *learningDocuments) Documents(context.Context) ([]do.LearningDocument, error) {
	r.calls++
	return r.values, nil
}

func TestLearningOwnerOnlyAndProgressReopen(t *testing.T) {
	ctx := context.Background()
	admins := &learningAdmins{}
	doc := do.LearningDocument{ID: strings.Repeat("a", 64), Revision: strings.Repeat("b", 64), Path: ".private/03-学习笔记/test.md", Title: "JWT学习", Content: "独立设备权限"}
	documents := &learningDocuments{values: []do.LearningDocument{doc, {ID: strings.Repeat("c", 64), Path: ".private/05-部署运维/password.md", Content: "excluded"}}}
	d := domain.NewLearningDomainService(domain.NewAIDomainService(domain.NewAdminDomainService(admins), do.AIAccessPolicy{AllowAllAdmins: true, PrivateKnowledgeAdminIDs: []uint64{1}}, 50))
	folder := t.TempDir()
	app := NewLearningAppService(d, documents, infra.NewLearningProgressFileRepo(folder))
	for _, id := range []uint64{0, 2, 3} {
		if _, err := app.List(ctx, id, ""); err == nil {
			t.Fatalf("id %d read private list", id)
		}
		if _, err := app.Document(ctx, id, doc.ID); err == nil {
			t.Fatalf("id %d read private body", id)
		}
		if err := app.SaveProgress(ctx, LearningProgressCommand{AdminID: id, ID: doc.ID, Revision: doc.Revision, Percent: 80}); err == nil {
			t.Fatalf("id %d saved progress", id)
		}
	}
	if documents.calls != 0 {
		t.Fatal("denied identity accessed documents")
	}
	list, err := app.List(ctx, 1, "设备")
	if err != nil || len(list.Documents) != 1 || list.Documents[0].Content != "" {
		t.Fatalf("search or metadata boundary: %+v %v", list, err)
	}
	if _, err := app.Document(ctx, 1, strings.Repeat("c", 64)); err == nil {
		t.Fatal("excluded directory accessible")
	}
	if _, err := app.Document(ctx, 1, "../../config.yaml"); err == nil {
		t.Fatal("disk path accepted")
	}
	cmd := LearningProgressCommand{AdminID: 1, ID: doc.ID, Revision: doc.Revision, Percent: 63, Completed: true}
	if err := app.SaveProgress(ctx, cmd); err != nil {
		t.Fatal(err)
	}
	app = NewLearningAppService(d, documents, infra.NewLearningProgressFileRepo(folder))
	value, err := app.Document(ctx, 1, doc.ID)
	if err != nil || value.Progress == nil || value.Progress.Percent != 63 || !value.Progress.Completed {
		t.Fatalf("reopen lost progress: %+v %v", value, err)
	}
	for _, bad := range []LearningProgressCommand{{AdminID: 1, ID: doc.ID, Revision: strings.Repeat("d", 64), Percent: 99}, {AdminID: 1, ID: doc.ID, Revision: doc.Revision, Percent: 101}} {
		if err := app.SaveProgress(ctx, bad); err == nil {
			t.Fatal("invalid progress accepted")
		}
	}
	value, _ = app.Document(ctx, 1, doc.ID)
	if value.Progress.Percent != 63 {
		t.Fatal("failed update changed progress")
	}
	documents.values[0].Revision = strings.Repeat("e", 64)
	value, _ = app.Document(ctx, 1, doc.ID)
	if value.Progress != nil {
		t.Fatal("old revision applied to new body")
	}
	admins.disabled = true
	if _, err := app.Document(ctx, 1, doc.ID); err == nil {
		t.Fatal("disabled owner retained access")
	}
}
