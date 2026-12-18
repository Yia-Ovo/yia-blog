package repo

import (
	"blog-server/common/consts"
	"blog-server/common/utils/convert"
	"blog-server/domain/do"
	"blog-server/infra/model"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

// AIProjectLinkFileRepo 为项目双端互通提供独立版本化（Version=1）的本地原子 JSON 文件仓储：
// 进程内互斥锁 + 临时文件 + fsync + rename 原子替换，不与旧 AIBridgeState 共用文件。
type AIProjectLinkFileRepo struct {
	directory string
	mu        sync.Mutex
}

func NewAIProjectLinkFileRepo(directory string) *AIProjectLinkFileRepo {
	return &AIProjectLinkFileRepo{directory: directory}
}

// Update 在锁内加载指定管理员的 ProjectLinkState，执行业务变更并在变更有效时原子落盘；
// 回调返回错误或上下文取消时不修改磁盘文件。
func (r *AIProjectLinkFileRepo) Update(ctx context.Context, adminID uint64, change func(*do.ProjectLinkState) error) error {
	if r == nil || r.directory == "" || adminID == 0 || change == nil {
		return errors.New("project link storage unavailable")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := os.MkdirAll(r.directory, 0700); err != nil {
		return err
	}
	dirInfo, err := os.Lstat(r.directory)
	if err != nil || !dirInfo.IsDir() || dirInfo.Mode()&os.ModeSymlink != 0 {
		return errors.New("invalid project link directory")
	}

	path := filepath.Join(r.directory, fmt.Sprintf("admin-%d.json", adminID))
	state := do.ProjectLinkState{
		Version:  consts.AIProjectLinkStateVersion,
		AdminID:  adminID,
		Links:    []do.ProjectLink{},
		Inputs:   []do.ProjectLinkInput{},
		Handoffs: []do.ProjectLinkHandoff{},
		Ledgers:  []do.SessionLedger{},
	}
	if info, err := os.Lstat(path); err == nil {
		if !info.Mode().IsRegular() || info.Size() > consts.AIProjectLinkStateMaxBytes {
			return errors.New("invalid project link state file")
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		var m model.AIProjectLinkStateModel
		if err := json.Unmarshal(raw, &m); err != nil || m.Version != consts.AIProjectLinkStateVersion || m.AdminID != adminID {
			return errors.New("invalid project link state owner or version")
		}
		state = convert.AIProjectLinkStateFromModel(m)
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}

	before, err := json.Marshal(convert.AIProjectLinkStateToModel(&state))
	if err != nil {
		return err
	}
	if err := change(&state); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	state.Version = consts.AIProjectLinkStateVersion
	state.AdminID = adminID
	after, err := json.Marshal(convert.AIProjectLinkStateToModel(&state))
	if err != nil {
		return err
	}
	if len(after) > consts.AIProjectLinkStateMaxBytes {
		return errors.New("project link state too large")
	}
	if string(before) == string(after) {
		return nil
	}

	tempFile, err := os.CreateTemp(r.directory, ".project-link-*")
	if err != nil {
		return err
	}
	tempPath := tempFile.Name()
	defer os.Remove(tempPath)
	if err = tempFile.Chmod(0600); err == nil {
		_, err = tempFile.Write(after)
	}
	if err == nil {
		err = tempFile.Sync()
	}
	closeErr := tempFile.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	return os.Rename(tempPath, path)
}
