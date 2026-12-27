package repo

import (
	"blog-server/common/utils/convert"
	"blog-server/domain/do"
	"blog-server/infra/model"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
)

const studyHistoryMaxEvents = 20000

// WalkStudyHistory 固定 owner/主题目录逐条核验提交摘要，不写磁盘或整体加载全部事件。
func (r *AIStudyMemoryFileRepo) WalkStudyHistory(ctx context.Context, adminID uint64, studyKey string, visit func(do.AIStudyHistoryRecord) error) (*do.AIStudyHistorySource, error) {
	_, valid := parseStudyKey(studyKey)
	if r == nil || r.directory == "" || adminID == 0 || !valid || visit == nil {
		return nil, errors.New("invalid study history storage parameters")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	root, err := openStudyDirectory(r.directory)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	owner, err := openStudyExistingChild(root, fmt.Sprintf("admin-%d", adminID))
	if err != nil {
		return nil, err
	}
	defer owner.Close()
	storage, err := openStudyExistingChild(owner, studyStorageName(studyKey))
	if err != nil {
		return nil, err
	}
	defer storage.Close()
	state, err := readStudyCurrent(storage, adminID, studyKey)
	if err != nil {
		return nil, err
	}
	source := &do.AIStudyHistorySource{Revision: state.Revision, StudyID: state.StudyID, ArchiveSHA256: state.ArchiveSHA256}
	if state.Revision == 0 {
		return source, nil
	}
	seen := map[string]bool{}
	entries, err := studyEventNames(storage)
	if err != nil {
		return nil, err
	}
	for _, name := range entries {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		id := strings.TrimSuffix(name, ".json")
		if !studyIDPattern.MatchString(id) {
			return nil, errors.New("invalid study event filename")
		}
		raw, err := readStudyOptional(storage, "events/"+name, 128<<10)
		if err != nil || raw == nil {
			return nil, errors.New("study event disappeared or could not be read")
		}
		marker, err := readStudyOptional(storage, "committed/"+id+".txt", 64)
		if err != nil {
			return nil, err
		}
		if marker == nil {
			// 当前快照中的事件已完成提交，即使进程中断发生在 commit 标记之前。
			if !slices.ContainsFunc(state.RecentTurns, func(turn do.AIStudyTurn) bool { return turn.RequestID == id }) {
				continue
			}
		} else {
			digest := sha256.Sum256(raw)
			if string(marker) != hex.EncodeToString(digest[:]) {
				return nil, errors.New("study history commit digest mismatch")
			}
		}
		var stored model.AIStudyTurnModel
		if json.Unmarshal(raw, &stored) != nil {
			return nil, errors.New("invalid study history event")
		}
		turn := convert.AIModelToStudyTurn(stored)
		if turn.RequestID != id || !do.ValidAIStudyStorageTurn(turn) {
			return nil, errors.New("invalid study history event identity or bounds")
		}
		if marker == nil && !slices.ContainsFunc(state.RecentTurns, func(current do.AIStudyTurn) bool {
			return studySameTurn(current, turn) && current.CompletedAt.Equal(turn.CompletedAt)
		}) {
			return nil, errors.New("study unmarked event differs from committed current")
		}
		if err := visit(do.AIStudyHistoryRecord{Turn: &turn, Source: "committed-event"}); err != nil {
			return nil, err
		}
		seen[id] = true
	}
	for _, turn := range state.RecentTurns {
		if !seen[turn.RequestID] {
			if err := visit(do.AIStudyHistoryRecord{Turn: &turn, Source: "current-committed-event"}); err != nil {
				return nil, err
			}
		}
	}
	archives, err := studyCommittedArchives(storage, state.ArchiveSHA256)
	if err != nil {
		return nil, err
	}
	for _, hash := range archives {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		archive, err := readStudyOptional(storage, "blobs/"+hash+".txt", do.AIStudyArchiveMaxBytes)
		if err != nil || archive == nil {
			return nil, errors.New("study original archive is missing")
		}
		digest := sha256.Sum256(archive)
		if hex.EncodeToString(digest[:]) != hash {
			return nil, errors.New("study original archive digest mismatch")
		}
		if err := visit(do.AIStudyHistoryRecord{Archive: string(archive), Source: hash}); err != nil {
			return nil, err
		}
	}
	return source, nil
}

func studyCommittedArchives(storage *os.Root, current string) ([]string, error) {
	result := []string{current}
	info, err := storage.Lstat("archive-committed")
	if errors.Is(err, os.ErrNotExist) {
		return result, nil
	}
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return nil, errors.New("unsafe study archive commit directory")
	}
	file, err := storage.Open("archive-committed")
	if err != nil {
		return nil, err
	}
	defer file.Close()
	held, err := file.Stat()
	if err != nil || !os.SameFile(info, held) {
		return nil, errors.New("study archive commit directory changed")
	}
	entries, err := file.ReadDir(257)
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	if len(entries) > 256 {
		return nil, errors.New("study archive index exceeds bounded scan")
	}
	older := []string{}
	for _, entry := range entries {
		hash := strings.TrimSuffix(entry.Name(), ".commit")
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".commit") || !studyHashPattern.MatchString(hash) {
			return nil, errors.New("invalid study archive commit entry")
		}
		marker, err := readStudyOptional(storage, "archive-committed/"+entry.Name(), 64)
		if err != nil || string(marker) != hash {
			return nil, errors.New("invalid study archive commit marker")
		}
		if hash != current {
			older = append(older, hash)
		}
	}
	slices.Sort(older)
	return append(result, older...), nil
}

// openStudyExistingChild 只固定已有目录，全文读取不会为陌生 owner 或主题创建文件。
func openStudyExistingChild(parent *os.Root, name string) (*os.Root, error) {
	if name == "" || strings.ContainsAny(name, `/\`) || name == "." || name == ".." {
		return nil, errors.New("invalid study history directory")
	}
	info, err := parent.Lstat(name)
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return nil, errors.New("study history directory is missing or unsafe")
	}
	child, err := parent.OpenRoot(name)
	if err != nil {
		return nil, err
	}
	held, err := child.Stat(".")
	if err != nil || !os.SameFile(info, held) {
		child.Close()
		return nil, errors.New("study history directory changed")
	}
	return child, nil
}

func studyEventNames(storage *os.Root) ([]string, error) {
	info, err := storage.Lstat("events")
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return nil, errors.New("study event directory is unsafe")
	}
	file, err := storage.Open("events")
	if err != nil {
		return nil, err
	}
	defer file.Close()
	held, err := file.Stat()
	if err != nil || !os.SameFile(info, held) {
		return nil, errors.New("study event directory changed")
	}
	entries, err := file.ReadDir(studyHistoryMaxEvents + 1)
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	if len(entries) > studyHistoryMaxEvents {
		return nil, errors.New("study event index exceeds bounded scan")
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			return nil, errors.New("unexpected study history event entry")
		}
		names = append(names, entry.Name())
	}
	slices.Sort(names)
	return names, nil
}
