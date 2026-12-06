package lexer

import (
	"strings"
	"testing"

	"owift/internal/diagnostic"
	"owift/internal/token"
)

func TestLexerBitwiseRejectionAndKeywords(t *testing.T) {
	src := `let x = a shl 2 bitand 0xFF bitor (bitnot c xor d);`
	bag := diagnostic.NewBag()
	toks := New("bit.ow", src, bag).Tokenize()
	if bag.HasErrors() {
		t.Fatalf("unexpected errors: %v", bag.Err())
	}
	wantKinds := []token.Kind{
		token.LET, token.IDENT, token.ASSIGN,
		token.IDENT, token.SHL, token.INT, token.BITAND, token.INT,
		token.BITOR, token.LPAREN, token.BITNOT, token.IDENT, token.XOR, token.IDENT, token.RPAREN,
		token.SEMICOLON, token.EOF,
	}
	if len(toks) != len(wantKinds) {
		t.Fatalf("len(toks) = %d, want %d", len(toks), len(wantKinds))
	}
	for i, w := range wantKinds {
		if toks[i].Kind != w {
			t.Fatalf("tok[%d] = %v (%q), want %v", i, toks[i].Kind, toks[i].Literal, w)
		}
	}

	// C bitwise symbols must be rejected in normal mode
	badSrc := `a & b | c ^ ~d << 1 >> 2`
	badBag := diagnostic.NewBag()
	New("bad_bit.ow", badSrc, badBag).Tokenize()
	if len(badBag.Diagnostics()) != 6 {
		t.Fatalf("got %d diagnostics for 6 C bitwise ops, want 6:\n%v", len(badBag.Diagnostics()), badBag.Err())
	}
}

func TestLexerStringInterpolation(t *testing.T) {
	src := `"hello ${name}, sum=${a + b}!"`
	bag := diagnostic.NewBag()
	toks := New("interp.ow", src, bag).Tokenize()
	if bag.HasErrors() {
		t.Fatalf("unexpected errors: %v", bag.Err())
	}
	wantKinds := []token.Kind{
		token.STRING_START,
		token.INTERP_START, token.IDENT, token.INTERP_END,
		token.STRING_PART,
		token.INTERP_START, token.IDENT, token.PLUS, token.IDENT, token.INTERP_END,
		token.STRING_END,
		token.EOF,
	}
	if len(toks) != len(wantKinds) {
		t.Fatalf("len(toks) = %d, want %d", len(toks), len(wantKinds))
	}
	for i, w := range wantKinds {
		if toks[i].Kind != w {
			t.Fatalf("tok[%d] = %v (%q), want %v", i, toks[i].Kind, toks[i].Literal, w)
		}
	}
	if toks[0].Literal != "hello " || toks[4].Literal != ", sum=" || toks[10].Literal != "!" {
		t.Fatalf("unexpected string segments: %q, %q, %q", toks[0].Literal, toks[4].Literal, toks[10].Literal)
	}
}

func TestLexerSixStateRawObjC(t *testing.T) {
	src := `@objc {
    // comment with } brace
    /* block comment with } and { */
    NSString *s = @"literal with } and \"}";
    char c = '}';
    int x = (${val} & 0xFF) << 2;
    if (x > 0) { NSLog(@"%d", x); }
}`
	bag := diagnostic.NewBag()
	toks := New("raw.ow", src, bag).Tokenize()
	if bag.HasErrors() {
		t.Fatalf("unexpected errors: %v", bag.Err())
	}
	if len(toks) != 3 || toks[0].Kind != token.AT_OBJC || toks[1].Kind != token.RAW_OBJC || toks[2].Kind != token.EOF {
		t.Fatalf("unexpected tokens: %+v", toks)
	}
	if !strings.Contains(toks[1].Literal, `NSLog(@"%d", x);`) {
		t.Fatalf("raw body truncated prematurely:\n%s", toks[1].Literal)
	}
	interps := ExtractRawObjCInterpolations(toks[1].Literal)
	if len(interps) != 1 || interps[0] != "val" {
		t.Fatalf("ExtractRawObjCInterpolations = %v, want [val]", interps)
	}
}

func TestLexerExportStarAdjacency(t *testing.T) {
	src := `func add*(a: i32) -> i32; let x = a * b;`
	bag := diagnostic.NewBag()
	toks := New("star.ow", src, bag).Tokenize()
	if bag.HasErrors() {
		t.Fatalf("unexpected errors: %v", bag.Err())
	}
	// toks[0]=func, toks[1]=add, toks[2]=* (NoSpaceBefore=true)
	if toks[2].Kind != token.STAR || !toks[2].NoSpaceBefore {
		t.Fatalf("expected adjacent STAR after add, got %+v", toks[2])
	}
	// Binary multiply '*' has spaces around it -> NoSpaceBefore=false
	foundMul := false
	for i := 3; i < len(toks); i++ {
		if toks[i].Kind == token.STAR {
			foundMul = true
			if toks[i].NoSpaceBefore {
				t.Fatalf("expected spaced binary STAR to have NoSpaceBefore=false")
			}
		}
	}
	if !foundMul {
		t.Fatalf("did not find binary multiply STAR")
	}
}

func TestLexerRangesAndNumericDots(t *testing.T) {
	src := `0..<10 0...10 3.14 t._0 t.0`
	bag := diagnostic.NewBag()
	toks := New("range.ow", src, bag).Tokenize()
	if bag.HasErrors() {
		t.Fatalf("unexpected errors: %v", bag.Err())
	}
	want := []token.Kind{
		token.INT, token.RANGE_HALF, token.INT,
		token.INT, token.RANGE_FULL, token.INT,
		token.FLOAT,
		token.IDENT, token.DOT, token.IDENT,
		token.IDENT, token.DOT, token.INT,
		token.EOF,
	}
	if len(toks) != len(want) {
		t.Fatalf("len(toks) = %d, want %d", len(toks), len(want))
	}
	for i, w := range want {
		if toks[i].Kind != w {
			t.Fatalf("tok[%d] = %v (%q), want %v", i, toks[i].Kind, toks[i].Literal, w)
		}
	}
}
