package parser

import (
	"testing"

	"owift/pkg/ast"
	"owift/pkg/lexer"
)

func TestParseVarAndArithmeticPrecedence(t *testing.T) {
	src := `let x = 1 + 2 * 3
var y: Double = 3.14
y = y + 1.0
print("x=${x}")
`
	p := New(lexer.New("test.ow", src))
	prog := p.ParseProgram()
	if len(p.Errors()) > 0 {
		t.Fatalf("unexpected parse errors: %v", p.Errors())
	}
	if len(prog.Statements) != 4 {
		t.Fatalf("got %d statements, want 4", len(prog.Statements))
	}

	decl, ok := prog.Statements[0].(*ast.VarDeclStmt)
	if !ok {
		t.Fatalf("stmt[0] is %T, want *ast.VarDeclStmt", prog.Statements[0])
	}
	if decl.IsMutable || decl.Name != "x" {
		t.Errorf("stmt[0] = (mutable=%v, name=%q), want (false, \"x\")", decl.IsMutable, decl.Name)
	}
	// Verify 1 + (2 * 3) precedence
	addExpr, ok := decl.Value.(*ast.BinaryExpr)
	if !ok || addExpr.Operator != "+" {
		t.Fatalf("expected top-level '+' binary expr, got %T", decl.Value)
	}
	mulExpr, ok := addExpr.Right.(*ast.BinaryExpr)
	if !ok || mulExpr.Operator != "*" {
		t.Fatalf("expected RHS '*' binary expr, got %T", addExpr.Right)
	}

	// Verify string interpolation in print("x=${x}")
	exprStmt, ok := prog.Statements[3].(*ast.ExprStmt)
	if !ok {
		t.Fatalf("stmt[3] is %T, want *ast.ExprStmt", prog.Statements[3])
	}
	call, ok := exprStmt.Expr.(*ast.CallExpr)
	if !ok || len(call.Args) != 1 {
		t.Fatalf("expected 1-arg CallExpr, got %T", exprStmt.Expr)
	}
	interp, ok := call.Args[0].Value.(*ast.StringInterpExpr)
	if !ok || len(interp.Parts) != 2 {
		t.Fatalf("expected StringInterpExpr with 2 parts, got %T", call.Args[0].Value)
	}
}

func TestParseCollectsMultipleErrorsWithoutPanic(t *testing.T) {
	src := `let = 10
var b 20
let ok = 1
`
	p := New(lexer.New("err.ow", src))
	prog := p.ParseProgram()
	if len(p.Errors()) < 2 {
		t.Fatalf("expected at least 2 collected errors, got %d: %v", len(p.Errors()), p.Errors())
	}
	if len(prog.Statements) != 1 {
		t.Errorf("expected 1 valid statement after synchronization, got %d", len(prog.Statements))
	}
}

func TestParseControlFlowAndFunc(t *testing.T) {
	src := `func fib(n: Int) -> Int {
    if n <= 1 {
        return n
    } else {
        return fib(n - 1) + fib(n - 2)
    }
}

for {
    break
}

for i < 10 {
    continue
}

for item in items {
    print(item)
}
`
	p := New(lexer.New("ctrl.ow", src))
	prog := p.ParseProgram()
	if len(p.Errors()) > 0 {
		t.Fatalf("unexpected parse errors: %v", p.Errors())
	}
	if len(prog.Statements) != 4 {
		t.Fatalf("got %d statements, want 4", len(prog.Statements))
	}

	fn, ok := prog.Statements[0].(*ast.FuncDeclStmt)
	if !ok {
		t.Fatalf("stmt[0] is %T, want *ast.FuncDeclStmt", prog.Statements[0])
	}
	if fn.Name != "fib" || len(fn.Params) != 1 || fn.ReturnType != "Int" {
		t.Errorf("unexpected func signature: %+v", fn)
	}

	fInf, ok := prog.Statements[1].(*ast.ForStmt)
	if !ok || fInf.Kind != ast.ForInfinite {
		t.Errorf("stmt[1] want ForInfinite, got %+v", prog.Statements[1])
	}
	fCond, ok := prog.Statements[2].(*ast.ForStmt)
	if !ok || fCond.Kind != ast.ForCondition {
		t.Errorf("stmt[2] want ForCondition, got %+v", prog.Statements[2])
	}
	fIn, ok := prog.Statements[3].(*ast.ForStmt)
	if !ok || fIn.Kind != ast.ForIn || fIn.ItemName != "item" {
		t.Errorf("stmt[3] want ForIn with item='item', got %+v", prog.Statements[3])
	}
}

func TestParseClassAndMemberAccess(t *testing.T) {
	src := `class App: NSObject, NSWindowDelegate {
    var title: String = "Hi"
    weak var parent: App? = nil

    func rename(to: String) {
        self.title = to
    }
}

let app = App()
app.title = "New"
print(app.parent?.title)
`
	p := New(lexer.New("cls.ow", src))
	prog := p.ParseProgram()
	if len(p.Errors()) > 0 {
		t.Fatalf("unexpected parse errors: %v", p.Errors())
	}
	if len(prog.Statements) != 4 {
		t.Fatalf("got %d statements, want 4", len(prog.Statements))
	}

	cls, ok := prog.Statements[0].(*ast.ClassDeclStmt)
	if !ok {
		t.Fatalf("stmt[0] is %T, want *ast.ClassDeclStmt", prog.Statements[0])
	}
	if cls.Name != "App" || cls.SuperClass != "NSObject" || len(cls.Protocols) != 1 || cls.Protocols[0] != "NSWindowDelegate" {
		t.Errorf("unexpected class header: %+v", cls)
	}
	if len(cls.Properties) != 2 || !cls.Properties[1].IsWeak {
		t.Errorf("unexpected class properties: %+v", cls.Properties)
	}
	if len(cls.Methods) != 1 || cls.Methods[0].Name != "rename" {
		t.Errorf("unexpected class methods: %+v", cls.Methods)
	}

	if _, ok := prog.Statements[2].(*ast.MemberAssignStmt); !ok {
		t.Errorf("stmt[2] is %T, want *ast.MemberAssignStmt", prog.Statements[2])
	}
}
