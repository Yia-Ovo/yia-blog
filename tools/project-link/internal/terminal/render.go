package terminal

import (
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"
)

const (
	ansiReset    = "\x1b[0m"
	ansiBold     = "\x1b[1m"
	ansiDim      = "\x1b[2m"
	ansiItalic   = "\x1b[3m"
	ansiUnder    = "\x1b[4m"
	ansiWhite    = "\x1b[97m"
	ansiMuted    = "\x1b[38;5;245m"
	ansiRuleGray = "\x1b[38;5;239m"
	ansiUserBg   = "\x1b[48;5;236m"
	ansiLavender = "\x1b[38;5;141m"
	ansiIceBlue  = "\x1b[38;5;117m"
	ansiSage     = "\x1b[38;5;114m"
	ansiWarn     = "\x1b[38;5;215m"
	ansiErr      = "\x1b[38;5;203m"
)

var (
	reHeading    = regexp.MustCompile(`^(#{1,6})\s+(.*)$`)
	reHR         = regexp.MustCompile(`^\s*([-*_])\s*([-*_]\s*){2,}$`)
	reBullet     = regexp.MustCompile(`^(\s*)[-*+]\s+(.*)$`)
	reOrdered    = regexp.MustCompile(`^(\s*)(\d+[.)]|[A-Da-d]\.)\s+(.*)$`)
	reQuote      = regexp.MustCompile(`^\s*>\s?(.*)$`)
	reInlineCode = regexp.MustCompile("`([^`\n]+)`")
	reBold       = regexp.MustCompile(`\*\*([^*\n]+)\*\*`)
	reMath       = regexp.MustCompile(`\$([^$\n]+)\$`)
	reLink       = regexp.MustCompile(`\[([^\]\n]+)\]\(([^)\n]+)\)`)
)

// ShouldUseColor 判断终端输出是否启用 ANSI 样式（兼容 Windows Terminal、PowerShell 及 VS Code Git Bash/Mintty）。
func ShouldUseColor(w io.Writer) bool {
	if os.Getenv("NO_COLOR") != "" {
		return false
	}
	f, ok := w.(*os.File)
	if !ok {
		return false
	}
	if info, err := f.Stat(); err == nil && (info.Mode()&os.ModeCharDevice) != 0 {
		return true
	}
	if term := strings.ToLower(strings.TrimSpace(os.Getenv("TERM"))); term != "" && term != "dumb" {
		return true
	}
	if os.Getenv("TERM_PROGRAM") != "" || os.Getenv("WT_SESSION") != "" || os.Getenv("FORCE_COLOR") != "" {
		return true
	}
	return false
}

// StyleHelper 复刻 Claude Code / Neon 终端的克制配色与结构元素。
type StyleHelper struct {
	Color bool
}

func (s StyleHelper) wrap(code, text string) string {
	if !s.Color || text == "" {
		return text
	}
	return code + text + ansiReset
}

func (s StyleHelper) Rule() string {
	return s.wrap(ansiRuleGray, "────────────────────────────────────────────────────────────────────────")
}

func (s StyleHelper) Prompt() string {
	return s.wrap(ansiBold+ansiWhite, "❯ ")
}

// UserTurnLine 渲染 Claude Code 风格的深灰底条用户消息行。
func (s StyleHelper) UserTurnLine(source string, seq uint64, content string) string {
	tag := sourceLabel(source)
	if seq > 0 {
		tag = fmt.Sprintf("%s #%d", tag, seq)
	}
	if !s.Color {
		return fmt.Sprintf("❯ %s  (%s)", content, tag)
	}
	return ansiUserBg + " " + ansiBold + ansiWhite + "❯ " + ansiReset + ansiUserBg + ansiWhite + content + "  " + ansiMuted + tag + " " + ansiReset
}

// AssistantLead 渲染 Claude Code 风格的 ● 起始圆点。
func (s StyleHelper) AssistantLead(engine string) string {
	switch strings.ToLower(strings.TrimSpace(engine)) {
	case "neon":
		return s.wrap(ansiLavender, "● ")
	case "sol":
		return s.wrap(ansiSage, "● ")
	default:
		return s.wrap(ansiWhite, "● ")
	}
}

func (s StyleHelper) EngineTag(engine string) string {
	label := strings.ToUpper(strings.TrimSpace(engine))
	if label == "" {
		label = "CC"
	}
	switch strings.ToLower(label) {
	case "neon":
		return s.wrap(ansiLavender, label)
	case "sol":
		return s.wrap(ansiSage, label)
	default:
		return s.wrap(ansiLavender, label)
	}
}

func (s StyleHelper) ToolLine(toolName, toolSummary string) string {
	if toolSummary != "" {
		return s.wrap(ansiMuted, "  ⎿ "+toolName+"  "+toolSummary)
	}
	return s.wrap(ansiMuted, "  ⎿ "+toolName)
}

func (s StyleHelper) StatusNote(status, message string) string {
	text := fmt.Sprintf("  ⎿ %s", status)
	if strings.TrimSpace(message) != "" {
		text += ": " + strings.TrimSpace(message)
	}
	if status == "failed" || status == "uncertain" {
		return s.wrap(ansiErr, text)
	}
	return s.wrap(ansiMuted, text)
}

// StreamMarkdownRenderer 按 Claude Code / Neon 终端的缩进与克制色彩流式渲染 Markdown。
type StreamMarkdownRenderer struct {
	out        io.Writer
	style      StyleHelper
	engine     string
	pending    strings.Builder
	inCode     bool
	wrote      bool
	bulletUsed bool
}

func NewStreamMarkdownRenderer(out io.Writer, color bool, engine string) *StreamMarkdownRenderer {
	return &StreamMarkdownRenderer{
		out:    out,
		style:  StyleHelper{Color: color},
		engine: engine,
	}
}

func (r *StreamMarkdownRenderer) WriteDelta(delta string) {
	if delta == "" {
		return
	}
	r.pending.WriteString(delta)
	buf := r.pending.String()
	idx := strings.LastIndexByte(buf, '\n')
	if idx < 0 {
		return
	}
	ready := buf[:idx+1]
	rem := buf[idx+1:]
	r.pending.Reset()
	r.pending.WriteString(rem)

	for _, line := range strings.Split(strings.TrimSuffix(ready, "\n"), "\n") {
		r.renderLine(strings.TrimSuffix(line, "\r"))
	}
}

func (r *StreamMarkdownRenderer) Flush() {
	if r.pending.Len() > 0 {
		rem := strings.TrimSuffix(r.pending.String(), "\r")
		r.pending.Reset()
		r.renderLine(rem)
	}
	r.inCode = false
}

func (r *StreamMarkdownRenderer) WroteAny() bool {
	return r.wrote
}

func RenderMarkdownBlock(out io.Writer, color bool, engine, text string) {
	r := NewStreamMarkdownRenderer(out, color, engine)
	r.WriteDelta(text)
	r.Flush()
}

func (r *StreamMarkdownRenderer) leadPrefix() string {
	if !r.bulletUsed {
		r.bulletUsed = true
		return r.style.AssistantLead(r.engine)
	}
	return "  "
}

func (r *StreamMarkdownRenderer) renderLine(line string) {
	r.wrote = true
	trimmed := strings.TrimSpace(line)

	if strings.HasPrefix(trimmed, "```") {
		if !r.inCode {
			r.inCode = true
			lang := strings.TrimSpace(strings.TrimPrefix(trimmed, "```"))
			if lang != "" {
				_, _ = fmt.Fprintln(r.out, r.leadPrefix()+r.style.wrap(ansiMuted, "┌─ "+lang))
			} else {
				_, _ = fmt.Fprintln(r.out, r.leadPrefix()+r.style.wrap(ansiMuted, "┌───"))
			}
		} else {
			r.inCode = false
			_, _ = fmt.Fprintln(r.out, "  "+r.style.wrap(ansiMuted, "└───"))
		}
		return
	}
	if r.inCode {
		_, _ = fmt.Fprintln(r.out, "  "+r.style.wrap(ansiRuleGray, "│ ")+r.style.wrap(ansiIceBlue, line))
		return
	}

	if trimmed == "" {
		_, _ = fmt.Fprintln(r.out)
		return
	}
	if reHR.MatchString(line) {
		_, _ = fmt.Fprintln(r.out, "  "+r.style.wrap(ansiRuleGray, "────────────────────────────────────────────"))
		return
	}
	if m := reHeading.FindStringSubmatch(line); m != nil {
		body := r.renderInline(m[2])
		_, _ = fmt.Fprintln(r.out, r.leadPrefix()+r.style.wrap(ansiBold+ansiLavender, body))
		return
	}
	if m := reQuote.FindStringSubmatch(line); m != nil {
		_, _ = fmt.Fprintln(r.out, r.leadPrefix()+r.style.wrap(ansiRuleGray, "│ ")+r.style.wrap(ansiMuted, r.renderInline(m[1])))
		return
	}
	if m := reBullet.FindStringSubmatch(line); m != nil {
		_, _ = fmt.Fprintln(r.out, r.leadPrefix()+m[1]+r.style.wrap(ansiMuted, "• ")+r.renderInline(m[2]))
		return
	}
	if m := reOrdered.FindStringSubmatch(line); m != nil {
		_, _ = fmt.Fprintln(r.out, r.leadPrefix()+m[1]+r.style.wrap(ansiWhite, m[2])+" "+r.renderInline(m[3]))
		return
	}

	_, _ = fmt.Fprintln(r.out, r.leadPrefix()+r.renderInline(line))
}

func (r *StreamMarkdownRenderer) renderInline(text string) string {
	out := reMath.ReplaceAllStringFunc(text, func(seg string) string {
		m := reMath.FindStringSubmatch(seg)
		if len(m) < 2 {
			return seg
		}
		return r.style.wrap(ansiIceBlue, prettifyMath(m[1]))
	})
	out = reLink.ReplaceAllStringFunc(out, func(seg string) string {
		m := reLink.FindStringSubmatch(seg)
		if len(m) < 3 {
			return seg
		}
		return r.style.wrap(ansiUnder+ansiIceBlue, m[1]) + r.style.wrap(ansiMuted, " ("+m[2]+")")
	})
	out = reInlineCode.ReplaceAllStringFunc(out, func(seg string) string {
		m := reInlineCode.FindStringSubmatch(seg)
		if len(m) < 2 {
			return seg
		}
		return r.style.wrap(ansiIceBlue, m[1])
	})
	out = reBold.ReplaceAllStringFunc(out, func(seg string) string {
		m := reBold.FindStringSubmatch(seg)
		if len(m) < 2 {
			return seg
		}
		return r.style.wrap(ansiBold+ansiWhite, m[1])
	})
	return out
}

var mathReplacer = strings.NewReplacer(
	`\log`, "log",
	`\ln`, "ln",
	`\times`, "×",
	`\cdot`, "·",
	`\le`, "≤",
	`\leq`, "≤",
	`\ge`, "≥",
	`\geq`, "≥",
	`\ne`, "≠",
	`\neq`, "≠",
	`\approx`, "≈",
	`\infty`, "∞",
	`\to`, "→",
	`\rightarrow`, "→",
	`\leftarrow`, "←",
	`\pm`, "±",
	`\alpha`, "α",
	`\beta`, "β",
	`\gamma`, "γ",
	`\theta`, "θ",
	`\lambda`, "λ",
	`\sigma`, "σ",
	`\Sigma`, "Σ",
	`\sum`, "∑",
	`\sqrt`, "√",
)

func prettifyMath(expr string) string {
	s := mathReplacer.Replace(strings.TrimSpace(expr))
	s = strings.ReplaceAll(s, "{", "")
	s = strings.ReplaceAll(s, "}", "")
	return s
}
