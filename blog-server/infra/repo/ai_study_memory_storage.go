package repo

import (
	"blog-server/common"
	"blog-server/common/utils/convert"
	"blog-server/domain/do"
	"blog-server/infra/model"
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var (
	studyIDPattern      = regexp.MustCompile(`^[a-zA-Z0-9_-]{16,64}$`)
	studyHashPattern    = regexp.MustCompile(`^[a-f0-9]{64}$`)
	studyKeyPartPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)
)

func parseStudyKey(key string) (string, bool) {
	projectID, topic, found := strings.Cut(key, ":")
	return projectID, found && studyKeyPartPattern.MatchString(projectID) && studyKeyPartPattern.MatchString(topic)
}

func studyStorageName(key string) string {
	digest := sha256.Sum256([]byte(key))
	return hex.EncodeToString(digest[:])
}

// aiStudyDisk 是私有存储信封；幂等凭据只写磁盘，不由领域对象的公开 JSON 暴露。
type aiStudyDisk struct {
	Version           int                      `json:"version"`
	State             model.AIStudyMemoryModel `json:"state"`
	LastSaveRequestID string                   `json:"last_save_request_id"`
	LastSaveHash      string                   `json:"last_save_hash"`
}

func encodeStudyCurrent(state *do.AIStudyMemory) ([]byte, error) {
	raw, err := json.Marshal(aiStudyDisk{1, convert.AIStudyMemoryToModel(state), state.LastSaveRequestID, state.LastSaveHash})
	if err != nil || len(raw) > studyCurrentMaxBytes {
		return nil, errors.New("study current metadata exceeds bounds")
	}
	return raw, nil
}

func validateStudyCurrent(state *do.AIStudyMemory) error {
	return do.ValidateAIStudyMemoryStorage(state)
}

func readStudyCurrent(root *os.Root, adminID uint64, studyKey string) (do.AIStudyMemory, error) {
	projectID, _ := parseStudyKey(studyKey)
	state := do.AIStudyMemory{AdminID: adminID, StudyID: studyKey, ProjectID: projectID, RecentTurns: []do.AIStudyTurn{}}
	raw, err := readStudyOptional(root, "current.json", studyCurrentMaxBytes)
	if err != nil || raw == nil {
		return state, err
	}
	var disk aiStudyDisk
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&disk) != nil || decoder.Decode(new(any)) != io.EOF || disk.Version != 1 || disk.State.AdminID != adminID || disk.State.StudyID != studyKey || disk.State.ProjectID != projectID || disk.State.Revision == 0 {
		return state, errors.New("invalid study metadata owner or version")
	}
	state = convert.AIModelToStudyMemory(disk.State)
	state.LastSaveRequestID, state.LastSaveHash = disk.LastSaveRequestID, disk.LastSaveHash
	if err := validateStudyCurrent(&state); err != nil {
		return state, err
	}
	_, err = studyRegularFile(root, "blobs/"+state.ArchiveSHA256+".txt", do.AIStudyArchiveMaxBytes)
	return state, err
}

// openStudyDirectory 从卷根逐级固定真实目录，不在校验前使用 MkdirAll 跟随祖先链接。
func openStudyDirectory(directory string) (*os.Root, error) {
	abs, err := filepath.Abs(directory)
	if err != nil {
		return nil, err
	}
	volume := filepath.VolumeName(abs)
	base := volume + string(filepath.Separator)
	root, err := os.OpenRoot(base)
	if err != nil {
		return nil, err
	}
	parts := strings.Split(strings.TrimPrefix(abs, base), string(filepath.Separator))
	for _, part := range parts {
		if part == "" {
			continue
		}
		child, err := openStudyChild(root, part)
		root.Close()
		if err != nil {
			return nil, err
		}
		root = child
	}
	return root, nil
}

func openStudyChild(parent *os.Root, name string) (*os.Root, error) {
	if name == "" || name == "." || name == ".." || strings.ContainsAny(name, `/\`) {
		return nil, errors.New("invalid study directory name")
	}
	info, err := parent.Lstat(name)
	if errors.Is(err, os.ErrNotExist) {
		if err = parent.Mkdir(name, 0700); err != nil && !errors.Is(err, os.ErrExist) {
			return nil, err
		}
		info, err = parent.Lstat(name)
	}
	if err != nil {
		return nil, err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return nil, errors.New("study directory must not be a link")
	}
	child, err := parent.OpenRoot(name)
	if err != nil {
		return nil, err
	}
	held, err := child.Stat(".")
	if err != nil || !os.SameFile(info, held) {
		child.Close()
		return nil, errors.New("study directory changed")
	}
	return child, nil
}

func studyRegularFile(root *os.Root, name string, limit int64) (os.FileInfo, error) {
	parts := strings.Split(filepath.ToSlash(name), "/")
	path := ""
	for i, part := range parts {
		if part == "" || part == "." || part == ".." {
			return nil, errors.New("invalid study file path")
		}
		path = filepath.Join(path, part)
		info, err := root.Lstat(path)
		if err != nil {
			return nil, err
		}
		if info.Mode()&os.ModeSymlink != 0 || (i < len(parts)-1 && !info.IsDir()) || (i == len(parts)-1 && (!info.Mode().IsRegular() || info.Size() > limit)) {
			return nil, errors.New("study file is a link, nonregular, or too large")
		}
		if i == len(parts)-1 {
			return info, nil
		}
	}
	return nil, errors.New("invalid study file path")
}

func readStudyOptional(root *os.Root, name string, limit int) ([]byte, error) {
	info, err := studyRegularFile(root, name, int64(limit))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	file, err := root.Open(name)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	held, err := file.Stat()
	if err != nil || !os.SameFile(info, held) {
		return nil, errors.New("study file changed before read")
	}
	raw, err := io.ReadAll(io.LimitReader(file, int64(limit)+1))
	if err != nil || len(raw) > limit {
		return nil, errors.New("study file exceeds bounded read")
	}
	return raw, nil
}

func immutableStudyWrite(root *os.Root, name string, data []byte, limit int) error {
	if len(data) > limit {
		return errors.New("study immutable data too large")
	}
	old, err := readStudyOptional(root, name, limit)
	if err != nil {
		return err
	}
	if old != nil {
		if !bytes.Equal(old, data) {
			return common.Errno{Code: 409, Msg: "训练归档或历史请求已存在不同内容，拒绝覆盖。"}
		}
		return nil
	}
	temporary, err := writeStudyTemporary(root, data)
	if err != nil {
		return err
	}
	defer root.Remove(temporary)
	// hardlink 原子发布完整文件且拒绝覆盖；进程中断最多留下未被引用的临时文件。
	if err := root.Link(temporary, name); err != nil {
		if !errors.Is(err, os.ErrExist) {
			return err
		}
		old, readErr := readStudyOptional(root, name, limit)
		if readErr != nil {
			return readErr
		}
		if !bytes.Equal(old, data) {
			return common.Errno{Code: 409, Msg: "训练归档或历史请求已存在不同内容，拒绝覆盖。"}
		}
	}
	return nil
}

func atomicStudyWrite(root *os.Root, name string, data []byte) error {
	if _, err := studyRegularFile(root, name, studyCurrentMaxBytes); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	temporary, err := writeStudyTemporary(root, data)
	if err != nil {
		return err
	}
	defer root.Remove(temporary)
	return root.Rename(temporary, name)
}

func writeStudyTemporary(root *os.Root, data []byte) (string, error) {
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return "", err
	}
	temporary := ".study-" + hex.EncodeToString(nonce[:])
	file, err := root.OpenFile(temporary, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return "", err
	}
	_, writeErr := file.Write(data)
	if writeErr == nil {
		writeErr = file.Sync()
	}
	closeErr := file.Close()
	if writeErr != nil {
		root.Remove(temporary)
		return "", writeErr
	}
	if closeErr != nil {
		root.Remove(temporary)
		return "", closeErr
	}
	return temporary, nil
}
