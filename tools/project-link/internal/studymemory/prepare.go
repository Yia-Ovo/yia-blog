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
	"yia-link/internal/localmemory"
	"yia-link/internal/protocol"
	"yia-link/internal/state"
)

// PersistedError 表示服务器已经确认保存，仅本机后续处理失败。
type PersistedError struct {
	Err       error
	RequestID string
}

func (e *PersistedError) Error() string {
	return fmt.Sprintf("云端已保存，但本机同步收尾未完成: %v", e.Err)
}
func (e *PersistedError) Unwrap() error { return e.Err }

// ArchiveOnlyError 是已归档回执，提示旧回答没有改动手机的最新进度。
type ArchiveOnlyError struct{}

func (*ArchiveOnlyError) Error() string {
	return "旧回答已归档，没有覆盖最新训练进度。"
}

type preparedInput struct {
	Version        int                    `json:"version"`
	RequestID      string                 `json:"request_id"`
	ConversationID string                 `json:"conversation_id"`
	InputSHA256    string                 `json:"input_sha256"`
	Snapshot       protocol.StudySnapshot `json:"snapshot"`
}

func inputDigest(input protocol.InputView) string {
	raw, _ := json.Marshal(struct {
		Content     string
		Attachments []string
	}{input.Content, input.AttachmentIDs})
	hash := sha256.Sum256(raw)
	return hex.EncodeToString(hash[:])
}

func (c *Controller) preparedPath(binding state.Binding, input protocol.InputView) string {
	hash := sha256.Sum256([]byte(input.RequestID + ":" + binding.NativeSessionID))
	return filepath.Join(c.directory(binding), "prepared", hex.EncodeToString(hash[:])+".json")
}

func (c *Controller) prepared(binding state.Binding, input protocol.InputView) (*preparedInput, error) {
	root, err := workspaceRoot(binding.LocalRoot)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	raw, err := readBounded(root, c.preparedPath(binding, input), 2<<20)
	if err != nil {
		return nil, err
	}
	var value preparedInput
	if json.Unmarshal(raw, &value) != nil || value.Version != 1 || value.RequestID != input.RequestID || value.ConversationID != binding.NativeSessionID || value.InputSHA256 != inputDigest(input) {
		return nil, errors.New("study input preparation does not match the original request")
	}
	if err := c.validate(binding, &value.Snapshot); err != nil {
		return nil, err
	}
	return &value, nil
}

// DiscardPrepared 只回收已知未完成且没有补传回答的准备记录，未知执行保留待核对。
func (c *Controller) DiscardPrepared(binding state.Binding, input protocol.InputView) error {
	if _, err := c.prepared(binding, input); errors.Is(err, os.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	root, err := workspaceRoot(binding.LocalRoot)
	if err != nil {
		return err
	}
	defer root.Close()
	hash := sha256.Sum256([]byte(input.RequestID + ":" + binding.NativeSessionID))
	outbox := filepath.Join(c.directory(binding), "outbox", hex.EncodeToString(hash[:])+".json")
	if _, err := root.Lstat(outbox); err == nil {
		return errors.New("cannot discard a study input with a pending completed answer")
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return root.Remove(c.preparedPath(binding, input))
}

// PrepareInput 在模型执行前固定真实服务器版本，补传不能换成较新版本。
func (c *Controller) PrepareInput(ctx context.Context, binding state.Binding, input protocol.InputView) (*protocol.StudySnapshot, error) {
	if !protocol.IsValidProjectLinkID(input.RequestID) {
		return nil, errors.New("invalid study input request ID")
	}
	if value, err := c.prepared(binding, input); err == nil {
		return &value.Snapshot, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	snapshot, err := c.Refresh(ctx, binding)
	if err != nil {
		return nil, err
	}
	if snapshot.Revision == 0 {
		ref, readErr := localmemory.ReadExamReference(binding)
		if readErr != nil {
			return nil, readErr
		}
		if ref.Present {
			archive, pending, seedErr := seedArchive(binding, ref.SourceNativeSessionID)
			if seedErr != nil {
				return nil, seedErr
			}
			hash := sha256.Sum256([]byte(c.key(binding) + ":" + input.RequestID + ":" + inputDigest(input)))
			snapshot, err = c.Client.SaveStudy(ctx, protocol.SaveStudyReq{OriginLinkID: binding.LinkID, StudyID: protocol.DefaultStudyTopic, RequestID: "seed_" + hex.EncodeToString(hash[:24]), ExpectedRevision: 0, Summary: ref.Memory, Progress: "接续进度以已核验摘要和待答题为准；原批改保留为历史。", PendingQuestion: pending, Archive: archive})
			if err != nil {
				return nil, err
			}
			if err := c.validate(binding, snapshot); err != nil {
				return nil, err
			}
			if err := c.cache(binding, snapshot); err != nil {
				return nil, &PersistedError{Err: err}
			}
		}
		if snapshot.Revision == 0 {
			return nil, errors.New("请先建立已核验的服务器训练记忆；本轮模型尚未启动。")
		}
	}
	value := preparedInput{1, input.RequestID, binding.NativeSessionID, inputDigest(input), *snapshot}
	raw, err := json.Marshal(value)
	if err != nil {
		return nil, err
	}
	cacheMu.Lock()
	defer cacheMu.Unlock()
	root, err := workspaceRoot(binding.LocalRoot)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	path := c.preparedPath(binding, input)
	directory := filepath.Dir(path)
	if err := ensureDirectory(root, directory); err != nil {
		return nil, err
	}
	file, err := root.Open(directory)
	if err != nil {
		return nil, err
	}
	entries, err := file.ReadDir(33)
	file.Close()
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	if old, err := readBounded(root, path, 2<<20); err == nil {
		var previous preparedInput
		if json.Unmarshal(old, &previous) != nil || previous.InputSHA256 != value.InputSHA256 || previous.RequestID != value.RequestID || previous.ConversationID != value.ConversationID {
			return nil, errors.New("study input preparation changed")
		}
		if err := c.validate(binding, &previous.Snapshot); err != nil {
			return nil, err
		}
		return &previous.Snapshot, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	if len(entries) >= 32 {
		return nil, errors.New("study prepared input limit reached; reconcile previous tasks before continuing")
	}
	if err := writeAtomic(root, path, raw); err != nil {
		return nil, err
	}
	return snapshot, nil
}
