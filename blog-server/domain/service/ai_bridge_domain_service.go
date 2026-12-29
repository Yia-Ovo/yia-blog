package service

import (
	"blog-server/common"
	"blog-server/common/consts"
	"blog-server/domain/do"
	"context"
	"crypto/subtle"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

// BridgeAccess 将设备权限绑定到现行超管和密码版本；退出网页不会使后台设备变成公共账号。
func (s *AIDomainService) BridgeAccess(ctx context.Context, id uint64) (do.AIAccess, uint64, error) {
	a, err := s.Access(ctx, id)
	if err != nil {
		return a, 0, err
	}
	if err = s.PrivateWorkspace(a); err != nil {
		return a, 0, err
	}
	admin, err := s.admins.GetAdminProfile(ctx, id)
	if err != nil {
		return a, 0, err
	}
	if admin == nil || admin.ID != id || !admin.IsOwner || admin.Status != consts.AdminStatusEnabled {
		return a, 0, common.PermissionErr
	}
	return a, admin.TokenVersion, nil
}

func (s *AIDomainService) AuthorizeBridge(st *do.AIBridgeState, a do.AIAccess) error {
	if st.AdminID != a.AdminID {
		return common.PermissionErr
	}
	return s.PrivateWorkspace(a)
}

func bridgeEqual(a, b string) bool {
	return a != "" && b != "" && subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

func (s *AIDomainService) PairBridge(st *do.AIBridgeState, a do.AIAccess, hash string, version uint64, now time.Time) error {
	if err := s.AuthorizeBridge(st, a); err != nil {
		return err
	}
	st.PairHash, st.PairUntil = hash, now.Add(consts.AIBridgePairDuration)
	st.PairVersion = version
	return nil
}

func (s *AIDomainService) RegisterBridge(st *do.AIBridgeState, a do.AIAccess, pairHash, id, name, tokenHash string, version uint64, now time.Time) error {
	if err := s.AuthorizeBridge(st, a); err != nil {
		return err
	}
	if !st.PairUntil.After(now) || st.PairVersion != version || !bridgeEqual(st.PairHash, pairHash) {
		return common.PermissionErr.WithMsg("配对码无效或已过期。")
	}
	name = strings.TrimSpace(name)
	if !aiIDPattern.MatchString(id) || name == "" || !utf8.ValidString(name) || utf8.RuneCountInString(name) > 80 || len(tokenHash) != 64 {
		return common.ParamErr
	}
	// 第一版每个所有者只配对一台电脑，换电脑使旧凭据立即失效。
	s.RevokeBridge(st, a, now)
	st.Device = do.AIBridgeDevice{ID: id, Name: name, TokenHash: tokenHash, TokenVersion: version, CreatedAt: now, LastSeen: now}
	return nil
}

func (s *AIDomainService) AuthenticateBridge(st *do.AIBridgeState, a do.AIAccess, deviceID, hash string, version uint64) error {
	if err := s.AuthorizeBridge(st, a); err != nil {
		return err
	}
	if st.Device.ID != deviceID || st.Device.TokenVersion != version || !bridgeEqual(st.Device.TokenHash, hash) {
		return common.PermissionErr
	}
	return nil
}

func (s *AIDomainService) RevokeBridge(st *do.AIBridgeState, a do.AIAccess, now time.Time) error {
	if err := s.AuthorizeBridge(st, a); err != nil {
		return err
	}
	st.Device = do.AIBridgeDevice{}
	st.PairHash = ""
	st.PairVersion = 0
	st.PairUntil = time.Time{}
	st.Threads = map[string]string{}
	for i := range st.Jobs {
		j := &st.Jobs[i]
		if j.Status == consts.AIBridgeQueued || j.Status == consts.AIBridgeClaimed || j.Status == consts.AIBridgeRunning {
			j.Status = consts.AIBridgeUncertain
			j.Message = "电脑配对已解除，请在本地核对任务。"
			j.Lease = ""
			j.UpdatedAt = now
		}
	}
	return nil
}

func (s *AIDomainService) ExpireBridge(st *do.AIBridgeState, now time.Time) {
	for i := range st.Jobs {
		j := &st.Jobs[i]
		if j.Executor == consts.AIBridgeExecutorAPI {
			if j.Status == consts.AIBridgeRunning && !j.LeaseUntil.After(now) {
				j.Status = consts.AIBridgeFailed
				j.Message = "服务器回答中断，请重新发送新问题；不会自动重复调用。"
				j.UpdatedAt = now
			}
			continue
		}
		if j.Status == consts.AIBridgeQueued && now.Sub(j.CreatedAt) > consts.AIBridgeQueueDuration {
			j.Status = consts.AIBridgeFailed
			j.Message = "排队超过一天，请重新确认需求。"
			j.UpdatedAt = now
		}
		if j.Status == consts.AIBridgeClaimed && !j.LeaseUntil.After(now) {
			j.Status = consts.AIBridgeQueued
			j.Lease = ""
			j.UpdatedAt = now
		}
		if j.Status == consts.AIBridgeRunning && !j.LeaseUntil.After(now) {
			j.Status = consts.AIBridgeUncertain
			j.Message = "电脑执行状态待核对，不会自动重复执行。"
			j.Lease = ""
			j.UpdatedAt = now
		}
	}
}

func (s *AIDomainService) CreateBridgeJob(st *do.AIBridgeState, a do.AIAccess, version uint64, id, threadID, content string, now time.Time, attachmentIDs ...[]string) (*do.AIBridgeJob, error) {
	if err := s.AuthorizeBridge(st, a); err != nil {
		return nil, err
	}
	content = strings.TrimSpace(content)
	if st.Device.ID == "" {
		return nil, common.ParamErr.WithMsg("请先配对电脑。")
	}
	if st.Device.TokenVersion != version {
		return nil, common.PermissionErr.WithMsg("密码已更新，请重新配对电脑。")
	}
	var fileIDs []string
	if len(attachmentIDs) > 0 {
		fileIDs = attachmentIDs[0]
	}
	if len(fileIDs) > consts.AIBridgeAttachmentMaxCount || !aiIDPattern.MatchString(id) || !aiImportedIDPattern.MatchString(threadID) || (content == "" && len(fileIDs) == 0) || !utf8.ValidString(content) || utf8.RuneCountInString(content) > 4000 {
		return nil, common.ParamErr
	}
	if st.Threads[threadID] != "yia-blog" && st.Threads[threadID] != "yia-project" {
		return nil, common.PermissionErr.WithMsg("这段历史尚未由已配对电脑同步。")
	}
	for i := range st.Jobs {
		j := &st.Jobs[i]
		if j.ID == id {
			if content == "" && len(j.Attachments) > 0 {
				content = bridgeAttachmentQuestion(j.Attachments)
			}
			if j.ThreadID != threadID || j.Content != content || !sameBridgeAttachmentIDs(j.Attachments, fileIDs) {
				return nil, common.ParamErr
			}
			return j, nil
		}
	}
	files, err := s.bridgeAttachmentsForSend(st, a, threadID, id, fileIDs, now)
	if err != nil {
		return nil, err
	}
	if content == "" {
		content = bridgeAttachmentQuestion(files)
	}
	s.ExpireBridge(st, now)
	pending := 0
	for _, j := range st.Jobs {
		if j.Status == consts.AIBridgeQueued || j.Status == consts.AIBridgeClaimed || j.Status == consts.AIBridgeRunning {
			pending++
		}
	}
	if pending >= consts.AIBridgeMaxPending {
		return nil, common.ParamErr.WithMsg("待处理消息已满，请等待电脑处理。")
	}
	day := now.In(time.FixedZone("Asia/Shanghai", 8*3600)).Format("2006-01-02")
	if st.Day != day {
		st.Day = day
		st.Requests = 0
	}
	if st.Requests >= consts.AIBridgeDailyLimit {
		return nil, common.Errno{Code: 429, Msg: "今日电脑接续次数已达上限。"}
	}
	if len(st.Jobs) >= consts.AIBridgeMaxJobs {
		removed := false
		for i, j := range st.Jobs {
			if j.Executor != consts.AIBridgeExecutorAPI && j.Status != consts.AIBridgeQueued && j.Status != consts.AIBridgeClaimed && j.Status != consts.AIBridgeRunning {
				st.Jobs = append(st.Jobs[:i], st.Jobs[i+1:]...)
				removed = true
				break
			}
		}
		if !removed {
			return nil, common.ParamErr.WithMsg("接续记录已达上限，请先整理已保存的离线答复。")
		}
	}
	st.Requests++
	for i := range files {
		files[i].JobID = id
		files[i].ExpiresAt = now.Add(consts.AIBridgeAttachmentRetention)
		for n := range st.Attachments {
			if st.Attachments[n].ID == files[i].ID {
				st.Attachments[n] = files[i]
				break
			}
		}
	}
	st.Jobs = append(st.Jobs, do.AIBridgeJob{ID: id, ThreadID: threadID, Content: content, Attachments: files, Executor: consts.AIBridgeExecutorDesktop, Status: consts.AIBridgeQueued, CreatedAt: now, UpdatedAt: now})
	return &st.Jobs[len(st.Jobs)-1], nil
}

// CreateRoutedBridgeJob 在保存队列的同一临界区选择执行端；重试始终返回原执行端。
func (s *AIDomainService) CreateRoutedBridgeJob(st *do.AIBridgeState, a do.AIAccess, version uint64, id, threadID, content string, now time.Time, attachmentIDs ...[]string) (*do.AIBridgeJob, bool, error) {
	exists := false
	for _, j := range st.Jobs {
		if j.ID == id {
			exists = true
			break
		}
	}
	j, err := s.CreateBridgeJob(st, a, version, id, threadID, content, now, attachmentIDs...)
	if err != nil || exists {
		return j, false, err
	}
	if len(j.Attachments) == 0 && !st.Device.LastSeen.Add(consts.AIBridgeOnlineDuration).After(now) {
		j.Executor = consts.AIBridgeExecutorAPI
	}
	return j, true, nil
}

// StartBridgeAPI 固定服务器启动意图，电脑无法领取或上报这个请求。
func (s *AIDomainService) StartBridgeAPI(st *do.AIBridgeState, a do.AIAccess, id string, now time.Time) error {
	if err := s.AuthorizeBridge(st, a); err != nil {
		return err
	}
	for i := range st.Jobs {
		j := &st.Jobs[i]
		if j.ID == id && j.Executor == consts.AIBridgeExecutorAPI && j.Status == consts.AIBridgeQueued {
			for k, previous := range st.Jobs {
				if previous.ID == id || previous.ThreadID != j.ThreadID {
					continue
				}
				if previous.Status == consts.AIBridgeRunning || previous.Status == consts.AIBridgeClaimed || (previous.Status == consts.AIBridgeQueued && k < i) || (previous.Status == consts.AIBridgeUncertain && previous.ReviewedAt == nil) {
					return common.Errno{Code: 429, Msg: "这段聊天的前一条任务尚未完成或待核对，请稍后继续。"}
				}
			}
			j.Status = consts.AIBridgeRunning
			j.LeaseUntil = now.Add(consts.AILeaseDuration)
			j.Message = "电脑离线，由服务器回答。"
			j.UpdatedAt = now
			return nil
		}
	}
	return common.ParamErr
}

// BridgeAPIStartUnknown 不因回执丢失重新生成已保存的请求。
func (s *AIDomainService) BridgeAPIStartUnknown(st *do.AIBridgeState, a do.AIAccess, id string, now time.Time) error {
	if err := s.AuthorizeBridge(st, a); err != nil {
		return err
	}
	for i := range st.Jobs {
		j := &st.Jobs[i]
		if j.ID == id && j.Executor == consts.AIBridgeExecutorAPI && j.Status == consts.AIBridgeRunning {
			j.Status = consts.AIBridgeUncertain
			j.Message = "服务器请求已保存但启动状态待核对，不会自动重复调用。"
			j.UpdatedAt = now
			return nil
		}
	}
	return common.ParamErr
}

// ReconcileBridgeAPI 只从已持久化的同一 AI 请求复制结果，不重新执行模型。
func (s *AIDomainService) ReconcileBridgeAPI(st *do.AIBridgeState, a do.AIAccess, id string, c *do.AIConversation, now time.Time) error {
	if err := s.AuthorizeBridge(st, a); err != nil {
		return err
	}
	if c == nil || c.ContextMode != consts.AIContextProject {
		return common.ParamErr
	}
	for i := range st.Jobs {
		j := &st.Jobs[i]
		if j.ID != id || j.Executor != consts.AIBridgeExecutorAPI {
			continue
		}
		if j.Status == consts.AIBridgeCancelled {
			return nil
		}
		if c.OriginImportID != j.ThreadID {
			return common.PermissionErr
		}
		foundUser := false
		for _, m := range c.Messages {
			if m.RequestID == id && m.Role == consts.AIRoleUser {
				if m.Content != j.Content {
					return common.ParamErr
				}
				foundUser = true
			}
		}
		if !foundUser {
			// 网页会话可能已被显式清理；缺少对应结果不影响其他回执，也不重发请求。
			return nil
		}
		for _, m := range c.Messages {
			if m.RequestID != id || m.Role != consts.AIRoleAssistant || m.Status == consts.AIStatusPending {
				continue
			}
			if j.Status == consts.AIBridgeCompleted || (j.Status == consts.AIBridgeFailed && m.Status == consts.AIStatusFailed) {
				return nil
			}
			if m.Status == consts.AIStatusCompleted {
				if strings.TrimSpace(m.Content) == "" || !utf8.ValidString(m.Content) || utf8.RuneCountInString(m.Content) > consts.AIAnswerMaxRunes {
					return common.ParamErr
				}
				j.Status, j.Answer = consts.AIBridgeCompleted, m.Content
				j.Message = "服务器已回答；电脑恢复后会保存离线问答并在后续问题中带入。"
			} else {
				j.Status = consts.AIBridgeFailed
				j.Message = "服务器回答未完成。本次尝试已计入额度，请重新发送新问题。"
			}
			j.UpdatedAt = now
			return nil
		}
		return nil
	}
	return common.ParamErr
}

// BridgeAPIHistory 仅导出当前所有者的已完成服务器问答，不交给电脑重新执行。
func (s *AIDomainService) BridgeAPIHistory(st *do.AIBridgeState, a do.AIAccess, threadID string) ([]do.AIBridgeJob, error) {
	if err := s.AuthorizeBridge(st, a); err != nil {
		return nil, err
	}
	if threadID != "" && (!aiImportedIDPattern.MatchString(threadID) || (st.Threads[threadID] != "yia-blog" && st.Threads[threadID] != "yia-project")) {
		return nil, common.PermissionErr
	}
	jobs := []do.AIBridgeJob{}
	for _, j := range st.Jobs {
		if j.Executor == consts.AIBridgeExecutorAPI && j.Status == consts.AIBridgeCompleted && j.Answer != "" && (threadID == "" || j.ThreadID == threadID) {
			jobs = append(jobs, j)
		}
	}
	return jobs, nil
}

// BridgeAPIContext 将最新电脑快照和已完成离线答复按发生时间合并，失败请求不充当回答。
func (s *AIDomainService) BridgeAPIContext(st *do.AIBridgeState, a do.AIAccess, imported *do.AIImportedThread, job do.AIBridgeJob) (do.AIConversation, error) {
	if err := s.ActiveImportedThread(imported, a, true); err != nil {
		return do.AIConversation{}, err
	}
	if job.Executor != consts.AIBridgeExecutorAPI || imported.ID != job.ThreadID {
		return do.AIConversation{}, common.ParamErr
	}
	jobs, err := s.BridgeAPIHistory(st, a, job.ThreadID)
	if err != nil {
		return do.AIConversation{}, err
	}
	messages := append([]do.AIMessage(nil), imported.Messages...)
	for _, previous := range jobs {
		messages = append(messages,
			do.AIMessage{ID: previous.ID + "-u", Role: consts.AIRoleUser, Content: previous.Content, Status: consts.AIStatusCompleted, CreateAt: previous.CreatedAt},
			do.AIMessage{ID: previous.ID + "-a", Role: consts.AIRoleAssistant, Content: previous.Answer, Status: consts.AIStatusCompleted, CreateAt: previous.UpdatedAt})
	}
	sort.SliceStable(messages, func(i, j int) bool { return messages[i].CreateAt.Before(messages[j].CreateAt) })
	messages = append(messages, do.AIMessage{ID: job.ID + "-u", RequestID: job.ID, Role: consts.AIRoleUser, Content: job.Content, Status: consts.AIStatusCompleted, CreateAt: job.CreatedAt})
	return do.AIConversation{ContextMode: consts.AIContextProject, OriginImportID: imported.ID, Messages: messages}, nil
}

func (s *AIDomainService) ClaimBridgeJob(st *do.AIBridgeState, a do.AIAccess, lease string, now time.Time, supportsAttachments ...bool) (*do.AIBridgeJob, error) {
	if err := s.AuthorizeBridge(st, a); err != nil {
		return nil, err
	}
	supports := len(supportsAttachments) > 0 && supportsAttachments[0]
	st.Device.SupportsAttachments = supports
	s.ExpireBridge(st, now)
	for i := range st.Jobs {
		j := &st.Jobs[i]
		if j.Executor == consts.AIBridgeExecutorAPI {
			continue
		}
		if j.Status == consts.AIBridgeRunning || j.Status == consts.AIBridgeClaimed {
			if len(j.Attachments) > 0 && !supports {
				return nil, nil
			}
			return j, nil
		}
	}
	// 已开始的电脑请求先恢复；只有新请求等离线回答保存后再带入上下文。
	for _, j := range st.Jobs {
		if j.Executor == consts.AIBridgeExecutorAPI && j.Status == consts.AIBridgeRunning {
			return nil, nil
		}
	}
	for i := range st.Jobs {
		j := &st.Jobs[i]
		if j.Executor != consts.AIBridgeExecutorAPI && j.Status == consts.AIBridgeQueued {
			if len(j.Attachments) > 0 && !supports {
				return nil, nil
			}
			j.Status = consts.AIBridgeClaimed
			j.Lease = lease
			j.LeaseUntil = now.Add(consts.AIBridgeClaimDuration)
			j.UpdatedAt = now
			return j, nil
		}
	}
	return nil, nil
}

// ReportBridgeJob running 是不可自动重放的边界，claim 响应丢失仍可重复领取。
func (s *AIDomainService) ReportBridgeJob(st *do.AIBridgeState, a do.AIAccess, id, lease, phase, turnID, message string, now time.Time) error {
	if err := s.AuthorizeBridge(st, a); err != nil {
		return err
	}
	if utf8.RuneCountInString(message) > 1000 || !utf8.ValidString(message) || len(turnID) > 128 {
		return common.ParamErr
	}
	for i := range st.Jobs {
		j := &st.Jobs[i]
		if j.ID != id {
			continue
		}
		if j.Executor == consts.AIBridgeExecutorAPI {
			return common.PermissionErr
		}
		if !bridgeEqual(j.Lease, lease) || !j.LeaseUntil.After(now) {
			return common.PermissionErr
		}
		if phase == consts.AIBridgeRunning {
			if j.Status != consts.AIBridgeClaimed && j.Status != consts.AIBridgeRunning {
				return common.ParamErr
			}
			if j.Status == consts.AIBridgeClaimed {
				j.LeaseUntil = now.Add(consts.AIBridgeRunDuration)
			}
		} else if phase == consts.AIBridgeQueued {
			if j.Status != consts.AIBridgeClaimed {
				return common.PermissionErr
			}
			j.Lease = ""
		} else if phase == consts.AIBridgeCompleted || phase == consts.AIBridgeFailed || phase == consts.AIBridgeUncertain {
			if j.Status != consts.AIBridgeClaimed && j.Status != consts.AIBridgeRunning {
				return common.ParamErr
			}
		} else {
			return common.ParamErr
		}
		if j.TurnID != "" && turnID != "" && j.TurnID != turnID {
			return common.ParamErr
		}
		if turnID != "" {
			j.TurnID = turnID
		}
		j.Status = phase
		j.Message = message
		j.UpdatedAt = now
		return nil
	}
	return common.ParamErr
}
