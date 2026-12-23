package token

import "fmt"

// Kind identifies the lexical category of a token.
type Kind int

const (
	ILLEGAL Kind = iota
	EOF

	// Identifiers and literals
	IDENT
	INT
	FLOAT
	STRING       // plain string literal without interpolation
	BYTE_STRING  // b"..." static ROM C string (@cStr)
	STRING_START // opening segment before first ${
	STRING_PART  // middle segment between } and next ${
	STRING_END   // closing segment after last }
	INTERP_START // ${
	INTERP_END   // } closing an interpolation
	RAW_OBJC     // body of @objc { ... } scanned by 6-state raw scanner

	// Operators & Delimiters
	PLUS        // +
	MINUS       // -
	STAR        // * (binary multiply OR export suffix right after decl ident)
	SLASH       // /
	PERCENT     // %
	ASSIGN      // =
	PLUS_EQ     // +=
	MINUS_EQ    // -=
	STAR_EQ     // *=
	SLASH_EQ    // /=
	PERCENT_EQ  // %=
	EQ          // ==
	NEQ         // !=
	LT          // <
	LTE         // <=
	GT          // >
	GTE         // >=
	AND_AND     // &&
	AMP         // & (unary inout address-of)
	OR_OR       // ||
	BANG        // !
	QUESTION    // ?
	Q_DOT       // ?.
	COALESCE    // ??
	RANGE_HALF  // ..<
	RANGE_FULL  // ...
	ARROW       // ->
	LPAREN      // (
	RPAREN      // )
	LBRACE      // {
	RBRACE      // }
	LBRACKET    // [
	RBRACKET    // ]
	COMMA       // ,
	COLON       // :
	SEMICOLON   // ;
	DOT         // .

	// @ low-level namespace tokens
	AT_OBJC  // @objc
	AT_NOARC // @noarc
	AT_CPTR   // @cPtr
	AT_CSLICE // @cSlice
	AT_CARRAY // @cArray
	AT_CSTR   // @cStr
	AT_CFN   // @cFn
	AT_SEL       // @sel
	AT_AVAILABLE // @available
	AT_EFFECT    // @effect
	AT_LINK      // @link
	AT_EXPORT    // @export

	// Hard keywords (36)
	FUNC
	LET
	VAR
	CLASS
	OBJECT
	PROTOCOL
	ENUM
	CASE
	SWITCH
	DEFAULT
	MUTATING
	INOUT
	OVERRIDE
	DEFER
	EXTERN
	AS
	IN
	IF
	ELSE
	GUARD
	FOR
	WHILE
	RETURN
	BREAK
	CONTINUE
	NIL
	TRUE
	FALSE
	SELF       // self
	SELF_TYPE  // Self
	SUPER
	WEAK
	UNOWNED
	IMPORT
	BITAND
	BITOR
	XOR
	BITNOT
	SHL
	SHR
	TRY
)

var kindNames = map[Kind]string{
	ILLEGAL:      "ILLEGAL",
	EOF:          "EOF",
	IDENT:        "IDENT",
	INT:          "INT",
	FLOAT:        "FLOAT",
	STRING:       "STRING",
	BYTE_STRING:  "BYTE_STRING",
	STRING_START: "STRING_START",
	STRING_PART:  "STRING_PART",
	STRING_END:   "STRING_END",
	INTERP_START: "${",
	INTERP_END:   "}",
	RAW_OBJC:     "RAW_OBJC",
	PLUS:         "+",
	MINUS:        "-",
	STAR:         "*",
	SLASH:        "/",
	PERCENT:      "%",
	ASSIGN:       "=",
	PLUS_EQ:      "+=",
	MINUS_EQ:     "-=",
	STAR_EQ:      "*=",
	SLASH_EQ:     "/=",
	PERCENT_EQ:   "%=",
	EQ:           "==",
	NEQ:          "!=",
	LT:           "<",
	LTE:          "<=",
	GT:           ">",
	GTE:          ">=",
	AND_AND:      "&&",
	AMP:          "&",
	OR_OR:        "||",
	BANG:         "!",
	QUESTION:     "?",
	Q_DOT:        "?.",
	COALESCE:     "??",
	RANGE_HALF:   "..<",
	RANGE_FULL:   "...",
	ARROW:        "->",
	LPAREN:       "(",
	RPAREN:       ")",
	LBRACE:       "{",
	RBRACE:       "}",
	LBRACKET:     "[",
	RBRACKET:     "]",
	COMMA:        ",",
	COLON:        ":",
	SEMICOLON:    ";",
	DOT:          ".",
	AT_OBJC:      "@objc",
	AT_NOARC:     "@noarc",
	AT_CPTR:      "@cPtr",
	AT_CSLICE:    "@cSlice",
	AT_CSTR:      "@cStr",
	AT_CFN:       "@cFn",
	AT_SEL:       "@sel",
	AT_AVAILABLE: "@available",
	AT_EFFECT:    "@effect",
	AT_LINK:      "@link",
	AT_EXPORT:    "@export",
	FUNC:         "fn",
	LET:          "let",
	VAR:          "var",
	CLASS:        "class",
	OBJECT:       "object",
	PROTOCOL:     "protocol",
	ENUM:         "enum",
	CASE:         "case",
	SWITCH:       "switch",
	DEFAULT:      "default",
	MUTATING:     "mutating",
	INOUT:        "inout",
	OVERRIDE:     "override",
	DEFER:        "defer",
	EXTERN:       "extern",
	AS:           "as",
	IN:           "in",
	IF:           "if",
	ELSE:         "else",
	GUARD:        "guard",
	FOR:          "for",
	WHILE:        "while",
	RETURN:       "return",
	BREAK:        "break",
	CONTINUE:     "continue",
	NIL:          "nil",
	TRUE:         "true",
	FALSE:        "false",
	SELF:         "self",
	SELF_TYPE:    "Self",
	SUPER:        "super",
	WEAK:         "weak",
	UNOWNED:      "unowned",
	IMPORT:       "import",
	BITAND:       "bitand",
	BITOR:        "bitor",
	XOR:          "xor",
	BITNOT:       "bitnot",
	SHL:          "shl",
	SHR:          "shr",
	TRY:          "try",
}

func (k Kind) String() string {
	if s, ok := kindNames[k]; ok {
		return s
	}
	return fmt.Sprintf("Kind(%d)", int(k))
}

var keywords = map[string]Kind{
	"fn":       FUNC,
	"let":      LET,
	"var":      VAR,
	"class":    CLASS,
	"object":   OBJECT,
	"protocol": PROTOCOL,
	"enum":     ENUM,
	"case":     CASE,
	"switch":   SWITCH,
	"default":  DEFAULT,
	"mutating": MUTATING,
	"inout":    INOUT,
	"override": OVERRIDE,
	"defer":    DEFER,
	"extern":   EXTERN,
	"as":       AS,
	"in":       IN,
	"if":       IF,
	"else":     ELSE,
	"guard":    GUARD,
	"for":      FOR,
	"while":    WHILE,
	"return":   RETURN,
	"break":    BREAK,
	"continue": CONTINUE,
	"nil":      NIL,
	"true":     TRUE,
	"false":    FALSE,
	"self":     SELF,
	"Self":     SELF_TYPE,
	"super":    SUPER,
	"weak":     WEAK,
	"unowned":  UNOWNED,
	"import":   IMPORT,
	"bitand":   BITAND,
	"bitor":    BITOR,
	"xor":      XOR,
	"bitnot":   BITNOT,
	"shl":      SHL,
	"shr":      SHR,
	"try":      TRY,
}

var atKeywords = map[string]Kind{
	"objc":  AT_OBJC,
	"noarc": AT_NOARC,
	"cPtr":   AT_CPTR,
	"cSlice": AT_CSLICE,
	"cArray": AT_CARRAY,
	"cStr":   AT_CSTR,
	"cFn":   AT_CFN,
	"sel":       AT_SEL,
	"available": AT_AVAILABLE,
	"effect":    AT_EFFECT,
	"link":      AT_LINK,
	"export":    AT_EXPORT,
}

var softTypeNames = map[string]string{
	"i8":     "i8",
	"ui8":    "ui8",
	"i16":    "i16",
	"ui16":   "ui16",
	"i32":    "i32",
	"ui32":   "ui32",
	"i64":    "i64",
	"ui64":   "ui64",
	"isize":  "isize",
	"usize":  "usize",
	"f32":    "f32",
	"f64":    "f64",
	"bool":   "bool",
	"String": "String",
	"void":   "void",
	"Dict":   "Dict",
	"Set":    "Set",
	// Soft aliases
	"Void":   "void",
	"int":    "isize",
	"uint":   "usize",
	"float":  "f32",
	"double": "f64",
}

// LookupIdent returns the keyword Kind if ident is a hard keyword, else IDENT.
func LookupIdent(ident string) Kind {
	if k, ok := keywords[ident]; ok {
		return k
	}
	return IDENT
}

// LookupAtKeyword returns the @-namespace token Kind for name (without leading '@').
func LookupAtKeyword(name string) (Kind, bool) {
	k, ok := atKeywords[name]
	return k, ok
}

// CanonicalSoftType resolves a soft type name or alias (e.g. "int" -> "isize").
func CanonicalSoftType(name string) (string, bool) {
	canon, ok := softTypeNames[name]
	return canon, ok
}

// IsSoftTypeName reports whether name is a built-in soft type or alias.
func IsSoftTypeName(name string) bool {
	_, ok := softTypeNames[name]
	return ok
}

// Pos represents a source location with 1-based line and column.
type Pos struct {
	File   string
	Line   int
	Col    int
	Offset int
	Length int
}

func (p Pos) String() string {
	if p.File == "" {
		return fmt.Sprintf("%d:%d", p.Line, p.Col)
	}
	return fmt.Sprintf("%s:%d:%d", p.File, p.Line, p.Col)
}

// Token is a single lexical unit produced by the lexer.
type Token struct {
	Kind    Kind
	Literal string
	Pos     Pos
	// NoSpaceBefore is true when this token immediately follows the previous token
	// with no intervening whitespace or comments (used for export suffix `*` adjacency).
	NoSpaceBefore bool
}
