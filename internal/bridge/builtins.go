package bridge

// ApplyBuiltins populates missing core Cocoa types, macros, structs, and methods
// without overwriting entries already loaded from .bridgesupport XML (XML-first rule).
func ApplyBuiltins(r *Registry) {
	ensureClass := func(name, super string, methods ...*MethodInfo) {
		cls, ok := r.Classes[name]
		if !ok {
			cls = &ClassInfo{
				Name:       name,
				Superclass: super,
				Methods:    make(map[string]*MethodInfo),
			}
			r.Classes[name] = cls
		}
		if cls.Superclass == "" {
			cls.Superclass = super
		}
		for _, m := range methods {
			if existing, exists := cls.Methods[m.Selector]; exists && existing.FromXML {
				continue
			}
			if _, exists := cls.Methods[m.Selector]; !exists {
				cls.Methods[m.Selector] = m
			}
		}
	}

	ensureProto := func(name string, inherits []string, methods ...*MethodInfo) {
		p, ok := r.Protocols[name]
		if !ok {
			p = &ProtocolInfo{
				Name:     name,
				Inherits: inherits,
				Methods:  make(map[string]*MethodInfo),
			}
			r.Protocols[name] = p
		}
		for _, m := range methods {
			if existing, exists := p.Methods[m.Selector]; exists && existing.FromXML {
				continue
			}
			if _, exists := p.Methods[m.Selector]; !exists {
				p.Methods[m.Selector] = m
			}
		}
	}

	ensureClass("NSObject", "",
		&MethodInfo{Selector: "init", ReturnType: "NSObject"},
		&MethodInfo{Selector: "description", ReturnType: "String"},
	)

	ensureClass("NSString", "NSObject",
		&MethodInfo{
			Selector:      "stringWithContentsOfFile:encoding:error:",
			IsClassMethod: true,
			Params: []ParamInfo{
				{Label: "stringWithContentsOfFile", Type: "String"},
				{Label: "encoding", Type: "usize"},
			},
			ReturnType:    "String?",
			ThrowsNSError: true,
			IntroducedIn:  "10.4",
		},
		&MethodInfo{Selector: "length", ReturnType: "usize"},
		&MethodInfo{Selector: "UTF8String", ReturnType: "@cStr"},
	)

	ensureClass("NSError", "NSObject",
		&MethodInfo{Selector: "code", ReturnType: "isize"},
		&MethodInfo{Selector: "domain", ReturnType: "String"},
		&MethodInfo{Selector: "localizedDescription", ReturnType: "String"},
	)

	ensureClass("NSNotification", "NSObject",
		&MethodInfo{Selector: "name", ReturnType: "String"},
	)

	ensureClass("NSApplication", "NSObject",
		&MethodInfo{Selector: "sharedApplication", IsClassMethod: true, ReturnType: "NSApplication"},
		&MethodInfo{Selector: "run", ReturnType: "Void"},
		&MethodInfo{
			Selector:   "setDelegate:",
			Params:     []ParamInfo{{Label: "setDelegate", Type: "NSApplicationDelegate"}},
			ReturnType: "Void",
		},
		&MethodInfo{
			Selector:     "setActivationPolicy:",
			Params:       []ParamInfo{{Label: "setActivationPolicy", Type: "isize"}},
			ReturnType:   "bool",
			IntroducedIn: "10.6",
		},
		&MethodInfo{
			Selector:   "activateIgnoringOtherApps:",
			Params:     []ParamInfo{{Label: "activateIgnoringOtherApps", Type: "bool"}},
			ReturnType: "Void",
		},
		&MethodInfo{
			Selector:   "terminate:",
			Params:     []ParamInfo{{Label: "terminate", Type: "NSObject?"}},
			ReturnType: "Void",
		},
	)

	ensureClass("NSWindow", "NSObject",
		&MethodInfo{
			Selector: "initWithContentRect:styleMask:backing:defer:",
			Params: []ParamInfo{
				{Label: "contentRect", Type: "NSRect"},
				{Label: "styleMask", Type: "usize"},
				{Label: "backing", Type: "usize"},
				{Label: "defer", Type: "bool"},
			},
			ReturnType: "NSWindow",
		},
		&MethodInfo{
			Selector:   "setTitle:",
			Params:     []ParamInfo{{Label: "setTitle", Type: "String"}},
			ReturnType: "Void",
		},
		&MethodInfo{Selector: "title", ReturnType: "String"},
		&MethodInfo{Selector: "contentView", ReturnType: "NSView"},
		&MethodInfo{
			Selector:   "makeKeyAndOrderFront:",
			Params:     []ParamInfo{{Label: "makeKeyAndOrderFront", Type: "NSObject?"}},
			ReturnType: "Void",
		},
		&MethodInfo{
			Selector:   "setReleasedWhenClosed:",
			Params:     []ParamInfo{{Label: "setReleasedWhenClosed", Type: "bool"}},
			ReturnType: "Void",
		},
		&MethodInfo{Selector: "center", ReturnType: "Void"},
	)

	ensureClass("NSView", "NSObject",
		&MethodInfo{
			Selector:   "addSubview:",
			Params:     []ParamInfo{{Label: "addSubview", Type: "NSView"}},
			ReturnType: "Void",
		},
	)

	ensureClass("NSControl", "NSView",
		&MethodInfo{
			Selector:   "setStringValue:",
			Params:     []ParamInfo{{Label: "setStringValue", Type: "String"}},
			ReturnType: "Void",
		},
		&MethodInfo{Selector: "stringValue", ReturnType: "String"},
		&MethodInfo{
			Selector:   "setAlignment:",
			Params:     []ParamInfo{{Label: "setAlignment", Type: "isize"}},
			ReturnType: "Void",
		},
		&MethodInfo{
			Selector:   "setFont:",
			Params:     []ParamInfo{{Label: "setFont", Type: "NSFont"}},
			ReturnType: "Void",
		},
		&MethodInfo{
			Selector:   "setTarget:",
			Params:     []ParamInfo{{Label: "setTarget", Type: "NSObject?"}},
			ReturnType: "Void",
		},
		&MethodInfo{
			Selector:   "setAction:",
			Params:     []ParamInfo{{Label: "setAction", Type: "@cPtr"}},
			ReturnType: "Void",
		},
	)

	ensureClass("NSTextField", "NSControl",
		&MethodInfo{
			Selector:   "initWithFrame:",
			Params:     []ParamInfo{{Label: "frame", Type: "NSRect"}},
			ReturnType: "NSTextField",
		},
		&MethodInfo{
			Selector:   "setBezeled:",
			Params:     []ParamInfo{{Label: "setBezeled", Type: "bool"}},
			ReturnType: "Void",
		},
		&MethodInfo{
			Selector:   "setDrawsBackground:",
			Params:     []ParamInfo{{Label: "setDrawsBackground", Type: "bool"}},
			ReturnType: "Void",
		},
		&MethodInfo{
			Selector:   "setEditable:",
			Params:     []ParamInfo{{Label: "setEditable", Type: "bool"}},
			ReturnType: "Void",
		},
		&MethodInfo{
			Selector:   "setSelectable:",
			Params:     []ParamInfo{{Label: "setSelectable", Type: "bool"}},
			ReturnType: "Void",
		},
	)

	ensureClass("NSButton", "NSControl",
		&MethodInfo{
			Selector:   "initWithFrame:",
			Params:     []ParamInfo{{Label: "frame", Type: "NSRect"}},
			ReturnType: "NSButton",
		},
		&MethodInfo{
			Selector:   "setTitle:",
			Params:     []ParamInfo{{Label: "setTitle", Type: "String"}},
			ReturnType: "Void",
		},
		&MethodInfo{
			Selector:   "setBezelStyle:",
			Params:     []ParamInfo{{Label: "setBezelStyle", Type: "usize"}},
			ReturnType: "Void",
		},
		&MethodInfo{
			Selector:      "buttonWithTitle:target:action:",
			IsClassMethod: true,
			Params: []ParamInfo{
				{Label: "title", Type: "String"},
				{Label: "target", Type: "NSObject?"},
				{Label: "action", Type: "@cPtr"},
			},
			ReturnType:   "NSButton",
			IntroducedIn: "10.12",
		},
	)

	ensureClass("NSFont", "NSObject",
		&MethodInfo{
			Selector:      "systemFontOfSize:",
			IsClassMethod: true,
			Params:        []ParamInfo{{Label: "systemFontOfSize", Type: "f64"}},
			ReturnType:    "NSFont",
		},
	)

	ensureClass("NSProcessInfo", "NSObject",
		&MethodInfo{Selector: "processInfo", IsClassMethod: true, ReturnType: "NSProcessInfo"},
		&MethodInfo{Selector: "environment", ReturnType: "Dict<String, String>"},
	)

	ensureProto("NSObject", nil)
	ensureProto("NSApplicationDelegate", []string{"NSObject"},
		&MethodInfo{
			Selector:   "applicationDidFinishLaunching:",
			Optional:   true,
			Params:     []ParamInfo{{Label: "notification", Type: "NSNotification"}},
			ReturnType: "Void",
		},
		&MethodInfo{
			Selector:   "applicationShouldTerminateAfterLastWindowClosed:",
			Optional:   true,
			Params:     []ParamInfo{{Label: "sender", Type: "NSApplication"}},
			ReturnType: "bool",
		},
	)

	// Core Cocoa structs missing from or macro-defined in .bridgesupport
	if _, ok := r.Structs["NSPoint"]; !ok {
		r.Structs["NSPoint"] = &StructInfo{Name: "NSPoint", Fields: map[string]string{"x": "f64", "y": "f64"}}
	}
	if _, ok := r.Structs["NSSize"]; !ok {
		r.Structs["NSSize"] = &StructInfo{Name: "NSSize", Fields: map[string]string{"width": "f64", "height": "f64"}}
	}
	if _, ok := r.Structs["NSRect"]; !ok {
		r.Structs["NSRect"] = &StructInfo{Name: "NSRect", Fields: map[string]string{"origin": "NSPoint", "size": "NSSize"}}
	}

	if _, ok := r.Functions["NSMakeRect"]; !ok {
		r.Functions["NSMakeRect"] = &FuncInfo{
			Name: "NSMakeRect",
			Params: []ParamInfo{
				{Label: "x", Type: "f64"},
				{Label: "y", Type: "f64"},
				{Label: "w", Type: "f64"},
				{Label: "h", Type: "f64"},
			},
			ReturnType: "NSRect",
		}
	}

	defaultConstants := map[string]string{
		"NSApp":                              "NSApplication",
		"NSUTF8StringEncoding":               "usize",
		"NSWindowStyleMaskTitled":            "usize",
		"NSWindowStyleMaskClosable":          "usize",
		"NSWindowStyleMaskMiniaturizable":    "usize",
		"NSWindowStyleMaskResizable":         "usize",
		"NSBackingStoreBuffered":             "usize",
		"NSTextAlignmentCenter":              "isize",
		"NSTextAlignmentLeft":                "isize",
		"NSTextAlignmentRight":               "isize",
		"NSBezelStyleRounded":                "usize",
		"NSApplicationActivationPolicyRegular": "isize",
	}
	for k, v := range defaultConstants {
		if _, ok := r.Constants[k]; !ok {
			r.Constants[k] = v
		}
	}
}
