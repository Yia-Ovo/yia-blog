package repo

import (
	"blog-server/common"
	"blog-server/common/utils/convert"
	"blog-server/domain/do"
	"blog-server/infra/model"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
)

func validStudyArchiveOnlyTurn(turn do.AIStudyTurn) bool {
	return do.ValidAIStudyStorageTurn(turn)
}

// preserveStudyArchiveOnly 只提交不可变事件；任何夹带的当前进度修改都必须拒绝。
func preserveStudyArchiveOnly(ctx context.Context, root *os.Root, before do.AIStudyMemory, after *do.AIStudyMemory) error {
	if before.Revision == 0 || !after.ArchivedOnly || after.Archive != "" || len(after.ArchiveOnlyTurns) > do.AIStudyRecentMaxTurns {
		return errors.New("invalid study archive-only change")
	}
	candidate := *after
	candidate.OriginLinkID = before.OriginLinkID
	beforeJSON, _ := encodeStudyCurrent(&before)
	afterJSON, err := encodeStudyCurrent(&candidate)
	if err != nil {
		return err
	}
	if !bytes.Equal(beforeJSON, afterJSON) {
		return common.Errno{Code: 409, Msg: "迟到问答只允许归档，不能修改当前训练进度。"}
	}
	seen := make(map[string]bool, len(after.ArchiveOnlyTurns))
	turns := make([]do.AIStudyTurn, 0, len(after.ArchiveOnlyTurns))
	for _, turn := range after.ArchiveOnlyTurns {
		if !validStudyArchiveOnlyTurn(turn) || seen[turn.RequestID] {
			return errors.New("invalid archive-only study turn")
		}
		seen[turn.RequestID] = true
		for _, current := range before.RecentTurns {
			if current.RequestID == turn.RequestID && !studySameTurn(current, turn) {
				return common.Errno{Code: 409, Msg: "重复迟到问答与当前已保存内容不同。"}
			}
		}
		turns = append(turns, turn)
	}
	for _, directory := range []string{"events", "committed"} {
		child, err := openStudyChild(root, directory)
		if err != nil {
			return err
		}
		child.Close()
	}
	// 先校验整批历史内容，避免同 ID 冲突时发布部分新事件。
	for i := range turns {
		raw, err := readStudyOptional(root, "events/"+turns[i].RequestID+".json", 128<<10)
		if err != nil {
			return err
		}
		if raw != nil {
			var stored model.AIStudyTurnModel
			if json.Unmarshal(raw, &stored) != nil {
				return common.Errno{Code: 409, Msg: "重复迟到问答的历史内容不同。"}
			}
			old := convert.AIModelToStudyTurn(stored)
			if !studySameTurn(old, turns[i]) {
				return common.Errno{Code: 409, Msg: "重复迟到问答的历史内容不同。"}
			}
			// 时间不参与幂等语义，重试始终保留首份已归档时间。
			turns[i] = old
		}
	}
	for _, turn := range turns {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := commitStudyEvent(root, turn); err != nil {
			return err
		}
	}
	*after = before
	after.ArchivedOnly = true
	return nil
}
