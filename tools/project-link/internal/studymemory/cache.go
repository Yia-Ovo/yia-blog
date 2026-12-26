package studymemory

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"yia-link/internal/protocol"
	"yia-link/internal/state"
)

const cacheBase = ".private/08-云端续聊同步/study-memory"

var cacheMu sync.Mutex

type cacheEnvelope struct {
	Version               int                    `json:"version"`
	CredentialFingerprint string                 `json:"credential_fingerprint"`
	Snapshot              protocol.StudySnapshot `json:"snapshot"`
}

func (c *Controller) directory(binding state.Binding) string {
	hash := sha256.Sum256([]byte(c.CredentialFingerprint + ":" + c.key(binding) + ":" + binding.LinkID))
	return filepath.Join(cacheBase, hex.EncodeToString(hash[:]))
}

func (c *Controller) cache(binding state.Binding, snapshot *protocol.StudySnapshot) error {
	cacheMu.Lock()
	defer cacheMu.Unlock()
	root, err := workspaceRoot(binding.LocalRoot)
	if err != nil {
		return err
	}
	defer root.Close()
	path := filepath.Join(c.directory(binding), "current.json")
	if old, err := readBounded(root, path, 2<<20); err == nil {
		var saved cacheEnvelope
		if json.Unmarshal(old, &saved) != nil || saved.CredentialFingerprint != c.CredentialFingerprint {
			return errors.New("invalid current study cache")
		}
		if saved.Snapshot.Revision > snapshot.Revision {
			return nil
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	raw, err := json.Marshal(cacheEnvelope{1, c.CredentialFingerprint, *snapshot})
	if err != nil {
		return err
	}
	return writeAtomic(root, path, raw)
}

func (c *Controller) Cached(binding state.Binding) (*protocol.StudySnapshot, error) {
	root, err := workspaceRoot(binding.LocalRoot)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	raw, err := readBounded(root, filepath.Join(c.directory(binding), "current.json"), 2<<20)
	if err != nil {
		return nil, err
	}
	var value cacheEnvelope
	if json.Unmarshal(raw, &value) != nil || value.Version != 1 || value.CredentialFingerprint != c.CredentialFingerprint {
		return nil, errors.New("invalid study cache")
	}
	if err := c.validate(binding, &value.Snapshot); err != nil {
		return nil, err
	}
	return &value.Snapshot, nil
}

func (c *Controller) Active(binding state.Binding) bool {
	if snapshot, err := c.Cached(binding); err == nil && snapshot.Revision > 0 {
		return true
	}
	return false
}

// RecordTurn 先保存有界补偿记录；网络失败保留原回答，后续只补传记忆，不重跑模型。
func (c *Controller) RecordTurn(ctx context.Context, binding state.Binding, input protocol.InputView, answer string) error {
	prepared, err := c.prepared(binding, input)
	if err != nil {
		return fmt.Errorf("回答已完成，但缺少执行前的训练版本，未猜测补传版本: %w", err)
	}
	question := input.Content
	if strings.TrimSpace(question) == "" && len(input.AttachmentIDs) > 0 {
		question = "用户提交附件。附件编号：" + strings.Join(input.AttachmentIDs, ", ")
	}
	request := protocol.SaveStudyTurnReq{ExpectedRevision: prepared.Snapshot.Revision, OriginLinkID: binding.LinkID, StudyID: protocol.DefaultStudyTopic, RequestID: input.RequestID, ConversationID: binding.NativeSessionID, Question: question, Answer: answer}
	root, err := workspaceRoot(binding.LocalRoot)
	if err != nil {
		return err
	}
	defer root.Close()
	directory := filepath.Join(c.directory(binding), "outbox")
	if err := ensureDirectory(root, directory); err != nil {
		return err
	}
	file, err := root.Open(directory)
	if err != nil {
		return err
	}
	entries, err := file.ReadDir(33)
	file.Close()
	if err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	hash := sha256.Sum256([]byte(request.RequestID + ":" + request.ConversationID))
	path := filepath.Join(directory, hex.EncodeToString(hash[:])+".json")
	raw, err := json.Marshal(request)
	if err != nil {
		return err
	}
	if old, err := readBounded(root, path, 1<<20); err == nil {
		if string(old) != string(raw) {
			return errors.New("study turn retry has different content")
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	} else {
		if len(entries) >= 32 {
			return errors.New("study memory outbox is full; keep the answer and reconnect")
		}
		if err := writeAtomic(root, path, raw); err != nil {
			return err
		}
	}
	snapshot, err := c.Client.SaveStudyTurn(ctx, request)
	if err != nil {
		return fmt.Errorf("回答已完成，记忆补传待完成: %w", err)
	}
	if err := c.confirmTurn(root, binding, path, c.preparedPath(binding, input), snapshot); err != nil {
		return err
	}
	if snapshot.ArchivedOnly {
		return &ArchiveOnlyError{}
	}
	return nil
}

func (c *Controller) confirmTurn(root *os.Root, binding state.Binding, path, preparedPath string, snapshot *protocol.StudySnapshot) error {
	if err := c.validate(binding, snapshot); err != nil {
		return err
	}
	// 先移除已确认补传，缓存失败也不能误称服务器尚未保存。
	if err := root.Remove(path); err != nil {
		return &PersistedError{Err: err}
	}
	if err := root.Remove(preparedPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return &PersistedError{Err: err}
	}
	if err := c.cache(binding, snapshot); err != nil {
		return &PersistedError{Err: err}
	}
	return nil
}

func (c *Controller) flush(ctx context.Context, binding state.Binding) error {
	root, err := workspaceRoot(binding.LocalRoot)
	if err != nil {
		return err
	}
	defer root.Close()
	directory := filepath.Join(c.directory(binding), "outbox")
	info, err := root.Lstat(directory)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return errors.New("invalid study outbox directory")
	}
	file, err := root.Open(directory)
	if err != nil {
		return err
	}
	entries, err := file.ReadDir(33)
	file.Close()
	if err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	if len(entries) > 32 {
		return errors.New("study outbox exceeds limit")
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })
	for i, entry := range entries {
		if i == 4 {
			break
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		path := filepath.Join(directory, entry.Name())
		raw, err := readBounded(root, path, 1<<20)
		if err != nil {
			return err
		}
		var request protocol.SaveStudyTurnReq
		if json.Unmarshal(raw, &request) != nil || request.OriginLinkID != binding.LinkID || request.StudyID != protocol.DefaultStudyTopic || !protocol.IsValidProjectLinkID(request.RequestID) {
			return errors.New("invalid study outbox record")
		}
		snapshot, err := c.Client.SaveStudyTurn(ctx, request)
		if err != nil {
			return err
		}
		input := protocol.InputView{RequestID: request.RequestID}
		sourceBinding := binding
		sourceBinding.NativeSessionID = request.ConversationID
		if err := c.confirmTurn(root, binding, path, c.preparedPath(sourceBinding, input), snapshot); err != nil {
			return err
		}
	}
	return nil
}
