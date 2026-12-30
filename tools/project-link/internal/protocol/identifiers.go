package protocol

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"strings"
	"unicode/utf8"
)

// ContainsLocalPathPattern 与 M1 领域层路径拦截规则保持一致，严禁本机路径进入服务端合同。
func ContainsLocalPathPattern(value string) bool {
	if value == "" {
		return false
	}
	if strings.Contains(value, "..") ||
		strings.Contains(value, "\\") ||
		strings.Contains(value, "/") ||
		strings.Contains(value, ":\\") ||
		strings.Contains(value, ":/") ||
		strings.HasPrefix(value, "~") {
		return true
	}
	return drivePrefixRegex.MatchString(value)
}

func IsValidProjectLinkID(id string) bool {
	return idPattern.MatchString(id)
}

func IsValidWorkspaceID(id string) bool {
	return workspacePattern.MatchString(id) && !ContainsLocalPathPattern(id)
}

func IsValidNativeSessionID(id string) bool {
	return sessionPattern.MatchString(id) && !ContainsLocalPathPattern(id)
}

func IsValidHexSHA256(digest string) bool {
	return hexSHA256Pattern.MatchString(digest)
}

func IsValidWorkspaceLabel(label string) bool {
	label = strings.TrimSpace(label)
	if label == "" || !utf8.ValidString(label) || utf8.RuneCountInString(label) > WorkspaceLabelMaxRunes {
		return false
	}
	return !ContainsLocalPathPattern(label)
}

func IsValidAnchor(value string) bool {
	value = strings.TrimSpace(value)
	if value == "" {
		return true
	}
	if !utf8.ValidString(value) || utf8.RuneCountInString(value) > AnchorMaxRunes {
		return false
	}
	if ContainsLocalPathPattern(value) {
		return false
	}
	lower := strings.ToLower(value)
	return !strings.Contains(lower, ".jsonl")
}

// NormalizeEngine 将 CLI/Hook 名称与标准引擎名统一为 sol / cc / neon。
func NormalizeEngine(raw string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case EngineSol, "codex":
		return EngineSol, nil
	case EngineCC, "claude":
		return EngineCC, nil
	case EngineNeon, "agy", "antigravity":
		return EngineNeon, nil
	default:
		return "", fmt.Errorf("unsupported engine %q", raw)
	}
}

// DefaultCapabilitiesForEngine 返回各引擎默认能力位，与 M0 冻结方案对齐。
func DefaultCapabilitiesForEngine(engine string) Capabilities {
	switch engine {
	case EngineSol:
		return Capabilities{
			Protocol:               ProtocolAppServer,
			SupportsResume:         true,
			SupportsInterrupt:      true,
			SupportsAttachments:    true,
			SupportsRemoteApproval: true,
		}
	case EngineCC, EngineNeon:
		return Capabilities{
			Protocol:               ProtocolStreamJSON,
			SupportsResume:         true,
			SupportsInterrupt:      true,
			SupportsAttachments:    false,
			SupportsRemoteApproval: true,
		}
	default:
		return Capabilities{Protocol: ProtocolStreamJSON}
	}
}

// GenerateID 生成符合 [a-zA-Z0-9_-]{16,64} 合同约束的随机标识。
func GenerateID(prefix string) (string, error) {
	prefix = strings.TrimSpace(prefix)
	if prefix == "" {
		prefix = "id"
	}
	buf := make([]byte, 12)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("generate random id: %w", err)
	}
	id := prefix + "_" + hex.EncodeToString(buf)
	if !IsValidProjectLinkID(id) {
		return "", fmt.Errorf("generated id %q violates protocol pattern", id)
	}
	return id, nil
}
