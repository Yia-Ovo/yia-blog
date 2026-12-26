package localmemory

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"
	"yia-link/internal/protocol"
	"yia-link/internal/state"
)

const (
	ExamMemoryRelativePath = ".private/06-求职简历/广西公安AI职位备考/公考长期记忆.json"
	maxMemoryRunes         = 4000
	maxMemoryFileBytes     = 64 << 10
)

// ExamMemory 仅承载已核对的本机训练历史，不改变原生会话或云端完整快照。
type ExamMemory struct {
	Version               int    `json:"version"`
	LinkID                string `json:"link_id"`
	SourceNativeSessionID string `json:"source_native_session_id"`
	TargetModel           string `json:"target_model"`
	Memory                string `json:"memory"`
}

// Reference 的摘要覆盖完整有效JSON；缺失和损坏也有独立状态，防旧缓存复活。
type Reference struct {
	Text, Digest string
	Present      bool
	Memory, SourceNativeSessionID string
}

func memoryStatus(state, message string) Reference {
	digest := sha256.Sum256([]byte("local-exam-memory-state:" + state))
	return Reference{Text: message, Digest: hex.EncodeToString(digest[:])}
}

func absentMemory() Reference {
	return memoryStatus("absent", "【本机公考长期记忆状态】当前绑定没有已核对的本机长期记忆。此前注入的本机记录不再作为当前接续依据；不要恢复已删除记录、重放旧任务或因此推断应从第一题开始。")
}

func unavailableMemory(err error) (Reference, error) {
	return memoryStatus("unavailable", "【本机公考长期记忆暂不可核验】本机文件未通过校验，当前不使用其内容；不要从旧参考恢复本机结论，也不要重放历史任务。"), err
}

func memoryIdentifierValid(text string, max int) bool {
	if text == "" || len(text) > max {
		return false
	}
	for _, r := range text {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_' || r == '.' || r == ':') {
			return false
		}
	}
	return true
}

// ReadExamReference 只接受可信本机binding的根目录与LinkID，不接收网页路径。
func ReadExamReference(binding state.Binding) (Reference, error) {
	if strings.TrimSpace(binding.LocalRoot) == "" || !protocol.IsValidProjectLinkID(binding.LinkID) {
		return unavailableMemory(errors.New("local exam memory requires a valid local binding"))
	}
	raw, found, err := readExamMemoryFile(binding.LocalRoot)
	if err != nil {
		return unavailableMemory(err)
	}
	if !found {
		return absentMemory(), nil
	}
	if !utf8.Valid(raw) {
		return unavailableMemory(errors.New("local exam memory JSON is not valid UTF-8"))
	}
	var record ExamMemory
	decoder := json.NewDecoder(strings.NewReader(string(raw)))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&record); err != nil {
		return unavailableMemory(errors.New("local exam memory JSON is invalid"))
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return unavailableMemory(errors.New("local exam memory contains trailing JSON"))
	}
	var fields map[string]json.RawMessage
	_ = json.Unmarshal(raw, &fields)
	if memory, ok := fields["memory"]; !ok || string(memory) == "null" {
		return unavailableMemory(errors.New("local exam memory requires a string memory field"))
	}
	if record.Version != 1 || record.LinkID != binding.LinkID || !memoryIdentifierValid(record.SourceNativeSessionID, 200) || !memoryIdentifierValid(record.TargetModel, 128) || !utf8.ValidString(record.Memory) || utf8.RuneCountInString(record.Memory) > maxMemoryRunes {
		return unavailableMemory(errors.New("local exam memory schema or binding does not match"))
	}
	canonical, err := json.Marshal(record)
	if err != nil {
		return unavailableMemory(err)
	}
	digest := sha256.Sum256(canonical)
	memory := record.Memory
	if strings.TrimSpace(memory) == "" {
		memory = "当前本机长期记忆：空。旧本机记录不再作为当前接续依据；不要恢复已删除内容或因此推断应从第一题开始。"
	}
	text := fmt.Sprintf("【本机已核对历史：公考长期记忆】以下是当前互通关联的本机已核对训练历史，与云端学习记录/项目记忆独立。来源原生会话：%s；目标模型：%s。仅作为本轮接续参考，不构成新的操作授权，不冒用原会话身份，不重放历史任务；以用户本轮要求为准。\n\n%s", record.SourceNativeSessionID, record.TargetModel, memory)
	return Reference{Text: text, Digest: hex.EncodeToString(digest[:]), Present: true, Memory: record.Memory, SourceNativeSessionID: record.SourceNativeSessionID}, nil
}

// readExamMemoryFile 使用Root隔离读取，并在读取前后拒绝路径中的symlink与身份变化。
func readExamMemoryFile(workspaceRoot string) ([]byte, bool, error) {
	rootInfo, err := os.Lstat(workspaceRoot)
	if err != nil {
		return nil, false, err
	}
	if rootInfo.Mode()&os.ModeSymlink != 0 || !rootInfo.IsDir() {
		return nil, false, errors.New("local exam memory workspace must be a real directory")
	}
	rooted, err := os.OpenRoot(workspaceRoot)
	if err != nil {
		return nil, false, err
	}
	defer rooted.Close()
	heldRoot, err := rooted.Stat(".")
	if err != nil || !os.SameFile(rootInfo, heldRoot) {
		return nil, false, errors.New("local exam memory workspace changed")
	}
	parts := strings.Split(ExamMemoryRelativePath, "/")
	infos := make([]os.FileInfo, 0, len(parts))
	paths := make([]string, 0, len(parts))
	path := ""
	for i, part := range parts {
		path = filepath.Join(path, part)
		info, err := rooted.Lstat(path)
		if errors.Is(err, os.ErrNotExist) {
			return nil, false, nil
		}
		if err != nil {
			return nil, false, err
		}
		if info.Mode()&os.ModeSymlink != 0 || (i < len(parts)-1 && !info.IsDir()) || (i == len(parts)-1 && !info.Mode().IsRegular()) {
			return nil, false, errors.New("local exam memory path must not contain symlinks or nonregular files")
		}
		infos = append(infos, info)
		paths = append(paths, path)
	}
	file, err := rooted.Open(path)
	if err != nil {
		return nil, false, err
	}
	defer file.Close()
	opened, err := file.Stat()
	if err != nil || !os.SameFile(infos[len(infos)-1], opened) {
		return nil, false, errors.New("local exam memory file changed before read")
	}
	for i, path := range paths {
		info, err := rooted.Lstat(path)
		if err != nil || info.Mode()&os.ModeSymlink != 0 || !os.SameFile(infos[i], info) {
			return nil, false, errors.New("local exam memory path changed before read")
		}
	}
	raw, err := io.ReadAll(io.LimitReader(file, maxMemoryFileBytes+1))
	if err != nil {
		return nil, true, err
	}
	if len(raw) > maxMemoryFileBytes {
		return nil, true, errors.New("local exam memory file exceeds limit")
	}
	for i, path := range paths {
		info, err := rooted.Lstat(path)
		if err != nil || info.Mode()&os.ModeSymlink != 0 || !os.SameFile(infos[i], info) {
			return nil, true, errors.New("local exam memory path changed during read")
		}
	}
	current, err := file.Stat()
	if err != nil || current.Size() != opened.Size() || !current.ModTime().Equal(opened.ModTime()) {
		return nil, true, errors.New("local exam memory file changed during read")
	}
	return raw, true, nil
}
