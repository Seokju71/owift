package lexer

import (
	"testing"

	"owift/pkg/token"
)

func TestNextTokenBasicAndPositions(t *testing.T) {
	input := `// header comment
let a = 10
var pi = 3.14
let msg = "Hi ${a}" /* inline */
print(a + 2 * 3)
`
	tests := []struct {
		typ  token.TokenType
		lit  string
		line int
		col  int
	}{
		{token.NEWLINE, "\n", 1, 18},
		{token.LET, "let", 2, 1},
		{token.IDENT, "a", 2, 5},
		{token.ASSIGN, "=", 2, 7},
		{token.INT, "10", 2, 9},
		{token.NEWLINE, "\n", 2, 11},
		{token.VAR, "var", 3, 1},
		{token.IDENT, "pi", 3, 5},
		{token.ASSIGN, "=", 3, 8},
		{token.FLOAT, "3.14", 3, 10},
		{token.NEWLINE, "\n", 3, 14},
		{token.LET, "let", 4, 1},
		{token.IDENT, "msg", 4, 5},
		{token.ASSIGN, "=", 4, 9},
		{token.STRING, "Hi ${a}", 4, 11},
		{token.NEWLINE, "\n", 4, 33},
		{token.IDENT, "print", 5, 1},
		{token.LPAREN, "(", 5, 6},
		{token.IDENT, "a", 5, 7},
		{token.PLUS, "+", 5, 9},
		{token.INT, "2", 5, 11},
		{token.ASTERISK, "*", 5, 13},
		{token.INT, "3", 5, 15},
		{token.RPAREN, ")", 5, 16},
		{token.NEWLINE, "\n", 5, 17},
		{token.EOF, "", 6, 1},
	}

	l := New("test.ow", input)
	for i, tt := range tests {
		tok := l.NextToken()
		if tok.Type != tt.typ || tok.Literal != tt.lit {
			t.Fatalf("token[%d] = (%s, %q), want (%s, %q)", i, tok.Type, tok.Literal, tt.typ, tt.lit)
		}
		if tok.Pos.File != "test.ow" || tok.Pos.Line != tt.line || tok.Pos.Column != tt.col {
			t.Errorf("token[%d] pos = %s, want test.ow:%d:%d", i, tok.Pos.String(), tt.line, tt.col)
		}
	}
}

func TestObjCBlockBraceBalancing(t *testing.T) {
	input := `@objc {
    if (YES) {
        NSLog(@"brace } inside string"); // brace } inside comment
    }
}
let after = 1
`
	l := New("objc.ow", input)
	tok := l.NextToken()
	if tok.Type != token.OBJC_BLOCK {
		t.Fatalf("got token type %s, want OBJC_BLOCK", tok.Type)
	}
	if tok.Pos.Line != 1 || tok.Pos.Column != 1 {
		t.Errorf("unexpected OBJC_BLOCK pos: %s", tok.Pos.String())
	}
	// Next non-newline token should be LET
	tok = l.NextToken()
	if tok.Type == token.NEWLINE {
		tok = l.NextToken()
	}
	if tok.Type != token.LET {
		t.Fatalf("expected LET after @objc block, got %s (%q)", tok.Type, tok.Literal)
	}
}
