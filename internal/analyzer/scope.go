package analyzer

import (
	"fmt"
	"path/filepath"
	"strings"

	"owift/internal/ast"
	"owift/internal/token"
	"owift/internal/util"
)

// SymbolKind classifies a declared symbol.
type SymbolKind int

const (
	SymVar SymbolKind = iota
	SymFunc
	SymClass
	SymObject
	SymProtocol
	SymEnum
	SymExternFunc
)

// Symbol represents a named entity in a lexical or module scope.
type Symbol struct {
	Name     string
	Kind     SymbolKind
	Exported bool
	NoARC    bool
	IsLet    bool
	IsInout  bool
	Type     ast.TypeExpr
	Decl     ast.Decl
	Pos      token.Pos
}

// Scope represents a single lexical scope backed by an OrderedMap for determinism.
type Scope struct {
	Parent  *Scope
	Symbols *util.OrderedMap[string, *Symbol]
}

// NewScope creates a child scope.
func NewScope(parent *Scope) *Scope {
	return &Scope{
		Parent:  parent,
		Symbols: util.NewOrderedMap[string, *Symbol](),
	}
}

// Define inserts sym into this scope. Returns existing symbol if duplicate name exists
// (blocking `*` vs non-`*` same-name collisions per SPEC §4.1).
func (s *Scope) Define(sym *Symbol) (*Symbol, bool) {
	if existing, ok := s.Symbols.Get(sym.Name); ok {
		return existing, false
	}
	s.Symbols.Set(sym.Name, sym)
	return nil, true
}

// Lookup searches this scope and parent scopes.
func (s *Scope) Lookup(name string) (*Symbol, bool) {
	for cur := s; cur != nil; cur = cur.Parent {
		if sym, ok := cur.Symbols.Get(name); ok {
			return sym, true
		}
	}
	return nil, false
}

// ScopeStack manages nested lexical scopes using util.Stack[*Scope].
type ScopeStack struct {
	stack *util.Stack[*Scope]
}

func NewScopeStack() *ScopeStack {
	st := util.NewStack[*Scope]()
	st.Push(NewScope(nil))
	return &ScopeStack{stack: st}
}

func (ss *ScopeStack) Current() *Scope {
	s, _ := ss.stack.Peek()
	return s
}

func (ss *ScopeStack) Push() *Scope {
	child := NewScope(ss.Current())
	ss.stack.Push(child)
	return child
}

func (ss *ScopeStack) Pop() {
	if ss.stack.Len() > 1 {
		ss.stack.Pop()
	}
}

// ModuleInfo holds parsed and analyzed metadata for one .ow module.
type ModuleInfo struct {
	Name    string // normalized module name (e.g. audio_dsp_core)
	RelPath string
	File    *ast.File
	Scope   *Scope
	Aliases map[string]string // alias -> normalized target module name
	Imports []string          // normalized imported module names
}

// DeriveModuleName converts a relative .ow path to a normalized module identifier (SPEC §4.6).
// Example: "src/audio/dsp-core.ow" -> "audio_dsp_core", "2d/vec.ow" -> "m_2d_vec".
func DeriveModuleName(relPath string) string {
	clean := filepath.ToSlash(relPath)
	clean = strings.TrimPrefix(clean, "./")
	clean = strings.TrimPrefix(clean, "src/")
	clean = strings.TrimSuffix(clean, ".ow")
	clean = strings.ReplaceAll(clean, "/", "_")
	clean = strings.ReplaceAll(clean, "\\", "_")
	clean = strings.ReplaceAll(clean, "-", "_")
	clean = strings.ReplaceAll(clean, ".", "_")
	if len(clean) == 0 {
		return "main"
	}
	if clean[0] >= '0' && clean[0] <= '9' {
		clean = "m_" + clean
	}
	return clean
}

// ImportPathToModule converts an import path like ["audio", "dsp"] to "audio_dsp".
func ImportPathToModule(parts []string) string {
	joined := strings.Join(parts, "_")
	joined = strings.ReplaceAll(joined, "-", "_")
	if len(joined) > 0 && joined[0] >= '0' && joined[0] <= '9' {
		joined = "m_" + joined
	}
	return joined
}

// CheckModuleDAG detects circular imports across modules using 3-color DFS.
// Returns a slice of cycle descriptions (empty if DAG is valid).
func CheckModuleDAG(modules *util.OrderedMap[string, *ModuleInfo]) []string {
	const (
		unvisited = 0
		visiting  = 1
		visited   = 2
	)
	state := make(map[string]int)
	var cycles []string

	var dfs func(modName string, trail []string)
	dfs = func(modName string, trail []string) {
		state[modName] = visiting
		mod, ok := modules.Get(modName)
		if !ok {
			state[modName] = visited
			return
		}
		for _, dep := range mod.Imports {
			if state[dep] == visiting {
				cycles = append(cycles, fmt.Sprintf("circular import detected: %s -> %s", strings.Join(append(trail, modName), " -> "), dep))
				continue
			}
			if state[dep] == unvisited {
				dfs(dep, append(trail, modName))
			}
		}
		state[modName] = visited
	}

	for _, name := range modules.Keys() {
		if state[name] == unvisited {
			dfs(name, nil)
		}
	}
	return cycles
}
