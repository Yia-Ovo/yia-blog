package repo

import (
	"blog-server/common"
	"blog-server/common/utils/convert"
	"blog-server/domain/do"
	"blog-server/infra/model"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"sync"
	"unicode/utf8"
)

const studyCurrentMaxBytes = 1 << 20

// AIStudyMemoryFileRepo 适合单进程部署；训练正文和不可变历史事件独立于有界 current metadata。
type AIStudyMemoryFileRepo struct {
	directory string
	mu        sync.Mutex
}

func NewAIStudyMemoryFileRepo(directory string) *AIStudyMemoryFileRepo {
	return &AIStudyMemoryFileRepo{directory: directory}
}

// Update 先保全归档和事件，再原子更新 current；回调失败或取消不提交当前状态。
func (r *AIStudyMemoryFileRepo) Update(ctx context.Context, adminID uint64, studyKey string, change func(*do.AIStudyMemory) error) error {
	projectID, valid := parseStudyKey(studyKey)
	if r == nil || r.directory == "" || adminID == 0 || !valid || change == nil {
		return errors.New("invalid study memory storage parameters")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	root, err := openStudyDirectory(r.directory)
	if err != nil {
		return err
	}
	defer root.Close()
	owner, err := openStudyChild(root, fmt.Sprintf("admin-%d", adminID))
	if err != nil {
		return err
	}
	defer owner.Close()
	storage, err := openStudyChild(owner, studyStorageName(studyKey))
	if err != nil {
		return err
	}
	defer storage.Close()
	state, err := readStudyCurrent(storage, adminID, studyKey)
	if err != nil {
		return err
	}
	before := state
	before.RecentTurns = slices.Clone(state.RecentTurns)
	if err := change(&state); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if state.AdminID != adminID || state.StudyID != studyKey || state.ProjectID != projectID {
		return common.PermissionErr
	}
	if err := validateStudyCurrent(&state); err != nil {
		return err
	}
	beforeJSON, _ := encodeStudyCurrent(&before)
	afterJSON, err := encodeStudyCurrent(&state)
	if err != nil {
		return err
	}
	if len(state.ArchiveOnlyTurns) > 0 || state.ArchivedOnly {
		return preserveStudyArchiveOnly(ctx, storage, before, &state)
	}
	if bytes.Equal(beforeJSON, afterJSON) && state.Archive == "" {
		return nil
	}
	if state.Revision == before.Revision && state.Archive == "" {
		withoutSourceChange := state
		withoutSourceChange.OriginLinkID = before.OriginLinkID
		unchanged, _ := encodeStudyCurrent(&withoutSourceChange)
		if bytes.Equal(beforeJSON, unchanged) {
			// 换端后重试旧请求仍是原操作，不能仅因来源 Link 不同改写当前状态。
			state = before
			return nil
		}
	}
	if before.Revision == ^uint64(0) || state.Revision != before.Revision+1 {
		return common.Errno{Code: 409, Msg: "训练状态版本变化无效。"}
	}
	for _, directory := range []string{"blobs", "events", "committed", "saves", "archive-committed"} {
		child, err := openStudyChild(storage, directory)
		if err != nil {
			return err
		}
		child.Close()
	}
	newTurns, replay, err := prepareStudyEvents(storage, before, &state)
	if err != nil {
		return err
	}
	if replay {
		// 已裁出 recent 的旧问答不得因重试重新排到最后，也不得增长版本。
		state = before
		return nil
	}
	if err := preserveStudyArchive(storage, &state); err != nil {
		return err
	}
	if err := preserveStudySave(storage, before, state); err != nil {
		return err
	}
	// 旧 current 已确认归档，即使早期版本未写过历史标记也可安全补齐。
	if before.Revision > 0 {
		if err := commitStudyArchive(storage, before.ArchiveSHA256); err != nil {
			return err
		}
	}
	// current 中出现过的问答已经提交；在其被裁出前修复可能因中断缺失的 commit 标记。
	for _, turn := range before.RecentTurns {
		if err := commitStudyEvent(storage, turn); err != nil {
			return err
		}
	}
	for _, turn := range newTurns {
		if err := writeStudyEvent(storage, turn); err != nil {
			return err
		}
	}
	afterJSON, err = encodeStudyCurrent(&state)
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := atomicStudyWrite(storage, "current.json", afterJSON); err != nil {
		return err
	}
	if err := commitStudyArchive(storage, state.ArchiveSHA256); err != nil {
		return err
	}
	for _, turn := range newTurns {
		if err := commitStudyEvent(storage, turn); err != nil {
			return err
		}
	}
	return nil
}

func commitStudyArchive(root *os.Root, digest string) error {
	if !studyHashPattern.MatchString(digest) {
		return errors.New("invalid study archive commit digest")
	}
	return immutableStudyWrite(root, "archive-committed/"+digest+".commit", []byte(digest), 64)
}

func preserveStudyArchive(root *os.Root, state *do.AIStudyMemory) error {
	if state.Archive != "" {
		if len(state.Archive) > do.AIStudyArchiveMaxBytes || !utf8.ValidString(state.Archive) {
			return errors.New("study archive too large")
		}
		digest := sha256.Sum256([]byte(state.Archive))
		if hex.EncodeToString(digest[:]) != state.ArchiveSHA256 {
			return errors.New("study archive hash mismatch")
		}
		return immutableStudyWrite(root, "blobs/"+state.ArchiveSHA256+".txt", []byte(state.Archive), do.AIStudyArchiveMaxBytes)
	}
	if state.ArchiveSHA256 == "" {
		return errors.New("study archive missing")
	}
	_, err := studyRegularFile(root, "blobs/"+state.ArchiveSHA256+".txt", do.AIStudyArchiveMaxBytes)
	return err
}

func preserveStudySave(root *os.Root, before, after do.AIStudyMemory) error {
	if before.LastSaveRequestID == after.LastSaveRequestID && before.LastSaveHash == after.LastSaveHash {
		return nil
	}
	if !studyIDPattern.MatchString(after.LastSaveRequestID) || !studyHashPattern.MatchString(after.LastSaveHash) {
		return errors.New("invalid study save receipt")
	}
	raw, _ := json.Marshal(struct {
		RequestID string `json:"request_id"`
		Hash      string `json:"hash"`
		Revision  uint64 `json:"revision"`
	}{after.LastSaveRequestID, after.LastSaveHash, after.Revision})
	return immutableStudyWrite(root, "saves/"+after.LastSaveRequestID+".json", raw, 1024)
}

func studySameTurn(a, b do.AIStudyTurn) bool {
	return a.RequestID == b.RequestID && a.ConversationID == b.ConversationID && a.Question == b.Question && a.Answer == b.Answer
}

func studyOnlyTurnChange(before, after do.AIStudyMemory) bool {
	a, b := before, after
	a.RecentTurns, b.RecentTurns = nil, nil
	a.Revision, b.Revision = 0, 0
	a.OriginLinkID, b.OriginLinkID = "", ""
	a.PendingQuestion, b.PendingQuestion = "", ""
	a.UpdatedAt, b.UpdatedAt = do.AIStudyTurn{}.CompletedAt, do.AIStudyTurn{}.CompletedAt
	x, _ := encodeStudyCurrent(&a)
	y, _ := encodeStudyCurrent(&b)
	return after.Archive == "" && bytes.Equal(x, y)
}

func prepareStudyEvents(root *os.Root, before do.AIStudyMemory, after *do.AIStudyMemory) ([]do.AIStudyTurn, bool, error) {
	known := make(map[string]do.AIStudyTurn, len(before.RecentTurns))
	for _, turn := range before.RecentTurns {
		known[turn.RequestID] = turn
	}
	newTurns := []do.AIStudyTurn{}
	duplicate := false
	for i := range after.RecentTurns {
		turn := &after.RecentTurns[i]
		if old, ok := known[turn.RequestID]; ok {
			if !studySameTurn(old, *turn) || !old.CompletedAt.Equal(turn.CompletedAt) {
				return nil, false, common.Errno{Code: 409, Msg: "已保存的训练问答不可改写。"}
			}
			continue
		}
		raw, err := readStudyOptional(root, "events/"+turn.RequestID+".json", 128<<10)
		if err != nil {
			return nil, false, err
		}
		if raw != nil {
			var stored model.AIStudyTurnModel
			if json.Unmarshal(raw, &stored) != nil {
				return nil, false, common.Errno{Code: 409, Msg: "重复训练问答的历史内容不同。"}
			}
			old := convert.AIModelToStudyTurn(stored)
			if !studySameTurn(old, *turn) {
				return nil, false, common.Errno{Code: 409, Msg: "重复训练问答的历史内容不同。"}
			}
			marker, err := readStudyOptional(root, "committed/"+turn.RequestID+".txt", 64)
			if err != nil {
				return nil, false, err
			}
			if marker != nil {
				digest := sha256.Sum256(raw)
				if string(marker) != hex.EncodeToString(digest[:]) {
					return nil, false, errors.New("invalid study event commit")
				}
				duplicate = true
				continue
			}
			// 归档已写但 current 尚未提交的中断重试沿用首份事件时间。
			turn.CompletedAt = old.CompletedAt
		}
		newTurns = append(newTurns, *turn)
	}
	if duplicate {
		if len(newTurns) != 0 || !studyOnlyTurnChange(before, *after) {
			return nil, false, common.Errno{Code: 409, Msg: "旧训练问答重试不能同时修改当前状态。"}
		}
		return nil, true, nil
	}
	return newTurns, false, nil
}

func writeStudyEvent(root *os.Root, turn do.AIStudyTurn) error {
	raw, err := json.Marshal(convert.AIStudyTurnToModel(turn))
	if err != nil {
		return err
	}
	return immutableStudyWrite(root, "events/"+turn.RequestID+".json", raw, 128<<10)
}

func commitStudyEvent(root *os.Root, turn do.AIStudyTurn) error {
	if err := writeStudyEvent(root, turn); err != nil {
		return err
	}
	raw, _ := json.Marshal(convert.AIStudyTurnToModel(turn))
	digest := sha256.Sum256(raw)
	return immutableStudyWrite(root, "committed/"+turn.RequestID+".txt", []byte(hex.EncodeToString(digest[:])), 64)
}
