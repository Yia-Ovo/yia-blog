package cloudsync

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	SyncDirRel       = ".private/08-云端续聊同步"
	CursorFileName   = "sync-cursor.json"
	HandoffFileName  = "active-handoff.md"
	cloudSyncPath    = "/api/blog/v1/device/ai/cloud-sync"
	maxResponseBytes = 2 << 20
	maxHandoffBytes  = 24 << 10
	maxInjectRunes   = 4000
	maxSeenIDs       = 500
)

type SyncReq struct {
	After string `json:"after,omitempty"`
	Limit int    `json:"limit,omitempty"`
}

type SyncMessage struct {
	ID       string    `json:"id"`
	ModelKey string    `json:"model_key,omitempty"`
	Role     string    `json:"role"`
	Content  string    `json:"content"`
	CreateAt time.Time `json:"create_at"`
}

type SyncConversation struct {
	ID       string        `json:"id"`
	Title    string        `json:"title"`
	ModelKey string        `json:"model_key,omitempty"`
	UpdateAt time.Time     `json:"update_at"`
	Messages []SyncMessage `json:"messages"`
}

type SyncResp struct {
	Conversations []SyncConversation `json:"conversations"`
	LatestAt      string             `json:"latest_at,omitempty"`
	HasMore       bool               `json:"has_more"`
}

type envelope struct {
	Code   int             `json:"code"`
	Msg    string          `json:"msg"`
	ErrMsg string          `json:"err_msg"`
	Data   json.RawMessage `json:"data"`
}

type CursorState struct {
	Version        int      `json:"version"`
	LastSyncedAt   string   `json:"last_synced_at,omitempty"`
	SeenMessageIDs []string `json:"seen_message_ids,omitempty"`
}

type PullResult struct {
	SyncedAt      string `json:"synced_at"`
	NewMessages   int    `json:"new_messages"`
	Conversations int    `json:"conversations"`
	HasMore       bool   `json:"has_more"`
	HandoffPath   string `json:"handoff_path"`
	CursorPath    string `json:"cursor_path"`
}

func syncDir(workspaceRoot string) string {
	return filepath.Join(workspaceRoot, ".private", "08-云端续聊同步")
}

func atomicWriteFile(path string, data []byte, perm os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".tmp-cloudsync-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	_ = os.Chmod(tmpPath, perm)
	if err := os.Rename(tmpPath, path); err != nil {
		return err
	}
	cleanup = false
	return nil
}

func loadCursor(path string) CursorState {
	raw, err := os.ReadFile(path)
	if err != nil {
		return CursorState{Version: 1}
	}
	var cur CursorState
	if json.Unmarshal(raw, &cur) != nil {
		return CursorState{Version: 1}
	}
	if cur.Version == 0 {
		cur.Version = 1
	}
	return cur
}

// Pull 从 blog-server 只读拉取云端 project 模式对话增量，并原子更新 .private/08-云端续聊同步/active-handoff.md。
// 严格不修改任何 CLI 原生 .jsonl 会话记录。
func Pull(ctx context.Context, baseURL, token, workspaceRoot string, httpClient *http.Client) (*PullResult, error) {
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	token = strings.TrimSpace(token)
	workspaceRoot = strings.TrimSpace(workspaceRoot)
	if baseURL == "" || token == "" || workspaceRoot == "" {
		return nil, errors.New("server, token, and workspace root are required")
	}
	privateDir := filepath.Join(workspaceRoot, ".private")
	info, err := os.Stat(privateDir)
	if err != nil || !info.IsDir() {
		return nil, errors.New("workspace does not contain .private directory")
	}

	dir := syncDir(workspaceRoot)
	cursorPath := filepath.Join(dir, CursorFileName)
	handoffPath := filepath.Join(dir, HandoffFileName)
	cursor := loadCursor(cursorPath)

	limit := 40
	if cursor.LastSyncedAt == "" {
		limit = 20
	}
	reqBody, err := json.Marshal(SyncReq{After: cursor.LastSyncedAt, Limit: limit})
	if err != nil {
		return nil, err
	}
	if httpClient == nil {
		httpClient = &http.Client{Timeout: 8 * time.Second}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, baseURL+cloudSyncPath, bytes.NewReader(reqBody))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)

	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, errors.New(strings.ReplaceAll(err.Error(), token, "[REDACTED]"))
	}
	defer resp.Body.Close()
	rawResp, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("cloud-sync returned HTTP %d", resp.StatusCode)
	}
	var env envelope
	if err := json.Unmarshal(rawResp, &env); err != nil {
		return nil, fmt.Errorf("decode cloud-sync envelope: %w", err)
	}
	if env.Code != 200 {
		return nil, fmt.Errorf("cloud-sync failed (code=%d): %s", env.Code, env.Msg)
	}
	var data SyncResp
	if len(env.Data) > 0 && string(env.Data) != "null" {
		if err := json.Unmarshal(env.Data, &data); err != nil {
			return nil, fmt.Errorf("decode cloud-sync payload: %w", err)
		}
	}

	seen := make(map[string]struct{}, len(cursor.SeenMessageIDs))
	for _, id := range cursor.SeenMessageIDs {
		seen[id] = struct{}{}
	}

	var b strings.Builder
	newMsgs := 0
	newConvs := 0
	for _, conv := range data.Conversations {
		var fresh []SyncMessage
		for _, m := range conv.Messages {
			if _, dup := seen[m.ID]; dup {
				continue
			}
			fresh = append(fresh, m)
			seen[m.ID] = struct{}{}
			cursor.SeenMessageIDs = append(cursor.SeenMessageIDs, m.ID)
		}
		if len(fresh) == 0 {
			continue
		}
		newConvs++
		title := strings.TrimSpace(conv.Title)
		if title == "" {
			title = conv.ID
		}
		b.WriteString(fmt.Sprintf("\n## 云端续聊：%s（%s）\n", title, conv.UpdateAt.Local().Format("2006-01-02 15:04")))
		for _, m := range fresh {
			newMsgs++
			roleLabel := "用户（手机/网页）"
			if m.Role == "assistant" {
				roleLabel = "云端模型"
				if m.ModelKey != "" {
					roleLabel += "（" + m.ModelKey + "）"
				}
			}
			b.WriteString(fmt.Sprintf("\n### %s · %s\n%s\n", roleLabel, m.CreateAt.Local().Format("15:04:05"), strings.TrimSpace(m.Content)))
		}
	}

	if newMsgs > 0 {
		existing, _ := os.ReadFile(handoffPath)
		header := "# 云端续聊增量同步记录（自动生成，不修改原生 .jsonl）\n"
		body := strings.TrimPrefix(string(existing), header)
		combined := body + b.String()
		if len(combined) > maxHandoffBytes {
			combined = combined[len(combined)-maxHandoffBytes:]
			if idx := strings.Index(combined, "\n## "); idx >= 0 {
				combined = combined[idx:]
			}
		}
		if err := atomicWriteFile(handoffPath, []byte(header+combined), 0o600); err != nil {
			return nil, err
		}
	}

	if data.LatestAt != "" {
		cursor.LastSyncedAt = data.LatestAt
	}
	if len(cursor.SeenMessageIDs) > maxSeenIDs {
		cursor.SeenMessageIDs = cursor.SeenMessageIDs[len(cursor.SeenMessageIDs)-maxSeenIDs:]
	}
	cursorRaw, err := json.MarshalIndent(cursor, "", "  ")
	if err != nil {
		return nil, err
	}
	if err := atomicWriteFile(cursorPath, append(cursorRaw, '\n'), 0o600); err != nil {
		return nil, err
	}

	return &PullResult{
		SyncedAt:      cursor.LastSyncedAt,
		NewMessages:   newMsgs,
		Conversations: newConvs,
		HasMore:       data.HasMore,
		HandoffPath:   handoffPath,
		CursorPath:    cursorPath,
	}, nil
}

// BuildSessionStartContext 读取 .private/08-云端续聊同步/active-handoff.md，生成适合注入新 CLI 会话的有界上下文。
func BuildSessionStartContext(workspaceRoot string) string {
	workspaceRoot = strings.TrimSpace(workspaceRoot)
	if workspaceRoot == "" {
		return ""
	}
	handoffPath := filepath.Join(syncDir(workspaceRoot), HandoffFileName)
	raw, err := os.ReadFile(handoffPath)
	if err != nil {
		return ""
	}
	text := strings.TrimSpace(string(raw))
	if text == "" {
		return ""
	}
	if utf8.RuneCountInString(text) > maxInjectRunes {
		runes := []rune(text)
		text = "…（已截取最新片段）\n" + string(runes[len(runes)-maxInjectRunes:])
	}
	return "【云端续聊开机回同步】以下是关机期间手机在云端产生的新增问答与进度（来源：.private/08-云端续聊同步/active-handoff.md，未改动原生 .jsonl）。若用户说「继续」，请直接从此处最新进度接续，并按需同步更新本地 .private/ 对应主进度文档：\n\n" + text
}
