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

type AIBridgeFileRepo struct {
	directory string
	mu        sync.RWMutex
}

func NewAIBridgeFileRepo(directory string) *AIBridgeFileRepo {
	return &AIBridgeFileRepo{directory: directory}
}

// Read 以共享读锁读取当前桥接状态，不执行双重 JSON 序列化且绝不写盘。
func (r *AIBridgeFileRepo) Read(ctx context.Context, id uint64, inspect func(*do.AIBridgeState) error) error {
	if r.directory == "" || id == 0 {
		return errors.New("bridge storage unavailable")
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	info, err := os.Lstat(r.directory)
	if errors.Is(err, os.ErrNotExist) {
		st := do.AIBridgeState{AdminID: id, Threads: map[string]string{}, Jobs: []do.AIBridgeJob{}}
		return inspect(&st)
	}
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return errors.New("invalid bridge directory")
	}
	path := filepath.Join(r.directory, fmt.Sprintf("admin-%d.json", id))
	st := do.AIBridgeState{AdminID: id, Threads: map[string]string{}, Jobs: []do.AIBridgeJob{}}
	if info, err := os.Lstat(path); err == nil {
		if !info.Mode().IsRegular() || info.Size() > 8<<20 {
			return errors.New("invalid bridge state")
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		var v model.AIBridgeModel
		if json.Unmarshal(data, &v) != nil || (v.Version != 1 && v.Version != 2 && v.Version != consts.AIBridgeStateVersion) || v.AdminID != id {
			return errors.New("invalid bridge owner")
		}
		st = convert.AIBridgeFromModel(v)
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return inspect(&st)
}

func (r *AIBridgeFileRepo) Update(ctx context.Context, id uint64, change func(*do.AIBridgeState) error) error {
	if r.directory == "" || id == 0 {
		return errors.New("bridge storage unavailable")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := os.MkdirAll(r.directory, 0700); err != nil {
		return err
	}
	info, err := os.Lstat(r.directory)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return errors.New("invalid bridge directory")
	}
	path := filepath.Join(r.directory, fmt.Sprintf("admin-%d.json", id))
	st := do.AIBridgeState{AdminID: id, Threads: map[string]string{}, Jobs: []do.AIBridgeJob{}}
	storedVersion := consts.AIBridgeStateVersion
	if info, err := os.Lstat(path); err == nil {
		if !info.Mode().IsRegular() || info.Size() > 8<<20 {
			return errors.New("invalid bridge state")
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		var v model.AIBridgeModel
		if json.Unmarshal(data, &v) != nil || (v.Version != 1 && v.Version != 2 && v.Version != consts.AIBridgeStateVersion) || v.AdminID != id {
			return errors.New("invalid bridge owner")
		}
		storedVersion = v.Version
		st = convert.AIBridgeFromModel(v)
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	before, _ := json.Marshal(convert.AIBridgeToModel(&st))
	if err := change(&st); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	data, err := json.Marshal(convert.AIBridgeToModel(&st))
	if err != nil {
		return err
	}
	if len(data) > 8<<20 {
		return errors.New("bridge state too large")
	}
	// 版本升级先落盘，旧后台回退时会拒绝新记录，避免丢弃离线答复字段。
	if string(before) == string(data) && storedVersion == consts.AIBridgeStateVersion {
		return nil
	}
	f, err := os.CreateTemp(r.directory, ".bridge-*")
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
	return os.Rename(f.Name(), path)
}
