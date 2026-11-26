package repo

import (
	"blog-server/common/consts"
	"blog-server/domain/do"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

type LearningFileRepo struct {
	root      string
	mu        sync.Mutex
	loaded    time.Time
	documents []do.LearningDocument
}

func NewLearningFileRepo(root string) *LearningFileRepo { return &LearningFileRepo{root: root} }

// Documents 缓存有界正文供目录搜索和完整阅读使用，不返回磁盘绝对路径。
func (r *LearningFileRepo) Documents(ctx context.Context) ([]do.LearningDocument, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if time.Since(r.loaded) < consts.LearningIndexTTL {
		return append([]do.LearningDocument(nil), r.documents...), nil
	}
	if r.root == "" {
		return nil, errors.New("learning directory unavailable")
	}
	info, err := os.Lstat(r.root)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return nil, errors.New("invalid learning directory")
	}
	root, err := os.OpenRoot(r.root)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	result := []do.LearningDocument{}
	total := int64(0)
	for _, folder := range consts.LearningRoots {
		// 所有祖先也必须是真实目录，禁止白名单内的链接跳到其他私人资料。
		valid := true
		prefix := ""
		for _, part := range strings.Split(folder, "/") {
			prefix = path.Join(prefix, part)
			st, e := root.Lstat(prefix)
			if e != nil || !st.IsDir() || st.Mode()&os.ModeSymlink != 0 {
				valid = false
				break
			}
		}
		if !valid {
			continue
		}
		err = fs.WalkDir(root.FS(), folder, func(name string, entry fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if err := ctx.Err(); err != nil {
				return err
			}
			if entry.Type()&os.ModeSymlink != 0 {
				return nil
			}
			if entry.IsDir() {
				if name != folder && strings.HasPrefix(entry.Name(), ".") {
					return fs.SkipDir
				}
				return nil
			}
			if strings.HasPrefix(entry.Name(), ".") {
				return nil
			}
			ext := strings.ToLower(path.Ext(name))
			if ext != ".md" && ext != ".go" && ext != ".ts" && ext != ".tsx" {
				return nil
			}
			st, e := root.Lstat(name)
			if e != nil {
				return e
			}
			if !st.Mode().IsRegular() || st.Size() > consts.LearningMaxDocumentBytes {
				return nil
			}
			file, e := root.Open(name)
			if e != nil {
				return e
			}
			data, e := io.ReadAll(io.LimitReader(file, consts.LearningMaxDocumentBytes+1))
			file.Close()
			if e != nil {
				return e
			}
			if len(data) > consts.LearningMaxDocumentBytes || !utf8.Valid(data) {
				return nil
			}
			total += int64(len(data))
			if total > consts.LearningMaxTotalBytes || len(result) >= consts.LearningMaxDocuments {
				return errors.New("learning index budget exceeded")
			}
			content := RedactAIKnowledge(string(data))
			title := strings.TrimSuffix(entry.Name(), path.Ext(entry.Name()))
			if ext == ".md" {
				for _, line := range strings.Split(content, "\n") {
					if strings.HasPrefix(strings.TrimSpace(line), "# ") {
						title = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), "# "))
						break
					}
				}
			}
			id := sha256.Sum256([]byte(name))
			revision := sha256.Sum256([]byte(content))
			result = append(result, do.LearningDocument{ID: hex.EncodeToString(id[:]), Path: name, Title: title, Category: strings.TrimPrefix(folder, ".private/"), Format: strings.TrimPrefix(ext, "."), Revision: hex.EncodeToString(revision[:]), Content: content, UpdatedAt: st.ModTime()})
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	sort.Slice(result, func(i, j int) bool { return result[i].Path < result[j].Path })
	r.documents = result
	r.loaded = time.Now()
	return append([]do.LearningDocument(nil), result...), nil
}
