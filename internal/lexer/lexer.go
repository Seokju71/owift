package lexer

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"owift/internal/diagnostic"
	"owift/internal/token"
)

// rawState represents the 6 states of the @objc { ... } raw scanner (SPEC §4.1).
type rawState int

const (
	rawNormal rawState = iota
	rawLineComment
	rawBlockComment
	rawString
	rawChar
	rawInterp
)

// Lexer tokenizes an Owift source file.
type Lexer struct {
	file string
	src  string
	pos  int // current byte offset
	line int // 1-based line
	col  int // 1-based column (byte-based for ASCII/UTF-8 col)

	diags *diagnostic.Bag

	// String interpolation state stack: each entry tracks open '{' depth inside ${ ... }.
	interpDepths []int
	// Pending tokens queued during string interpolation transitions.
	pending []token.Token

	// Set to true immediately after lexing @objc so the following '{' enters 6-state raw mode.
	pendingRawObjC bool
	// Set while lexing optional @objc(...) boundary contract parentheses.
	objcContractDepth int
}

// New creates a new Lexer for file with source text src.
func New(file, src string, diags *diagnostic.Bag) *Lexer {
	if diags == nil {
		diags = diagnostic.NewBag()
	}
	return &Lexer{
		file:  file,
		src:   src,
		pos:   0,
		line:  1,
		col:   1,
		diags: diags,
	}
}

// Tokenize scans all tokens until EOF.
func (l *Lexer) Tokenize() []token.Token {
	var toks []token.Token
	for {
		tok := l.NextToken()
		toks = append(toks, tok)
		if tok.Kind == token.EOF {
			break
		}
	}
	return toks
}

func (l *Lexer) eof() bool {
	return l.pos >= len(l.src)
}

func (l *Lexer) peek() byte {
	if l.pos >= len(l.src) {
		return 0
	}
	return l.src[l.pos]
}

func (l *Lexer) peekAt(offset int) byte {
	idx := l.pos + offset
	if idx < 0 || idx >= len(l.src) {
		return 0
	}
	return l.src[idx]
}

func (l *Lexer) advance() byte {
	if l.pos >= len(l.src) {
		return 0
	}
	ch := l.src[l.pos]
	l.pos++
	if ch == '\n' {
		l.line++
		l.col = 1
	} else {
		l.col++
	}
	return ch
}

func (l *Lexer) curPos(length int) token.Pos {
	return token.Pos{
		File:   l.file,
		Line:   l.line,
		Col:    l.col,
		Offset: l.pos,
		Length: length,
	}
}

// skipWhitespaceAndComments skips spaces, tabs, newlines, // and /* */ comments.
// Returns true if anything was skipped.
func (l *Lexer) skipWhitespaceAndComments() bool {
	skipped := false
	for !l.eof() {
		ch := l.peek()
		if ch == ' ' || ch == '\t' || ch == '\r' || ch == '\n' {
			l.advance()
			skipped = true
			continue
		}
		if ch == '/' && l.peekAt(1) == '/' {
			skipped = true
			for !l.eof() && l.peek() != '\n' {
				l.advance()
			}
			continue
		}
		if ch == '/' && l.peekAt(1) == '*' {
			skipped = true
			startPos := l.curPos(2)
			l.advance()
			l.advance()
			closed := false
			for !l.eof() {
				if l.peek() == '*' && l.peekAt(1) == '/' {
					l.advance()
					l.advance()
					closed = true
					break
				}
				l.advance()
			}
			if !closed {
				l.diags.Errorf(startPos, "unterminated block comment")
			}
			continue
		}
		break
	}
	return skipped
}

// NextToken returns the next token from the input.
func (l *Lexer) NextToken() token.Token {
	if len(l.pending) > 0 {
		tok := l.pending[0]
		l.pending = l.pending[1:]
		return tok
	}

	skipped := l.skipWhitespaceAndComments()
	noSpace := !skipped && l.pos > 0

	if l.eof() {
		l.pendingRawObjC = false
		return token.Token{
			Kind:          token.EOF,
			Pos:           l.curPos(1),
			NoSpaceBefore: noSpace,
		}
	}

	// If we just saw @objc and now see '{', enter 6-state raw scanner mode.
	if l.pendingRawObjC {
		if l.peek() == '{' && l.objcContractDepth == 0 {
			l.pendingRawObjC = false
			return l.scanRawObjC(noSpace)
		}
		if l.peek() == '(' {
			l.objcContractDepth++
		} else if l.peek() == ')' && l.objcContractDepth > 0 {
			l.objcContractDepth--
		} else if l.objcContractDepth == 0 {
			l.pendingRawObjC = false
		}
	}

	startPos := l.curPos(1)
	ch := l.peek()

	// Closing '}' of an active string interpolation
	if ch == '}' && len(l.interpDepths) > 0 {
		top := len(l.interpDepths) - 1
		if l.interpDepths[top] == 0 {
			l.advance() // consume '}'
			l.interpDepths = l.interpDepths[:top]
			interpEnd := token.Token{
				Kind:          token.INTERP_END,
				Literal:       "}",
				Pos:           startPos,
				NoSpaceBefore: noSpace,
			}
			// Continue scanning the rest of the string literal after '}'
			prevPending := l.pending
			l.pending = nil
			nextSeg := l.scanStringSegment(false)
			newPending := make([]token.Token, 0, 1+len(l.pending)+len(prevPending))
			newPending = append(newPending, nextSeg)
			newPending = append(newPending, l.pending...)
			newPending = append(newPending, prevPending...)
			l.pending = newPending
			return interpEnd
		}
		l.interpDepths[top]--
		l.advance()
		return token.Token{Kind: token.RBRACE, Literal: "}", Pos: startPos, NoSpaceBefore: noSpace}
	}

	if ch == '{' && len(l.interpDepths) > 0 {
		l.interpDepths[len(l.interpDepths)-1]++
		l.advance()
		return token.Token{Kind: token.LBRACE, Literal: "{", Pos: startPos, NoSpaceBefore: noSpace}
	}

	// Byte/C string literal: b"..." (no interpolation, @noarc safe)
	if ch == 'b' && l.peekAt(1) == '"' {
		return l.scanByteString(noSpace)
	}

	// Raw string literal: r"..." (no escapes, no interpolation)
	if ch == 'r' && l.peekAt(1) == '"' {
		return l.scanRawString(noSpace)
	}

	// Identifiers and keywords
	if isIdentStart(ch) {
		return l.scanIdent(noSpace)
	}

	// Numbers
	if ch >= '0' && ch <= '9' {
		return l.scanNumber(noSpace)
	}

	// String literal (with optional ${...} interpolation)
	if ch == '"' {
		return l.scanStringStart(noSpace)
	}

	// @ low-level namespace
	if ch == '@' {
		return l.scanAtKeyword(noSpace)
	}

	// Reject removed shorthand closure params ($0, $1, ...)
	if ch == '$' {
		return l.scanIllegalDollar(noSpace)
	}

	return l.scanOperatorOrPunct(noSpace)
}

func (l *Lexer) scanIdent(noSpace bool) token.Token {
	start := l.pos
	startPos := l.curPos(0)
	for !l.eof() && isIdentPart(l.peek()) {
		l.advance()
	}
	lit := l.src[start:l.pos]
	startPos.Length = len(lit)
	kind := token.LookupIdent(lit)
	return token.Token{
		Kind:          kind,
		Literal:       lit,
		Pos:           startPos,
		NoSpaceBefore: noSpace,
	}
}

func (l *Lexer) scanAtKeyword(noSpace bool) token.Token {
	start := l.pos
	startPos := l.curPos(0)
	l.advance() // consume '@'
	nameStart := l.pos
	for !l.eof() && isIdentPart(l.peek()) {
		l.advance()
	}
	name := l.src[nameStart:l.pos]
	lit := l.src[start:l.pos]
	startPos.Length = len(lit)

	if kind, ok := token.LookupAtKeyword(name); ok {
		if kind == token.AT_OBJC {
			l.pendingRawObjC = true
		}
		return token.Token{
			Kind:          kind,
			Literal:       lit,
			Pos:           startPos,
			NoSpaceBefore: noSpace,
		}
	}

	l.diags.ErrorWithHint(
		startPos,
		fmt.Sprintf("unknown '@%s' directive", name),
		"supported '@' directives are @objc, @noarc, @cPtr, @cSlice, @cStr, @cFn",
	)
	return token.Token{
		Kind:          token.ILLEGAL,
		Literal:       lit,
		Pos:           startPos,
		NoSpaceBefore: noSpace,
	}
}

func (l *Lexer) scanIllegalDollar(noSpace bool) token.Token {
	start := l.pos
	startPos := l.curPos(0)
	l.advance() // consume '$'
	for !l.eof() && isIdentPart(l.peek()) {
		l.advance()
	}
	lit := l.src[start:l.pos]
	startPos.Length = len(lit)
	l.diags.ErrorWithHint(
		startPos,
		fmt.Sprintf("shorthand parameter '%s' is not supported", lit),
		"declare explicit closure parameters instead (e.g. (x: i32) -> i32 { x + 1 })",
	)
	return token.Token{
		Kind:          token.ILLEGAL,
		Literal:       lit,
		Pos:           startPos,
		NoSpaceBefore: noSpace,
	}
}

func (l *Lexer) scanNumber(noSpace bool) token.Token {
	start := l.pos
	startPos := l.curPos(0)
	isFloat := false

	// Prefix: 0x, 0b, 0o
	if l.peek() == '0' {
		next := l.peekAt(1)
		switch next {
		case 'x', 'X':
			l.advance()
			l.advance()
			for !l.eof() && (isHexDigit(l.peek()) || l.peek() == '_') {
				l.advance()
			}
	lit := l.src[start:l.pos]
			startPos.Length = len(lit)
			return token.Token{Kind: token.INT, Literal: lit, Pos: startPos, NoSpaceBefore: noSpace}
		case 'b', 'B':
			l.advance()
			l.advance()
			for !l.eof() && (l.peek() == '0' || l.peek() == '1' || l.peek() == '_') {
				l.advance()
			}
	lit := l.src[start:l.pos]
			startPos.Length = len(lit)
			return token.Token{Kind: token.INT, Literal: lit, Pos: startPos, NoSpaceBefore: noSpace}
		case 'o', 'O':
			l.advance()
			l.advance()
			for !l.eof() && ((l.peek() >= '0' && l.peek() <= '7') || l.peek() == '_') {
				l.advance()
			}
	lit := l.src[start:l.pos]
			startPos.Length = len(lit)
			return token.Token{Kind: token.INT, Literal: lit, Pos: startPos, NoSpaceBefore: noSpace}
		}
	}

	for !l.eof() && ((l.peek() >= '0' && l.peek() <= '9') || l.peek() == '_') {
		l.advance()
	}

	// Fractional part: only if '.' is followed by a digit (so 0..<10 and 0...10 work cleanly)
	if l.peek() == '.' && l.peekAt(1) >= '0' && l.peekAt(1) <= '9' {
		isFloat = true
		l.advance() // consume '.'
		for !l.eof() && ((l.peek() >= '0' && l.peek() <= '9') || l.peek() == '_') {
			l.advance()
		}
	}

	// Exponent part: e/E[+-]?digits
	if l.peek() == 'e' || l.peek() == 'E' {
		isFloat = true
		l.advance()
		if l.peek() == '+' || l.peek() == '-' {
			l.advance()
		}
		for !l.eof() && ((l.peek() >= '0' && l.peek() <= '9') || l.peek() == '_') {
			l.advance()
		}
	}

	// Optional explicit numeric type suffix: f32, f64, i32, i64, u32, u64, ui32, ui64
	rem := l.src[l.pos:]
	for _, suf := range []string{"ui32", "ui64", "f32", "f64", "i32", "i64", "u32", "u64"} {
		if strings.HasPrefix(rem, suf) {
			nextIdx := l.pos + len(suf)
			if nextIdx >= len(l.src) || !isIdentPart(l.src[nextIdx]) {
				for i := 0; i < len(suf); i++ {
					l.advance()
				}
				if suf == "f32" || suf == "f64" {
					isFloat = true
				}
				break
			}
		}
	}

	lit := l.src[start:l.pos]
	startPos.Length = len(lit)
	kind := token.INT
	if isFloat {
		kind = token.FLOAT
	}
	return token.Token{
		Kind:          kind,
		Literal:       lit,
		Pos:           startPos,
		NoSpaceBefore: noSpace,
	}
}

func (l *Lexer) scanRawString(noSpace bool) token.Token {
	startPos := l.curPos(2)
	l.advance() // consume 'r'
	l.advance() // consume opening '"'
	var buf strings.Builder
	closed := false
	for !l.eof() {
		ch := l.advance()
		if ch == '"' {
			closed = true
			break
		}
		buf.WriteByte(ch)
	}
	if !closed {
		l.diags.ErrorfCode(diagnostic.CodeLexError, startPos, "unterminated raw string literal")
	}
	startPos.Length = l.pos - startPos.Offset
	return token.Token{
		Kind:          token.STRING,
		Literal:       buf.String(),
		Pos:           startPos,
		NoSpaceBefore: noSpace,
	}
}

func (l *Lexer) scanByteString(noSpace bool) token.Token {
	startPos := l.curPos(2)
	l.advance() // consume 'b'
	l.advance() // consume opening '"'
	var buf strings.Builder
	closed := false
	for !l.eof() {
		ch := l.advance()
		if ch == '"' {
			closed = true
			break
		}
		if ch == '\\' && !l.eof() {
			esc := l.advance()
			switch esc {
			case 'n':
				buf.WriteByte('\n')
			case 'r':
				buf.WriteByte('\r')
			case 't':
				buf.WriteByte('\t')
			case '\\':
				buf.WriteByte('\\')
			case '"':
				buf.WriteByte('"')
			case '0':
				buf.WriteByte(0)
			default:
				buf.WriteByte(esc)
			}
			continue
		}
		buf.WriteByte(ch)
	}
	if !closed {
		l.diags.ErrorfCode(diagnostic.CodeLexError, startPos, "unterminated byte string literal")
	}
	startPos.Length = l.pos - startPos.Offset
	return token.Token{
		Kind:          token.BYTE_STRING,
		Literal:       buf.String(),
		Pos:           startPos,
		NoSpaceBefore: noSpace,
	}
}

func (l *Lexer) scanStringStart(noSpace bool) token.Token {
	l.advance() // consume opening '"'
	tok := l.scanStringSegment(true)
	tok.NoSpaceBefore = noSpace
	return tok
}

// scanStringSegment scans string text until either closing '"' or interpolation "${".
// If isStart is true, a closing '"' produces STRING and "${" produces STRING_START + queued INTERP_START.
// If isStart is false, a closing '"' produces STRING_END and "${" produces STRING_PART + queued INTERP_START.
func (l *Lexer) scanStringSegment(isStart bool) token.Token {
	startPos := l.curPos(0)
	startOffset := l.pos
	var buf strings.Builder

	for !l.eof() {
		ch := l.peek()
		if ch == '"' {
			l.advance()
			startPos.Length = l.pos - startOffset
			kind := token.STRING_END
			if isStart {
				kind = token.STRING
			}
			return token.Token{Kind: kind, Literal: buf.String(), Pos: startPos}
		}
		if ch == '\n' {
			startPos.Length = l.pos - startOffset
			l.diags.Errorf(startPos, "unterminated string literal")
			return token.Token{Kind: token.ILLEGAL, Literal: buf.String(), Pos: startPos}
		}
		if ch == '\\' {
			l.advance()
			if l.eof() {
				l.diags.Errorf(startPos, "unterminated string escape")
				return token.Token{Kind: token.ILLEGAL, Literal: buf.String(), Pos: startPos}
			}
			esc := l.advance()
			switch esc {
			case 'n':
				buf.WriteByte('\n')
			case 'r':
				buf.WriteByte('\r')
			case 't':
				buf.WriteByte('\t')
			case '\\':
				buf.WriteByte('\\')
			case '"':
				buf.WriteByte('"')
			case '$':
				buf.WriteByte('$')
			case '0':
				buf.WriteByte(0)
			default:
				buf.WriteByte('\\')
				buf.WriteByte(esc)
			}
			continue
		}
		if ch == '$' && l.peekAt(1) == '{' {
			interpPos := l.curPos(2)
			l.advance() // '$'
			l.advance() // '{'
			l.interpDepths = append(l.interpDepths, 0)
			l.pending = append(l.pending, token.Token{
				Kind:    token.INTERP_START,
				Literal: "${",
				Pos:     interpPos,
			})
			startPos.Length = interpPos.Offset - startOffset
			kind := token.STRING_PART
			if isStart {
				kind = token.STRING_START
			}
			return token.Token{Kind: kind, Literal: buf.String(), Pos: startPos}
		}
		buf.WriteByte(l.advance())
	}

	startPos.Length = l.pos - startOffset
	l.diags.Errorf(startPos, "unterminated string literal")
	return token.Token{Kind: token.ILLEGAL, Literal: buf.String(), Pos: startPos}
}

// scanRawObjC implements the 6-state @objc { ... } raw scanner (SPEC §4.1):
// Normal, LineComment, BlockComment, String, Char, Interp.
func (l *Lexer) scanRawObjC(noSpace bool) token.Token {
	startPos := l.curPos(1)
	l.advance() // consume opening '{'
	bodyStart := l.pos

	state := rawNormal
	depth := 1
	interpDepth := 0

	for !l.eof() {
		ch := l.peek()
		switch state {
		case rawNormal:
			if ch == '/' && l.peekAt(1) == '/' {
				l.advance()
				l.advance()
				state = rawLineComment
				continue
			}
			if ch == '/' && l.peekAt(1) == '*' {
				l.advance()
				l.advance()
				state = rawBlockComment
				continue
			}
			if ch == '"' {
				l.advance()
				state = rawString
				continue
			}
			if ch == '\'' {
				l.advance()
				state = rawChar
				continue
			}
			if ch == '$' && l.peekAt(1) == '{' {
				l.advance()
				l.advance()
				interpDepth = 1
				state = rawInterp
				continue
			}
			if ch == '{' {
				depth++
				l.advance()
				continue
			}
			if ch == '}' {
				depth--
				if depth == 0 {
					bodyEnd := l.pos
					l.advance() // consume closing '}'
					rawBody := l.src[bodyStart:bodyEnd]
					startPos.Length = l.pos - startPos.Offset
					return token.Token{
						Kind:          token.RAW_OBJC,
						Literal:       rawBody,
						Pos:           startPos,
						NoSpaceBefore: noSpace,
					}
				}
				l.advance()
				continue
			}
			l.advance()

		case rawLineComment:
			l.advance()
			if ch == '\n' {
				state = rawNormal
			}

		case rawBlockComment:
			if ch == '*' && l.peekAt(1) == '/' {
				l.advance()
				l.advance()
				state = rawNormal
				continue
			}
			l.advance()

		case rawString:
			if ch == '\\' {
				l.advance()
				if !l.eof() {
					l.advance()
				}
				continue
			}
			l.advance()
			if ch == '"' {
				state = rawNormal
			}

		case rawChar:
			if ch == '\\' {
				l.advance()
				if !l.eof() {
					l.advance()
				}
				continue
			}
			l.advance()
			if ch == '\'' {
				state = rawNormal
			}

		case rawInterp:
			if ch == '{' {
				interpDepth++
				l.advance()
				continue
			}
			if ch == '}' {
				interpDepth--
				l.advance()
				if interpDepth == 0 {
					state = rawNormal
				}
				continue
			}
			l.advance()
		}
	}

	startPos.Length = l.pos - startPos.Offset
	l.diags.Errorf(startPos, "unterminated @objc { ... } block")
	return token.Token{
		Kind:          token.ILLEGAL,
		Literal:       l.src[bodyStart:l.pos],
		Pos:           startPos,
		NoSpaceBefore: noSpace,
	}
}

func (l *Lexer) scanOperatorOrPunct(noSpace bool) token.Token {
	startPos := l.curPos(1)
	ch := l.advance()

	makeTok := func(k token.Kind, lit string) token.Token {
		p := startPos
		p.Length = len(lit)
		return token.Token{Kind: k, Literal: lit, Pos: p, NoSpaceBefore: noSpace}
	}

	switch ch {
	case '(':
		return makeTok(token.LPAREN, "(")
	case ')':
		return makeTok(token.RPAREN, ")")
	case '{':
		return makeTok(token.LBRACE, "{")
	case '}':
		return makeTok(token.RBRACE, "}")
	case '[':
		return makeTok(token.LBRACKET, "[")
	case ']':
		return makeTok(token.RBRACKET, "]")
	case ',':
		return makeTok(token.COMMA, ",")
	case ':':
		return makeTok(token.COLON, ":")
	case ';':
		return makeTok(token.SEMICOLON, ";")
	case '+':
		if l.peek() == '=' {
			l.advance()
			return makeTok(token.PLUS_EQ, "+=")
		}
		return makeTok(token.PLUS, "+")
	case '-':
		if l.peek() == '=' {
			l.advance()
			return makeTok(token.MINUS_EQ, "-=")
		}
		if l.peek() == '>' {
			l.advance()
			return makeTok(token.ARROW, "->")
		}
		return makeTok(token.MINUS, "-")
	case '*':
		if l.peek() == '=' {
			l.advance()
			return makeTok(token.STAR_EQ, "*=")
		}
		return makeTok(token.STAR, "*")
	case '/':
		if l.peek() == '=' {
			l.advance()
			return makeTok(token.SLASH_EQ, "/=")
		}
		return makeTok(token.SLASH, "/")
	case '%':
		if l.peek() == '=' {
			l.advance()
			return makeTok(token.PERCENT_EQ, "%=")
		}
		return makeTok(token.PERCENT, "%")
	case '=':
		if l.peek() == '=' {
			l.advance()
			return makeTok(token.EQ, "==")
		}
		return makeTok(token.ASSIGN, "=")
	case '!':
		if l.peek() == '=' {
			l.advance()
			return makeTok(token.NEQ, "!=")
		}
		return makeTok(token.BANG, "!")
	case '<':
		if l.peek() == '=' {
			l.advance()
			return makeTok(token.LTE, "<=")
		}
		if l.peek() == '<' {
			l.advance()
			p := startPos
			p.Length = 2
			l.diags.ErrorWithHint(p, "C bitwise operator '<<' is not allowed", "use keyword 'shl' instead")
			return makeTok(token.ILLEGAL, "<<")
		}
		return makeTok(token.LT, "<")
	case '>':
		if l.peek() == '=' {
			l.advance()
			return makeTok(token.GTE, ">=")
		}
		if l.peek() == '>' && !noSpace {
			l.advance()
			p := startPos
			p.Length = 2
			l.diags.ErrorWithHint(p, "C bitwise operator '>>' is not allowed", "use keyword 'shr' instead")
			return makeTok(token.ILLEGAL, ">>")
		}
		return makeTok(token.GT, ">")
	case '&':
		if l.peek() == '&' {
			l.advance()
			return makeTok(token.AND_AND, "&&")
		}
		if isIdentStart(l.peek()) {
			return makeTok(token.AMP, "&")
		}
		l.diags.ErrorWithHint(startPos, "C bitwise operator '&' is not allowed", "use keyword 'bitand' instead")
		return makeTok(token.ILLEGAL, "&")
	case '|':
		if l.peek() == '|' {
			l.advance()
			return makeTok(token.OR_OR, "||")
		}
		l.diags.ErrorWithHint(startPos, "C bitwise operator '|' is not allowed", "use keyword 'bitor' instead")
		return makeTok(token.ILLEGAL, "|")
	case '^':
		l.diags.ErrorWithHint(startPos, "C bitwise operator '^' is not allowed", "use keyword 'xor' instead")
		return makeTok(token.ILLEGAL, "^")
	case '~':
		l.diags.ErrorWithHint(startPos, "C bitwise operator '~' is not allowed", "use keyword 'bitnot' instead")
		return makeTok(token.ILLEGAL, "~")
	case '?':
		if l.peek() == '?' {
			l.advance()
			return makeTok(token.COALESCE, "??")
		}
		if l.peek() == '.' {
			l.advance()
			return makeTok(token.Q_DOT, "?.")
		}
		return makeTok(token.QUESTION, "?")
	case '.':
		if l.peek() == '.' {
			if l.peekAt(1) == '<' {
				l.advance()
				l.advance()
				return makeTok(token.RANGE_HALF, "..<")
			}
			if l.peekAt(1) == '.' {
				l.advance()
				l.advance()
				return makeTok(token.RANGE_FULL, "...")
			}
		}
		return makeTok(token.DOT, ".")
	}

	// Consume multi-byte UTF-8 rune if needed for cleaner illegal token reporting
	lit := string(ch)
	if ch >= utf8.RuneSelf {
		r, size := utf8.DecodeRuneInString(l.src[l.pos-1:])
		if size > 1 {
			l.pos += size - 1
			l.col += size - 1
			lit = string(r)
		}
	}
	l.diags.Errorf(startPos, "unexpected character %q", lit)
	return makeTok(token.ILLEGAL, lit)
}

func isIdentStart(ch byte) bool {
	return (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || ch == '_'
}

func isIdentPart(ch byte) bool {
	return isIdentStart(ch) || (ch >= '0' && ch <= '9')
}

func isHexDigit(ch byte) bool {
	return (ch >= '0' && ch <= '9') || (ch >= 'a' && ch <= 'f') || (ch >= 'A' && ch <= 'F')
}

// ExtractRawObjCInterpolations extracts `${expr}` variable names from a RAW_OBJC body.
func ExtractRawObjCInterpolations(raw string) []string {
	var out []string
	state := rawNormal
	for i := 0; i < len(raw); i++ {
		ch := raw[i]
		next := byte(0)
		if i+1 < len(raw) {
			next = raw[i+1]
		}
		switch state {
		case rawNormal:
			if ch == '/' && next == '/' {
				i++
				state = rawLineComment
			} else if ch == '/' && next == '*' {
				i++
				state = rawBlockComment
			} else if ch == '"' {
				state = rawString
			} else if ch == '\'' {
				state = rawChar
			} else if ch == '$' && next == '{' {
				i += 2
				start := i
				depth := 1
				for i < len(raw) && depth > 0 {
					if raw[i] == '{' {
						depth++
					} else if raw[i] == '}' {
						depth--
						if depth == 0 {
							break
						}
					}
					i++
				}
				expr := strings.TrimFunc(raw[start:i], unicode.IsSpace)
				if expr != "" {
					out = append(out, expr)
				}
			}
		case rawLineComment:
			if ch == '\n' {
				state = rawNormal
			}
		case rawBlockComment:
			if ch == '*' && next == '/' {
				i++
				state = rawNormal
			}
		case rawString:
			if ch == '\\' {
				i++
			} else if ch == '"' {
				state = rawNormal
			}
		case rawChar:
			if ch == '\\' {
				i++
			} else if ch == '\'' {
				state = rawNormal
			}
		}
	}
	return out
}
