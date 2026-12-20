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
