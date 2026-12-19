package bridge

import "strings"

const CacheFormatVersion = "v025"

// Registry stores Cocoa API metadata loaded from .bridgesupport XML + builtins fallback.
type Registry struct {
	SDKVersion string
	MacOSMin   string
	FormatVer  string

	Classes   map[string]*ClassInfo
	Protocols map[string]*ProtocolInfo
	Structs   map[string]*StructInfo
	Functions map[string]*FuncInfo
	Constants map[string]string // name -> OwiftType
}

// NewRegistry initializes an empty Registry.
func NewRegistry(sdkVer, macOSMin string) *Registry {
	return &Registry{
		SDKVersion: sdkVer,
		MacOSMin:   macOSMin,
		FormatVer:  CacheFormatVersion,
		Classes:    make(map[string]*ClassInfo),
		Protocols:  make(map[string]*ProtocolInfo),
		Structs:    make(map[string]*StructInfo),
		Functions:  make(map[string]*FuncInfo),
		Constants:  make(map[string]string),
	}
}

type ClassInfo struct {
	Name         string
	Superclass   string
	IntroducedIn string
	Methods      map[string]*MethodInfo // key: selector
}

type ProtocolInfo struct {
	Name         string
	Inherits     []string
	IntroducedIn string
	Methods      map[string]*MethodInfo // key: selector
}

type MethodInfo struct {
	Selector      string
	IsClassMethod bool
	Optional      bool
	Params        []ParamInfo
	ReturnType    string
	ThrowsNSError bool // true when trailing Obj-C parameter is NSError**
	IntroducedIn  string
	FromXML       bool // true if loaded from .bridgesupport XML (XML takes priority)
}

type ParamInfo struct {
	Label string
	Type  string
}

type StructInfo struct {
	Name   string
	Fields map[string]string // field -> OwiftType
}

type FuncInfo struct {
	Name         string
	Params       []ParamInfo
	ReturnType   string
	IntroducedIn string
}

// EncodeToOwift converts an Objective-C @encode type string to an Owift type name (SPEC §4.5).
func EncodeToOwift(enc string) string {
	enc = strings.TrimSpace(enc)
	// Strip qualifiers (r=const, n=in, N=inout, o=out, O=bycopy, R=byref, V=oneway)
	for len(enc) > 0 && strings.ContainsRune("rnNoORV", rune(enc[0])) {
		enc = enc[1:]
	}
	switch enc {
	case "v":
		return "void"
	case "c":
		return "i8"
	case "C":
		return "ui8"
	case "B":
		return "bool"
	case "s":
		return "i16"
	case "S":
		return "ui16"
	case "i":
		return "i32"
	case "I":
		return "ui32"
	case "l", "q":
		return "i64"
	case "L", "Q":
		return "ui64"
	case "f":
		return "f32"
	case "d":
		return "f64"
	case "*":
		return "@cStr"
	case "^v":
		return "@cPtr"
	case "^?":
		return "@cFn() -> void"
	case "@":
		return "NSObject"
	case "^@":
		return "NSError**"
	default:
		if strings.HasPrefix(enc, "{") {
			// Struct encoding like {CGRect=...} or {_NSRect=...}
			inner := strings.TrimPrefix(enc, "{")
			if eq := strings.IndexByte(inner, '='); eq > 0 {
				name := strings.TrimPrefix(inner[:eq], "_")
				return name
			}
		}
		if strings.HasPrefix(enc, "^") {
			return "@cPtr"
		}
		return "NSObject"
	}
}

// OwiftToEncode converts an Owift type name to its Objective-C @encode string (SPEC §4.5).
func OwiftToEncode(owType string) string {
	switch owType {
	case "void", "Void":
		return "v"
	case "i8", "bool":
		return "c"
	case "ui8":
		return "C"
	case "i16":
		return "s"
	case "ui16":
		return "S"
	case "i32":
		return "i"
	case "ui32":
		return "I"
	case "i64", "isize", "int":
		return "q"
	case "ui64", "usize", "uint":
		return "Q"
	case "f32", "float":
		return "f"
	case "f64", "double":
		return "d"
	case "@cPtr":
		return "^v"
	case "@cStr":
		return "*"
	default:
		if strings.HasPrefix(owType, "@cFn") {
			return "^?"
		}
		return "@"
	}
}
