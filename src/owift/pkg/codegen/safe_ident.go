package codegen

var reservedObjCIdents = map[string]bool{
	// C keywords
	"auto": true, "break": true, "case": true, "char": true,
	"const": true, "continue": true, "default": true, "do": true,
	"double": true, "else": true, "enum": true, "extern": true,
	"float": true, "for": true, "goto": true, "if": true,
	"int": true, "long": true, "register": true, "return": true,
	"short": true, "signed": true, "sizeof": true, "static": true,
	"struct": true, "switch": true, "typedef": true, "union": true,
	"unsigned": true, "void": true, "volatile": true, "while": true,

	// Objective-C keywords and types
	"id": true, "SEL": true, "IMP": true, "Class": true,
	"Protocol": true, "BOOL": true, "YES": true, "NO": true,
	"nil": true, "Nil": true, "self": true, "super": true,
	"in": true, "out": true, "inout": true, "bycopy": true,
	"byref": true, "oneway": true,

	// NSObject base methods
	"description": true, "hash": true, "class": true, "zone": true,
	"copy": true, "mutableCopy": true, "init": true, "dealloc": true,
}

// SafeIdent prefixes user-declared identifiers that collide with C, Objective-C,
// or NSObject reserved names with an underscore.
func SafeIdent(name string) string {
	if reservedObjCIdents[name] {
		return "_" + name
	}
	return name
}
