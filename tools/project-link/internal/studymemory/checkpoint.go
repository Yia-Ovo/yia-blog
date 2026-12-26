package studymemory

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"yia-link/internal/protocol"
	"yia-link/internal/state"
)

// CheckpointPendingError 仅表示保存请求已发送且回执尚未核验，不代表模型执行失败。
type CheckpointPendingError struct{ Err error }

func (e *CheckpointPendingError) Error() string {
	return "长期记忆保存回执待核对: " + e.Err.Error()
}
func (e *CheckpointPendingError) Unwrap() error { return e.Err }

func (c *Controller) checkpointPath(binding state.Binding, requestID string) string {
	hash := sha256.Sum256([]byte(requestID))
	return filepath.Join(c.directory(binding), "checkpoints", hex.EncodeToString(hash[:])+".json")
}

func (c *Controller) checkpoint(binding state.Binding, input protocol.InputView) (*protocol.SaveStudyReq, error) {
	root, err := workspaceRoot(binding.LocalRoot)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	raw, err := readBounded(root, c.checkpointPath(binding, input.RequestID), 6<<20)
	if err != nil {
		return nil, err
	}
	var request protocol.SaveStudyReq
	if json.Unmarshal(raw, &request) != nil || request.RequestID != input.RequestID || request.OriginLinkID != binding.LinkID || request.StudyID != protocol.DefaultStudyTopic {
		return nil, errors.New("invalid pending study checkpoint")
	}
	return &request, nil
}

func (c *Controller) retainCheckpoint(binding state.Binding, request protocol.SaveStudyReq) error {
	cacheMu.Lock()
	defer cacheMu.Unlock()
	root, err := workspaceRoot(binding.LocalRoot)
	if err != nil {
		return err
	}
	defer root.Close()
	path := c.checkpointPath(binding, request.RequestID)
	if err := ensureDirectory(root, filepath.Dir(path)); err != nil {
		return err
	}
	raw, err := json.Marshal(request)
	if err != nil {
		return err
	}
	if old, err := readBounded(root, path, 6<<20); err == nil {
		if string(old) != string(raw) {
			return errors.New("pending study checkpoint changed")
		}
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	file, err := root.Open(filepath.Dir(path))
	if err != nil {
		return err
	}
	entries, err := file.ReadDir(33)
	file.Close()
	if err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	if len(entries) >= 32 {
		return errors.New("pending study checkpoint limit reached; reconcile before saving again")
	}
	return writeAtomic(root, path, raw)
}

func (c *Controller) confirmCheckpoint(binding state.Binding, requestID string) error {
	root, err := workspaceRoot(binding.LocalRoot)
	if err != nil {
		return err
	}
	defer root.Close()
	return root.Remove(c.checkpointPath(binding, requestID))
}
