package owiftfmt

import (
	"strings"
	"unicode"
)

// Format formats Owift source code using canonical 4-space indentation,
// consistent operator/punctuation spacing, canonical import style (no trailing ';'),
// and preserved comments and @objc { ... } raw blocks.
// Format is idempotent: Format(Format(src)) == Format(src).
func Format(src string) string {
	// Normalize CRLF -> LF
	src = strings.ReplaceAll(src, "\r\n", "\n")
	src = strings.ReplaceAll(src, "\r", "\n")

	lines := strings.Split(src, "\n")
	var out []string

	indent := 0
	// Track switch brace depths so `case ...:` / `default:` align with `switch`
	// and their body statements indent one level deeper.
	type switchFrame struct {
		braceDepth int // brace depth inside switch { ... }
		inCase     bool
	}
	var switchStack []switchFrame

	inBlockComment := false
	inRawObjC := false
	rawObjCBraceDepth := 0
	blankRun := 0

	for _, rawLine := range lines {
		// Inside multi-line @objc { ... } block: preserve raw Obj-C content verbatim
		// (only trimming trailing whitespace) while tracking brace depth.
		if inRawObjC {
			trimmedRight := strings.TrimRight(rawLine, " \t")
			delta := countCodeBraces(trimmedRight)
			rawObjCBraceDepth += delta
			if rawObjCBraceDepth <= 0 {
				inRawObjC = false
				rawObjCBraceDepth = 0
				indent--
				if indent < 0 {
					indent = 0
				}
				out = append(out, strings.Repeat("    ", indent)+"}")
				blankRun = 0
				continue
			}
			out = append(out, trimmedRight)
			blankRun = 0
			continue
		}

		trimmed := strings.TrimSpace(rawLine)

		// Inside multi-line /* ... */ block comment
		if inBlockComment {
			out = append(out, strings.Repeat("    ", indent)+trimmed)
			if strings.Contains(trimmed, "*/") {
				inBlockComment = false
			}
			blankRun = 0
			continue
		}

		// Collapse consecutive blank lines to at most 1
		if trimmed == "" {
			if len(out) > 0 && blankRun == 0 {
				out = append(out, "")
				blankRun++
			}
			continue
		}
		blankRun = 0

		// Line comment only
		if strings.HasPrefix(trimmed, "//") {
			curIndent := indent
			if len(switchStack) > 0 && switchStack[len(switchStack)-1].braceDepth == indent && switchStack[len(switchStack)-1].inCase {
				curIndent++
			}
			out = append(out, strings.Repeat("    ", curIndent)+trimmed)
			continue
		}
		if strings.HasPrefix(trimmed, "/*") {
			curIndent := indent
			if len(switchStack) > 0 && switchStack[len(switchStack)-1].braceDepth == indent && switchStack[len(switchStack)-1].inCase {
				curIndent++
			}
			out = append(out, strings.Repeat("    ", curIndent)+trimmed)
			if !strings.Contains(trimmed[2:], "*/") {
				inBlockComment = true
			}
			continue
		}

		// Split trailing // comment if any (outside strings)
		codePart, commentPart := splitTrailingComment(trimmed)
		codePart = strings.TrimSpace(codePart)

		// Detect @objc { start
		if strings.HasPrefix(codePart, "@objc") && strings.Contains(codePart, "{") {
			curIndent := indent
			if len(switchStack) > 0 && switchStack[len(switchStack)-1].braceDepth == indent && switchStack[len(switchStack)-1].inCase {
				curIndent++
			}
			lineStr := strings.Repeat("    ", curIndent) + "@objc {"
			if commentPart != "" {
				lineStr += " " + commentPart
			}
			// Handle single-line @objc { ... }
			delta := countCodeBraces(codePart)
			if delta == 0 {
				out = append(out, strings.Repeat("    ", curIndent)+trimmed)
				continue
			}
			out = append(out, lineStr)
			inRawObjC = true
			rawObjCBraceDepth = delta
			indent++
			continue
		}

		// Count leading closing braces `}` to dedent before emitting this line
		leadingClose := 0
		for _, r := range codePart {
			if r == '}' {
				leadingClose++
			} else if r != ' ' && r != '\t' {
				break
			}
		}
		if leadingClose > 0 {
			for i := 0; i < leadingClose; i++ {
				if len(switchStack) > 0 && switchStack[len(switchStack)-1].braceDepth == indent {
					switchStack = switchStack[:len(switchStack)-1]
				}
				indent--
				if indent < 0 {
					indent = 0
				}
			}
		}

		// Canonical formatting of codePart
		formattedCode := formatCodeLine(codePart)

		// Determine effective indentation for this line (handling switch case/default)
		lineIndent := indent
		isSwitchLabel := isSwitchCaseLabel(formattedCode)
		if len(switchStack) > 0 && switchStack[len(switchStack)-1].braceDepth == indent {
			if isSwitchLabel {
				switchStack[len(switchStack)-1].inCase = true
				if lineIndent > 0 {
					lineIndent--
				}
			}
		}

		lineStr := strings.Repeat("    ", lineIndent) + formattedCode
		if commentPart != "" {
			lineStr += " " + commentPart
		}
		out = append(out, lineStr)

		// Update brace depth for subsequent lines
		netBraces := countCodeBraces(formattedCode) + leadingClose
		if netBraces > 0 {
			isSwitchStart := strings.HasPrefix(formattedCode, "switch ") && strings.HasSuffix(formattedCode, "{")
			indent += netBraces
			if isSwitchStart {
				switchStack = append(switchStack, switchFrame{braceDepth: indent, inCase: false})
			}
		} else if netBraces < 0 {
			// Closing braces later on the same line (rare)
			for i := 0; i < -netBraces; i++ {
				if len(switchStack) > 0 && switchStack[len(switchStack)-1].braceDepth == indent {
					switchStack = switchStack[:len(switchStack)-1]
				}
				indent--
				if indent < 0 {
					indent = 0
				}
			}
		}
	}

	// Trim trailing blank lines and guarantee a single trailing newline
	for len(out) > 0 && out[len(out)-1] == "" {
		out = out[:len(out)-1]
	}
	if len(out) == 0 {
		return ""
	}
	return strings.Join(out, "\n") + "\n"
}

func isSwitchCaseLabel(line string) bool {
	if strings.HasPrefix(line, "default:") {
		return true
	}
	if strings.HasPrefix(line, "case ") && strings.HasSuffix(line, ":") {
		return true
	}
	return false
}

// splitTrailingComment splits a line into code and trailing `// ...` comment, ignoring `//` inside strings.
func splitTrailingComment(line string) (code, comment string) {
	inStr := false
	escaped := false
	for i := 0; i < len(line); i++ {
		ch := line[i]
		if inStr {
			if escaped {
				escaped = false
			} else if ch == '\\' {
				escaped = true
			} else if ch == '"' {
				inStr = false
			}
			continue
		}
		if ch == '"' {
			inStr = true
			continue
		}
		if ch == '/' && i+1 < len(line) && line[i+1] == '/' {
			return strings.TrimRight(line[:i], " \t"), strings.TrimSpace(line[i:])
		}
	}
	return line, ""
}

// countCodeBraces returns (# of '{') - (# of '}') outside string literals and comments.
func countCodeBraces(line string) int {
	inStr := false
	escaped := false
	interpDepth := 0
	delta := 0
	for i := 0; i < len(line); i++ {
		ch := line[i]
		if inStr {
			if escaped {
				escaped = false
			} else if ch == '\\' {
				escaped = true
			} else if ch == '$' && i+1 < len(line) && line[i+1] == '{' {
				interpDepth++
				i++
			} else if ch == '}' && interpDepth > 0 {
				interpDepth--
			} else if ch == '"' && interpDepth == 0 {
				inStr = false
			}
			continue
		}
		if ch == '"' {
			inStr = true
			continue
		}
		if ch == '/' && i+1 < len(line) && line[i+1] == '/' {
			break
		}
		if ch == '{' {
			delta++
		} else if ch == '}' {
			delta--
		}
	}
	return delta
}

type fmtTokKind int

const (
	ftWord fmtTokKind = iota
	ftString
	ftOp
	ftPunct
)

type fmtTok struct {
	kind          fmtTokKind
	text          string
	noSpaceBefore bool
}

// formatCodeLine normalizes whitespace within a single line of Owift code.
func formatCodeLine(line string) string {
	// Canonical import style (P1-7): omit trailing semicolon on `import` declarations
	if strings.HasPrefix(line, "import ") {
		line = strings.TrimRight(strings.TrimSuffix(strings.TrimSpace(line), ";"), " \t")
	}

	toks := lexLineTokens(line)
	if len(toks) == 0 {
		return ""
	}

	// Pre-scan generic `< ... >` regions so `<` / `>` inside generics get no extra spaces.
	isGenericAngle := markGenericAngles(toks)

	var b strings.Builder
	for i, tok := range toks {
		if i > 0 {
			prev := toks[i-1]
			if needSpaceBetween(toks, i-1, i, prev, tok, isGenericAngle) {
				b.WriteByte(' ')
			}
		}
		b.WriteString(tok.text)
	}
	return b.String()
}

func lexLineTokens(line string) []fmtTok {
	var toks []fmtTok
	n := len(line)
	i := 0
	for i < n {
		hadSpace := false
		for i < n && (line[i] == ' ' || line[i] == '\t') {
			hadSpace = true
			i++
		}
		if i >= n {
			break
		}
		noSpace := !hadSpace && len(toks) > 0

		// String literal (including ${...} interpolation)
		if line[i] == '"' {
			start := i
			i++
			escaped := false
			interp := 0
			for i < n {
				c := line[i]
				if escaped {
					escaped = false
					i++
					continue
				}
				if c == '\\' {
					escaped = true
					i++
					continue
				}
				if c == '$' && i+1 < n && line[i+1] == '{' {
					interp++
					i += 2
					continue
				}
				if c == '}' && interp > 0 {
					interp--
					i++
					continue
				}
				if c == '"' && interp == 0 {
					i++
					break
				}
				i++
			}
			toks = append(toks, fmtTok{kind: ftString, text: line[start:i], noSpaceBefore: noSpace})
			continue
		}

		// Identifier / keyword / @directive / number
		if isWordStart(line[i]) {
			start := i
			if line[i] == '@' {
				i++
			}
			for i < n && isWordPart(line[i]) {
				i++
			}
			// Float literal `3.14`
			if unicode.IsDigit(rune(line[start])) && i < n && line[i] == '.' && i+1 < n && unicode.IsDigit(rune(line[i+1])) {
				i++
				for i < n && (isWordPart(line[i]) || line[i] == '+' || line[i] == '-') {
					if (line[i] == '+' || line[i] == '-') && line[i-1] != 'e' && line[i-1] != 'E' {
						break
					}
					i++
				}
			}
			toks = append(toks, fmtTok{kind: ftWord, text: line[start:i], noSpaceBefore: noSpace})
			continue
		}

		// Multi-char operators
		if i+1 < n {
			two := line[i : i+2]
			switch two {
			case "->", "==", "!=", "<=", ">=", "+=", "-=", "*=", "/=", "%=", "&&", "||", "??", "?.":
				toks = append(toks, fmtTok{kind: ftOp, text: two, noSpaceBefore: noSpace})
				i += 2
				continue
			}
		}

		// Single-char punctuation / operator
		ch := line[i : i+1]
		i++
		kind := ftPunct
		switch ch {
		case "=", "+", "-", "*", "/", "%", "<", ">", "!", "&", "|", "^", "~":
			kind = ftOp
		}
		toks = append(toks, fmtTok{kind: kind, text: ch, noSpaceBefore: noSpace})
	}
	return toks
}

func isWordStart(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_' || c == '@'
}

func isWordPart(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_'
}

// markGenericAngles identifies `<` and `>` tokens that delimit generic type parameter/argument lists.
func markGenericAngles(toks []fmtTok) map[int]bool {
	res := make(map[int]bool)
	for i := 0; i < len(toks); i++ {
		if toks[i].text != "<" {
			continue
		}
		// Generic `<` immediately follows a word or export `*` (e.g. `Pair<T>`, `Box*<T>`, `@cSlice<f32>`)
		if i == 0 || (toks[i-1].kind != ftWord && !(toks[i-1].text == "*" && toks[i-1].noSpaceBefore)) {
			continue
		}
		if !toks[i].noSpaceBefore {
			continue
		}
		// Find matching `>` with only type-like tokens inside
		depth := 0
		valid := true
		matchIdx := -1
		for j := i; j < len(toks); j++ {
			t := toks[j].text
			if t == "<" {
				depth++
			} else if t == ">" {
				depth--
				if depth == 0 {
					matchIdx = j
					break
				}
			} else if t == ";" || t == "=" || t == "&&" || t == "||" {
				valid = false
				break
			}
		}
		if valid && matchIdx > i+1 {
			res[i] = true
			res[matchIdx] = true
		}
	}
	return res
}

func needSpaceBetween(toks []fmtTok, prevIdx, curIdx int, prev, cur fmtTok, genAngle map[int]bool) bool {
	p, c := prev.text, cur.text

	// Never space before `,`, `;`, `)`, `]`, `?.`, `?`
	if c == "," || c == ";" || c == ")" || c == "]" || c == "?." || c == "?" {
		return false
	}
	// `.` has space only after control keywords/ops (e.g. `case .ok:`, `return .idle;`)
	if c == "." {
		return isKeywordBeforeExpr(p) || prev.kind == ftOp || p == ","
	}
	// Never space after `(`, `[`, `.`, `?.`
	if p == "(" || p == "[" || p == "." || p == "?." {
		return false
	}
	// Never space before `:` except in `class Foo : Base` / `protocol P : Q` / `enum E : i64`
	if c == ":" {
		if prevIdx > 0 {
			for k := prevIdx - 1; k >= 0; k-- {
				kw := toks[k].text
				if kw == "class" || kw == "protocol" || kw == "enum" {
					return true
				}
				if kw == "func" || kw == "let" || kw == "var" || kw == "(" || kw == "," || kw == "case" {
					break
				}
			}
		}
		return false
	}
	// Always space after `,`, `;`, `:`
	if p == "," || p == ";" || p == ":" {
		return true
	}

	// Generic `<` and `>`
	if genAngle[curIdx] && c == "<" {
		return false
	}
	if genAngle[prevIdx] && p == "<" {
		return false
	}
	if genAngle[curIdx] && c == ">" {
		return false
	}
	if genAngle[prevIdx] && p == ">" {
		if c == "(" {
			return false
		}
		if c == "{" {
			for k := prevIdx - 1; k >= 0; k-- {
				if toks[k].text == "Dict" {
					return false
				}
				if toks[k].text == "object" || toks[k].text == "func" {
					break
				}
			}
			return true
		}
		if genAngle[curIdx] && c == ">" {
			return false
		}
		return true
	}

	// Export suffix `*` attached directly to declaration name: `func foo*`, `object Box*<T>`, `var x*:`
	if c == "*" && cur.noSpaceBefore && prev.kind == ftWord {
		if curIdx+1 < len(toks) {
			next := toks[curIdx+1].text
			if next == "(" || next == "<" || next == ":" || next == "{" || next == "=" {
				return false
			}
		}
	}
	if p == "*" && prev.noSpaceBefore {
		if c == "(" || c == "<" || c == ":" {
			return false
		}
	}

	// Unary `!`, `-`, `&` (inout)
	if p == "!" {
		// Force unwrap `x! + 1` vs unary `!cond`
		if prev.noSpaceBefore && (prevIdx > 0 && (toks[prevIdx-1].kind == ftWord || toks[prevIdx-1].text == ")" || toks[prevIdx-1].text == "]")) {
			return c != "(" && c != "[" && c != "." && c != "?."
		}
		return false
	}
	if c == "!" {
		// Force unwrap has no space before `!`, unary `!` after keyword/op has space
		if prev.kind == ftWord && !isKeywordBeforeExpr(p) {
			return false
		}
		if p == ")" || p == "]" {
			return false
		}
		return true
	}
	if p == "&" && cur.kind == ftWord {
		return false
	}
	if p == "-" && isUnaryMinus(toks, prevIdx) {
		return false
	}

	// `(` after function/type name has no space; after control keyword (`if`, `while`, `return`, `switch`, `guard`, `for`, `case`) has space
	if c == "(" {
		if isKeywordBeforeExpr(p) || p == "->" || prev.kind == ftOp {
			return true
		}
		return false
	}
	// `[` after identifier/expression is indexing (no space); after keyword/op has space
	if c == "[" {
		if isKeywordBeforeExpr(p) || prev.kind == ftOp {
			return true
		}
		return false
	}

	// `{` gets a space before it EXCEPT empty `Dict<K, V>{}`
	if c == "{" {
		if p == ">" && genAngle[prevIdx] {
			// Check if Dict<K, V>{ ... }
			if curIdx+1 < len(toks) && toks[curIdx+1].text == "}" {
				return false
			}
			// Check if preceded by Dict<...>
			for k := prevIdx - 1; k >= 0; k-- {
				if toks[k].text == "Dict" {
					return false
				}
				if toks[k].text == "object" || toks[k].text == "func" {
					break
				}
			}
		}
		return true
	}
	if p == "{" {
		if c == "}" {
			return false
		}
		return true
	}
	if c == "}" {
		return true
	}

	// Binary operators and `->` always have spaces around them
	if prev.kind == ftOp || cur.kind == ftOp {
		return true
	}

	// Word followed by word or string (e.g. `func main`, `let x`, `return "hi"`)
	return true
}

func isKeywordBeforeExpr(w string) bool {
	switch w {
	case "if", "else", "while", "for", "in", "return", "switch", "case", "guard",
		"let", "var", "as", "bitand", "bitor", "xor", "bitnot", "shl", "shr":
		return true
	}
	return false
}

func isUnaryMinus(toks []fmtTok, idx int) bool {
	if idx == 0 {
		return true
	}
	prev := toks[idx-1]
	if prev.kind == ftOp || prev.text == "(" || prev.text == "[" || prev.text == "," || prev.text == ":" || prev.text == "{" {
		return true
	}
	if prev.kind == ftWord && isKeywordBeforeExpr(prev.text) {
		return true
	}
	return false
}
