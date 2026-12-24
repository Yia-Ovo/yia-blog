package terminal

import (
	"strings"
)

// 按完整命令边界查表替换，避免 \le 吞掉 \left、\ne 吞掉 \neg、\in 吞掉 \int。
var mathWordCommands = map[string]string{
	"displaystyle":       "",
	"textstyle":          "",
	"scriptstyle":        "",
	"longrightarrow":     "→",
	"longleftarrow":      "←",
	"Longleftrightarrow": "⇔",
	"leftrightarrow":     "↔",
	"Leftrightarrow":     "⇔",
	"Rightarrow":         "⇒",
	"Leftarrow":          "⇐",
	"rightarrow":         "→",
	"leftarrow":          "←",
	"implies":            "⇒",
	"iff":                "⇔",
	"subseteq":           "⊆",
	"supseteq":           "⊇",
	"subset":             "⊂",
	"supset":             "⊃",
	"emptyset":           "∅",
	"varnothing":         "∅",
	"notin":              "∉",
	"forall":             "∀",
	"exists":             "∃",
	"partial":            "∂",
	"nabla":              "∇",
	"infty":              "∞",
	"approx":             "≈",
	"equiv":              "≡",
	"propto":             "∝",
	"cdots":              "…",
	"ldots":              "…",
	"dots":               "…",
	"times":              "×",
	"cdot":               "·",
	"div":                "÷",
	"leq":                "≤",
	"geq":                "≥",
	"neq":                "≠",
	"le":                 "≤",
	"ge":                 "≥",
	"ne":                 "≠",
	"pm":                 "±",
	"mp":                 "∓",
	"to":                 "→",
	"in":                 "∈",
	"cup":                "∪",
	"cap":                "∩",
	"land":               "∧",
	"lor":                "∨",
	"neg":                "¬",
	"sim":                "~",
	"langle":             "⟨",
	"rangle":             "⟩",
	"lfloor":             "⌊",
	"rfloor":             "⌋",
	"lceil":              "⌈",
	"rceil":              "⌉",
	"left":               "",
	"right":              "",
	"qquad":              "  ",
	"quad":               " ",
	"alpha":              "α",
	"beta":               "β",
	"gamma":              "γ",
	"delta":              "δ",
	"epsilon":            "ε",
	"varepsilon":         "ε",
	"theta":              "θ",
	"lambda":             "λ",
	"mu":                 "μ",
	"pi":                 "π",
	"rho":                "ρ",
	"sigma":              "σ",
	"tau":                "τ",
	"phi":                "φ",
	"omega":              "ω",
	"Gamma":              "Γ",
	"Delta":              "Δ",
	"Theta":              "Θ",
	"Lambda":             "Λ",
	"Pi":                 "Π",
	"Sigma":              "Σ",
	"Phi":                "Φ",
	"Psi":                "Ψ",
	"Omega":              "Ω",
	"sum":                "∑",
	"prod":               "∏",
	"int":                "∫",
	"log":                "log",
	"ln":                 "ln",
	"exp":                "exp",
	"lim":                "lim",
	"max":                "max",
	"min":                "min",
	"arg":                "arg",
	"sin":                "sin",
	"cos":                "cos",
	"tan":                "tan",
	"mod":                "mod",
	"Pr":                 "Pr",
}

var mathSymbolReplacer = strings.NewReplacer(
	`\,`, " ",
	`\;`, " ",
	`\:`, " ",
	`\!`, "",
	`\ `, " ",
	`\%`, "%",
	`\_`, "_",
	`\&`, "&",
	`\{`, "\uE001",
	`\}`, "\uE002",
)

var mathUnwrapCommands = []string{
	`\operatorname`,
	`\textbf`,
	`\textit`,
	`\textrm`,
	`\texttt`,
	`\mathbf`,
	`\mathrm`,
	`\mathit`,
	`\mathsf`,
	`\mathcal`,
	`\mathbb`,
	`\overline`,
	`\underline`,
	`\widehat`,
	`\widetilde`,
	`\boxed`,
	`\text`,
	`\hat`,
	`\bar`,
	`\vec`,
	`\tilde`,
}

var mathFracCommands = []string{`\dfrac`, `\tfrac`, `\frac`}

func readBraceGroup(s string, pos int) (content string, next int, ok bool) {
	for pos < len(s) && (s[pos] == ' ' || s[pos] == '\t') {
		pos++
	}
	if pos >= len(s) || s[pos] != '{' {
		return "", pos, false
	}
	depth := 0
	start := pos + 1
	for i := pos; i < len(s); i++ {
		if s[i] == '\\' && i+1 < len(s) {
			i++
			continue
		}
		if s[i] == '{' {
			depth++
		} else if s[i] == '}' {
			depth--
			if depth == 0 {
				return s[start:i], i + 1, true
			}
		}
	}
	return "", pos, false
}

func isCommandBoundary(s string, end int) bool {
	if end >= len(s) {
		return true
	}
	ch := s[end]
	return !((ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z'))
}

func needsMathParens(expr string) bool {
	t := strings.TrimSpace(expr)
	if t == "" {
		return false
	}
	// 已被最外层成对括号包裹的表达式无需再套一层。
	if strings.HasPrefix(t, "(") && strings.HasSuffix(t, ")") {
		depth := 0
		balancedOuter := true
		for i := 0; i < len(t); i++ {
			if t[i] == '(' {
				depth++
			} else if t[i] == ')' {
				depth--
				if depth == 0 && i < len(t)-1 {
					balancedOuter = false
					break
				}
			}
		}
		if balancedOuter {
			return false
		}
	}
	depth := 0
	for _, r := range t {
		switch r {
		case '(', '[', '{':
			depth++
		case ')', ']', '}':
			if depth > 0 {
				depth--
			}
		case '+', '-', '×', '÷', '/', ' ':
			if depth == 0 {
				return true
			}
		}
	}
	return false
}

func wrapMathPart(expr string) string {
	t := strings.TrimSpace(expr)
	if needsMathParens(t) {
		return "(" + t + ")"
	}
	return t
}

func expandMathFractions(s string) string {
	for {
		replaced := false
		for _, cmd := range mathFracCommands {
			idx := 0
			for idx < len(s) {
				pos := strings.Index(s[idx:], cmd)
				if pos < 0 {
					break
				}
				pos += idx
				endCmd := pos + len(cmd)
				if !isCommandBoundary(s, endCmd) {
					idx = endCmd
					continue
				}
				num, afterNum, ok1 := readBraceGroup(s, endCmd)
				den, afterDen, ok2 := readBraceGroup(s, afterNum)
				if !ok1 || !ok2 {
					idx = endCmd
					continue
				}
				prettyNum := prettifyMath(num)
				prettyDen := prettifyMath(den)
				piece := wrapMathPart(prettyNum) + " / " + wrapMathPart(prettyDen)
				s = s[:pos] + piece + s[afterDen:]
				replaced = true
				break
			}
			if replaced {
				break
			}
		}
		if !replaced {
			return s
		}
	}
}

func expandMathRoots(s string) string {
	const cmd = `\sqrt`
	idx := 0
	for idx < len(s) {
		pos := strings.Index(s[idx:], cmd)
		if pos < 0 {
			return s
		}
		pos += idx
		endCmd := pos + len(cmd)
		if !isCommandBoundary(s, endCmd) {
			idx = endCmd
			continue
		}
		cursor := endCmd
		prefix := "√"
		if cursor < len(s) && s[cursor] == '[' {
			if closeIdx := strings.IndexByte(s[cursor:], ']'); closeIdx > 0 {
				deg := strings.TrimSpace(s[cursor+1 : cursor+closeIdx])
				if deg != "" {
					prefix = deg + "√"
				}
				cursor += closeIdx + 1
			}
		}
		inner, after, ok := readBraceGroup(s, cursor)
		if !ok {
			s = s[:pos] + "√" + s[endCmd:]
			idx = pos + len("√")
			continue
		}
		body := prettifyMath(inner)
		if needsMathParens(body) {
			body = "(" + body + ")"
		}
		replacement := prefix + body
		s = s[:pos] + replacement + s[after:]
		idx = pos + len(replacement)
	}
	return s
}

func unwrapMathFormatting(s string) string {
	for {
		replaced := false
		for _, cmd := range mathUnwrapCommands {
			idx := 0
			for idx < len(s) {
				pos := strings.Index(s[idx:], cmd)
				if pos < 0 {
					break
				}
				pos += idx
				endCmd := pos + len(cmd)
				if !isCommandBoundary(s, endCmd) {
					idx = endCmd
					continue
				}
				inner, after, ok := readBraceGroup(s, endCmd)
				if !ok {
					idx = endCmd
					continue
				}
				s = s[:pos] + inner + s[after:]
				replaced = true
				break
			}
			if replaced {
				break
			}
		}
		if !replaced {
			return s
		}
	}
}

func formatMathScripts(s string) string {
	var out strings.Builder
	out.Grow(len(s))
	for i := 0; i < len(s); i++ {
		if (s[i] == '^' || s[i] == '_') && i+1 < len(s) {
			op := s[i]
			if s[i+1] == '{' {
				if inner, after, ok := readBraceGroup(s, i+1); ok {
					clean := strings.TrimSpace(prettifyMath(inner))
					if op == '^' && clean == "2" {
						out.WriteString("²")
					} else if op == '^' && clean == "3" {
						out.WriteString("³")
					} else if needsMathParens(clean) {
						out.WriteByte(op)
						out.WriteByte('(')
						out.WriteString(clean)
						out.WriteByte(')')
					} else {
						out.WriteByte(op)
						out.WriteString(clean)
					}
					i = after - 1
					continue
				}
			} else if op == '^' && (s[i+1] == '2' || s[i+1] == '3') && (i+2 >= len(s) || s[i+2] < '0' || s[i+2] > '9') {
				if s[i+1] == '2' {
					out.WriteString("²")
				} else {
					out.WriteString("³")
				}
				i++
				continue
			}
		}
		out.WriteByte(s[i])
	}
	return out.String()
}

func prettifyMath(expr string) string {
	s := strings.TrimSpace(expr)
	s = unwrapMathFormatting(s)
	s = expandMathFractions(s)
	s = expandMathRoots(s)
	s = formatMathScripts(s)
	s = mathSymbolReplacer.Replace(s)
	// 按完整命令边界查表替换；未收录的 \cmd 去掉反斜杠只保留词面。
	s = reRemainingLatex.ReplaceAllStringFunc(s, func(tok string) string {
		name := tok[1:]
		if mapped, ok := mathWordCommands[name]; ok {
			return mapped
		}
		return name
	})
	s = strings.ReplaceAll(s, "{", "")
	s = strings.ReplaceAll(s, "}", "")
	s = strings.ReplaceAll(s, "\uE001", "{")
	s = strings.ReplaceAll(s, "\uE002", "}")
	s = reMathSpaces.ReplaceAllString(s, " ")
	return strings.TrimSpace(s)
}
