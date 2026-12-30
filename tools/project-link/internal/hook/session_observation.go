package hook

import (
	"context"
	"encoding/json"
	"strings"
	"time"
	"yia-link/internal/ledger"
	"yia-link/internal/protocol"
	"yia-link/internal/state"
	"yia-link/internal/workspace"
)

// FindActiveBinding 按精确会话身份不变量查找活跃绑定：
// 当 ev.NativeSessionID != "" 时必须严格匹配 (Engine, NativeSessionID)，绝不按工作区串刷其他会话；
// 仅在 ev.NativeSessionID == "" 时才允许按 (WorkspaceID, Engine) 兜底。
func FindActiveBinding(st *state.LocalState, ev Event) (state.Binding, bool) {
	if st == nil {
		return state.Binding{}, false
	}
	if ev.NativeSessionID != "" {
		return st.FindActiveBindingBySession(ev.Engine, ev.NativeSessionID)
	}
	if ev.CWD == "" {
		return state.Binding{}, false
	}
	canonical, err := workspace.CanonicalizeDir(ev.CWD)
	if err != nil {
		return state.Binding{}, false
	}
	wsID := workspace.ComputeWorkspaceID(canonical)
	b, ok := st.FindActiveBindingByWorkspace(wsID)
	if !ok {
		return state.Binding{}, false
	}
	if ev.Engine != "" && b.Engine != ev.Engine {
		return state.Binding{}, false
	}
	return b, true
}

func (h *Handler) recordSessionObservation(ev Event, writerState string) {
	if h.Store == nil {
		return
	}
	if ev.NativeSessionID == "" && ev.CWD == "" {
		return
	}
	wsID := ""
	if ev.CWD != "" {
		if canonical, err := workspace.CanonicalizeDir(ev.CWD); err == nil {
			wsID = workspace.ComputeWorkspaceID(canonical)
		}
	}
	anchor := ""
	if ev.TranscriptPath != "" {
		anchor = ledger.ComputeTranscriptAnchorFromFile(ev.TranscriptPath)
	}
	now := h.now()
	_, _ = h.Store.Update(func(st *state.LocalState) error {
		if ev.NativeSessionID != "" {
			key := state.SessionKey(ev.Engine, ev.NativeSessionID)
			obs := st.ObservedSessions[key]
			obs.Engine = ev.Engine
			obs.NativeSessionID = ev.NativeSessionID
			if wsID != "" {
				obs.WorkspaceID = wsID
			}
			if ev.CWD != "" {
				obs.LocalCWD = ev.CWD
			}
			if ev.TranscriptPath != "" {
				obs.LocalTranscriptPath = ev.TranscriptPath
			}
			if ev.EventName != "" {
				obs.LastEvent = ev.EventName
			}
			if writerState != "" {
				obs.WriterState = writerState
			}
			if ev.LastUserInput != "" {
				obs.LastUserInput = ev.LastUserInput
			}
			if anchor != "" {
				obs.LogicalAnchor = anchor
			}
			obs.UpdatedAt = now
			st.ObservedSessions[key] = obs
		}

		// 若本机已对该会话开启双端互通，同步刷新本机绑定上的 transcriptPath 与 writerState。
		// 严格遵守精确会话身份不变量：NativeSessionID 非空时严禁按 WorkspaceID 兜底串刷同工作区其他会话。
		for id, b := range st.Bindings {
			if !b.Enabled {
				continue
			}
			matched := false
			if ev.NativeSessionID != "" {
				matched = b.Engine == ev.Engine && b.NativeSessionID == ev.NativeSessionID
			} else if wsID != "" {
				matched = b.WorkspaceID == wsID && b.Engine == ev.Engine
			}
			if matched {
				if ev.TranscriptPath != "" {
					b.LocalTranscriptPath = ev.TranscriptPath
				}
				if writerState != "" {
					b.WriterState = writerState
				}
				b.UpdatedAt = now
				st.Bindings[id] = b
			}
		}
		return nil
	})
}

func (h *Handler) refreshLedgerBestEffort(ctx context.Context, ev Event) {
	if h.Store == nil || h.Ledger == nil {
		return
	}
	st, err := h.Store.Load()
	if err != nil {
		return
	}
	binding, ok := FindActiveBinding(st, ev)
	if !ok {
		return
	}

	var cmds []protocol.LedgerCommandRecord
	if ev.EventName == EventPostToolUse {
		if cmdStr := extractCommandFromToolArgs(ev.ToolName, ev.ToolArgs); cmdStr != "" {
			exitCode := 0
			summary := "ok"
			if ev.ToolError != "" {
				exitCode = 1
				summary = ev.ToolError
			}
			cmds = append(cmds, protocol.LedgerCommandRecord{
				Command:    cmdStr,
				ExitCode:   exitCode,
				Summary:    summary,
				ExecutedAt: h.now(),
			})
		}
	}

	transcriptPath := ev.TranscriptPath
	if transcriptPath == "" {
		transcriptPath = binding.LocalTranscriptPath
	}

	// 严格不把工具输出或模型回复写入 Decisions；仅记录真实 git 状态、已验证命令与逻辑锚点。
	snap, err := h.Ledger.Capture(ctx, ledger.CaptureParams{
		LinkID:              binding.LinkID,
		Engine:              binding.Engine,
		NativeSessionID:     binding.NativeSessionID,
		SwitchEpoch:         binding.SwitchEpoch,
		WorkspaceRoot:       binding.LocalRoot,
		LocalTranscriptPath: transcriptPath,
		Commands:            cmds,
		Now:                 h.now(),
	})
	if err != nil || snap == nil {
		return
	}

	_, _ = h.Store.Update(func(s *state.LocalState) error {
		b, exists := s.Bindings[binding.LinkID]
		if !exists {
			return nil
		}
		b.LastLedgerSeq = snap.LedgerSeq
		b.LatestLedgerID = snap.LedgerID
		b.LatestLedgerDigest = snap.ContentSHA256
		b.UpdatedAt = h.now()
		s.Bindings[binding.LinkID] = b
		return nil
	})

	if h.Client != nil {
		uploadCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		_, _ = h.Client.UploadLedger(uploadCtx, protocol.LedgerViewToReq(binding.InstanceID, *snap))
	}
}

func extractCommandFromToolArgs(toolName string, rawArgs json.RawMessage) string {
	lowerName := strings.ToLower(strings.TrimSpace(toolName))
	if lowerName == "" || len(rawArgs) == 0 {
		return ""
	}
	isShellTool := lowerName == "bash" ||
		lowerName == "run_command" ||
		lowerName == "shell" ||
		lowerName == "shell_command" ||
		strings.Contains(lowerName, "command")
	if !isShellTool {
		return ""
	}
	var m map[string]any
	if err := json.Unmarshal(rawArgs, &m); err != nil {
		return ""
	}
	for _, key := range []string{"CommandLine", "commandLine", "command", "cmd"} {
		if v, ok := m[key].(string); ok && strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}
