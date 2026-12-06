package codegen

var cObjCReserved = map[string]bool{
	"auto": true, "char": true, "const": true, "default": true, "do": true,
	"double": true, "extern": true, "float": true, "goto": true, "inline": true,
	"int": true, "long": true, "register": true, "restrict": true, "short": true,
	"signed": true, "sizeof": true, "static": true, "struct": true, "switch": true,
	"typedef": true, "union": true, "unsigned": true, "void": true, "volatile": true,
	"id": true, "SEL": true, "IMP": true, "Class": true, "Protocol": true,
	"BOOL": true, "YES": true, "NO": true, "Nil": true, "super": true,
}

// SafeLocalIdent protects local Owift variable/parameter names from colliding
// with C/Objective-C reserved keywords (not applied to external Cocoa/extern symbols).
func SafeLocalIdent(name string) string {
	if cObjCReserved[name] {
		return "_ow_id_" + name
	}
	return name
}

// MangleSymbol produces the module-scoped C/Obj-C symbol name `_ow_<module>_<Symbol>`.
func MangleSymbol(moduleName, symbol string) string {
	return "_ow_" + moduleName + "_" + symbol
}
