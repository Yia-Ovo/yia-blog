package service

import (
	"blog-server/common"
	"blog-server/common/consts"
	"blog-server/domain/do"
	"crypto/sha256"
	"encoding/hex"
	"mime"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

var bridgeAttachmentSHA = regexp.MustCompile(`^[a-f0-9]{64}$`)
var bridgeAttachmentMIME = regexp.MustCompile(`^[a-z0-9!#$&^_.+-]+/[a-z0-9!#$&^_.+-]+$`)

func validBridgeAttachmentName(name string) bool {
	if strings.TrimSpace(name) == "" || name == "." || name == ".." || !utf8.ValidString(name) || len(name) > consts.AIBridgeAttachmentNameMaxBytes || utf8.RuneCountInString(name) > consts.AIBridgeAttachmentNameMaxRunes || strings.ContainsAny(name, `/\<>:"|?*`) || strings.IndexFunc(name, unicode.IsControl) >= 0 || strings.HasSuffix(name, " ") || strings.HasSuffix(name, ".") {
		return false
	}
	base := strings.ToUpper(strings.SplitN(name, ".", 2)[0])
	for _, digit := range []string{"¹", "²", "³"} {
		if base == "COM"+digit || base == "LPT"+digit {
			return false
		}
	}
	if base == "CON" || base == "PRN" || base == "AUX" || base == "NUL" {
		return false
	}
	return !(len(base) == 4 && (strings.HasPrefix(base, "COM") || strings.HasPrefix(base, "LPT")) && base[3] >= '1' && base[3] <= '9')
}

func sameBridgeAttachment(a, b do.AIBridgeAttachment) bool {
	return a.ID == b.ID && a.AdminID == b.AdminID && a.ThreadID == b.ThreadID && a.Name == b.Name && a.MediaType == b.MediaType && a.Size == b.Size && a.SHA256 == b.SHA256
}

func validBridgeAttachment(a do.AIBridgeAttachment) bool {
	return aiIDPattern.MatchString(a.ID) && a.AdminID != 0 && aiImportedIDPattern.MatchString(a.ThreadID) && validBridgeAttachmentName(a.Name) && a.Size >= 0 && a.Size <= consts.AIBridgeAttachmentMaxBytes && bridgeAttachmentSHA.MatchString(a.SHA256) && len(a.MediaType) <= 128 && bridgeAttachmentMIME.MatchString(a.MediaType)
}

// SetBridgeAttachmentSupport 由每次已认证设备请求刷新，电脑离线时保留最后的能力声明。
func (s *AIDomainService) SetBridgeAttachmentSupport(st *do.AIBridgeState, a do.AIAccess, supports bool) error {
	if err := s.AuthorizeBridge(st, a); err != nil {
		return err
	}
	st.Device.SupportsAttachments = supports
	return nil
}

func (s *AIDomainService) BridgeAttachmentsEnabled(st *do.AIBridgeState, a do.AIAccess, version uint64) (bool, error) {
	if err := s.AuthorizeBridge(st, a); err != nil {
		return false, err
	}
	return st.Device.ID != "" && st.Device.TokenVersion == version && st.Device.SupportsAttachments, nil
}

// PruneBridgeAttachments 只清理本账号过期文件；真实待领取或执行中的任务仍保留附件。
func (s *AIDomainService) PruneBridgeAttachments(st *do.AIBridgeState, a do.AIAccess, now time.Time) ([]do.AIBridgeAttachment, error) {
	if err := s.AuthorizeBridge(st, a); err != nil {
		return nil, err
	}
	if len(st.Attachments) > consts.AIBridgeAttachmentMaxRecords {
		return nil, common.ServerErr
	}
	s.ExpireBridge(st, now)
	var kept, removed []do.AIBridgeAttachment
	for _, file := range st.Attachments {
		if !validBridgeAttachment(file) || file.AdminID != a.AdminID {
			return nil, common.ServerErr
		}
		active := false
		if file.JobID != "" {
			for _, job := range st.Jobs {
				if job.ID == file.JobID && (job.Status == consts.AIBridgeQueued || job.Status == consts.AIBridgeClaimed || job.Status == consts.AIBridgeRunning) {
					active = true
					break
				}
			}
		}
		if file.ExpiresAt.After(now) || active || len(removed) >= consts.AIBridgeAttachmentCleanupMaxRecords {
			kept = append(kept, file)
		} else {
			removed = append(removed, file)
		}
	}
	st.Attachments = kept
	return removed, nil
}

// PrepareBridgeAttachmentCleanup 保留已登记及真实活动任务的引用，给未登记残留文件留出上传宽限。
func (s *AIDomainService) PrepareBridgeAttachmentCleanup(st *do.AIBridgeState, a do.AIAccess, now time.Time) ([]do.AIBridgeAttachment, do.AIBridgeAttachmentCleanup, error) {
	removed, err := s.PruneBridgeAttachments(st, a, now)
	if err != nil {
		return nil, do.AIBridgeAttachmentCleanup{}, err
	}
	if len(st.Jobs) > consts.AIBridgeMaxJobs {
		return nil, do.AIBridgeAttachmentCleanup{}, common.ServerErr
	}
	seen := map[string]bool{}
	var ids []string
	for _, file := range st.Attachments {
		seen[file.ID] = true
		ids = append(ids, file.ID)
	}
	for _, job := range st.Jobs {
		if job.Status != consts.AIBridgeQueued && job.Status != consts.AIBridgeClaimed && job.Status != consts.AIBridgeRunning {
			continue
		}
		if len(job.Attachments) > consts.AIBridgeAttachmentMaxCount {
			return nil, do.AIBridgeAttachmentCleanup{}, common.ServerErr
		}
		for _, file := range job.Attachments {
			if !validBridgeAttachment(file) || file.AdminID != a.AdminID || file.ThreadID != job.ThreadID || file.JobID != job.ID {
				return nil, do.AIBridgeAttachmentCleanup{}, common.ServerErr
			}
			if !seen[file.ID] {
				seen[file.ID] = true
				ids = append(ids, file.ID)
			}
		}
	}
	if len(ids) > consts.AIBridgeAttachmentMaxRecords {
		return nil, do.AIBridgeAttachmentCleanup{}, common.ServerErr
	}
	return removed, do.AIBridgeAttachmentCleanup{RetainedIDs: ids, Before: now.Add(-consts.AIBridgeAttachmentUploadDuration), MaxDeletes: consts.AIBridgeAttachmentCleanupMaxRecords - len(removed)}, nil
}

// PrepareBridgeAttachment 绑定现行超管、配对电脑和原聊天；同一上传 ID 不能更换原文件。
func (s *AIDomainService) PrepareBridgeAttachment(st *do.AIBridgeState, a do.AIAccess, version uint64, id, threadID, name, mediaType string, data []byte, now time.Time) (do.AIBridgeAttachment, error) {
	if err := s.AuthorizeBridge(st, a); err != nil {
		return do.AIBridgeAttachment{}, err
	}
	if st.Device.ID == "" {
		return do.AIBridgeAttachment{}, common.ParamErr.WithMsg("请先配对电脑。")
	}
	if st.Device.TokenVersion != version {
		return do.AIBridgeAttachment{}, common.PermissionErr.WithMsg("密码已更新，请重新配对电脑。")
	}
	if !st.Device.SupportsAttachments {
		return do.AIBridgeAttachment{}, common.ParamErr.WithMsg("电脑同步程序需要更新后才能接收文件。")
	}
	if !aiIDPattern.MatchString(id) || !aiImportedIDPattern.MatchString(threadID) || !validBridgeAttachmentName(name) {
		return do.AIBridgeAttachment{}, common.ParamErr.WithMsg("附件标识或文件名无效。")
	}
	if st.Threads[threadID] != "yia-blog" && st.Threads[threadID] != "yia-project" {
		return do.AIBridgeAttachment{}, common.PermissionErr.WithMsg("这段历史尚未由已配对电脑同步。")
	}
	if len(data) > consts.AIBridgeAttachmentMaxBytes {
		return do.AIBridgeAttachment{}, common.ParamErr.WithMsg("每个文件最多 5 MB。")
	}
	if mediaType == "" {
		mediaType = "application/octet-stream"
	}
	mediaType, _, err := mime.ParseMediaType(mediaType)
	if err != nil || len(mediaType) > 128 || !bridgeAttachmentMIME.MatchString(mediaType) {
		return do.AIBridgeAttachment{}, common.ParamErr.WithMsg("文件类型无效。")
	}
	hash := sha256.Sum256(data)
	file := do.AIBridgeAttachment{ID: id, Name: name, MediaType: mediaType, SHA256: hex.EncodeToString(hash[:]), AdminID: a.AdminID, ThreadID: threadID, Size: int64(len(data)), CreatedAt: now, ExpiresAt: now.Add(consts.AIBridgeAttachmentUploadDuration)}
	for _, old := range st.Attachments {
		if old.ID != id {
			continue
		}
		if !sameBridgeAttachment(old, file) {
			return do.AIBridgeAttachment{}, common.ParamErr.WithMsg("同一附件标识不能更换文件内容。")
		}
		if !old.ExpiresAt.After(now) {
			return do.AIBridgeAttachment{}, common.ParamErr.WithMsg("附件已过期，请重新选择文件。")
		}
		return old, nil
	}
	for _, job := range st.Jobs {
		for _, old := range job.Attachments {
			if old.ID == id {
				return do.AIBridgeAttachment{}, common.ParamErr.WithMsg("附件已使用或过期，请重新选择文件。")
			}
		}
	}
	var size int64
	for _, old := range st.Attachments {
		if !validBridgeAttachment(old) || old.AdminID != a.AdminID {
			return do.AIBridgeAttachment{}, common.ServerErr
		}
		size += old.Size
	}
	if len(st.Attachments) >= consts.AIBridgeAttachmentMaxRecords || size+file.Size > consts.AIBridgeAttachmentQuotaBytes {
		return do.AIBridgeAttachment{}, common.ParamErr.WithMsg("电脑附件空间已满，请稍后清理或等待过期文件回收。")
	}
	st.Attachments = append(st.Attachments, file)
	return file, nil
}

func (s *AIDomainService) bridgeAttachmentsForSend(st *do.AIBridgeState, a do.AIAccess, threadID, jobID string, ids []string, now time.Time) ([]do.AIBridgeAttachment, error) {
	if len(ids) > consts.AIBridgeAttachmentMaxCount {
		return nil, common.ParamErr.WithMsg("每次最多添加 3 个附件。")
	}
	var files []do.AIBridgeAttachment
	seen := map[string]bool{}
	for _, id := range ids {
		if !aiIDPattern.MatchString(id) || seen[id] {
			return nil, common.ParamErr
		}
		seen[id] = true
		found := false
		for _, file := range st.Attachments {
			if file.ID != id {
				continue
			}
			if !validBridgeAttachment(file) || file.AdminID != a.AdminID || file.ThreadID != threadID || (file.JobID != "" && file.JobID != jobID) {
				return nil, common.PermissionErr
			}
			if !file.ExpiresAt.After(now) {
				return nil, common.ParamErr.WithMsg("附件已过期，请重新选择文件。")
			}
			files = append(files, file)
			found = true
			break
		}
		if !found {
			return nil, common.ParamErr.WithMsg("附件不存在或尚未上传完成。")
		}
	}
	return files, nil
}

func bridgeAttachmentQuestion(files []do.AIBridgeAttachment) string {
	names := make([]string, 0, len(files))
	for _, file := range files {
		names = append(names, file.Name)
	}
	return "请查看我上传的附件：" + strings.Join(names, "、") + "。"
}

func sameBridgeAttachmentIDs(files []do.AIBridgeAttachment, ids []string) bool {
	if len(files) != len(ids) {
		return false
	}
	for i, file := range files {
		if file.ID != ids[i] {
			return false
		}
	}
	return true
}

// BridgeAttachmentForJob 在当前设备认证后，再核对原聊天、任务绑定和有效领取租约；
// 仍在 claimed 下载阶段且未超过排队上限时顺延领取租约，避免跨境慢链路下载大文件时租约中途过期。
func (s *AIDomainService) BridgeAttachmentForJob(st *do.AIBridgeState, a do.AIAccess, jobID, fileID, lease string, now time.Time) (do.AIBridgeAttachment, error) {
	if err := s.AuthorizeBridge(st, a); err != nil {
		return do.AIBridgeAttachment{}, err
	}
	if !aiIDPattern.MatchString(jobID) || !aiIDPattern.MatchString(fileID) {
		return do.AIBridgeAttachment{}, common.ParamErr
	}
	for i := range st.Jobs {
		job := &st.Jobs[i]
		if job.ID != jobID {
			continue
		}
		if job.Executor == consts.AIBridgeExecutorAPI || (job.Status != consts.AIBridgeClaimed && job.Status != consts.AIBridgeRunning) || !bridgeEqual(job.Lease, lease) || !job.LeaseUntil.After(now) {
			return do.AIBridgeAttachment{}, common.PermissionErr
		}
		if st.Threads[job.ThreadID] != "yia-blog" && st.Threads[job.ThreadID] != "yia-project" {
			return do.AIBridgeAttachment{}, common.PermissionErr
		}
		for _, file := range job.Attachments {
			if file.ID != fileID {
				continue
			}
			if !validBridgeAttachment(file) || file.AdminID != a.AdminID || file.ThreadID != job.ThreadID || file.JobID != job.ID {
				return do.AIBridgeAttachment{}, common.PermissionErr
			}
			for _, stored := range st.Attachments {
				if sameBridgeAttachment(file, stored) && stored.JobID == job.ID && stored.ExpiresAt.After(now) {
					if job.Status == consts.AIBridgeClaimed {
						nextLease := now.Add(consts.AIBridgeClaimDuration)
						if !job.CreatedAt.IsZero() {
							maxLease := job.CreatedAt.Add(consts.AIBridgeQueueDuration)
							if nextLease.After(maxLease) {
								nextLease = maxLease
							}
						}
						if nextLease.After(job.LeaseUntil) {
							job.LeaseUntil = nextLease
						}
					}
					return stored, nil
				}
			}
			return do.AIBridgeAttachment{}, common.ParamErr.WithMsg("附件已过期，请重新上传。")
		}
		return do.AIBridgeAttachment{}, common.PermissionErr
	}
	return do.AIBridgeAttachment{}, common.PermissionErr
}

// SliceBridgeAttachment 校验原始字节摘要并按需切分下载范围；offset/limit 均未传时返回整文件。
func (s *AIDomainService) SliceBridgeAttachment(file do.AIBridgeAttachment, data []byte, offset, limit *int64) (do.AIBridgeAttachmentSlice, error) {
	if !validBridgeAttachment(file) || file.Size != int64(len(data)) || len(data) > consts.AIBridgeAttachmentMaxBytes {
		return do.AIBridgeAttachmentSlice{}, common.ParamErr.WithMsg("附件不存在或已过期，请重新上传。")
	}
	hash := sha256.Sum256(data)
	if hex.EncodeToString(hash[:]) != file.SHA256 {
		return do.AIBridgeAttachmentSlice{}, common.ParamErr.WithMsg("附件不存在或已过期，请重新上传。")
	}
	if offset == nil && limit == nil {
		return do.AIBridgeAttachmentSlice{Data: data, Offset: 0, Total: file.Size}, nil
	}
	if offset == nil || limit == nil {
		return do.AIBridgeAttachmentSlice{}, common.ParamErr
	}
	start, size := *offset, *limit
	if start < 0 || size <= 0 || size > consts.AIBridgeAttachmentMaxBytes {
		return do.AIBridgeAttachmentSlice{}, common.ParamErr
	}
	if file.Size == 0 {
		if start != 0 {
			return do.AIBridgeAttachmentSlice{}, common.ParamErr
		}
		return do.AIBridgeAttachmentSlice{Data: []byte{}, Offset: 0, Total: 0, Partial: true}, nil
	}
	if start >= file.Size {
		return do.AIBridgeAttachmentSlice{}, common.ParamErr
	}
	end := start + size
	if end > file.Size {
		end = file.Size
	}
	return do.AIBridgeAttachmentSlice{Data: data[start:end], Offset: start, Total: file.Size, Partial: true}, nil
}
