package repo

import (
	"blog-server/common/consts"
	"blog-server/domain/do"
	domainrepo "blog-server/domain/repo"
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"runtime"
	"strings"
	"sync"
)

var bridgeAttachmentID = regexp.MustCompile(`^[A-Za-z0-9_-]{16,64}$`)
var storedBridgeAttachmentSHA = regexp.MustCompile(`^[a-f0-9]{64}$`)
var bridgeAttachmentTemporary = regexp.MustCompile(`^\.attachment-[a-f0-9]{32}\.tmp$`)

// AIBridgeAttachmentFileRepo 原样保存私人文件，Root 句柄使后续访问限定在账号目录内。
type AIBridgeAttachmentFileRepo struct {
	directory string
	mu        sync.RWMutex
}

func NewAIBridgeAttachmentFileRepo(directory string) *AIBridgeAttachmentFileRepo {
	return &AIBridgeAttachmentFileRepo{directory: directory}
}

func (r *AIBridgeAttachmentFileRepo) ownerRoot(id uint64, create bool) (*os.Root, error) {
	if r.directory == "" || id == 0 {
		return nil, errors.New("bridge attachment storage unavailable")
	}
	if create {
		if err := os.MkdirAll(r.directory, 0700); err != nil {
			return nil, err
		}
	}
	info, err := os.Lstat(r.directory)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return nil, errors.New("invalid attachment root")
	}
	root, err := os.OpenRoot(r.directory)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	opened, err := root.Stat(".")
	if err != nil || !os.SameFile(info, opened) {
		return nil, errors.New("attachment root changed")
	}
	name := fmt.Sprintf("admin-%d", id)
	if create {
		if err := root.Mkdir(name, 0700); err != nil && !errors.Is(err, os.ErrExist) {
			return nil, err
		}
	}
	info, err = root.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return nil, errors.New("invalid attachment owner directory")
	}
	owner, err := root.OpenRoot(name)
	if err != nil {
		return nil, err
	}
	opened, err = owner.Stat(".")
	if err != nil || !os.SameFile(info, opened) {
		owner.Close()
		return nil, errors.New("attachment owner directory changed")
	}
	return owner, nil
}

func attachmentStorageMetadata(id uint64, a do.AIBridgeAttachment) bool {
	return id != 0 && a.AdminID == id && bridgeAttachmentID.MatchString(a.ID) && a.Size >= 0 && a.Size <= consts.AIBridgeAttachmentMaxBytes && storedBridgeAttachmentSHA.MatchString(a.SHA256)
}

func readBridgeAttachment(ctx context.Context, root *os.Root, a do.AIBridgeAttachment) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	name := a.ID + ".bin"
	info, err := root.Lstat(name)
	if errors.Is(err, os.ErrNotExist) {
		return nil, domainrepo.ErrAIBridgeAttachmentNotFound
	}
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() != a.Size || info.Size() > consts.AIBridgeAttachmentMaxBytes {
		return nil, errors.New("invalid attachment file")
	}
	f, err := root.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil || !opened.Mode().IsRegular() || !os.SameFile(info, opened) {
		return nil, errors.New("attachment file changed")
	}
	data, err := io.ReadAll(io.LimitReader(f, consts.AIBridgeAttachmentMaxBytes+1))
	if err != nil {
		return nil, err
	}
	hash := sha256.Sum256(data)
	if int64(len(data)) != a.Size || hex.EncodeToString(hash[:]) != a.SHA256 {
		return nil, errors.New("attachment content mismatch")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return data, nil
}

func attachmentDirectoryBudget(root *os.Root) (int64, int, error) {
	directory, err := root.Open(".")
	if err != nil {
		return 0, 0, err
	}
	defer directory.Close()
	entries, err := directory.ReadDir(consts.AIBridgeAttachmentMaxRecords + 1)
	if err != nil && !errors.Is(err, io.EOF) {
		return 0, 0, err
	}
	var size int64
	count := 0
	for _, entry := range entries {
		info, err := root.Lstat(entry.Name())
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return 0, 0, err
		}
		if !info.Mode().IsRegular() {
			return 0, 0, errors.New("unexpected attachment directory entry")
		}
		count++
		if count > consts.AIBridgeAttachmentMaxRecords {
			return 0, 0, errors.New("attachment file count exceeded")
		}
		size += info.Size()
		if size > consts.AIBridgeAttachmentQuotaBytes {
			return 0, 0, errors.New("attachment byte quota exceeded")
		}
	}
	return size, count, nil
}

func syncAttachmentDirectory(root *os.Root) error {
	if runtime.GOOS == "windows" {
		return nil
	}
	directory, err := root.Open(".")
	if err != nil {
		return err
	}
	defer directory.Close()
	return directory.Sync()
}

func (r *AIBridgeAttachmentFileRepo) Put(ctx context.Context, id uint64, a do.AIBridgeAttachment, data []byte) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	hash := sha256.Sum256(data)
	if !attachmentStorageMetadata(id, a) || int64(len(data)) != a.Size || hex.EncodeToString(hash[:]) != a.SHA256 {
		return errors.New("invalid attachment metadata")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	root, err := r.ownerRoot(id, true)
	if err != nil {
		return err
	}
	defer root.Close()
	if existing, err := readBridgeAttachment(ctx, root, a); err == nil {
		if bytes.Equal(existing, data) {
			return nil
		}
		return errors.New("attachment identity collision")
	} else if !errors.Is(err, domainrepo.ErrAIBridgeAttachmentNotFound) {
		return err
	}
	used, count, err := attachmentDirectoryBudget(root)
	if err != nil {
		return err
	}
	if count >= consts.AIBridgeAttachmentMaxRecords || used+a.Size > consts.AIBridgeAttachmentQuotaBytes {
		return errors.New("attachment storage quota exceeded")
	}
	var random [16]byte
	if _, err := rand.Read(random[:]); err != nil {
		return err
	}
	temporary := ".attachment-" + hex.EncodeToString(random[:]) + ".tmp"
	f, err := root.OpenFile(temporary, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	defer root.Remove(temporary)
	if size, err := f.Write(data); err != nil || size != len(data) {
		f.Close()
		if err != nil {
			return err
		}
		return io.ErrShortWrite
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	// Link 只发布不存在的目标，跨实例同 ID 上传也不会覆盖已经完成的文件。
	if err := root.Link(temporary, a.ID+".bin"); err != nil {
		if existing, readErr := readBridgeAttachment(ctx, root, a); readErr == nil && bytes.Equal(existing, data) {
			return nil
		}
		return err
	}
	return syncAttachmentDirectory(root)
}

func (r *AIBridgeAttachmentFileRepo) Read(ctx context.Context, id uint64, a do.AIBridgeAttachment) ([]byte, error) {
	if !attachmentStorageMetadata(id, a) {
		return nil, domainrepo.ErrAIBridgeAttachmentNotFound
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	root, err := r.ownerRoot(id, false)
	if errors.Is(err, os.ErrNotExist) {
		return nil, domainrepo.ErrAIBridgeAttachmentNotFound
	}
	if err != nil {
		return nil, err
	}
	defer root.Close()
	return readBridgeAttachment(ctx, root, a)
}

func (r *AIBridgeAttachmentFileRepo) Delete(ctx context.Context, id uint64, fileID string) error {
	if id == 0 || !bridgeAttachmentID.MatchString(fileID) {
		return errors.New("invalid attachment delete identity")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	root, err := r.ownerRoot(id, false)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer root.Close()
	name := fileID + ".bin"
	info, err := root.Lstat(name)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return errors.New("refusing attachment link or directory deletion")
	}
	if err := root.Remove(name); err != nil {
		return err
	}
	return syncAttachmentDirectory(root)
}

// Prune 仅回收旧的未登记原文件和本仓储临时文件，不删除保留清单、近期上传或链接。
func (r *AIBridgeAttachmentFileRepo) Prune(ctx context.Context, id uint64, plan do.AIBridgeAttachmentCleanup) error {
	if id == 0 || plan.Before.IsZero() || plan.MaxDeletes < 0 || plan.MaxDeletes > consts.AIBridgeAttachmentCleanupMaxRecords || len(plan.RetainedIDs) > consts.AIBridgeAttachmentMaxRecords {
		return errors.New("invalid attachment cleanup plan")
	}
	keep := map[string]bool{}
	for _, fileID := range plan.RetainedIDs {
		if !bridgeAttachmentID.MatchString(fileID) {
			return errors.New("invalid retained attachment identity")
		}
		keep[fileID] = true
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if plan.MaxDeletes == 0 {
		return nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	root, err := r.ownerRoot(id, false)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer root.Close()
	directory, err := root.Open(".")
	if err != nil {
		return err
	}
	defer directory.Close()
	// 发布后崩溃可能同时留下 .bin 和 .tmp；扫描仍有界，但不被第129项残留锁死。
	entries, err := directory.ReadDir(consts.AIBridgeAttachmentMaxRecords + consts.AIBridgeAttachmentCleanupMaxRecords + 1)
	if err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	deleted := 0
	for _, entry := range entries {
		if deleted >= plan.MaxDeletes {
			break
		}
		name := entry.Name()
		fileID := strings.TrimSuffix(name, ".bin")
		if strings.HasSuffix(name, ".bin") && bridgeAttachmentID.MatchString(fileID) {
			if keep[fileID] {
				continue
			}
		} else if !bridgeAttachmentTemporary.MatchString(name) {
			continue
		}
		info, err := root.Lstat(name)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return errors.New("refusing linked orphan attachment cleanup")
		}
		if info.ModTime().After(plan.Before) {
			continue
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := root.Remove(name); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		deleted++
	}
	if deleted > 0 {
		return syncAttachmentDirectory(root)
	}
	return nil
}
