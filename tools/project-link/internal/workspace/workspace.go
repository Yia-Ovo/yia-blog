package workspace

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"unicode/utf8"

	"yia-link/internal/protocol"
)

// Info 表示已通过可信项目白名单与根目录校验的工作区标识。
// LocalRoot 严禁上传至服务端或暴露到网页端视图。
type Info struct {
	ProjectID      string
	WorkspaceID    string
	WorkspaceLabel string
	LocalRoot      string
}

// Registry 维护本机可信项目白名单（默认与 M1 保持一致：yia-blog / yia-project）。
type Registry struct {
	allowedProjects []string
}

// NewRegistry 创建项目白名单注册表；未传参时默认允许 yia-blog 与 yia-project。
func NewRegistry(allowedProjects ...string) *Registry {
	projects := make([]string, 0, len(allowedProjects))
	for _, p := range allowedProjects {
		p = strings.TrimSpace(p)
		if p != "" && !protocol.ContainsLocalPathPattern(p) {
			projects = append(projects, p)
		}
	}
	if len(projects) == 0 {
		projects = []string{"yia-blog", "yia-project"}
	}
	return &Registry{allowedProjects: projects}
}

// IsAllowed 判断项目是否在可信白名单中。
func (r *Registry) IsAllowed(projectID string) bool {
	if r == nil || protocol.ContainsLocalPathPattern(projectID) {
		return false
	}
	return slices.Contains(r.allowedProjects, projectID)
}

// Resolve 校验项目白名单与工作区根目录，生成路径无关的稳定 WorkspaceID 与安全展示标签。
func (r *Registry) Resolve(projectID, rootPath, labelHint string) (Info, error) {
	projectID = strings.TrimSpace(projectID)
	if !r.IsAllowed(projectID) {
		return Info{}, fmt.Errorf("project %q is not in trusted whitelist", projectID)
	}
	canonical, err := CanonicalizeDir(rootPath)
	if err != nil {
		return Info{}, err
	}
	wsID := ComputeWorkspaceID(canonical)
	label := BuildWorkspaceLabel(projectID, labelHint, filepath.Base(canonical))
	if !protocol.IsValidWorkspaceID(wsID) || !protocol.IsValidWorkspaceLabel(label) {
		return Info{}, errors.New("resolved workspace metadata failed protocol validation")
	}
	return Info{
		ProjectID:      projectID,
		WorkspaceID:    wsID,
		WorkspaceLabel: label,
		LocalRoot:      canonical,
	}, nil
}

// CanonicalizeDir 校验并规范化工作区根目录：拒绝空值、路径穿越、非目录或不存在路径。
func CanonicalizeDir(rootPath string) (string, error) {
	rootPath = strings.TrimSpace(rootPath)
	if rootPath == "" {
		return "", errors.New("workspace path is required")
	}
	// 显式拒绝包含 ".." 路径段，避免路径穿越绕过。
	for _, seg := range strings.FieldsFunc(rootPath, func(r rune) bool { return r == '/' || r == '\\' }) {
		if seg == ".." {
			return "", errors.New("workspace path must not contain '..' traversal")
		}
	}
	abs, err := filepath.Abs(rootPath)
	if err != nil {
		return "", fmt.Errorf("resolve absolute workspace path: %w", err)
	}
	resolved, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return "", fmt.Errorf("resolve workspace symlinks: %w", err)
	}
	stat, err := os.Stat(resolved)
	if err != nil {
		return "", fmt.Errorf("stat workspace path: %w", err)
	}
	if !stat.IsDir() {
		return "", errors.New("workspace path must be a directory")
	}
	return filepath.Clean(resolved), nil
}

// ComputeWorkspaceID 对规范化工作区根目录做稳定 SHA-256 哈希，输出 ws_<24hex>（不含任何路径信息）。
func ComputeWorkspaceID(canonicalRoot string) string {
	normalized := filepath.ToSlash(filepath.Clean(canonicalRoot))
	if runtime.GOOS == "windows" {
		normalized = strings.ToLower(normalized)
	}
	sum := sha256.Sum256([]byte("yia-link-ws:" + normalized))
	return "ws_" + hex.EncodeToString(sum[:12])
}

// BuildWorkspaceLabel 生成不包含任何路径分隔符、盘符或穿越字符的安全展示名。
func BuildWorkspaceLabel(projectID, hint, fallbackBase string) string {
	tag := sanitizeLabelPart(hint)
	if tag == "" {
		tag = sanitizeLabelPart(fallbackBase)
	}
	label := sanitizeLabelPart(projectID)
	if tag != "" && !strings.EqualFold(tag, label) {
		label = fmt.Sprintf("%s (%s)", label, tag)
	}
	if label == "" {
		label = "workspace"
	}
	if utf8.RuneCountInString(label) > protocol.WorkspaceLabelMaxRunes {
		runes := []rune(label)
		label = string(runes[:protocol.WorkspaceLabelMaxRunes])
	}
	return label
}

func sanitizeLabelPart(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	replacer := strings.NewReplacer(
		"..", "-",
		"/", "-",
		"\\", "-",
		":", "-",
		"~", "",
	)
	cleaned := strings.TrimSpace(replacer.Replace(raw))
	cleaned = strings.Trim(cleaned, "- ")
	return cleaned
}
