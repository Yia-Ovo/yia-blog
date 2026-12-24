package terminal

import (
	"bytes"
	"strings"
	"testing"
)

func TestStreamMarkdownRendererFormatsMarkdownAndMath(t *testing.T) {
	var buf bytes.Buffer
	r := NewStreamMarkdownRenderer(&buf, true, "cc")
	r.WriteDelta("### **第 84 题**\n在排序中 $O(n \\log n)$ 与 `1` 相比，**正确**的是：\n")
	r.WriteDelta("A. 归并排序稳定\n```go\nfmt.Println(1)\n```\n")
	r.Flush()

	out := buf.String()
	if strings.Contains(out, "**") {
		t.Fatalf("expected raw bold markers stripped, got %q", out)
	}
	if strings.Contains(out, "$O(") || strings.Contains(out, `\log`) {
		t.Fatalf("expected inline math prettified, got %q", out)
	}
	if !strings.Contains(out, "O(n log n)") {
		t.Fatalf("expected prettified math O(n log n), got %q", out)
	}
	if !strings.Contains(out, "fmt.Println(1)") || !strings.Contains(out, "┌─ go") {
		t.Fatalf("expected fenced code block formatted, got %q", out)
	}
	if !strings.Contains(out, "\x1b[") {
		t.Fatalf("expected ANSI escape sequences when color=true, got %q", out)
	}
}

func TestStreamMarkdownRendererPlainWhenColorDisabled(t *testing.T) {
	var buf bytes.Buffer
	r := NewStreamMarkdownRenderer(&buf, false, "cc")
	r.WriteDelta("**加粗** 和 `code` 和 $O(n \\log n)$")
	r.Flush()

	out := buf.String()
	if strings.Contains(out, "\x1b[") {
		t.Fatalf("expected no ANSI codes when color=false, got %q", out)
	}
	if !strings.Contains(out, "加粗 和 code 和 O(n log n)") {
		t.Fatalf("unexpected plain output: %q", out)
	}
}

func TestStyleHelperAntigravityCLIColors(t *testing.T) {
	s := StyleHelper{Color: true}
	user := s.UserTurnLine("mobile", 26, "查看功能权限")
	if !strings.Contains(user, ansiSkyBlue) || !strings.Contains(user, "> 查看功能权限") || !strings.Contains(user, "手机 #26") {
		t.Fatalf("unexpected user line: %q", user)
	}
	tool := s.ToolLine("Explored", "2 files (render.go, ai.css)")
	if !strings.Contains(tool, ansiSage+"● ") || !strings.Contains(tool, ansiGold) || !strings.Contains(tool, "(2 files (render.go, ai.css))") {
		t.Fatalf("unexpected tool line: %q", tool)
	}
}

func TestStreamMarkdownRendererPrettifiesLatexFractionsAndBlockMath(t *testing.T) {
	var buf bytes.Buffer
	src := strings.Join([]string{
		`$$\text{F1} = \frac{2 \times P \times R}{P + R}$$`,
		`$$\text{F1} = \frac{2 \times 0.80 \times 0.20}{0.80 + 0.20} = \frac{0.32}{1.00} = \mathbf{0.32}$$`,
		`- 算术平均数 $(0.80 + 0.20) \div 2 = 0.50$`,
		`- 欧氏距离 $\sqrt{a^2 + b^2} \leq c$`,
	}, "\n")
	RenderMarkdownBlock(&buf, false, "cc", src)
	out := buf.String()

	for _, forbidden := range []string{`$`, `\text`, `\frac`, `\mathbf`, `\div`, `\leq`, `\sqrt`} {
		if strings.Contains(out, forbidden) {
			t.Fatalf("expected %q removed from rendered math, got:\n%s", forbidden, out)
		}
	}
	for _, want := range []string{
		"F1 = (2 × P × R) / (P + R)",
		"F1 = (2 × 0.80 × 0.20) / (0.80 + 0.20) = 0.32 / 1.00 = 0.32",
		"(0.80 + 0.20) ÷ 2 = 0.50",
		"√(a² + b²) ≤ c",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("expected %q in rendered math, got:\n%s", want, out)
		}
	}
}

func TestStreamMarkdownRendererMathBoundariesCodeAndCurrency(t *testing.T) {
	var buf bytes.Buffer
	src := strings.Join([]string{
		`集合 $A = \{1, 2\}$，积分 $\left(\int_0^1 x dx\right) \land \neg p$`,
		"代码 `$PATH` and `$HOME` 与价格 $5 and $10 不应被当公式。",
		`\]`,
		`普通正文保持不变。`,
	}, "\n")
	RenderMarkdownBlock(&buf, false, "cc", src)
	out := buf.String()

	for _, want := range []string{
		"A = {1, 2}",
		"(∫_0^1 x dx) ∧ ¬ p",
		"$PATH and $HOME",
		"$5 and $10",
		"普通正文保持不变。",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("expected %q in output, got:\n%s", want, out)
		}
	}
	for _, bad := range []string{"≤ft", "≠g", "∈t"} {
		if strings.Contains(out, bad) {
			t.Fatalf("prefix collision %q found in output:\n%s", bad, out)
		}
	}
}

func TestStreamMarkdownRendererHighlightsStandaloneBoldInlineBoldAndOptions(t *testing.T) {
	var buf bytes.Buffer
	src := strings.Join([]string{
		"**第 116 题｜单选（程序基础：Python 字典计数读码）**",
		"下列说法**正确**的有哪些？包含**A**和**B**两处加粗。",
		"A. 选项一",
		"B. 选项二",
	}, "\n")
	RenderMarkdownBlock(&buf, true, "cc", src)
	out := buf.String()

	if !strings.Contains(out, ansiBold+ansiOrchid+"第 116 题｜单选（程序基础：Python 字典计数读码）"+ansiReset) {
		t.Fatalf("expected standalone bold title in orchid purple, got:\n%q", out)
	}
	if !strings.Contains(out, ansiBold+ansiTeal+"正确"+ansiReset) {
		t.Fatalf("expected inline bold keyword in cool teal, got:\n%q", out)
	}
	if !strings.Contains(out, ansiBold+ansiTeal+"A"+ansiReset) || !strings.Contains(out, ansiBold+ansiTeal+"B"+ansiReset) {
		t.Fatalf("expected multi-bold line to keep inline teal highlighting, got:\n%q", out)
	}
	if !strings.Contains(out, ansiBold+ansiSage+"A."+ansiReset) || !strings.Contains(out, ansiBold+ansiSage+"B."+ansiReset) {
		t.Fatalf("expected choice labels A./B. in sage green, got:\n%q", out)
	}
}

func TestStreamMarkdownRendererCleanStyleMode(t *testing.T) {
	var buf bytes.Buffer
	RenderMarkdownBlockWithStyle(&buf, true, "cc", true, "重点是**最小权限**与**零光污染**。")
	out := buf.String()
	if !strings.Contains(out, ansiBold+ansiWhite+ansiUnder+"最小权限"+ansiReset) {
		t.Fatalf("expected clean style inline bold in white underline, got:\n%q", out)
	}
	if strings.Contains(out, ansiTeal) {
		t.Fatalf("expected clean style to omit teal highlight, got:\n%q", out)
	}

	t.Setenv("YIA_CLI_STYLE", "clean")
	var envBuf bytes.Buffer
	RenderMarkdownBlock(&envBuf, true, "cc", "支持**素雅切换**。")
	if !strings.Contains(envBuf.String(), ansiBold+ansiWhite+ansiUnder+"素雅切换"+ansiReset) {
		t.Fatalf("expected YIA_CLI_STYLE=clean to enable clean style by default, got:\n%q", envBuf.String())
	}
}

func TestParseStyleCommand(t *testing.T) {
	next, ok, usage := parseStyleCommand([]string{"/style"}, false)
	if !ok || !next || usage != "" {
		t.Fatalf("expected toggle to clean, got next=%v ok=%v usage=%q", next, ok, usage)
	}
	next, ok, _ = parseStyleCommand([]string{"/style", "vivid"}, true)
	if !ok || next {
		t.Fatalf("expected explicit vivid, got next=%v ok=%v", next, ok)
	}
	next, ok, _ = parseStyleCommand([]string{"/style", "clean"}, false)
	if !ok || !next {
		t.Fatalf("expected explicit clean, got next=%v ok=%v", next, ok)
	}
	next, ok, usage = parseStyleCommand([]string{"/style", "unknown"}, true)
	if ok || !next || !strings.Contains(usage, "/style") {
		t.Fatalf("expected usage hint without changing state, got next=%v ok=%v usage=%q", next, ok, usage)
	}
}
