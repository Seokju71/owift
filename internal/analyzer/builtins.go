package analyzer

import "owift/internal/ast"

// BuiltinKind identifies the receiver category for built-in methods.
type BuiltinKind int

const (
	BuiltinUnknown BuiltinKind = iota
	BuiltinString
	BuiltinArray
	BuiltinDict
	BuiltinSet
	BuiltinCSlice
)

// BuiltinMethodSpec describes a built-in method's arity and mutability.
type BuiltinMethodSpec struct {
	Name     string
	Arity    int
	Mutating bool
}

var builtinMethodTable = map[BuiltinKind]map[string]BuiltinMethodSpec{
	BuiltinString: {
		"len":        {Name: "len", Arity: 0},
		"isEmpty":    {Name: "isEmpty", Arity: 0},
		"trim":       {Name: "trim", Arity: 0},
		"upper":      {Name: "upper", Arity: 0},
		"lower":      {Name: "lower", Arity: 0},
		"toInt":      {Name: "toInt", Arity: 0},
		"toFloat":    {Name: "toFloat", Arity: 0},
		"contains":   {Name: "contains", Arity: 1},
		"startsWith": {Name: "startsWith", Arity: 1},
		"endsWith":   {Name: "endsWith", Arity: 1},
		"indexOf":    {Name: "indexOf", Arity: 1},
		"charCodeAt": {Name: "charCodeAt", Arity: 1},
		"split":      {Name: "split", Arity: 1},
		"remove":     {Name: "remove", Arity: 1},
		"replace":    {Name: "replace", Arity: 2},
		"slice":      {Name: "slice", Arity: 2},
	},
	BuiltinArray: {
		"isEmpty":  {Name: "isEmpty", Arity: 0},
		"first":    {Name: "first", Arity: 0},
		"last":     {Name: "last", Arity: 0},
		"contains": {Name: "contains", Arity: 1},
		"join":     {Name: "join", Arity: 1},
		"map":      {Name: "map", Arity: 1},
		"filter":   {Name: "filter", Arity: 1},
		"reduce":   {Name: "reduce", Arity: 2},
		"append":   {Name: "append", Arity: 1, Mutating: true},
		"pop":      {Name: "pop", Arity: 0, Mutating: true},
		"removeAt": {Name: "removeAt", Arity: 1, Mutating: true},
		"insert":   {Name: "insert", Arity: 2, Mutating: true},
		"clear":    {Name: "clear", Arity: 0, Mutating: true},
	},
	BuiltinDict: {
		"isEmpty":   {Name: "isEmpty", Arity: 0},
		"keys":      {Name: "keys", Arity: 0},
		"values":    {Name: "values", Arity: 0},
		"has":       {Name: "has", Arity: 1},
		"mapValues": {Name: "mapValues", Arity: 1},
		"filter":    {Name: "filter", Arity: 1},
		"remove":    {Name: "remove", Arity: 1, Mutating: true},
		"clear":     {Name: "clear", Arity: 0, Mutating: true},
	},
	BuiltinSet: {
		"isEmpty":  {Name: "isEmpty", Arity: 0},
		"contains": {Name: "contains", Arity: 1},
		"insert":   {Name: "insert", Arity: 1, Mutating: true},
		"remove":   {Name: "remove", Arity: 1, Mutating: true},
		"clear":    {Name: "clear", Arity: 0, Mutating: true},
	},
	BuiltinCSlice: {
		"slice": {Name: "slice", Arity: 2},
	},
}

// BuiltinKindOf maps an Owift AST type to its built-in receiver category.
func BuiltinKindOf(t ast.TypeExpr) BuiltinKind {
	switch n := t.(type) {
	case *ast.ArrayType:
		return BuiltinArray
	case *ast.DictType:
		return BuiltinDict
	case *ast.CSliceType:
		return BuiltinCSlice
	case *ast.NamedType:
		if n.Module == "" && n.Name == "String" {
			return BuiltinString
		}
		if n.Module == "" && n.Name == "Set" {
			return BuiltinSet
		}
	}
	return BuiltinUnknown
}

// LookupBuiltinMethod returns the centralized spec for a built-in method.
func LookupBuiltinMethod(kind BuiltinKind, name string) (BuiltinMethodSpec, bool) {
	methods, ok := builtinMethodTable[kind]
	if !ok {
		return BuiltinMethodSpec{}, false
	}
	spec, ok := methods[name]
	return spec, ok
}

// IsMutatingBuiltinMethod reports whether `name` mutates a receiver of type `t`.
func IsMutatingBuiltinMethod(t ast.TypeExpr, name string) bool {
	kind := BuiltinKindOf(t)
	if kind == BuiltinUnknown {
		return false
	}
	spec, ok := LookupBuiltinMethod(kind, name)
	return ok && spec.Mutating
}
