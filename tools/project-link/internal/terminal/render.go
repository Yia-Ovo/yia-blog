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
	ansiOrchid   = "\x1b[38;5;177m" // 引擎徽章紫色
	ansiSkyBlue  = "\x1b[38;5;75m"  // 提问/代码/路径蓝色（256 色近似）
	ansiIceBlue  = "\x1b[38;5;117m" // 代码块蓝色（256 色近似）
	ansiSage     = "\x1b[38;5;114m" // 工具圆点/列表与选项标号鼠尾草绿
	ansiGold     = "\x1b[38;5;215m" // 工具动作暖金
	ansiTeal     = "\x1b[38;5;80m"  // 标题/重点清透冰青（256 色近似）
	ansiWarn     = "\x1b[38;5;215m"
	ansiErr      = "\x1b[38;5;203m"
)

var webPalette = strings.NewReplacer(
	ansiTeal, "\x1b[38;2;103;216;198m",
	ansiSkyBlue, "\x1b[38;2;121;184;255m",
	ansiIceBlue, "\x1b[38;2;121;184;255m",
	ansiSage, "\x1b[38;2;135;215;135m",
)

var (
	reHeading         = regexp.MustCompile(`^(#{1,6})\s+(.*)$`)
	reHR              = regexp.MustCompile(`^\s*([-*_])\s*([-*_]\s*){2,}$`)
	reBullet          = regexp.MustCompile(`^(\s*)[-*+]\s+(.*)$`)
	reOrdered         = regexp.MustCompile(`^(\s*)(\d+[.)]|[A-Ha-h]\.)\s+(.*)$`)
	reQuote           = regexp.MustCompile(`^\s*>\s?(.*)$`)
	reInlineCode      = regexp.MustCompile("`([^`\n]+)`")
	reBold            = regexp.MustCompile(`\*\*([^*\n]+)\*\*`)
	reBlockMath       = regexp.MustCompile(`\$\$([^$\n]+)\$\$`)
	reBracketMath     = regexp.MustCompile(`\\\[([^\n]+?)\\\]`)
	reParenMath       = regexp.MustCompile(`\\\(([^\n]+?)\\\)`)
	reMath            = regexp.MustCompile(`\$([^$\n]+)\$`)
	reLink            = regexp.MustCompile(`\[([^\]\n]+)\]\(([^)\n]+)\)`)
	reMathSpaces      = regexp.MustCompile(`[ \t]{2,}`)
	reRemainingLatex  = regexp.MustCompile(`\\[a-zA-Z]+`)
	reQuestionNumber  = regexp.MustCompile(`^第\s*\d+\s*题(?:\s|[｜|:：、.．·（(]|$)`)
	reCircledQuestion = regexp.MustCompile(`^([①-⑳㉑-㉟㊱-㊿])[\s、.．:：-]*(.+)$`)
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

// DefaultCleanStyle 保留旧调用兼容；排版固定冰青，不再读取旧样式偏好。
func DefaultCleanStyle() bool {
	return false
}

// ShouldUseTrueColor 只在明确支持 RGB 的彩色终端使用网页原色；其他终端保留 256 色近似。
func ShouldUseTrueColor(w io.Writer) bool {
	if !ShouldUseColor(w) {
		return false
	}
	colorTerm := strings.ToLower(strings.TrimSpace(os.Getenv("COLORTERM")))
	return colorTerm == "truecolor" || colorTerm == "24bit" || os.Getenv("WT_SESSION") != "" || strings.EqualFold(os.Getenv("TERM_PROGRAM"), "vscode")
}

// StyleHelper 对齐网页固定冰青语义色（青色标题/重点、蓝色代码、绿色选项）。
type StyleHelper struct {
	Color     bool
	TrueColor bool
	Clean     bool // 旧调用兼容字段，不影响固定排版。
}

func (s StyleHelper) wrap(code, text string) string {
	if !s.Color || text == "" {
		return text
	}
	if s.TrueColor {
		code = webPalette.Replace(code)
	}
	return code + text + ansiReset
}

func (s StyleHelper) Rule() string {
	return s.wrap(ansiRuleGray, "────────────────────────────────────────────────────────────────────────")
}

func (s StyleHelper) Prompt() string {
	return s.wrap(ansiBold+ansiSkyBlue, "> ")
}

// UserTurnLine 渲染亮蓝提问行，保持多行提问易读。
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

// StreamMarkdownRenderer 以与网页一致的固定语义配色流式渲染 Markdown。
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

func NewStreamMarkdownRendererWithStyle(out io.Writer, color bool, engine string, _ bool) *StreamMarkdownRenderer {
	return &StreamMarkdownRenderer{
		out:    out,
		style:  StyleHelper{Color: color, TrueColor: ShouldUseTrueColor(out)},
		engine: engine,
	}
}

// SetCleanStyle 保留旧调用兼容；切换请求不改变固定冰青排版。
func (r *StreamMarkdownRenderer) SetCleanStyle(_ bool) {}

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
		r.renderHeading(m[2])
		return
	}
	// 整行独立加粗与网页小标题使用同一青色，不改保存的原文。
	if strings.HasPrefix(trimmed, "**") && strings.HasSuffix(trimmed, "**") && len(trimmed) > 4 {
		inner := trimmed[2 : len(trimmed)-2]
		if strings.TrimSpace(inner) != "" && !strings.Contains(inner, "**") {
			r.renderHeading(inner)
			return
		}
	}
	if _, ok := readableQuestionHeading(trimmed); ok {
		r.renderHeading(trimmed)
		return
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

func (r *StreamMarkdownRenderer) renderHeading(text string) {
	clean := reBold.ReplaceAllString(text, "$1")
	clean = replaceMathExpressions(clean, prettifyMath)
	clean = reInlineCode.ReplaceAllString(clean, "$1")
	if readable, ok := readableQuestionHeading(clean); ok {
		clean = readable
	}
	_, _ = fmt.Fprintln(r.out, r.style.wrap(ansiBold+ansiTeal, clean))
}

// readableQuestionHeading 仅改善明确题目行首的圈数字，正文步骤与代码/公式由原渲染分支保留。
func readableQuestionHeading(text string) (string, bool) {
	if reQuestionNumber.MatchString(text) {
		return text, true
	}
	match := reCircledQuestion.FindStringSubmatch(text)
	if match == nil {
		return text, false
	}
	body := strings.TrimSpace(match[2])
	if reQuestionNumber.MatchString(body) {
		return body, true
	}
	isQuestion := strings.ContainsAny(body, "？?")
	for _, cue := range []string{"下列哪", "以下哪", "下列说法", "以下说法", "下面代码", "下列代码", "执行下面", "要计算"} {
		isQuestion = isQuestion || strings.HasPrefix(body, cue)
	}
	if !isQuestion {
		return text, false
	}
	number := []rune(match[1])[0]
	var index rune
	switch {
	case number >= '①' && number <= '⑳':
		index = number - '①' + 1
	case number >= '㉑' && number <= '㉟':
		index = number - '㉑' + 21
	case number >= '㊱' && number <= '㊿':
		index = number - '㊱' + 36
	}
	return fmt.Sprintf("第 %d 题  %s", index, body), true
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
		return r.style.wrap(ansiBold+ansiTeal, m[1])
	})
	return out
}
