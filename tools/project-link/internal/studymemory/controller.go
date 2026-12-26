package studymemory

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"
	"yia-link/internal/localmemory"
	"yia-link/internal/protocol"
	"yia-link/internal/state"
)

type Client interface {
	Study(context.Context, string, string) (*protocol.StudySnapshot, error)
	SaveStudy(context.Context, protocol.SaveStudyReq) (*protocol.StudySnapshot, error)
	SaveStudyTurn(context.Context, protocol.SaveStudyTurnReq) (*protocol.StudySnapshot, error)
}

// Controller 维护同主题的云端权威记忆；本机只保留按凭据隔离的缓存和补偿。
type Controller struct {
	Client                Client
	CredentialFingerprint string
}

func New(api Client, credential string) *Controller {
	digest := sha256.Sum256([]byte(credential))
	return &Controller{Client: api, CredentialFingerprint: hex.EncodeToString(digest[:])}
}

func (c *Controller) key(binding state.Binding) string {
	return binding.ProjectID + ":" + protocol.DefaultStudyTopic
}

func (c *Controller) validate(binding state.Binding, snapshot *protocol.StudySnapshot) error {
	if snapshot == nil || snapshot.OriginLinkID != binding.LinkID || snapshot.ProjectID != binding.ProjectID || snapshot.StudyID != c.key(binding) {
		return errors.New("study response identity does not match binding")
	}
	if !utf8.ValidString(snapshot.Summary) || !utf8.ValidString(snapshot.Progress) || !utf8.ValidString(snapshot.PendingQuestion) || len([]rune(snapshot.Summary)) > 4000 || len([]rune(snapshot.Progress)) > 2000 || len([]rune(snapshot.PendingQuestion)) > 12000 || len(snapshot.RecentTurns) > 7 {
		return errors.New("study response exceeds memory limits")
	}
	for _, turn := range snapshot.RecentTurns {
		if !protocol.IsValidProjectLinkID(turn.RequestID) || !utf8.ValidString(turn.Question) || !utf8.ValidString(turn.Answer) || len([]rune(turn.Question)) > 4000 || len([]rune(turn.Answer)) > 12000 {
			return errors.New("study response contains an invalid recent turn")
		}
	}
	return nil
}

func (c *Controller) Refresh(ctx context.Context, binding state.Binding) (*protocol.StudySnapshot, error) {
	if c.Client == nil {
		return nil, errors.New("study cloud client is missing")
	}
	syncErr := c.flush(ctx, binding)
	snapshot, err := c.Client.Study(ctx, binding.LinkID, protocol.DefaultStudyTopic)
	if err != nil {
		return nil, err
	}
	if err := c.validate(binding, snapshot); err != nil {
		return nil, err
	}
	if snapshot.Revision > 0 {
		if err := c.cache(binding, snapshot); err != nil {
			return nil, err
		}
	}
	// 保留补传错误供本轮准备门禁，同时允许读取手机的最新状态。
	return snapshot, syncErr
}

// SaveCommand 仅识别当前整条用户口令；首次种子读取固定公考目录。
func (c *Controller) SaveCommand(ctx context.Context, binding state.Binding, input protocol.InputView) (string, bool, error) {
	if strings.TrimSpace(input.Content) != "长期记忆化" || len(input.AttachmentIDs) != 0 {
		return "", false, nil
	}
	if !protocol.IsValidProjectLinkID(input.RequestID) {
		return "", true, errors.New("invalid study checkpoint request ID")
	}
	pending, err := c.checkpoint(binding, input)
	if err == nil {
		return c.sendCheckpoint(ctx, binding, *pending)
	}
	if !errors.Is(err, os.ErrNotExist) {
		return "", true, err
	}
	snapshot, err := c.Refresh(ctx, binding)
	if err != nil {
		return "", true, err
	}
	request := protocol.SaveStudyReq{OriginLinkID: binding.LinkID, StudyID: protocol.DefaultStudyTopic, RequestID: input.RequestID, ExpectedRevision: snapshot.Revision}
	if snapshot.Revision == 0 {
		ref, err := localmemory.ReadExamReference(binding)
		if err != nil || !ref.Present {
			return "", true, errors.New("本机没有与当前训练绑定匹配的已核验公考记忆；未写入云端")
		}
		request.Summary = ref.Memory
		request.Archive, request.PendingQuestion, err = seedArchive(binding, ref.SourceNativeSessionID)
		if err != nil {
			return "", true, err
		}
		request.Progress = "接续进度以已核验摘要和待答题为准；原批改保留为历史。"
	} else {
		// PC返场不得用旧本机文件覆盖手机较新的进度。
		request.Summary, request.Progress, request.PendingQuestion = snapshot.Summary, snapshot.Progress, snapshot.PendingQuestion
		current, err := json.Marshal(snapshot)
		if err != nil {
			return "", true, err
		}
		request.Archive = string(current)
		ref, readErr := localmemory.ReadExamReference(binding)
		if readErr != nil {
			return "", true, readErr
		}
		if ref.Present {
			archive, _, err := seedArchive(binding, ref.SourceNativeSessionID)
			if err != nil {
				return "", true, err
			}
			// 手机先建记忆时仍保全PC原档；当前摘要和进度保持云端值。
			request.Archive = archive
		}
	}
	if err := c.retainCheckpoint(binding, request); err != nil {
		return "", true, err
	}
	return c.sendCheckpoint(ctx, binding, request)
}

func (c *Controller) sendCheckpoint(ctx context.Context, binding state.Binding, request protocol.SaveStudyReq) (string, bool, error) {
	if c.Client == nil {
		return "", true, errors.New("study cloud client is missing")
	}
	saved, err := c.Client.SaveStudy(ctx, request)
	if err != nil {
		return "", true, &CheckpointPendingError{err}
	}
	if err := c.validate(binding, saved); err != nil {
		return "", true, &CheckpointPendingError{err}
	}
	if err := c.confirmCheckpoint(binding, request.RequestID); err != nil {
		return "", true, &PersistedError{Err: err, RequestID: request.RequestID}
	}
	if err := c.cache(binding, saved); err != nil {
		return "", true, &PersistedError{Err: err, RequestID: request.RequestID}
	}
	return fmt.Sprintf("长期记忆已保存到云端，版本 %d。手机和电脑将读取同一份训练状态，切模型保留进度。", saved.Revision), true, nil
}

func seedArchive(binding state.Binding, sourceID string) (string, string, error) {
	for _, r := range sourceID {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_') {
			return "", "", errors.New("invalid study archive source ID")
		}
	}
	root, err := workspaceRoot(binding.LocalRoot)
	if err != nil {
		return "", "", err
	}
	defer root.Close()
	base := ".private/06-求职简历/广西公安AI职位备考"
	pendingPath := filepath.Join(base, "当前待答题.md")
	pending, err := readBounded(root, pendingPath, 64<<10)
	if errors.Is(err, os.ErrNotExist) {
		pending, err = readBounded(root, filepath.Join(base, "当前待答题-165-167.md"), 64<<10)
	}
	if err != nil {
		return "", "", err
	}
	paths := []string{filepath.Join(base, "训练历史", "yia-chat-"+sourceID+".jsonl"), filepath.Join(base, "训练历史", "学习记录-41-164.json")}
	files := map[string]string{"pending_question": string(pending)}
	for _, path := range paths {
		raw, err := readBounded(root, path, 2<<20)
		if err != nil {
			return "", "", fmt.Errorf("训练归档未通过固定路径核验: %w", err)
		}
		files[filepath.Base(path)] = string(raw)
	}
	raw, err := json.Marshal(struct {
		Version int               `json:"version"`
		Files   map[string]string `json:"files"`
	}{1, files})
	if err != nil {
		return "", "", err
	}
	if len(raw) > 4<<20 {
		return "", "", errors.New("study seed archive exceeds 4 MiB")
	}
	return string(raw), string(pending), nil
}
