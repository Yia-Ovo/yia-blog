package service

import (
	"blog-server/common/consts"
	"blog-server/domain/do"
	"strings"
	"testing"
	"time"
)

func TestBridgeAttachmentAccessNamesAndImmutableUpload(t *testing.T) {
	s, st, a, now := bridgeFixture()
	st.Device.SupportsAttachments = true
	id, thread := "attachment-00000001", "thread-00000000001"
	data := []byte{0, 255, 1, 42}
	for _, denied := range []do.AIAccess{{AdminID: 1}, {AdminID: 2, PrivateKnowledge: true}} {
		if _, err := s.PrepareBridgeAttachment(st, denied, 7, id, thread, "文件.docx", "application/octet-stream", data, now); err == nil {
			t.Fatal("unauthorized upload accepted")
		}
	}
	if _, err := s.PrepareBridgeAttachment(st, a, 8, id, thread, "文件.docx", "application/octet-stream", data, now); err == nil {
		t.Fatal("stale password accepted")
	}
	if _, err := s.PrepareBridgeAttachment(st, a, 7, id, "other-thread-00001", "文件.docx", "application/octet-stream", data, now); err == nil {
		t.Fatal("unsynchronized thread accepted")
	}
	for _, name := range []string{"../x.pdf", `a\b.pdf`, "x:ads.txt", "NUL.txt", "com1.txt", "COM¹.pdf", "file.", "file ", "a\nb.pdf", strings.Repeat("文", 81)} {
		if _, err := s.PrepareBridgeAttachment(st, a, 7, id, thread, name, "application/pdf", data, now); err == nil {
			t.Fatalf("invalid filename accepted: %q", name)
		}
	}
	file, err := s.PrepareBridgeAttachment(st, a, 7, id, thread, "文件.docx", "application/octet-stream", data, now)
	if err != nil || file.Size != int64(len(data)) || len(st.Attachments) != 1 {
		t.Fatalf("valid upload=%+v err=%v", file, err)
	}
	retry, err := s.PrepareBridgeAttachment(st, a, 7, id, thread, "文件.docx", "application/octet-stream", data, now.Add(time.Minute))
	if err != nil || retry != file || len(st.Attachments) != 1 {
		t.Fatal("identical retry allocated a second file")
	}
	if _, err := s.PrepareBridgeAttachment(st, a, 7, id, thread, "文件.docx", "application/octet-stream", []byte{8}, now); err == nil {
		t.Fatal("same identifier replaced contents")
	}
	if _, err := s.PrepareBridgeAttachment(st, a, 7, id, thread, "不同名称.docx", "application/octet-stream", data, now); err == nil {
		t.Fatal("same identifier replaced filename")
	}
	if _, err := s.PrepareBridgeAttachment(st, a, 7, "empty-file-000001", thread, "empty.txt", "", nil, now); err != nil {
		t.Fatal("empty original file rejected", err)
	}
}

func TestBridgeAttachmentOfflineRoutingClaimAndJobLease(t *testing.T) {
	s, st, a, now := bridgeFixture()
	st.Device.SupportsAttachments = true
	st.Device.LastSeen = now.Add(-time.Hour)
	thread := "thread-00000000001"
	first, err := s.PrepareBridgeAttachment(st, a, 7, "attachment-first01", thread, "截图.png", "image/png", []byte{0, 1}, now)
	if err != nil {
		t.Fatal(err)
	}
	second, err := s.PrepareBridgeAttachment(st, a, 7, "attachment-second1", thread, "说明.pdf", "application/pdf", []byte{0, 2}, now)
	if err != nil {
		t.Fatal(err)
	}
	ids := []string{first.ID, second.ID}
	job, created, err := s.CreateRoutedBridgeJob(st, a, 7, "request-files-0001", thread, "", now, ids)
	if err != nil || !created || job.Executor != consts.AIBridgeExecutorDesktop || !strings.Contains(job.Content, first.Name) || len(job.Attachments) != 2 {
		t.Fatalf("file route=%+v created=%v err=%v", job, created, err)
	}
	if claim, err := s.ClaimBridgeJob(st, a, "old-lease", now); err != nil || claim != nil || st.Jobs[0].Status != consts.AIBridgeQueued {
		t.Fatal("legacy client claimed files")
	}
	claim, err := s.ClaimBridgeJob(st, a, "new-lease", now, true)
	if err != nil || claim == nil {
		t.Fatal("capable device could not claim", err)
	}
	if _, err := s.BridgeAttachmentForJob(st, a, job.ID, first.ID, "wrong-lease", now); err == nil {
		t.Fatal("bad lease read file")
	}
	if _, err := s.BridgeAttachmentForJob(st, a, job.ID, "not-attached-00001", claim.Lease, now); err == nil {
		t.Fatal("foreign file identifier read")
	}
	if _, err := s.BridgeAttachmentForJob(st, a, job.ID, first.ID, claim.Lease, now.Add(consts.AIBridgeClaimDuration)); err == nil {
		t.Fatal("expired lease read file")
	}
	if got, err := s.BridgeAttachmentForJob(st, a, job.ID, first.ID, claim.Lease, now); err != nil || got.SHA256 != first.SHA256 {
		t.Fatal("claimed file unavailable", err)
	}
	if _, created, err := s.CreateRoutedBridgeJob(st, a, 7, job.ID, thread, "", now.Add(time.Second), ids); err != nil || created || st.Requests != 1 {
		t.Fatal("retry created another model request")
	}
	if _, _, err := s.CreateRoutedBridgeJob(st, a, 7, job.ID, thread, "", now, []string{second.ID, first.ID}); err == nil {
		t.Fatal("changed attachment order reused request")
	}
	if _, err := s.CreateBridgeJob(st, a, 7, "request-other-001", thread, "same files", now, ids); err == nil {
		t.Fatal("files bound to another job reused")
	}
	if err := s.RevokeBridge(st, a, now); err != nil {
		t.Fatal(err)
	}
	if _, err := s.BridgeAttachmentForJob(st, a, job.ID, first.ID, claim.Lease, now); err == nil {
		t.Fatal("revoked pairing retained download")
	}
}

func TestBridgeAttachmentQuotaAndBoundedExpiry(t *testing.T) {
	s, st, a, now := bridgeFixture()
	st.Device.SupportsAttachments = true
	file, err := s.PrepareBridgeAttachment(st, a, 7, "attachment-00000001", "thread-00000000001", "file.bin", "application/octet-stream", []byte{1}, now)
	if err != nil {
		t.Fatal(err)
	}
	removed, err := s.PruneBridgeAttachments(st, a, now.Add(consts.AIBridgeAttachmentUploadDuration))
	if err != nil || len(removed) != 1 || len(st.Attachments) != 0 {
		t.Fatal("unbound file expiry failed", err)
	}
	file.JobID, file.ExpiresAt = "request-keep-00001", now.Add(-time.Second)
	st.Attachments = []do.AIBridgeAttachment{file}
	st.Jobs = []do.AIBridgeJob{{ID: file.JobID, ThreadID: file.ThreadID, Status: consts.AIBridgeRunning, CreatedAt: now, LeaseUntil: now.Add(time.Minute)}}
	removed, err = s.PruneBridgeAttachments(st, a, now)
	if err != nil || len(removed) != 0 {
		t.Fatal("executing task file was cleared")
	}
	st.Jobs[0].Status = consts.AIBridgeCompleted
	removed, err = s.PruneBridgeAttachments(st, a, now)
	if err != nil || len(removed) != 1 {
		t.Fatal("terminal expired file not cleared")
	}
	st.Jobs = nil
	for i := 0; i < 12; i++ {
		big := file
		big.ID = strings.Repeat("x", 16) + string(rune('a'+i))
		big.Size = consts.AIBridgeAttachmentMaxBytes
		big.ExpiresAt = now.Add(time.Hour)
		st.Attachments = append(st.Attachments, big)
	}
	if _, err := s.PrepareBridgeAttachment(st, a, 7, "too-large-file-001", file.ThreadID, "too-big.bin", "application/octet-stream", make([]byte, consts.AIBridgeAttachmentMaxBytes), now); err == nil {
		t.Fatal("64 MiB logical quota bypassed")
	}
	if _, err := s.PrepareBridgeAttachment(st, a, 7, "oversize-file-001", file.ThreadID, "too-big.bin", "application/octet-stream", make([]byte, consts.AIBridgeAttachmentMaxBytes+1), now); err == nil {
		t.Fatal("5 MiB single file limit bypassed")
	}
}

func TestBridgeAttachmentCleanupPlanSharesBudgetAndProtectsActivity(t *testing.T) {
	s, st, a, now := bridgeFixture()
	st.Device.SupportsAttachments = true
	file, err := s.PrepareBridgeAttachment(st, a, 7, "attachment-clean01", "thread-00000000001", "file.bin", "application/octet-stream", []byte{1}, now)
	if err != nil {
		t.Fatal(err)
	}
	file.ExpiresAt = now.Add(-time.Second)
	st.Attachments = []do.AIBridgeAttachment{file}
	removed, plan, err := s.PrepareBridgeAttachmentCleanup(st, a, now)
	if err != nil || len(removed) != 1 || plan.MaxDeletes != consts.AIBridgeAttachmentCleanupMaxRecords-1 || len(plan.RetainedIDs) != 0 || !plan.Before.Equal(now.Add(-consts.AIBridgeAttachmentUploadDuration)) {
		t.Fatalf("cleanup plan=%+v err=%v", plan, err)
	}
	file.JobID = "request-active001"
	st.Jobs = []do.AIBridgeJob{{ID: file.JobID, ThreadID: file.ThreadID, Status: consts.AIBridgeRunning, LeaseUntil: now.Add(time.Minute), Attachments: []do.AIBridgeAttachment{file}}}
	_, plan, err = s.PrepareBridgeAttachmentCleanup(st, a, now)
	if err != nil || len(plan.RetainedIDs) != 1 || plan.RetainedIDs[0] != file.ID {
		t.Fatal("active job reference not protected", err)
	}
	if _, _, err := s.PrepareBridgeAttachmentCleanup(st, do.AIAccess{AdminID: 2, PrivateKnowledge: true}, now); err == nil {
		t.Fatal("foreign owner produced cleanup plan")
	}
}

func TestBridgeAttachmentClaimLeaseRenewalAndRangeSlicing(t *testing.T) {
	s, st, a, now := bridgeFixture()
	st.Device.SupportsAttachments = true
	thread := "thread-00000000001"
	payload := []byte("0123456789abcdef")
	file, err := s.PrepareBridgeAttachment(st, a, 7, "attachment-chunk01", thread, "clip.mp4", "video/mp4", payload, now)
	if err != nil {
		t.Fatal(err)
	}
	job, _, err := s.CreateRoutedBridgeJob(st, a, 7, "request-chunk-0001", thread, "see clip", now, []string{file.ID})
	if err != nil {
		t.Fatal(err)
	}
	claim, err := s.ClaimBridgeJob(st, a, "chunk-lease", now, true)
	if err != nil || claim == nil {
		t.Fatal("claim failed", err)
	}
	// 在租约有效期内下载分片时顺延 claimed 租约，避免跨境慢链路下载大文件时租约中途过期。
	mid := now.Add(consts.AIBridgeClaimDuration - 10*time.Second)
	got, err := s.BridgeAttachmentForJob(st, a, job.ID, file.ID, claim.Lease, mid)
	if err != nil || !st.Jobs[0].LeaseUntil.Equal(mid.Add(consts.AIBridgeClaimDuration)) {
		t.Fatalf("lease not extended: leaseUntil=%v err=%v", st.Jobs[0].LeaseUntil, err)
	}
	if _, err := s.BridgeAttachmentForJob(st, a, job.ID, file.ID, claim.Lease, now.Add(consts.AIBridgeClaimDuration+30*time.Second)); err != nil {
		t.Fatal("extended lease rejected active download", err)
	}
	// 整文件（offset/limit 均为 nil）与分片读取。
	full, err := s.SliceBridgeAttachment(got, payload, nil, nil)
	if err != nil || full.Partial || string(full.Data) != string(payload) || full.Total != int64(len(payload)) {
		t.Fatalf("full slice failed: %+v err=%v", full, err)
	}
	off0, off10, lim10, badNeg, badZero, badPast := int64(0), int64(10), int64(10), int64(-1), int64(0), int64(len(payload))
	first, err := s.SliceBridgeAttachment(got, payload, &off0, &lim10)
	if err != nil || !first.Partial || string(first.Data) != "0123456789" || first.Offset != 0 || first.Total != 16 {
		t.Fatalf("first chunk failed: %+v err=%v", first, err)
	}
	second, err := s.SliceBridgeAttachment(got, payload, &off10, &lim10)
	if err != nil || !second.Partial || string(second.Data) != "abcdef" || second.Offset != 10 || second.Total != 16 {
		t.Fatalf("second chunk failed: %+v err=%v", second, err)
	}
	for _, pair := range [][2]*int64{{&off0, nil}, {nil, &lim10}, {&badNeg, &lim10}, {&off0, &badZero}, {&badPast, &lim10}} {
		if _, err := s.SliceBridgeAttachment(got, payload, pair[0], pair[1]); err == nil {
			t.Fatalf("invalid range accepted: %+v", pair)
		}
	}
	emptyFile, err := s.PrepareBridgeAttachment(st, a, 7, "attachment-empty01", thread, "empty.bin", "application/octet-stream", []byte{}, now)
	if err != nil {
		t.Fatal(err)
	}
	emptySlice, err := s.SliceBridgeAttachment(emptyFile, []byte{}, &off0, &lim10)
	if err != nil || len(emptySlice.Data) != 0 || emptySlice.Total != 0 {
		t.Fatalf("empty file slice failed: %+v err=%v", emptySlice, err)
	}
}
