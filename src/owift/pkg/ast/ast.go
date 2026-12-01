package ast

import "owift/pkg/token"

// Node is the base interface implemented by all AST nodes.
type Node interface {
	Pos() token.Position
}

// Statement represents a top-level or block statement.
type Statement interface {
	Node
	statementNode()
}

// Expression represents a value-producing expression.
type Expression interface {
	Node
	expressionNode()
}

// Program is the root AST node for a single .ow source unit.
type Program struct {
	Statements []Statement
}

func (p *Program) Pos() token.Position {
	if len(p.Statements) > 0 {
		return p.Statements[0].Pos()
	}
	return token.Position{Line: 1, Column: 1}
}

// VarDeclStmt represents `let name[: Type] = value` or `var name[: Type] = value`.
type VarDeclStmt struct {
	Position  token.Position
	IsMutable bool
	Name      string
	TypeName  string
	Value     Expression
}

func (s *VarDeclStmt) Pos() token.Position { return s.Position }
func (s *VarDeclStmt) statementNode()      {}

// AssignStmt represents `name = value`.
type AssignStmt struct {
	Position token.Position
	Name     string
	Value    Expression
}

func (s *AssignStmt) Pos() token.Position { return s.Position }
func (s *AssignStmt) statementNode()      {}

// ExprStmt wraps a standalone expression used as a statement (e.g., print(...)).
type ExprStmt struct {
	Position token.Position
	Expr     Expression
}

func (s *ExprStmt) Pos() token.Position { return s.Position }
func (s *ExprStmt) statementNode()      {}

// BlockStmt represents a `{ ... }` sequence of statements.
type BlockStmt struct {
	Position   token.Position
	Statements []Statement
}

func (s *BlockStmt) Pos() token.Position { return s.Position }
func (s *BlockStmt) statementNode()      {}

// IfStmt represents `if cond { ... } [else if ... | else { ... }]`.
type IfStmt struct {
	Position    token.Position
	Condition   Expression
	Consequence *BlockStmt
	Alternative Statement // *IfStmt (else if) or *BlockStmt (else) or nil
}

func (s *IfStmt) Pos() token.Position { return s.Position }
func (s *IfStmt) statementNode()      {}

// ForKind distinguishes the 3 forms of owift's unified `for` loop.
type ForKind int

const (
	ForInfinite  ForKind = iota // for { ... }
	ForCondition                // for cond { ... }
	ForIn                       // for item in collection { ... }
)

// ForStmt represents `for { ... }`, `for cond { ... }`, or `for item in iter { ... }`.
type ForStmt struct {
	Position   token.Position
	Kind       ForKind
	Condition  Expression // used when Kind == ForCondition
	ItemName   string     // used when Kind == ForIn
	Collection Expression // used when Kind == ForIn
	Body       *BlockStmt
}

func (s *ForStmt) Pos() token.Position { return s.Position }
func (s *ForStmt) statementNode()      {}

// BreakStmt represents `break`.
type BreakStmt struct {
	Position token.Position
}

func (s *BreakStmt) Pos() token.Position { return s.Position }
func (s *BreakStmt) statementNode()      {}

// ContinueStmt represents `continue`.
type ContinueStmt struct {
	Position token.Position
}

func (s *ContinueStmt) Pos() token.Position { return s.Position }
func (s *ContinueStmt) statementNode()      {}

// Param represents a function parameter `name: Type`.
type Param struct {
	Position token.Position
	Name     string
	TypeName string
}

// FuncDeclStmt represents `func name(p1: T1, ...) [-> ReturnType] { ... }`.
type FuncDeclStmt struct {
	Position   token.Position
	Name       string
	Params     []Param
	ReturnType string // empty string means void
	Body       *BlockStmt
}

func (s *FuncDeclStmt) Pos() token.Position { return s.Position }
func (s *FuncDeclStmt) statementNode()      {}

// ReturnStmt represents `return [expr]`.
type ReturnStmt struct {
	Position token.Position
	Value    Expression // nil for bare return
}

func (s *ReturnStmt) Pos() token.Position { return s.Position }
func (s *ReturnStmt) statementNode()      {}

// PropertyDecl represents a class property (`[weak] var/let name: Type [= expr]`).
type PropertyDecl struct {
	Position     token.Position
	IsWeak       bool
	IsMutable    bool
	Name         string
	TypeName     string
	DefaultValue Expression
}

func (p *PropertyDecl) Pos() token.Position { return p.Position }

// ClassDeclStmt represents `class Name[: Super, Proto1, ...] { ... }`.
type ClassDeclStmt struct {
	Position   token.Position
	Name       string
	SuperClass string
	Protocols  []string
	Properties []*PropertyDecl
	Methods    []*FuncDeclStmt
}

func (s *ClassDeclStmt) Pos() token.Position { return s.Position }
func (s *ClassDeclStmt) statementNode()      {}

// MemberAssignStmt represents `obj.prop = value`.
type MemberAssignStmt struct {
	Position token.Position
	Target   *MemberExpr
	Value    Expression
}

func (s *MemberAssignStmt) Pos() token.Position { return s.Position }
func (s *MemberAssignStmt) statementNode()      {}

// ImportStmt represents:
//   - `import Cocoa` (framework: IsFile=false, IsHeader=false, IsSystemHeader=false)
//   - `import "unit.ow"` (owift unit: IsFile=true)
//   - `import "local.h"` (local C/Obj-C header: IsHeader=true)
//   - `import <math.h>` (system C/Obj-C header: IsSystemHeader=true)
type ImportStmt struct {
	Position       token.Position
	Name           string
	IsFile         bool
	IsHeader       bool
	IsSystemHeader bool
}

func (s *ImportStmt) Pos() token.Position { return s.Position }
func (s *ImportStmt) statementNode()      {}

// ObjCBlockStmt represents a raw `@objc { ... }` escape-hatch block inside a function/main.
type ObjCBlockStmt struct {
	Position token.Position
	Code     string
}

func (s *ObjCBlockStmt) Pos() token.Position { return s.Position }
func (s *ObjCBlockStmt) statementNode()      {}

// ObjCTopBlockStmt represents a top-level `@objc_top { ... }` block emitted outside main().
type ObjCTopBlockStmt struct {
	Position token.Position
	Code     string
}

func (s *ObjCTopBlockStmt) Pos() token.Position { return s.Position }
func (s *ObjCTopBlockStmt) statementNode()      {}

// EnumDeclStmt represents `enum State { case idle, running }`.
type EnumDeclStmt struct {
	Position token.Position
	Name     string
	Cases    []string
}

func (s *EnumDeclStmt) Pos() token.Position { return s.Position }
func (s *EnumDeclStmt) statementNode()      {}

// IdentExpr represents a variable or function identifier reference.
type IdentExpr struct {
	Position token.Position
	Name     string
}

func (e *IdentExpr) Pos() token.Position { return e.Position }
func (e *IdentExpr) expressionNode()     {}

// IntLiteral represents an integer constant.
type IntLiteral struct {
	Position token.Position
	Value    int64
	Raw      string
}

func (e *IntLiteral) Pos() token.Position { return e.Position }
func (e *IntLiteral) expressionNode()     {}

// FloatLiteral represents a floating-point constant.
type FloatLiteral struct {
	Position token.Position
	Value    float64
	Raw      string
}

func (e *FloatLiteral) Pos() token.Position { return e.Position }
func (e *FloatLiteral) expressionNode()     {}

// BoolLiteral represents `true` or `false`.
type BoolLiteral struct {
	Position token.Position
	Value    bool
}

func (e *BoolLiteral) Pos() token.Position { return e.Position }
func (e *BoolLiteral) expressionNode()     {}

// NilLiteral represents `nil`.
type NilLiteral struct {
	Position token.Position
}

func (e *NilLiteral) Pos() token.Position { return e.Position }
func (e *NilLiteral) expressionNode()     {}

// StringLiteral represents a plain string literal without interpolation.
type StringLiteral struct {
	Position token.Position
	Value    string
}

func (e *StringLiteral) Pos() token.Position { return e.Position }
func (e *StringLiteral) expressionNode()     {}

// StringPart is one piece of an interpolated string: either literal text or an expression.
type StringPart struct {
	IsExpr bool
	Text   string
	Expr   Expression
}

// StringInterpExpr represents a string literal containing `${...}` interpolations.
type StringInterpExpr struct {
	Position token.Position
	Parts    []StringPart
}

func (e *StringInterpExpr) Pos() token.Position { return e.Position }
func (e *StringInterpExpr) expressionNode()     {}

// PrefixExpr represents unary operations (`-x`, `!x`).
type PrefixExpr struct {
	Position token.Position
	Operator string
	Right    Expression
}

func (e *PrefixExpr) Pos() token.Position { return e.Position }
func (e *PrefixExpr) expressionNode()     {}

// BinaryExpr represents binary operations (`a + b`, `a * b`, `a == b`, etc.).
type BinaryExpr struct {
	Position token.Position
	Left     Expression
	Operator string
	Right    Expression
}

func (e *BinaryExpr) Pos() token.Position { return e.Position }
func (e *BinaryExpr) expressionNode()     {}

// CallArg represents a single argument in a function or method call, with an optional label.
type CallArg struct {
	Label string
	Value Expression
}

// CallExpr represents a function or method call `fn(arg1, label: arg2, ...)`.
type CallExpr struct {
	Position token.Position
	Function Expression
	Args     []CallArg
}

func (e *CallExpr) Pos() token.Position { return e.Position }
func (e *CallExpr) expressionNode()     {}

// MemberExpr represents property or method access `obj.prop` or `obj?.prop`.
type MemberExpr struct {
	Position token.Position
	Object   Expression
	Property string
	Optional bool
}

func (e *MemberExpr) Pos() token.Position { return e.Position }
func (e *MemberExpr) expressionNode()     {}

// ArrayLiteral represents `[elem1, elem2, ...]`.
type ArrayLiteral struct {
	Position token.Position
	Elements []Expression
}

func (e *ArrayLiteral) Pos() token.Position { return e.Position }
func (e *ArrayLiteral) expressionNode()     {}

// IndexExpr represents `arr[idx]`.
type IndexExpr struct {
	Position token.Position
	Left     Expression
	Index    Expression
}

func (e *IndexExpr) Pos() token.Position { return e.Position }
func (e *IndexExpr) expressionNode()     {}

// ObjCExpr represents an inline `@objc( ... )` expression.
type ObjCExpr struct {
	Position token.Position
	Code     string
}

func (e *ObjCExpr) Pos() token.Position { return e.Position }
func (e *ObjCExpr) expressionNode()     {}
