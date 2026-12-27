package service

import (
	"blog-server/common"
	"blog-server/domain/do"
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"
)

var studyMarkdownHeading = regexp.MustCompile(`(?m)^#{1,3}\s+[^\r\n]+(?:\r?\n|$)`)

// ReadArchive 解析已有完整档案，不从摘要重建缺失消息，未知格式保留整块原文。
func (s *AIStudyHistorySelection) ReadArchive(raw, source string) error {
	if !utf8.ValidString(raw) || len(raw) > do.AIStudyArchiveMaxBytes || len(source) > 1024 {
		return common.ParamErr.WithMsg("完整原档格式或容量无效。")
	}
	return s.readArchive(raw, source, 0)
}

func (s *AIStudyHistorySelection) readArchive(raw, source string, depth int) error {
	if depth > 3 {
		return s.AddBlock(studyOpaqueBlock(raw, source, "opaque"))
	}
	var object struct {
		Files    map[string]string `json:"files"`
		Messages []json.RawMessage `json:"messages"`
		Records  []json.RawMessage `json:"records"`
	}
	if json.Unmarshal([]byte(raw), &object) == nil {
		if len(object.Files) != 0 {
			names := make([]string, 0, len(object.Files))
			for name := range object.Files {
				names = append(names, name)
			}
			slices.Sort(names)
			for _, name := range names {
				if len(name) > 256 {
					return common.ParamErr.WithMsg("原档来源名超过查询容量，未装载。")
				}
				if err := s.readArchive(object.Files[name], source+"/"+name, depth+1); err != nil {
					return err
				}
			}
			return nil
		}
		if len(object.Messages) != 0 {
			return s.readArchiveMessages(object.Messages, source)
		}
		if len(object.Records) != 0 {
			for i, record := range object.Records {
				if err := s.AddBlock(studyOpaqueBlock(string(record), source, fmt.Sprintf("record-%d", i+1))); err != nil {
					return err
				}
			}
			return nil
		}
	}
	var array []json.RawMessage
	if json.Unmarshal([]byte(raw), &array) == nil && len(array) != 0 {
		return s.readArchiveMessages(array, source)
	}
	if strings.HasSuffix(strings.ToLower(source), ".jsonl") || strings.HasSuffix(strings.ToLower(source), ".ndjson") {
		scanner := bufio.NewScanner(strings.NewReader(raw))
		scanner.Buffer(make([]byte, 64<<10), do.AIStudyArchiveMaxBytes)
		messages := []json.RawMessage{}
		for scanner.Scan() {
			line := scanner.Text()
			if strings.TrimSpace(line) == "" {
				continue
			}
			if !json.Valid([]byte(line)) {
				return s.AddBlock(studyOpaqueBlock(raw, source, "opaque-jsonl"))
			}
			messages = append(messages, json.RawMessage(line))
			if len(messages) > AIStudyHistoryMaxRecords {
				return common.Errno{Code: 413, Msg: "完整原档记录数超过查询容量。"}
			}
		}
		if err := scanner.Err(); err != nil {
			return err
		}
		if len(messages) > 0 {
			return s.readArchiveMessages(messages, source)
		}
	}
	// Markdown 按完整标题段保留连续原文；单段超限只报告未装载，不截断。
	if strings.HasSuffix(strings.ToLower(source), ".md") || strings.HasPrefix(strings.TrimSpace(raw), "# ") {
		starts := studyMarkdownHeading.FindAllStringIndex(raw, AIStudyHistoryMaxRecords+1)
		if len(starts) > AIStudyHistoryMaxRecords {
			return common.Errno{Code: 413, Msg: "完整文档段数超过查询容量。"}
		}
		if len(starts) > 0 {
			positions := []int{0}
			for _, start := range starts {
				if start[0] != 0 {
					positions = append(positions, start[0])
				}
			}
			positions = append(positions, len(raw))
			for i := 0; i < len(positions)-1; i++ {
				if err := s.AddBlock(studyOpaqueBlock(raw[positions[i]:positions[i+1]], source, fmt.Sprintf("section-%d", i+1))); err != nil {
					return err
				}
			}
			return nil
		}
	}
	return s.AddBlock(studyOpaqueBlock(raw, source, "opaque"))
}

func studyOpaqueBlock(raw, source, id string) do.AIStudyArchiveBlock {
	digest := sha256.Sum256([]byte(raw))
	return do.AIStudyArchiveBlock{ID: id + "-" + hex.EncodeToString(digest[:8]), Source: source, Body: raw}
}

func (s *AIStudyHistorySelection) readArchiveMessages(raw []json.RawMessage, source string) error {
	if len(raw) > AIStudyHistoryMaxRecords {
		return common.Errno{Code: 413, Msg: "完整原档记录数超过查询容量。"}
	}
	blocks := make([]do.AIStudyArchiveBlock, 0, len(raw))
	for i, record := range raw {
		var message struct {
			ID        string          `json:"id"`
			Role      string          `json:"role"`
			Content   string          `json:"content"`
			Model     string          `json:"model"`
			ModelKey  string          `json:"model_key"`
			CreatedAt time.Time       `json:"created_at"`
			CreateAt  time.Time       `json:"create_at"`
			Message   json.RawMessage `json:"message"`
		}
		block := studyOpaqueBlock(string(record), source, fmt.Sprintf("record-%d", i+1))
		if json.Unmarshal(record, &message) == nil && (message.Role == "user" || message.Role == "assistant") && message.Content != "" {
			block.Body, block.Role = message.Content, message.Role
			if message.ID != "" && len(message.ID) <= 128 {
				block.ID = message.ID
			}
			block.Model = message.Model
			if block.Model == "" {
				block.Model = message.ModelKey
			}
			block.CreatedAt = message.CreatedAt
			if block.CreatedAt.IsZero() {
				block.CreatedAt = message.CreateAt
			}
		}
		block.QuestionNumbers = StudyQuestionNumbers(block.Body)
		blocks = append(blocks, block)
	}
	for i := range blocks {
		// 出题、用户选项和批改是连续消息；保留邻接原文才能核验整道题。
		for j := max(0, i-2); j <= min(len(blocks)-1, i+2); j++ {
			if j != i {
				for _, number := range blocks[j].QuestionNumbers {
					if !slices.Contains(blocks[i].RelatedQuestionNumbers, number) {
						blocks[i].RelatedQuestionNumbers = append(blocks[i].RelatedQuestionNumbers, number)
					}
				}
			}
		}
		if err := s.AddBlock(blocks[i]); err != nil {
			return err
		}
	}
	return nil
}
