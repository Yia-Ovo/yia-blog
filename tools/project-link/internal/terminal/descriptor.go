package terminal

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"yia-link/internal/protocol"
	"yia-link/internal/state"
)

// DescriptorPath 返回指定 linkID 对应的本机终端总线描述文件路径。
func DescriptorPath(stateDir, linkID string) (string, error) {
	if strings.TrimSpace(stateDir) == "" {
		return "", errors.New("state dir is required")
	}
	if !protocol.IsValidProjectLinkID(linkID) {
		return "", fmt.Errorf("invalid link_id %q", linkID)
	}
	return filepath.Join(stateDir, "ipc", linkID+".term.json"), nil
}

// LoadDescriptor 从私有状态目录读取并校验本机终端总线描述文件（仅允许 loopback 地址）。
func LoadDescriptor(stateDir, linkID string) (*Descriptor, error) {
	path, err := DescriptorPath(stateDir, linkID)
	if err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var desc Descriptor
	if err := json.Unmarshal(raw, &desc); err != nil {
		return nil, fmt.Errorf("decode terminal descriptor: %w", err)
	}
	if desc.Version != descriptorVersion || desc.LinkID != linkID || strings.TrimSpace(desc.Secret) == "" {
		return nil, errors.New("invalid terminal descriptor metadata")
	}
	if !isLoopbackAddress(desc.Address) {
		return nil, fmt.Errorf("terminal descriptor address %q is not loopback", desc.Address)
	}
	return &desc, nil
}

// DiscoverDescriptor 根据可选 linkID 或本地 state.json 中最新启用的活跃绑定定位共享后台。
func DiscoverDescriptor(stateDir, linkID string) (*Descriptor, error) {
	linkID = strings.TrimSpace(linkID)
	if linkID == "" {
		store, err := state.NewStore(stateDir)
		if err != nil {
			return nil, err
		}
		stateDir = store.Dir()
		st, err := store.Load()
		if err != nil {
			return nil, err
		}
		var best state.Binding
		found := false
		for _, b := range st.Bindings {
			if !b.Enabled {
				continue
			}
			if !found || b.UpdatedAt.After(best.UpdatedAt) {
				best = b
				found = true
			}
		}
		if !found {
			return nil, errors.New("no enabled project-link binding found in local state")
		}
		linkID = best.LinkID
	} else if strings.TrimSpace(stateDir) == "" {
		store, err := state.NewStore("")
		if err != nil {
			return nil, err
		}
		stateDir = store.Dir()
	}
	return LoadDescriptor(stateDir, linkID)
}

func (h *Hub) writeDescriptorLocked() error {
	desc := Descriptor{
		Version:         descriptorVersion,
		LinkID:          h.binding.LinkID,
		ProjectID:       h.binding.ProjectID,
		WorkspaceLabel:  h.binding.WorkspaceLabel,
		Engine:          h.binding.Engine,
		NativeSessionID: h.binding.NativeSessionID,
		SwitchEpoch:     h.binding.SwitchEpoch,
		Address:         h.listener.Addr().String(),
		Secret:          h.secret,
		PID:             os.Getpid(),
		CreatedAt:       h.cfg.Now().UTC(),
	}
	return state.AtomicWriteJSON(h.descPath, desc)
}
