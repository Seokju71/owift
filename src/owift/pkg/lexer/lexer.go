package lexer

import (
	"bytes"

	"owift/pkg/token"
)

// Lexer scans owift source text into a stream of tokens with file/line/column metadata.
type Lexer struct {
	file         string
	input        string
	position     int  // current index in input (points to ch)
	readPosition int  // next index in input
	ch           byte // current byte under examination (0 = EOF)
	line         int
	column       int
}

// New creates a new Lexer for the given filename and source text.
func New(file, input string) *Lexer {
	l := &Lexer{
		file:   file,
		input:  input,
		line:   1,
		column: 0,
	}
	l.readChar()
	return l
}

func (l *Lexer) readChar() {
	if l.readPosition >= len(l.input) {
		l.ch = 0
	} else {
		l.ch = l.input[l.readPosition]
	}
	l.position = l.readPosition
	l.readPosition++
	if l.ch == '\n' {
		// Line increment happens when advancing past '\n', so keep column tracking
		// accurate for the newline token itself and reset on the character after it.
	}
	l.column++
}

func (l *Lexer) advance() {
	if l.ch == '\n' {
		l.line++
		l.column = 0
	}
	l.readChar()
}

func (l *Lexer) peekChar() byte {
	if l.readPosition >= len(l.input) {
		return 0
	}
	return l.input[l.readPosition]
}

func (l *Lexer) currentPos() token.Position {
	return token.Position{
		File:   l.file,
		Line:   l.line,
		Column: l.column,
	}
}

func (l *Lexer) skipWhitespaceAndComments() {
	for {
		// Skip horizontal whitespace and carriage returns (preserve '\n' as NEWLINE).
		for l.ch == ' ' || l.ch == '\t' || l.ch == '\r' {
			l.advance()
		}
		// Single-line comment // ...
		if l.ch == '/' && l.peekChar() == '/' {
			for l.ch != '\n' && l.ch != 0 {
				l.advance()
			}
			continue
		}
		// Block comment /* ... */
		if l.ch == '/' && l.peekChar() == '*' {
			l.advance() // '/'
			l.advance() // '*'
			for l.ch != 0 {
				if l.ch == '*' && l.peekChar() == '/' {
					l.advance() // '*'
					l.advance() // '/'
					break
				}
				l.advance()
			}
			continue
		}
		break
	}
}

// NextToken scans and returns the next token from the source input.
func (l *Lexer) NextToken() token.Token {
	l.skipWhitespaceAndComments()

	pos := l.currentPos()

	switch l.ch {
	case 0:
		return token.Token{Type: token.EOF, Literal: "", Pos: pos}
	case '\n':
		l.advance()
		return token.Token{Type: token.NEWLINE, Literal: "\n", Pos: pos}
	case '=':
		if l.peekChar() == '=' {
			l.advance()
			l.advance()
			return token.Token{Type: token.EQ, Literal: "==", Pos: pos}
		}
		l.advance()
		return token.Token{Type: token.ASSIGN, Literal: "=", Pos: pos}
	case '+':
		l.advance()
		return token.Token{Type: token.PLUS, Literal: "+", Pos: pos}
	case '-':
		if l.peekChar() == '>' {
			l.advance()
			l.advance()
			return token.Token{Type: token.ARROW, Literal: "->", Pos: pos}
		}
		l.advance()
		return token.Token{Type: token.MINUS, Literal: "-", Pos: pos}
	case '*':
		l.advance()
		return token.Token{Type: token.ASTERISK, Literal: "*", Pos: pos}
	case '/':
		l.advance()
		return token.Token{Type: token.SLASH, Literal: "/", Pos: pos}
	case '%':
		l.advance()
		return token.Token{Type: token.PERCENT, Literal: "%", Pos: pos}
	case '!':
		if l.peekChar() == '=' {
			l.advance()
			l.advance()
			return token.Token{Type: token.NOT_EQ, Literal: "!=", Pos: pos}
		}
		l.advance()
		return token.Token{Type: token.BANG, Literal: "!", Pos: pos}
	case '<':
		if l.peekChar() == '=' {
			l.advance()
			l.advance()
			return token.Token{Type: token.LTE, Literal: "<=", Pos: pos}
		}
		l.advance()
		return token.Token{Type: token.LT, Literal: "<", Pos: pos}
	case '>':
		if l.peekChar() == '=' {
			l.advance()
			l.advance()
			return token.Token{Type: token.GTE, Literal: ">=", Pos: pos}
		}
		l.advance()
		return token.Token{Type: token.GT, Literal: ">", Pos: pos}
	case '&':
		if l.peekChar() == '&' {
			l.advance()
			l.advance()
			return token.Token{Type: token.AND, Literal: "&&", Pos: pos}
		}
		l.advance()
		return token.Token{Type: token.AMP, Literal: "&", Pos: pos}
	case '|':
		if l.peekChar() == '|' {
			l.advance()
			l.advance()
			return token.Token{Type: token.OR, Literal: "||", Pos: pos}
		}
		l.advance()
		return token.Token{Type: token.PIPE, Literal: "|", Pos: pos}
	case '@':
		return l.readAtDirective(pos)
	case ',':
		l.advance()
		return token.Token{Type: token.COMMA, Literal: ",", Pos: pos}
	case ':':
		l.advance()
		return token.Token{Type: token.COLON, Literal: ":", Pos: pos}
	case ';':
		l.advance()
		return token.Token{Type: token.SEMICOLON, Literal: ";", Pos: pos}
	case '.':
		l.advance()
		return token.Token{Type: token.DOT, Literal: ".", Pos: pos}
	case '?':
		l.advance()
		return token.Token{Type: token.QUESTION, Literal: "?", Pos: pos}
	case '(':
		l.advance()
		return token.Token{Type: token.LPAREN, Literal: "(", Pos: pos}
	case ')':
		l.advance()
		return token.Token{Type: token.RPAREN, Literal: ")", Pos: pos}
	case '{':
		l.advance()
		return token.Token{Type: token.LBRACE, Literal: "{", Pos: pos}
	case '}':
		l.advance()
		return token.Token{Type: token.RBRACE, Literal: "}", Pos: pos}
	case '[':
		l.advance()
		return token.Token{Type: token.LBRACKET, Literal: "[", Pos: pos}
	case ']':
		l.advance()
		return token.Token{Type: token.RBRACKET, Literal: "]", Pos: pos}
	case '"':
		lit, ok := l.readString()
		if !ok {
			return token.Token{Type: token.ILLEGAL, Literal: lit, Pos: pos}
		}
		return token.Token{Type: token.STRING, Literal: lit, Pos: pos}
	default:
		if isIdentStart(l.ch) {
			lit := l.readIdentifier()
			return token.Token{
				Type:    token.LookupIdent(lit),
				Literal: lit,
				Pos:     pos,
			}
		}
		if isDigit(l.ch) {
			lit, isFloat := l.readNumber()
			tokType := token.INT
			if isFloat {
				tokType = token.FLOAT
			}
			return token.Token{Type: tokType, Literal: lit, Pos: pos}
		}
		ch := l.ch
		l.advance()
		return token.Token{Type: token.ILLEGAL, Literal: string(ch), Pos: pos}
	}
}

func (l *Lexer) readIdentifier() string {
	start := l.position
	for isIdentPart(l.ch) {
		l.advance()
	}
	return l.input[start:l.position]
}

func (l *Lexer) readNumber() (string, bool) {
	start := l.position
	isFloat := false
	for isDigit(l.ch) {
		l.advance()
	}
	if l.ch == '.' && isDigit(l.peekChar()) {
		isFloat = true
		l.advance() // '.'
		for isDigit(l.ch) {
			l.advance()
		}
	}
	return l.input[start:l.position], isFloat
}

func (l *Lexer) readString() (string, bool) {
	var buf bytes.Buffer
	l.advance() // skip opening '"'
	for l.ch != 0 && l.ch != '"' && l.ch != '\n' {
		if l.ch == '\\' {
			l.advance()
			switch l.ch {
			case 'n':
				buf.WriteByte('\n')
			case 't':
				buf.WriteByte('\t')
			case 'r':
				buf.WriteByte('\r')
			case '"':
				buf.WriteByte('"')
			case '\\':
				buf.WriteByte('\\')
			case '$':
				buf.WriteString("\\$")
			case 0:
				return buf.String(), false
			default:
				buf.WriteByte('\\')
				buf.WriteByte(l.ch)
			}
			l.advance()
			continue
		}
		buf.WriteByte(l.ch)
		l.advance()
	}
	if l.ch != '"' {
		return buf.String(), false
	}
	l.advance() // skip closing '"'
	return buf.String(), true
}

func isIdentStart(ch byte) bool {
	return (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || ch == '_'
}

func isIdentPart(ch byte) bool {
	return isIdentStart(ch) || isDigit(ch)
}

func isDigit(ch byte) bool {
	return ch >= '0' && ch <= '9'
}

// readAtDirective scans `@objc { ... }`, `@objc( ... )`, and `@objc_top { ... }`
// using delimiter balancing while ignoring delimiters inside string literals and comments.
func (l *Lexer) readAtDirective(pos token.Position) token.Token {
	l.advance() // skip '@'
	if !isIdentStart(l.ch) {
		return token.Token{Type: token.ILLEGAL, Literal: "@", Pos: pos}
	}
	name := l.readIdentifier()
	if name != "objc" && name != "objc_top" {
		return token.Token{Type: token.ILLEGAL, Literal: "@" + name, Pos: pos}
	}

	// Skip horizontal whitespace (and newlines for block forms) before delimiter.
	for l.ch == ' ' || l.ch == '\t' || l.ch == '\r' || l.ch == '\n' {
		l.advance()
	}

	if name == "objc" && l.ch == '(' {
		raw, ok := l.readBalanced('(', ')')
		if !ok {
			return token.Token{Type: token.ILLEGAL, Literal: "@objc(", Pos: pos}
		}
		return token.Token{Type: token.OBJC_EXPR, Literal: raw, Pos: pos}
	}

	if l.ch != '{' {
		return token.Token{Type: token.ILLEGAL, Literal: "@" + name, Pos: pos}
	}

	raw, ok := l.readBalanced('{', '}')
	if !ok {
		return token.Token{Type: token.ILLEGAL, Literal: "@" + name, Pos: pos}
	}
	if name == "objc_top" {
		return token.Token{Type: token.OBJC_TOP, Literal: raw, Pos: pos}
	}
	return token.Token{Type: token.OBJC_BLOCK, Literal: raw, Pos: pos}
}

func (l *Lexer) readBalanced(openCh, closeCh byte) (string, bool) {
	l.advance() // consume opening delimiter
	start := l.position
	depth := 1

	for l.ch != 0 && depth > 0 {
		// Skip single-line comment // ...
		if l.ch == '/' && l.peekChar() == '/' {
			for l.ch != '\n' && l.ch != 0 {
				l.advance()
			}
			continue
		}
		// Skip block comment /* ... */
		if l.ch == '/' && l.peekChar() == '*' {
			l.advance()
			l.advance()
			for l.ch != 0 {
				if l.ch == '*' && l.peekChar() == '/' {
					l.advance()
					l.advance()
					break
				}
				l.advance()
			}
			continue
		}
		// Skip C / Objective-C string literal "..." or @"..."
		if l.ch == '"' {
			l.advance()
			for l.ch != 0 && l.ch != '"' {
				if l.ch == '\\' {
					l.advance()
				}
				l.advance()
			}
			if l.ch == '"' {
				l.advance()
			}
			continue
		}
		if l.ch == openCh {
			depth++
			l.advance()
			continue
		}
		if l.ch == closeCh {
			depth--
			if depth == 0 {
				raw := l.input[start:l.position]
				l.advance() // consume closing delimiter
				return raw, true
			}
			l.advance()
			continue
		}
		l.advance()
	}

	return "", false
}
