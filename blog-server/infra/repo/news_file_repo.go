package repo

import (
	"blog-server/common/consts"
	"blog-server/domain/do"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
)

// NewsFileRepo 的目录来自部署配置，快照以临时文件加 rename 完整替换，不写博客文章表。
type NewsFileRepo struct{ directory string }

func NewNewsFileRepo(directory string) *NewsFileRepo {
	if directory == "" {
		directory = filepath.Join("uploads", "news")
	}
	return &NewsFileRepo{directory: directory}
}

func (r *NewsFileRepo) Load(ctx context.Context) (do.NewsSnapshot, error) {
	if err := ctx.Err(); err != nil {
		return do.NewsSnapshot{}, err
	}
	file, err := os.Open(filepath.Join(r.directory, "snapshot.json"))
	if errors.Is(err, os.ErrNotExist) {
		return do.NewsSnapshot{}, nil
	}
	if err != nil {
		return do.NewsSnapshot{}, err
	}
	defer file.Close()
	body, err := io.ReadAll(io.LimitReader(file, consts.NewsMaxSnapshotBytes+1))
	if err != nil {
		return do.NewsSnapshot{}, err
	}
	if len(body) > consts.NewsMaxSnapshotBytes {
		return do.NewsSnapshot{}, errors.New("news snapshot too large")
	}
	var snapshot do.NewsSnapshot
	if err := json.Unmarshal(body, &snapshot); err != nil {
		return do.NewsSnapshot{}, err
	}
	return snapshot, ctx.Err()
}

func (r *NewsFileRepo) Save(ctx context.Context, snapshot do.NewsSnapshot) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	body, err := json.Marshal(snapshot)
	if err != nil {
		return err
	}
	if len(body) > consts.NewsMaxSnapshotBytes {
		return errors.New("news snapshot too large")
	}
	if err := os.MkdirAll(r.directory, 0750); err != nil {
		return err
	}
	file, err := os.CreateTemp(r.directory, ".snapshot-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	if _, err = file.Write(body); err != nil {
		file.Close()
		return err
	}
	if err = file.Sync(); err != nil {
		file.Close()
		return err
	}
	if err = file.Close(); err != nil {
		return err
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	return os.Rename(file.Name(), filepath.Join(r.directory, "snapshot.json"))
}
