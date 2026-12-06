package parser

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"owift/internal/ast"
	"owift/internal/diagnostic"
	"owift/internal/token"
)

func TestParseValidFixtures(t *testing.T) {
	fixtures := []string{
		"01_pipeline.ow",
		"02_types_interp.ow",
		"03_bitwise_ops.ow",
		"04_func_tuple_err.ow",
		"05_class_protocol.ow",
		"06_object_value.ow",
		"08_closure_block.ow",
		"09_defer_enum.ow",
	}

	for _, name := range fixtures {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join("..", "..", "testdata", name)
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("read %s: %v", path, err)
			}
			bag := diagnostic.NewBag()
			file := Parse(name, string(data), bag)
			if bag.HasErrors() {
				rendered := bag.Render(map[string]string{name: string(data)})
				t.Fatalf("unexpected parse errors in %s:\n%s", name, rendered)
			}
			if file == nil || len(file.Decls) == 0 {
				t.Fatalf("expected declarations in %s", name)
			}
		})
	}
}

func TestParseNegativeErrorFixture(t *testing.T) {
	path := filepath.Join("..", "..", "testdata", "14_negative_error.ow")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	bag := diagnostic.NewBag()
	Parse("14_negative_error.ow", string(data), bag)
	if !bag.HasErrors() {
		t.Fatalf("expected diagnostics for 14_negative_error.ow, got none")
	}

	rendered := bag.Render(map[string]string{"14_negative_error.ow": string(data)})
	expectedSubstrings := []string{
		"module alias must be at least 2 characters",
		"wildcard import 'import *' is not supported",
		"'using' directive is not supported",
		"export suffix '*' is not allowed in local declaration",
		"export suffix '*' is not allowed in expressions",
		"numeric tuple member access '.0' is forbidden",
		"chained comparison operators are not allowed",
		"ternary operator '? :' is not supported",
		"ambiguous empty dictionary literal '[:]' is not supported",
		"nested optional type '??' is not supported",
		"C bitwise operator '&' is not allowed",
		"shorthand parameter '$0' is not supported",
		"unexpected ';' after defer block",
	}
	for _, want := range expectedSubstrings {
		if !strings.Contains(rendered, want) {
			t.Errorf("missing expected diagnostic %q in output:\n%s", want, rendered)
		}
	}
}

func TestPrattPrecedenceAndAssociativity(t *testing.T) {
	src := `func p() -> Void {
		let r1 = a as i32 + b;
		let r2 = a shl 2 bitand 0xFF;
		let r3 = a ?? b ?? c;
		let r4 = bitnot -x;
	}`
	bag := diagnostic.NewBag()
	f := Parse("prec.ow", src, bag)
	if bag.HasErrors() {
		t.Fatalf("unexpected errors: %v", bag.Err())
	}
	fn := f.Decls[0].(*ast.FuncDecl)

	// r1: (a as i32) + b
	r1 := fn.Body.Stmts[0].(*ast.VarDecl).Init.(*ast.BinaryExpr)
	if r1.Op != token.PLUS {
		t.Fatalf("r1 top op = %v, want PLUS", r1.Op)
	}
	if _, ok := r1.Left.(*ast.CastExpr); !ok {
		t.Fatalf("r1.Left = %T, want *ast.CastExpr", r1.Left)
	}

	// r2: (a shl 2) bitand 0xFF (left-associative Level 4)
	r2 := fn.Body.Stmts[1].(*ast.VarDecl).Init.(*ast.BinaryExpr)
	if r2.Op != token.BITAND {
		t.Fatalf("r2 top op = %v, want BITAND", r2.Op)
	}
	r2Left := r2.Left.(*ast.BinaryExpr)
	if r2Left.Op != token.SHL {
		t.Fatalf("r2.Left op = %v, want SHL", r2Left.Op)
	}

	// r3: a ?? (b ?? c) (right-associative Level 10)
	r3 := fn.Body.Stmts[2].(*ast.VarDecl).Init.(*ast.BinaryExpr)
	if r3.Op != token.COALESCE {
		t.Fatalf("r3 top op = %v, want COALESCE", r3.Op)
	}
	if _, ok := r3.Right.(*ast.BinaryExpr); !ok {
		t.Fatalf("r3.Right = %T, want *ast.BinaryExpr (right-assoc ??)", r3.Right)
	}

	// r4: bitnot (-x) (right-associative Level 2)
	r4 := fn.Body.Stmts[3].(*ast.VarDecl).Init.(*ast.UnaryExpr)
	if r4.Op != token.BITNOT {
		t.Fatalf("r4 op = %v, want BITNOT", r4.Op)
	}
	innerUnary, ok := r4.Operand.(*ast.UnaryExpr)
	if !ok || innerUnary.Op != token.MINUS {
		t.Fatalf("r4.Operand = %#v, want UnaryExpr(MINUS)", r4.Operand)
	}
}

func TestImportAliasAST(t *testing.T) {
	src := `import audio.processing.dsp_filter as dsp_filter
import math_util;`
	bag := diagnostic.NewBag()
	f := Parse("imp.ow", src, bag)
	if bag.HasErrors() {
		t.Fatalf("unexpected errors: %v", bag.Err())
	}
	if len(f.Decls) != 2 {
		t.Fatalf("len(Decls) = %d, want 2", len(f.Decls))
	}
	i0 := f.Decls[0].(*ast.ImportDecl)
	if strings.Join(i0.Path, ".") != "audio.processing.dsp_filter" || i0.Alias != "dsp_filter" {
		t.Fatalf("i0 = %+v", i0)
	}
	i1 := f.Decls[1].(*ast.ImportDecl)
	if strings.Join(i1.Path, ".") != "math_util" || i1.Alias != "" {
		t.Fatalf("i1 = %+v", i1)
	}
}
