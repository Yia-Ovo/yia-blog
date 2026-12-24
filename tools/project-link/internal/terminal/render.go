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
	ansiMuted    = "\x1b[38;5;244m"
	ansiRuleGray = "\x1b[38;5;238m"
	ansiOrchid   = "\x1b[38;5;177m" // Antigravity CLI 标题洋红紫
	ansiSkyBlue  = "\x1b[38;5;75m"  // Antigravity CLI 提问/代码/路径天蓝
	ansiIceBlue  = "\x1b[38;5;117m" // 代码块正文明亮冰蓝
	ansiSage     = "\x1b[38;5;114m" // 工具圆点/列表与选项标号鼠尾草绿
	ansiGold     = "\x1b[38;5;215m" // 工具动作暖金
	ansiTeal     = "\x1b[38;5;80m"  // 行内加粗重点词清透冰青
	ansiWarn     = "\x1b[38;5;215m"
	ansiErr      = "\x1b[38;5;203m"
)

var (
	reHeading        = regexp.MustCompile(`^(#{1,6})\s+(.*)$`)
	reHR             = regexp.MustCompile(`^\s*([-*_])\s*([-*_]\s*){2,}$`)
	reBullet         = regexp.MustCompile(`^(\s*)[-*+]\s+(.*)$`)
	reOrdered        = regexp.MustCompile(`^(\s*)(\d+[.)]|[A-Ha-h]\.)\s+(.*)$`)
	reQuote          = regexp.MustCompile(`^\s*>\s?(.*)$`)
	reInlineCode     = regexp.MustCompile("`([^`\n]+)`")
	reBold           = regexp.MustCompile(`\*\*([^*\n]+)\*\*`)
	reBlockMath      = regexp.MustCompile(`\$\$([^$\n]+)\$\$`)
	reBracketMath    = regexp.MustCompile(`\\\[([^\n]+?)\\\]`)
	reParenMath      = regexp.MustCompile(`\\\(([^\n]+?)\\\)`)
	reMath           = regexp.MustCompile(`\$([^$\n]+)\$`)
	reLink           = regexp.MustCompile(`\[([^\]\n]+)\]\(([^)\n]+)\)`)
	reMathSpaces     = regexp.MustCompile(`[ \t]{2,}`)
	reRemainingLatex = regexp.MustCompile(`\\[a-zA-Z]+`)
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

// DefaultCleanStyle 从环境变量读取默认行内加粗风格（YIA_CLI_STYLE=clean 为素雅模式，其余默认冰青模式）。
func DefaultCleanStyle() bool {
	return strings.EqualFold(strings.TrimSpace(os.Getenv("YIA_CLI_STYLE")), "clean")
}

// StyleHelper 对齐 Antigravity CLI 的克制配色与结构元素（天蓝提问、洋红紫标题、冰青/素雅重点、绿点暖金工具）。
type StyleHelper struct {
	Color bool
	Clean bool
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
	return s.wrap(ansiBold+ansiSkyBlue, "> ")
}

// UserTurnLine 渲染 Antigravity CLI 风格的亮天蓝提问行（无厚重灰底块，多行更清爽）。
func (s StyleHelper) UserTurnLine(source string, seq uint64, content string) string {
	tag := sourceLabel(source)
	if seq > 0 {
		tag = fmt.Sprintf("%s #%d", tag, seq)
	}
	if !s.Color {
		return fmt.Sprintf("> %s  (%s)", content, tag)
	}
	return s.wrap(ansiBold+ansiSkyBlue, "> "+content) + "  " + s.wrap(ansiMuted, tag)
}

// AssistantLead 保留引擎状态圆点着色，用于状态与头部标识。
func (s StyleHelper) AssistantLead(engine string) string {
	switch strings.ToLower(strings.TrimSpace(engine)) {
	case "neon":
		return s.wrap(ansiOrchid, "● ")
	case "sol":
		return s.wrap(ansiSage, "● ")
	default:
		return s.wrap(ansiSkyBlue, "● ")
	}
}

func (s StyleHelper) EngineTag(engine string) string {
	label := strings.ToUpper(strings.TrimSpace(engine))
	if label == "" {
		label = "CC"
	}
	switch strings.ToLower(label) {
	case "neon":
		return s.wrap(ansiBold+ansiOrchid, label)
	case "sol":
		return s.wrap(ansiBold+ansiSage, label)
	default:
		return s.wrap(ansiBold+ansiOrchid, label)
	}
}

// ToolLine 渲染 Antigravity CLI 风格的「绿圆点 + 暖金动作 + 柔和详情」工具调用行。
func (s StyleHelper) ToolLine(toolName, toolSummary string) string {
	summary := compactToolSummary(toolSummary, 96)
	if !s.Color {
		if summary != "" {
			return fmt.Sprintf("● %s (%s)", toolName, summary)
		}
		return fmt.Sprintf("● %s", toolName)
	}
	lead := s.wrap(ansiSage, "● ") + s.wrap(ansiBold+ansiGold, toolName)
	if summary != "" {
		return lead + " " + s.wrap(ansiMuted, "("+summary+")")
	}
	return lead
}

func (s StyleHelper) StatusNote(status, message string) string {
	text := fmt.Sprintf("└ %s", status)
	if strings.TrimSpace(message) != "" {
		text += ": " + strings.TrimSpace(message)
	}
	if status == "failed" || status == "uncertain" {
		return s.wrap(ansiErr, text)
	}
	return s.wrap(ansiMuted, text)
}

func compactToolSummary(raw string, maxRunes int) string {
	clean := strings.Join(strings.Fields(strings.TrimSpace(raw)), " ")
	if clean == "" {
		return ""
	}
	runes := []rune(clean)
	if len(runes) > maxRunes {
		return string(runes[:maxRunes-1]) + "…"
	}
	return clean
}

// StreamMarkdownRenderer 对齐 Antigravity CLI 终端的配色与排版流式渲染 Markdown。
type StreamMarkdownRenderer struct {
	out     io.Writer
	style   StyleHelper
	engine  string
	pending strings.Builder
	inCode  bool
	inMath  bool
	wrote   bool
}

func NewStreamMarkdownRenderer(out io.Writer, color bool, engine string) *StreamMarkdownRenderer {
	return NewStreamMarkdownRendererWithStyle(out, color, engine, DefaultCleanStyle())
}

func NewStreamMarkdownRendererWithStyle(out io.Writer, color bool, engine string, clean bool) *StreamMarkdownRenderer {
	return &StreamMarkdownRenderer{
		out:    out,
		style:  StyleHelper{Color: color, Clean: clean},
		engine: engine,
	}
}

func (r *StreamMarkdownRenderer) SetCleanStyle(clean bool) {
	if r != nil {
		r.style.Clean = clean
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
	r.inMath = false
}

func (r *StreamMarkdownRenderer) WroteAny() bool {
	return r.wrote
}

func RenderMarkdownBlock(out io.Writer, color bool, engine, text string) {
	RenderMarkdownBlockWithStyle(out, color, engine, DefaultCleanStyle(), text)
}

func RenderMarkdownBlockWithStyle(out io.Writer, color bool, engine string, clean bool, text string) {
	r := NewStreamMarkdownRendererWithStyle(out, color, engine, clean)
	r.WriteDelta(text)
	r.Flush()
}

func (r *StreamMarkdownRenderer) renderLine(line string) {
	r.wrote = true
	trimmed := strings.TrimSpace(line)

	if strings.HasPrefix(trimmed, "```") {
		if !r.inCode {
			r.inCode = true
			lang := strings.TrimSpace(strings.TrimPrefix(trimmed, "```"))
			if lang != "" {
				_, _ = fmt.Fprintln(r.out, r.style.wrap(ansiMuted, "┌─ "+lang))
			} else {
				_, _ = fmt.Fprintln(r.out, r.style.wrap(ansiMuted, "┌───"))
			}
		} else {
			r.inCode = false
			_, _ = fmt.Fprintln(r.out, r.style.wrap(ansiMuted, "└───"))
		}
		return
	}
	if r.inCode {
		_, _ = fmt.Fprintln(r.out, r.style.wrap(ansiRuleGray, "│ ")+r.style.wrap(ansiIceBlue, line))
		return
	}

	// 支持多行 $$ ... $$、\[ ... \] 独立公式块（单行 $$...$$ 由 renderInline 处理）。
	if trimmed == "$$" {
		r.inMath = !r.inMath
		return
	}
	if trimmed == `\[` {
		r.inMath = true
		return
	}
	if trimmed == `\]` {
		r.inMath = false
		return
	}
	if r.inMath {
		if trimmed == "" {
			_, _ = fmt.Fprintln(r.out)
			return
		}
		_, _ = fmt.Fprintln(r.out, "  "+r.style.wrap(ansiSkyBlue, prettifyMath(trimmed)))
		return
	}

	if trimmed == "" {
		_, _ = fmt.Fprintln(r.out)
		return
	}
	if reHR.MatchString(line) {
		_, _ = fmt.Fprintln(r.out, r.style.wrap(ansiRuleGray, "────────────────────────────────────────────────"))
		return
	}
	if m := reHeading.FindStringSubmatch(line); m != nil {
		// 标题本身已为粗体洋红紫，剥离内部 ** 避免 ansiReset 打断整行标题色。
		clean := reBold.ReplaceAllString(m[2], "$1")
		clean = replaceMathExpressions(clean, func(expr string) string {
			return prettifyMath(expr)
		})
		clean = reInlineCode.ReplaceAllString(clean, "$1")
		_, _ = fmt.Fprintln(r.out, r.style.wrap(ansiBold+ansiOrchid, clean))
		return
	}
	// 整行独立加粗（如 **第 116 题｜单选（...）**、**参考答案**）按小标题洋红紫高亮，避免大段题流全是单调加粗白。
	if strings.HasPrefix(trimmed, "**") && strings.HasSuffix(trimmed, "**") && len(trimmed) > 4 {
		inner := trimmed[2 : len(trimmed)-2]
		if strings.TrimSpace(inner) != "" && !strings.Contains(inner, "**") {
			clean := replaceMathExpressions(inner, func(expr string) string {
				return prettifyMath(expr)
			})
			clean = reInlineCode.ReplaceAllString(clean, "$1")
			_, _ = fmt.Fprintln(r.out, r.style.wrap(ansiBold+ansiOrchid, clean))
			return
		}
	}
	if m := reQuote.FindStringSubmatch(line); m != nil {
		_, _ = fmt.Fprintln(r.out, r.style.wrap(ansiRuleGray, "│ ")+r.style.wrap(ansiMuted, r.renderInline(m[1])))
		return
	}
	if m := reBullet.FindStringSubmatch(line); m != nil {
		_, _ = fmt.Fprintln(r.out, m[1]+r.style.wrap(ansiSage, "• ")+r.renderInline(m[2]))
		return
	}
	if m := reOrdered.FindStringSubmatch(line); m != nil {
		_, _ = fmt.Fprintln(r.out, m[1]+r.style.wrap(ansiBold+ansiSage, m[2])+" "+r.renderInline(m[3]))
		return
	}

	_, _ = fmt.Fprintln(r.out, r.renderInline(line))
}

var reCurrencyInline = regexp.MustCompile(`^\d[\d,.]*\s+[a-zA-Z\p{Han}]`)

func looksLikeInlineMath(expr string) bool {
	t := strings.TrimSpace(expr)
	if t == "" || t != expr {
		return false
	}
	if reCurrencyInline.MatchString(t) {
		return false
	}
	for _, r := range t {
		switch r {
		case '\\', '^', '_', '=', '+', '-', '×', '÷', '/', '<', '>', '(', ')':
			return true
		}
	}
	if len(t) >= 1 && ((t[0] >= 'a' && t[0] <= 'z') || (t[0] >= 'A' && t[0] <= 'Z')) {
		for i := 1; i < len(t); i++ {
			ch := t[i]
			if !((ch >= '0' && ch <= '9') || ch == '_') {
				return false
			}
		}
		return true
	}
	return false
}

func replaceMathExpressions(text string, format func(expr string) string) string {
	// 先切分反引号行内代码片段，避免 `$PATH` and `$HOME` 被当成数学公式。
	codeSpans := reInlineCode.FindAllStringIndex(text, -1)
	if len(codeSpans) == 0 {
		return replaceMathSegment(text, format)
	}
	var out strings.Builder
	last := 0
	for _, span := range codeSpans {
		if span[0] > last {
			out.WriteString(replaceMathSegment(text[last:span[0]], format))
		}
		out.WriteString(text[span[0]:span[1]])
		last = span[1]
	}
	if last < len(text) {
		out.WriteString(replaceMathSegment(text[last:], format))
	}
	return out.String()
}

func replaceMathSegment(text string, format func(expr string) string) string {
	apply := func(re *regexp.Regexp, src string, filter func(string) bool) string {
		return re.ReplaceAllStringFunc(src, func(seg string) string {
			m := re.FindStringSubmatch(seg)
			if len(m) < 2 {
				return seg
			}
			if filter != nil && !filter(m[1]) {
				return seg
			}
			return format(m[1])
		})
	}
	// 先匹配 $$...$$、\[...\]、\(...\)，再匹配单 $...$，避免 $$...$$ 外层残留 $。
	out := apply(reBlockMath, text, nil)
	out = apply(reBracketMath, out, nil)
	out = apply(reParenMath, out, nil)
	out = apply(reMath, out, looksLikeInlineMath)
	return out
}

func (r *StreamMarkdownRenderer) renderInline(text string) string {
	out := replaceMathExpressions(text, func(expr string) string {
		return r.style.wrap(ansiSkyBlue, prettifyMath(expr))
	})
	out = reLink.ReplaceAllStringFunc(out, func(seg string) string {
		m := reLink.FindStringSubmatch(seg)
		if len(m) < 3 {
			return seg
		}
		if strings.HasPrefix(strings.ToLower(m[2]), "file://") {
			return r.style.wrap(ansiUnder+ansiSkyBlue, m[1])
		}
		return r.style.wrap(ansiUnder+ansiSkyBlue, m[1]) + r.style.wrap(ansiMuted, " ("+m[2]+")")
	})
	out = reInlineCode.ReplaceAllStringFunc(out, func(seg string) string {
		m := reInlineCode.FindStringSubmatch(seg)
		if len(m) < 2 {
			return seg
		}
		return r.style.wrap(ansiSkyBlue, m[1])
	})
	out = reBold.ReplaceAllStringFunc(out, func(seg string) string {
		m := reBold.FindStringSubmatch(seg)
		if len(m) < 2 {
			return seg
		}
		if r.style.Clean {
			return r.style.wrap(ansiBold+ansiWhite+ansiUnder, m[1])
		}
		return r.style.wrap(ansiBold+ansiTeal, m[1])
	})
	return out
}
