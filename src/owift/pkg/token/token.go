package token

import "fmt"

// TokenType identifies the lexical category of a token.
type TokenType string

// Position records the exact source location of a token or AST node.
type Position struct {
	File   string
	Line   int
	Column int
}

// String formats Position as file:line:column.
func (p Position) String() string {
	if p.File == "" {
		return fmt.Sprintf("%d:%d", p.Line, p.Column)
	}
	return fmt.Sprintf("%s:%d:%d", p.File, p.Line, p.Column)
}

// Token represents a single lexical unit produced by the lexer.
type Token struct {
	Type    TokenType
	Literal string
	Pos     Position
}

const (
	ILLEGAL TokenType = "ILLEGAL"
	EOF     TokenType = "EOF"
	NEWLINE TokenType = "NEWLINE"

	// Identifiers and literals
	IDENT      TokenType = "IDENT"
	INT        TokenType = "INT"
	FLOAT      TokenType = "FLOAT"
	STRING     TokenType = "STRING"
	OBJC_BLOCK TokenType = "OBJC_BLOCK"
	OBJC_TOP   TokenType = "OBJC_TOP"
	OBJC_EXPR  TokenType = "OBJC_EXPR"

	// Operators
	ASSIGN   TokenType = "="
	PLUS     TokenType = "+"
	MINUS    TokenType = "-"
	ASTERISK TokenType = "*"
	SLASH    TokenType = "/"
	PERCENT  TokenType = "%"
	BANG     TokenType = "!"
	AMP      TokenType = "&"
	PIPE     TokenType = "|"

	EQ     TokenType = "=="
	NOT_EQ TokenType = "!="
	LT     TokenType = "<"
	GT     TokenType = ">"
	LTE    TokenType = "<="
	GTE    TokenType = ">="
	AND    TokenType = "&&"
	OR     TokenType = "||"
	ARROW  TokenType = "->"

	// Delimiters
	COMMA     TokenType = ","
	COLON     TokenType = ":"
	SEMICOLON TokenType = ";"
	DOT       TokenType = "."
	QUESTION  TokenType = "?"
	LPAREN    TokenType = "("
	RPAREN    TokenType = ")"
	LBRACE    TokenType = "{"
	RBRACE    TokenType = "}"
	LBRACKET  TokenType = "["
	RBRACKET  TokenType = "]"

	// Keywords
	LET      TokenType = "LET"
	VAR      TokenType = "VAR"
	TRUE     TokenType = "TRUE"
	FALSE    TokenType = "FALSE"
	NIL      TokenType = "NIL"
	FUNC     TokenType = "FUNC"
	RETURN   TokenType = "RETURN"
	IF       TokenType = "IF"
	ELSE     TokenType = "ELSE"
	FOR      TokenType = "FOR"
	IN       TokenType = "IN"
	BREAK    TokenType = "BREAK"
	CONTINUE TokenType = "CONTINUE"
	CLASS    TokenType = "CLASS"
	WEAK     TokenType = "WEAK"
	SELF     TokenType = "SELF"
	SUPER    TokenType = "SUPER"
	IMPORT   TokenType = "IMPORT"
	ENUM     TokenType = "ENUM"
	CASE     TokenType = "CASE"
)

var keywords = map[string]TokenType{
	"let":      LET,
	"var":      VAR,
	"true":     TRUE,
	"false":    FALSE,
	"nil":      NIL,
	"func":     FUNC,
	"return":   RETURN,
	"if":       IF,
	"else":     ELSE,
	"for":      FOR,
	"in":       IN,
	"break":    BREAK,
	"continue": CONTINUE,
	"class":    CLASS,
	"weak":     WEAK,
	"self":     SELF,
	"super":    SUPER,
	"import":   IMPORT,
	"enum":     ENUM,
	"case":     CASE,
}

// LookupIdent returns the keyword TokenType if ident is a reserved keyword,
// or IDENT otherwise.
func LookupIdent(ident string) TokenType {
	if tok, ok := keywords[ident]; ok {
		return tok
	}
	return IDENT
}
