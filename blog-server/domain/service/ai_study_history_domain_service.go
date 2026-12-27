package service

import (
	"blog-server/common"
	"blog-server/domain/do"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"hash"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

const (
	AIStudyHistoryMaxPageBytes = 512 << 10
	AIStudyHistoryMaxRecords   = 20000
)

var studyQuestionNumber = regexp.MustCompile(`(?:第\s*)?([0-9]{1,6})\s*题|(?m)^\s*(?:#{1,6}\s*)?(?:\*\*)?([0-9]{1,6})[.、]`)
var studyQuotedHistoryQuery = regexp.MustCompile(`[“「"]([^”」"\n]{2,80})[”」"]`)
var studyNamedHistoryQuery = regexp.MustCompile(`\b[A-Za-z][A-Za-z0-9_+-]{2,40}\b`)

// StudyQuestionNumbers 只索引明确题号标记，不把日期、分数或任意数字当题号。
func StudyQuestionNumbers(text string) []int {
	result := []int{}
	for _, match := range studyQuestionNumber.FindAllStringSubmatch(text, 256) {
		value := match[1]
		if value == "" {
			value = match[2]
		}
		number, err := strconv.Atoi(value)
		if err == nil && number > 0 && !slices.Contains(result, number) {
			result = append(result, number)
		}
	}
	return result
}

// StudyHistoryQuestionQuery 优先使用明确题号，其次使用用户引用的词或技术名；不猜中文主题。
func StudyHistoryQuestionQuery(text string) (do.AIStudyHistoryQuery, bool) {
	if numbers := StudyQuestionNumbers(text); len(numbers) > 0 {
		return do.AIStudyHistoryQuery{QuestionNumber: numbers[0], Limit: 20}, true
	}
	if match := studyQuotedHistoryQuery.FindStringSubmatch(text); len(match) > 1 {
		return do.AIStudyHistoryQuery{Query: match[1], Limit: 12}, true
	}
	if match := studyNamedHistoryQuery.FindString(text); match != "" {
		return do.AIStudyHistoryQuery{Query: match, Limit: 12}, true
	}
	return do.AIStudyHistoryQuery{}, false
}

type studyHistoryCursor struct {
	Version  int    `json:"v"`
	Offset   int    `json:"offset"`
	Revision uint64 `json:"revision"`
	Query    string `json:"query"`
	History  string `json:"history"`
}

// AIStudyHistorySelection 在有界内存中选择完整记录，权限由同一领域服务复核。
type AIStudyHistorySelection struct {
	query     do.AIStudyHistoryQuery
	queryHash string
	cursor    *studyHistoryCursor
	digest    hash.Hash
	seen      map[string]struct{}
	page      do.AIStudyHistoryPage
	matched   int
	selected  int
	bytes     int
	endOffset int
	records   int
}

// HistorySelection 校验归属及查询边界，查询游标不会授予跨主题读取权限。
func (s *AIStudyMemoryDomainService) HistorySelection(st *do.AIStudyMemory, access do.AIAccess, query do.AIStudyHistoryQuery) (*AIStudyHistorySelection, error) {
	if err := s.Authorize(st, access); err != nil {
		return nil, err
	}
	if query.Limit == 0 {
		query.Limit = 6
	}
	query.Query = strings.TrimSpace(query.Query)
	if query.Limit < 1 || query.Limit > 20 || query.QuestionNumber < 0 || query.QuestionNumber > 999999 || !utf8.ValidString(query.Query) || utf8.RuneCountInString(query.Query) > 200 || (query.RequestID != "" && !aiIDPattern.MatchString(query.RequestID)) || len(query.Cursor) > 1024 {
		return nil, common.ParamErr.WithMsg("原文查询条件无效。")
	}
	canonical, _ := json.Marshal(struct {
		StudyID        string
		QuestionNumber int
		RequestID      string
		Query          string
		Limit          int
	}{st.StudyID, query.QuestionNumber, query.RequestID, query.Query, query.Limit})
	digest := sha256.Sum256(canonical)
	value := &AIStudyHistorySelection{query: query, queryHash: hex.EncodeToString(digest[:]), digest: sha256.New(), seen: map[string]struct{}{}, page: do.AIStudyHistoryPage{Turns: []do.AIStudyTurn{}, ArchiveBlocks: []do.AIStudyArchiveBlock{}, Unloaded: []do.AIStudyHistoryUnloaded{}, Complete: true}}
	if query.Cursor != "" {
		raw, err := base64.RawURLEncoding.DecodeString(query.Cursor)
		var cursor studyHistoryCursor
		if err != nil || json.Unmarshal(raw, &cursor) != nil || cursor.Version != 1 || cursor.Offset < 0 || cursor.Offset > AIStudyHistoryMaxRecords || cursor.Query != value.queryHash || cursor.Revision != st.Revision || len(cursor.History) != 64 {
			return nil, studyConflict("原文或查询已变化，请从第一页重新读取。")
		}
		value.cursor = &cursor
		value.endOffset = cursor.Offset
	}
	return value, nil
}

// AddTurn 优先保留仓储已确认的完整事件，不重复装载同一请求。
func (s *AIStudyHistorySelection) AddTurn(turn do.AIStudyTurn, source string) error {
	return s.add("turn:"+turn.RequestID, source, turn.Question+"\n"+turn.Answer, turn.RequestID, &turn, nil)
}

// AddBlock 原始记录独立保存来源，不把结构化笔记当成模型原回答。
func (s *AIStudyHistorySelection) AddBlock(block do.AIStudyArchiveBlock) error {
	block.QuestionNumbers = StudyQuestionNumbers(block.Body)
	// 同一原始消息出现在多个已提交档案时只读取一次，内容不同的纠正仍独立保留。
	digest := sha256.Sum256([]byte(block.Body))
	return s.add("block:"+block.ID+":"+hex.EncodeToString(digest[:]), block.Source, block.Body, block.ID, nil, &block)
}

func (s *AIStudyHistorySelection) add(key, source, text, requestID string, turn *do.AIStudyTurn, block *do.AIStudyArchiveBlock) error {
	if _, found := s.seen[key]; found {
		return nil
	}
	s.records++
	if s.records > AIStudyHistoryMaxRecords {
		return common.Errno{Code: 413, Msg: "原文历史超过单次索引扫描容量，请分拆主题后读取；原文未被裁剪。"}
	}
	s.seen[key] = struct{}{}
	bodyHash := sha256.Sum256([]byte(text))
	_, _ = s.digest.Write([]byte(key + ":" + hex.EncodeToString(bodyHash[:]) + "\n"))
	numbers := StudyQuestionNumbers(text)
	if block != nil {
		numbers = append(numbers, block.RelatedQuestionNumbers...)
	}
	if (s.query.RequestID != "" && s.query.RequestID != requestID) || (s.query.QuestionNumber > 0 && !slices.Contains(numbers, s.query.QuestionNumber)) || (s.query.Query != "" && !strings.Contains(strings.ToLower(text), strings.ToLower(s.query.Query))) {
		return nil
	}
	index := s.matched
	s.matched++
	offset := 0
	if s.cursor != nil {
		offset = s.cursor.Offset
	}
	if index < offset || s.selected >= s.query.Limit {
		return nil
	}
	raw, _ := json.Marshal(struct {
		Turn  *do.AIStudyTurn
		Block *do.AIStudyArchiveBlock
	}{turn, block})
	if len(raw) > AIStudyHistoryMaxPageBytes-(16<<10) {
		s.page.Unloaded = append(s.page.Unloaded, do.AIStudyHistoryUnloaded{ID: requestID, Source: source, Reason: "完整原文单块超过本页容量，未截短或装载。"})
		s.page.Complete = false
		s.selected++
		s.endOffset = index + 1
		return nil
	}
	if s.bytes+len(raw) > AIStudyHistoryMaxPageBytes-(16<<10) {
		s.selected = s.query.Limit // 下一页从此完整记录开始。
		return nil
	}
	if turn != nil {
		s.page.Turns = append(s.page.Turns, *turn)
	} else {
		s.page.ArchiveBlocks = append(s.page.ArchiveBlocks, *block)
	}
	s.bytes += len(raw)
	s.selected++
	s.endOffset = index + 1
	return nil
}

// Finish 绑定全扫描内容摘要，迟到事件即使未增长训练版本也会使旧游标失效。
func (s *AIStudyHistorySelection) Finish(source *do.AIStudyHistorySource) (*do.AIStudyHistoryPage, error) {
	if source == nil {
		return nil, common.ServerErr
	}
	history := hex.EncodeToString(s.digest.Sum(nil))
	if s.cursor != nil && (source.Revision != s.cursor.Revision || history != s.cursor.History) {
		return nil, studyConflict("原文历史已变化，请从第一页重新读取。")
	}
	s.page.Revision, s.page.StudyID, s.page.ArchiveSHA256 = source.Revision, source.StudyID, source.ArchiveSHA256
	s.page.HasMore = s.matched > s.endOffset
	if s.page.HasMore {
		raw, _ := json.Marshal(studyHistoryCursor{Version: 1, Offset: s.endOffset, Revision: source.Revision, Query: s.queryHash, History: history})
		s.page.NextCursor = base64.RawURLEncoding.EncodeToString(raw)
	}
	return &s.page, nil
}
