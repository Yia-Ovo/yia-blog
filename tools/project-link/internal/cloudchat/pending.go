package cloudchat

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"yia-link/internal/lock"
	"yia-link/internal/protocol"
	"yia-link/internal/state"
)

// Pending 只保存可见提问与固定请求身份；不含凭据、模型内部上下文或工具事件。
type Pending struct {
	Version   int                       `json:"version"`
	Request   protocol.CloudChatSendReq `json:"request"`
	CreatedAt time.Time                 `json:"created_at"`
}

type pendingStore struct {
	directory string
	locks     *lock.Manager
	lockKey   string
}

func (p pendingStore) load() (*Pending, error) {
	file, err := os.Open(filepath.Join(p.directory, "request.json"))
	if errors.Is(err, os.ErrNotExist) {
		if _, directoryErr := os.Lstat(p.directory); directoryErr == nil {
			return nil, errors.New("另一个终端正在保存提问，或上次提问保存未完成；当前暂停发送。")
		} else if !errors.Is(directoryErr, os.ErrNotExist) {
			return nil, directoryErr
		}
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer file.Close()
	raw, err := io.ReadAll(io.LimitReader(file, (64<<10)+1))
	if err != nil {
		return nil, err
	}
	var value Pending
	if len(raw) > 64<<10 || json.Unmarshal(raw, &value) != nil || value.Version != 1 || !protocol.IsValidProjectLinkID(value.Request.RequestID) || value.Request.ConversationID == "" || value.Request.Content == "" {
		return nil, errors.New("本机待核对提问无法完整读取；没有删除或重发。")
	}
	return &value, nil
}

// reserve 用原子建目录串行化同一来源的多个终端窗口，再原子保存原文。
func (p pendingStore) reserve(value Pending) error {
	handle, err := p.locks.Acquire("cloud-chat", p.lockKey)
	if err != nil {
		return errors.New("另一个终端正在保存或确认提问，请稍后再试。")
	}
	defer handle.Release()
	if err := os.Mkdir(p.directory, 0o700); err != nil {
		if errors.Is(err, os.ErrExist) {
			pending, readErr := p.load()
			if readErr != nil {
				return readErr
			}
			if pending == nil {
				return errors.New("另一个终端刚完成提问；请刷新状态后继续。")
			}
			return &PendingError{RequestID: pending.Request.RequestID}
		}
		return err
	}
	if err := state.AtomicWriteJSON(filepath.Join(p.directory, "request.json"), value); err != nil {
		// 尚未联网且没有已保存请求时，释放本次创建的空目录。
		_ = os.Remove(p.directory)
		return fmt.Errorf("save cloud question before sending: %w", err)
	}
	return nil
}

func (p pendingStore) complete(requestID string) error {
	handle, lockErr := p.locks.Acquire("cloud-chat", p.lockKey)
	if lockErr != nil {
		return errors.New("另一个终端正在确认提问，请稍后刷新。")
	}
	defer handle.Release()
	value, err := p.load()
	if err != nil || value == nil {
		return err
	}
	if value.Request.RequestID != requestID {
		return errors.New("pending cloud request changed while completing")
	}
	if err := os.Remove(filepath.Join(p.directory, "request.json")); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := os.Remove(p.directory); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}
