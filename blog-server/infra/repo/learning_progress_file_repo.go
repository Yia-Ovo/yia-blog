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

type LearningProgressFileRepo struct {
	directory string
	mu        sync.Mutex
}

func NewLearningProgressFileRepo(directory string) *LearningProgressFileRepo {
	return &LearningProgressFileRepo{directory: directory}
}

// Update 适用于当前单进程；回调失败不保存，目录不属于网站静态资源。
func (r *LearningProgressFileRepo) Update(ctx context.Context, id uint64, change func(*do.LearningState) error) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.directory == "" || id == 0 {
		return errors.New("learning progress unavailable")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := os.MkdirAll(r.directory, 0700); err != nil {
		return err
	}
	info, err := os.Lstat(r.directory)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return errors.New("invalid learning progress directory")
	}
	filePath := filepath.Join(r.directory, fmt.Sprintf("admin-%d.json", id))
	state := do.LearningState{AdminID: id, Positions: map[string]do.LearningPosition{}}
	if st, err := os.Lstat(filePath); err == nil {
		if !st.Mode().IsRegular() || st.Size() > consts.LearningProgressMaxBytes {
			return errors.New("invalid learning progress file")
		}
		data, err := os.ReadFile(filePath)
		if err != nil {
			return err
		}
		var v model.LearningStateModel
		if json.Unmarshal(data, &v) != nil || v.Version != 1 || v.AdminID != id || len(v.Positions) > consts.LearningMaxDocuments {
			return errors.New("invalid learning progress owner")
		}
		state = convert.LearningFromModel(v)
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	before, _ := json.Marshal(convert.LearningToModel(&state))
	if err := change(&state); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	data, err := json.Marshal(convert.LearningToModel(&state))
	if err != nil {
		return err
	}
	if len(data) > consts.LearningProgressMaxBytes {
		return errors.New("learning progress budget exceeded")
	}
	if string(before) == string(data) {
		return nil
	}
	f, err := os.CreateTemp(r.directory, ".learning-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if err = f.Chmod(0600); err == nil {
		_, err = f.Write(data)
	}
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), filePath)
}
