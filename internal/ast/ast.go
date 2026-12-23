package ast

import "owift/internal/token"

// Node is implemented by all AST nodes.
type Node interface {
	Span() token.Pos
}

// Decl represents a top-level or member declaration.
type Decl interface {
	Node
	declNode()
}

// Stmt represents a statement.
type Stmt interface {
	Node
	stmtNode()
}

// Expr represents an expression.
type Expr interface {
	Node
	exprNode()
}

// TypeExpr represents a type annotation.
type TypeExpr interface {
	Node
	typeNode()
}

// File is the root AST node for a single .ow source file.
type File struct {
	Path  string
	Links []string
	Decls []Decl
}

func (f *File) Span() token.Pos {
	if len(f.Decls) > 0 {
		return f.Decls[0].Span()
	}
	return token.Pos{File: f.Path, Line: 1, Col: 1}
}

// --- Parameters & Auxiliary Structs ---

type Param struct {
	Pos     token.Pos
	IsVar   bool   // true for mutable collection parameter `var arr: [T]`
	IsInout bool   // true for pass-by-pointer parameter `state: inout FilterState`
	Label   string // optional external label (empty if none, "_" if omitted)
	Name    string
	Type    TypeExpr
}

type EnumCase struct {
	Pos     token.Pos
	Name    string
	Value   Expr       // optional explicit raw value
	Payload []TypeExpr // optional associated value types: case ok(i64)
}

type CallArg struct {
	Pos   token.Pos
	Label string // optional argument label (e.g. width: 100)
	Value Expr
}

type DictEntry struct {
	Key   Expr
	Value Expr
}

type CaptureItem struct {
	Pos  token.Pos
	Kind string // "weak" or "unowned"
	Name string // e.g. "self"
}

// --- Declarations ---

type ImportDecl struct {
	Pos      token.Pos
	Path     []string
	Alias    string
	AliasPos token.Pos
}

func (d *ImportDecl) Span() token.Pos { return d.Pos }
func (d *ImportDecl) declNode()       {}

type VarDecl struct {
	Pos         token.Pos
	IsLet       bool
	IsWeak      bool
	IsUnowned   bool
	Exported    bool
	Name        string
	NamePos     token.Pos
	Type        TypeExpr
	Init        Expr
	ElseErrName string
	ElseErrBody *BlockStmt
}

func (d *VarDecl) Span() token.Pos { return d.Pos }
func (d *VarDecl) declNode()       {}
func (d *VarDecl) stmtNode()       {}

type TupleDestructDecl struct {
	Pos   token.Pos
	IsLet bool
	Names []string
	Init  Expr
}

func (d *TupleDestructDecl) Span() token.Pos { return d.Pos }
func (d *TupleDestructDecl) declNode()       {}
func (d *TupleDestructDecl) stmtNode()       {}

type FuncDecl struct {
	Pos        token.Pos
	Exported        bool
	ExportName      string
	NoARC           bool
	Mutating   bool
	Override   bool
	Name       string
	NamePos    token.Pos
	TypeParams      []string
	TypeConstraints map[string][]string
	Params          []Param
	ReturnType TypeExpr
	Body       *BlockStmt // nil for protocol method requirements
}

func (d *FuncDecl) Span() token.Pos { return d.Pos }
func (d *FuncDecl) declNode()       {}

type InitDecl struct {
	Pos      token.Pos
	Exported bool
	NoARC    bool
	Override bool
	Params   []Param
	Body     *BlockStmt
}

func (d *InitDecl) Span() token.Pos { return d.Pos }
func (d *InitDecl) declNode()       {}

type DeinitDecl struct {
	Pos  token.Pos
	Body *BlockStmt
}

func (d *DeinitDecl) Span() token.Pos { return d.Pos }
func (d *DeinitDecl) declNode()       {}

type ClassDecl struct {
	Pos      token.Pos
	Exported bool
	Name     string
	NamePos  token.Pos
	Bases    []string // superclass and/or adopted protocols
	Members  []Decl
}

func (d *ClassDecl) Span() token.Pos { return d.Pos }
func (d *ClassDecl) declNode()       {}

type ObjectDecl struct {
	Pos        token.Pos
	Exported   bool
	Name       string
	NamePos    token.Pos
	TypeParams      []string
	TypeConstraints map[string][]string
	Members         []Decl
}

func (d *ObjectDecl) Span() token.Pos { return d.Pos }
func (d *ObjectDecl) declNode()       {}

type ProtocolDecl struct {
	Pos      token.Pos
	Exported bool
	Name     string
	NamePos  token.Pos
	Bases    []string // explicit inherited protocols (no implicit NSObject)
	Members  []Decl
}

func (d *ProtocolDecl) Span() token.Pos { return d.Pos }
func (d *ProtocolDecl) declNode()       {}

type EnumDecl struct {
	Pos      token.Pos
	Exported bool
	IsFlags  bool
	Name     string
	NamePos  token.Pos
	RawType  TypeExpr
	Cases    []EnumCase
}

func (d *EnumDecl) Span() token.Pos { return d.Pos }
func (d *EnumDecl) declNode()       {}

// HasAssociatedValues reports whether any case of this enum carries payload types.
func (d *EnumDecl) HasAssociatedValues() bool {
	for _, c := range d.Cases {
		if len(c.Payload) > 0 {
			return true
		}
	}
	return false
}

type ExternFuncDecl struct {
	Pos        token.Pos
	ABI        string // "C"
	Effect     string // "", "none", "alloc", "io"
	Exported   bool
	Name       string
	NamePos    token.Pos
	Params     []Param
	Variadic   bool
	ReturnType TypeExpr
}

func (d *ExternFuncDecl) Span() token.Pos { return d.Pos }
func (d *ExternFuncDecl) declNode()       {}

type RawObjCStmt struct {
	Pos            token.Pos
	Body           string
	Interpolations []string
	Brw            []string
	Mut            []string
	Out            []string
}

func (s *RawObjCStmt) Span() token.Pos { return s.Pos }
func (s *RawObjCStmt) declNode()       {}
func (s *RawObjCStmt) stmtNode()       {}

// --- Type Expressions ---

type NamedType struct {
	Pos      token.Pos
	Module   string // optional module qualifier
	Name     string
	TypeArgs []TypeExpr
}

func (t *NamedType) Span() token.Pos { return t.Pos }
func (t *NamedType) typeNode()       {}

type OptionalType struct {
	Pos   token.Pos
	Inner TypeExpr
}

func (t *OptionalType) Span() token.Pos { return t.Pos }
func (t *OptionalType) typeNode()       {}

type ArrayType struct {
	Pos  token.Pos
	Elem TypeExpr
}

func (t *ArrayType) Span() token.Pos { return t.Pos }
func (t *ArrayType) typeNode()       {}

type CSliceType struct {
	Pos  token.Pos
	Elem TypeExpr
}

func (t *CSliceType) Span() token.Pos { return t.Pos }
func (t *CSliceType) typeNode()       {}

// CArrayType represents `@cArray<T, N>`, a fixed-size zero-initialized C stack buffer.
type CArrayType struct {
	Pos  token.Pos
	Elem TypeExpr
	Len  int64
}

func (t *CArrayType) Span() token.Pos { return t.Pos }
func (t *CArrayType) typeNode()       {}

type CPtrType struct {
	Pos  token.Pos
	Elem TypeExpr
}

func (t *CPtrType) Span() token.Pos { return t.Pos }
func (t *CPtrType) typeNode()       {}

type DictType struct {
	Pos   token.Pos
	Key   TypeExpr
	Value TypeExpr
}

func (t *DictType) Span() token.Pos { return t.Pos }
func (t *DictType) typeNode()       {}

type TupleType struct {
	Pos   token.Pos
	Elems []TypeExpr
}

func (t *TupleType) Span() token.Pos { return t.Pos }
func (t *TupleType) typeNode()       {}

type FuncType struct {
	Pos    token.Pos
	IsCFn  bool
	Params []TypeExpr
	Return TypeExpr
}

func (t *FuncType) Span() token.Pos { return t.Pos }
func (t *FuncType) typeNode()       {}

// --- Statements ---

type BlockStmt struct {
	Pos    token.Pos
	EndPos token.Pos
	Stmts  []Stmt
}

func (s *BlockStmt) Span() token.Pos { return s.Pos }
func (s *BlockStmt) stmtNode()       {}

type AssignStmt struct {
	Pos    token.Pos
	Target Expr
	Op     token.Kind
	Value  Expr
}

func (s *AssignStmt) Span() token.Pos { return s.Pos }
func (s *AssignStmt) stmtNode()       {}

type ExprStmt struct {
	Pos  token.Pos
	Expr Expr
}

func (s *ExprStmt) Span() token.Pos { return s.Pos }
func (s *ExprStmt) stmtNode()       {}

type IfStmt struct {
	Pos              token.Pos
	IfLetName        string // non-empty for `if let x = expr { ... }`
	IfLetExpr        Expr
	AvailableVersion string // non-empty for `if @available(macOS X.Y) { ... }`
	Cond             Expr
	Then             *BlockStmt
	Else             Stmt // *BlockStmt, *IfStmt, or nil
}

func (s *IfStmt) Span() token.Pos { return s.Pos }
func (s *IfStmt) stmtNode()       {}

type GuardStmt struct {
	Pos          token.Pos
	GuardLetName string // non-empty for `guard let x = expr else { ... }`
	GuardLetExpr Expr
	Cond         Expr // non-nil for `guard cond else { ... }`
	Else         *BlockStmt
}

func (s *GuardStmt) Span() token.Pos { return s.Pos }
func (s *GuardStmt) stmtNode()       {}

type ForStmt struct {
	Pos     token.Pos
	VarName string
	Iter    Expr
	Body    *BlockStmt
}

func (s *ForStmt) Span() token.Pos { return s.Pos }
func (s *ForStmt) stmtNode()       {}

type WhileStmt struct {
	Pos  token.Pos
	Cond Expr
	Body *BlockStmt
}

func (s *WhileStmt) Span() token.Pos { return s.Pos }
func (s *WhileStmt) stmtNode()       {}

type SwitchCase struct {
	Pos       token.Pos
	IsDefault bool
	Patterns  []Expr
	Body      []Stmt
}

type SwitchStmt struct {
	Pos   token.Pos
	Value Expr
	Cases []SwitchCase
}

func (s *SwitchStmt) Span() token.Pos { return s.Pos }
func (s *SwitchStmt) stmtNode()       {}

type ReturnStmt struct {
	Pos   token.Pos
	Value Expr
}

func (s *ReturnStmt) Span() token.Pos { return s.Pos }
func (s *ReturnStmt) stmtNode()       {}

type BreakStmt struct {
	Pos token.Pos
}

func (s *BreakStmt) Span() token.Pos { return s.Pos }
func (s *BreakStmt) stmtNode()       {}

type ContinueStmt struct {
	Pos token.Pos
}

func (s *ContinueStmt) Span() token.Pos { return s.Pos }
func (s *ContinueStmt) stmtNode()       {}

type DeferStmt struct {
	Pos  token.Pos
	Body *BlockStmt
}

func (s *DeferStmt) Span() token.Pos { return s.Pos }
func (s *DeferStmt) stmtNode()       {}

// --- Expressions ---

type IdentExpr struct {
	Pos  token.Pos
	Name string
}

func (e *IdentExpr) Span() token.Pos { return e.Pos }
func (e *IdentExpr) exprNode()       {}

type SelfExpr struct {
	Pos     token.Pos
	IsSuper bool
}

func (e *SelfExpr) Span() token.Pos { return e.Pos }
func (e *SelfExpr) exprNode()       {}

type IntLit struct {
	Pos token.Pos
	Raw string
}

func (e *IntLit) Span() token.Pos { return e.Pos }
func (e *IntLit) exprNode()       {}

type FloatLit struct {
	Pos token.Pos
	Raw string
}

func (e *FloatLit) Span() token.Pos { return e.Pos }
func (e *FloatLit) exprNode()       {}

type ByteStringLit struct {
	Pos   token.Pos
	Value string
}

func (e *ByteStringLit) Span() token.Pos { return e.Pos }
func (e *ByteStringLit) exprNode()       {}

type BitcastExpr struct {
	Pos  token.Pos
	Type TypeExpr
	Expr Expr
}

func (e *BitcastExpr) Span() token.Pos { return e.Pos }
func (e *BitcastExpr) exprNode()       {}

type BoolLit struct {
	Pos   token.Pos
	Value bool
}

func (e *BoolLit) Span() token.Pos { return e.Pos }
func (e *BoolLit) exprNode()       {}

type NilLit struct {
	Pos token.Pos
}

func (e *NilLit) Span() token.Pos { return e.Pos }
func (e *NilLit) exprNode()       {}

type StringLit struct {
	Pos   token.Pos
	Value string
}

func (e *StringLit) Span() token.Pos { return e.Pos }
func (e *StringLit) exprNode()       {}

type InterpStringExpr struct {
	Pos   token.Pos
	Parts []Expr
}

func (e *InterpStringExpr) Span() token.Pos { return e.Pos }
func (e *InterpStringExpr) exprNode()       {}

type FormattedExpr struct {
	Pos    token.Pos
	Expr   Expr
	Format string
}

func (e *FormattedExpr) Span() token.Pos { return e.Pos }
func (e *FormattedExpr) exprNode()       {}

type UnaryExpr struct {
	Pos     token.Pos
	Op      token.Kind
	Operand Expr
}

func (e *UnaryExpr) Span() token.Pos { return e.Pos }
func (e *UnaryExpr) exprNode()       {}

type BinaryExpr struct {
	Pos   token.Pos
	Left  Expr
	Op    token.Kind
	Right Expr
}

func (e *BinaryExpr) Span() token.Pos { return e.Pos }
func (e *BinaryExpr) exprNode()       {}

type CastExpr struct {
	Pos  token.Pos
	Expr Expr
	Type TypeExpr
}

func (e *CastExpr) Span() token.Pos { return e.Pos }
func (e *CastExpr) exprNode()       {}

type CallExpr struct {
	Pos      token.Pos
	Callee   Expr
	TypeArgs []TypeExpr
	Args     []CallArg
}

func (e *CallExpr) Span() token.Pos { return e.Pos }
func (e *CallExpr) exprNode()       {}

type MemberExpr struct {
	Pos      token.Pos
	Object   Expr
	Member   string
	Optional bool // true for ?.
}

func (e *MemberExpr) Span() token.Pos { return e.Pos }
func (e *MemberExpr) exprNode()       {}

type IndexExpr struct {
	Pos    token.Pos
	Object Expr
	Index  Expr
}

func (e *IndexExpr) Span() token.Pos { return e.Pos }
func (e *IndexExpr) exprNode()       {}

type ForceUnwrapExpr struct {
	Pos  token.Pos
	Expr Expr
}

func (e *ForceUnwrapExpr) Span() token.Pos { return e.Pos }
func (e *ForceUnwrapExpr) exprNode()       {}

// TryExpr represents `try expr`, unwrapping a `(T?, NSError?)` or `(T, NSError?)`
// result and early-returning `(zero, err)` from the enclosing function on error.
type TryExpr struct {
	Pos  token.Pos
	Expr Expr
}

func (e *TryExpr) Span() token.Pos { return e.Pos }
func (e *TryExpr) exprNode()       {}

type TupleExpr struct {
	Pos   token.Pos
	Elems []Expr
}

func (e *TupleExpr) Span() token.Pos { return e.Pos }
func (e *TupleExpr) exprNode()       {}

type ArrayLit struct {
	Pos   token.Pos
	Elems []Expr
}

func (e *ArrayLit) Span() token.Pos { return e.Pos }
func (e *ArrayLit) exprNode()       {}

type CSliceInitExpr struct {
	Pos   token.Pos
	Elem  TypeExpr
	Ptr   Expr
	Count Expr
}

func (e *CSliceInitExpr) Span() token.Pos { return e.Pos }
func (e *CSliceInitExpr) exprNode()       {}

type DictLit struct {
	Pos       token.Pos
	KeyType   TypeExpr
	ValueType TypeExpr
	Entries   []DictEntry
}

func (e *DictLit) Span() token.Pos { return e.Pos }
func (e *DictLit) exprNode()       {}

type ClosureExpr struct {
	Pos        token.Pos
	Capture    []CaptureItem
	Params     []Param
	ReturnType TypeExpr
	Body       *BlockStmt
}

func (e *ClosureExpr) Span() token.Pos { return e.Pos }
func (e *ClosureExpr) exprNode()       {}

type SelectorExpr struct {
	Pos  token.Pos
	Name string
}

func (e *SelectorExpr) Span() token.Pos { return e.Pos }
func (e *SelectorExpr) exprNode()       {}

// EnumPatternExpr represents an enum associated-value pattern in a switch case,
// e.g. `.ok(let v)`, `Result.ok(let v)`, or `.rect(let w, let h)`.
type EnumPatternExpr struct {
	Pos      token.Pos
	EnumExpr Expr     // nil for shorthand `.case(...)`, or Enum / mod.Enum
	CaseName string
	Bindings []string // binding names ("_" means ignore)
}

func (e *EnumPatternExpr) Span() token.Pos { return e.Pos }
func (e *EnumPatternExpr) exprNode()       {}

type EnumShorthandExpr struct {
	Pos  token.Pos
	Name string
}

func (e *EnumShorthandExpr) Span() token.Pos { return e.Pos }
func (e *EnumShorthandExpr) exprNode()       {}
