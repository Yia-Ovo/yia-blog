package terminal

import (
	"bytes"
	"os"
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

	if !strings.Contains(out, ansiBold+ansiTeal+"第 116 题｜单选（程序基础：Python 字典计数读码）"+ansiReset) {
		t.Fatalf("expected standalone bold title in web teal, got:\n%q", out)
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

func TestStreamMarkdownRendererIgnoresLegacyCleanStyle(t *testing.T) {
	var buf bytes.Buffer
	RenderMarkdownBlockWithStyle(&buf, true, "cc", true, "重点是**最小权限**与**零光污染**。")
	out := buf.String()
	if !strings.Contains(out, ansiBold+ansiTeal+"最小权限"+ansiReset) || strings.Contains(out, ansiWhite+ansiUnder) {
		t.Fatalf("expected fixed teal even through legacy clean API, got:\n%q", out)
	}

	t.Setenv("YIA_CLI_STYLE", "clean")
	var envBuf bytes.Buffer
	RenderMarkdownBlock(&envBuf, true, "cc", "支持**素雅切换**。")
	if DefaultCleanStyle() || !strings.Contains(envBuf.String(), ansiBold+ansiTeal+"素雅切换"+ansiReset) {
		t.Fatalf("expected legacy environment not to change fixed teal, got:\n%q", envBuf.String())
	}
}

func TestStyleHelperWebPaletteAndFallback(t *testing.T) {
	for _, test := range []struct {
		code, rgb string
	}{
		{ansiTeal, "\x1b[38;2;103;216;198m"},
		{ansiSkyBlue, "\x1b[38;2;121;184;255m"},
		{ansiIceBlue, "\x1b[38;2;121;184;255m"},
		{ansiSage, "\x1b[38;2;135;215;135m"},
	} {
		if got := (StyleHelper{Color: true, TrueColor: true}).wrap(ansiBold+test.code, "原文"); got != ansiBold+test.rgb+"原文"+ansiReset {
			t.Fatalf("unexpected web RGB color: %q", got)
		}
		if got := (StyleHelper{Color: true}).wrap(test.code, "原文"); got != test.code+"原文"+ansiReset {
			t.Fatalf("unknown terminals must retain 256-color fallback: %q", got)
		}
		if got := (StyleHelper{TrueColor: true}).wrap(test.code, "原文"); got != "原文" {
			t.Fatalf("disabled color must not emit RGB escapes: %q", got)
		}
	}
}

func TestTerminalColorCapabilityAndNoColor(t *testing.T) {
	t.Setenv("NO_COLOR", "")
	t.Setenv("WT_SESSION", "")
	t.Setenv("TERM_PROGRAM", "")
	t.Setenv("TERM", "xterm-256color")
	t.Setenv("FORCE_COLOR", "1")
	t.Setenv("COLORTERM", "truecolor")
	if !ShouldUseTrueColor(os.Stdout) {
		t.Fatal("known RGB terminal must use the web palette")
	}
	t.Setenv("COLORTERM", "")
	if ShouldUseTrueColor(os.Stdout) {
		t.Fatal("unknown RGB capability must use the 256-color palette")
	}
	t.Setenv("COLORTERM", "truecolor")
	t.Setenv("NO_COLOR", "1")
	if ShouldUseColor(os.Stdout) || ShouldUseTrueColor(os.Stdout) {
		t.Fatal("NO_COLOR must disable all terminal color capabilities")
	}
}

func TestStreamMarkdownRendererReadableQuestionNumbers(t *testing.T) {
	for _, test := range []struct{ input, want string }{
		{"**① 下面代码的结果是多少？**", "第 1 题  下面代码的结果是多少？"},
		{"### ② 下面代码中，南京对应的结果是多少？", "第 2 题  下面代码中，南京对应的结果是多少？"},
		{"③ 要计算金额的平均值，应该写哪句？", "第 3 题  要计算金额的平均值，应该写哪句？"},
		{"⑳ 下列说法正确的是：", "第 20 题  下列说法正确的是："},
		{"㉑ 以下哪项成立？", "第 21 题  以下哪项成立？"},
		{"㊿ 以下哪项成立？", "第 50 题  以下哪项成立？"},
		{"**第 165 题｜单选**", "第 165 题｜单选"},
		{"① 第 165 题｜单选", "第 165 题｜单选"},
	} {
		t.Run(test.input, func(t *testing.T) {
			var full, streamed bytes.Buffer
			RenderMarkdownBlock(&full, true, "sol", test.input)
			renderer := NewStreamMarkdownRenderer(&streamed, true, "sol")
			for index := 0; index < len(test.input); index++ {
				renderer.WriteDelta(test.input[index : index+1])
			}
			renderer.Flush()
			if full.String() != streamed.String() {
				t.Fatalf("split streaming and history differ:\n%q\n%q", full.String(), streamed.String())
			}
			if !strings.Contains(full.String(), ansiBold+ansiTeal+test.want+ansiReset) {
				t.Fatalf("question number must be readable and teal: %q", full.String())
			}
			var plain bytes.Buffer
			RenderMarkdownBlock(&plain, false, "sol", test.input)
			if plain.String() != test.want+"\n" {
				t.Fatalf("plain terminal must retain readable question label: %q", plain.String())
			}
		})
	}
}

func TestStreamMarkdownRendererKeepsCircledStepsCodeAndMath(t *testing.T) {
	source := strings.Join([]string{
		"① 初始化变量", "**② 检查输入**", "正文中的③ 下面代码的结果是多少？不作为题头。",
		"```text", "④ 下面代码的结果是多少？", "```", "`⑤ 下列哪项成立？`",
		"$$", "⑥ 下列哪项成立？", "$$", "\\[", "⑦ 下列哪项成立？", "\\]",
	}, "\n")
	var buf bytes.Buffer
	RenderMarkdownBlock(&buf, false, "sol", source)
	if strings.Contains(buf.String(), "第 ") {
		t.Fatalf("steps, code and math must not become question labels: %q", buf.String())
	}
	for _, want := range []string{"① 初始化变量", "② 检查输入", "正文中的③", "④ 下面代码", "⑤ 下列哪项", "⑥ 下列哪项", "⑦ 下列哪项"} {
		if !strings.Contains(buf.String(), want) {
			t.Fatalf("original circled content missing: %s\n%s", want, buf.String())
		}
	}
}
