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
		&MethodInfo{
			Selector:      "stringWithUTF8String:",
			IsClassMethod: true,
			Params:        []ParamInfo{{Label: "stringWithUTF8String", Type: "@cStr"}},
			ReturnType:    "String?",
		},
		&MethodInfo{
			Selector:   "dataUsingEncoding:",
			Params:     []ParamInfo{{Label: "dataUsingEncoding", Type: "usize"}},
			ReturnType: "NSData?",
		},
		&MethodInfo{
			Selector: "initWithData:encoding:",
			Params: []ParamInfo{
				{Label: "data", Type: "NSData"},
				{Label: "encoding", Type: "usize"},
			},
			ReturnType: "String?",
		},
		&MethodInfo{
			Selector:   "stringByAppendingPathComponent:",
			Params:     []ParamInfo{{Label: "stringByAppendingPathComponent", Type: "String"}},
			ReturnType: "String",
		},
		&MethodInfo{Selector: "lastPathComponent", ReturnType: "String"},
		&MethodInfo{Selector: "stringByDeletingLastPathComponent", ReturnType: "String"},
		&MethodInfo{Selector: "pathExtension", ReturnType: "String"},
		&MethodInfo{Selector: "stringByDeletingPathExtension", ReturnType: "String"},
		&MethodInfo{Selector: "stringByStandardizingPath", ReturnType: "String"},
		&MethodInfo{Selector: "isAbsolutePath", ReturnType: "bool"},
	)

	ensureClass("NSData", "NSObject",
		&MethodInfo{Selector: "length", ReturnType: "usize"},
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
		&MethodInfo{Selector: "run", ReturnType: "void"},
		&MethodInfo{
			Selector:   "setDelegate:",
			Params:     []ParamInfo{{Label: "setDelegate", Type: "NSApplicationDelegate"}},
			ReturnType: "void",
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
			ReturnType: "void",
		},
		&MethodInfo{
			Selector:   "terminate:",
			Params:     []ParamInfo{{Label: "terminate", Type: "NSObject?"}},
			ReturnType: "void",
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
			ReturnType: "void",
		},
		&MethodInfo{Selector: "title", ReturnType: "String"},
		&MethodInfo{Selector: "contentView", ReturnType: "NSView"},
		&MethodInfo{
			Selector:   "makeKeyAndOrderFront:",
			Params:     []ParamInfo{{Label: "makeKeyAndOrderFront", Type: "NSObject?"}},
			ReturnType: "void",
		},
		&MethodInfo{
			Selector:   "setReleasedWhenClosed:",
			Params:     []ParamInfo{{Label: "setReleasedWhenClosed", Type: "bool"}},
			ReturnType: "void",
		},
		&MethodInfo{Selector: "center", ReturnType: "void"},
	)

	ensureClass("NSView", "NSObject",
		&MethodInfo{
			Selector:   "addSubview:",
			Params:     []ParamInfo{{Label: "addSubview", Type: "NSView"}},
			ReturnType: "void",
		},
	)

	ensureClass("NSControl", "NSView",
		&MethodInfo{
			Selector:   "setStringValue:",
			Params:     []ParamInfo{{Label: "setStringValue", Type: "String"}},
			ReturnType: "void",
		},
		&MethodInfo{Selector: "stringValue", ReturnType: "String"},
		&MethodInfo{
			Selector:   "setAlignment:",
			Params:     []ParamInfo{{Label: "setAlignment", Type: "isize"}},
			ReturnType: "void",
		},
		&MethodInfo{
			Selector:   "setFont:",
			Params:     []ParamInfo{{Label: "setFont", Type: "NSFont"}},
			ReturnType: "void",
		},
		&MethodInfo{
			Selector:   "setTarget:",
			Params:     []ParamInfo{{Label: "setTarget", Type: "NSObject?"}},
			ReturnType: "void",
		},
		&MethodInfo{
			Selector:   "setAction:",
			Params:     []ParamInfo{{Label: "setAction", Type: "@cPtr"}},
			ReturnType: "void",
		},
		&MethodInfo{
			Selector:   "setEnabled:",
			Params:     []ParamInfo{{Label: "setEnabled", Type: "bool"}},
			ReturnType: "void",
		},
		&MethodInfo{Selector: "isEnabled", ReturnType: "bool"},
		&MethodInfo{Selector: "cell", ReturnType: "NSObject"},
		&MethodInfo{
			Selector:   "setDoubleValue:",
			Params:     []ParamInfo{{Label: "setDoubleValue", Type: "f64"}},
			ReturnType: "void",
		},
		&MethodInfo{Selector: "doubleValue", ReturnType: "f64"},
	)

	ensureClass("NSTextFieldCell", "NSObject",
		&MethodInfo{
			Selector:   "setPlaceholderString:",
			Params:     []ParamInfo{{Label: "setPlaceholderString", Type: "String"}},
			ReturnType: "void",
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
			ReturnType: "void",
		},
		&MethodInfo{
			Selector:   "setDrawsBackground:",
			Params:     []ParamInfo{{Label: "setDrawsBackground", Type: "bool"}},
			ReturnType: "void",
		},
		&MethodInfo{
			Selector:   "setEditable:",
			Params:     []ParamInfo{{Label: "setEditable", Type: "bool"}},
			ReturnType: "void",
		},
		&MethodInfo{
			Selector:   "setSelectable:",
			Params:     []ParamInfo{{Label: "setSelectable", Type: "bool"}},
			ReturnType: "void",
		},
		&MethodInfo{
			Selector:   "setTextColor:",
			Params:     []ParamInfo{{Label: "setTextColor", Type: "NSColor"}},
			ReturnType: "void",
		},
		&MethodInfo{
			Selector:     "setPlaceholderString:",
			Params:       []ParamInfo{{Label: "setPlaceholderString", Type: "String"}},
			ReturnType:   "void",
			IntroducedIn: "10.10",
		},
		&MethodInfo{
			Selector:   "setDelegate:",
			Params:     []ParamInfo{{Label: "setDelegate", Type: "NSObject?"}},
			ReturnType: "void",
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
			ReturnType: "void",
		},
		&MethodInfo{Selector: "title", ReturnType: "String"},
		&MethodInfo{
			Selector:   "setBezelStyle:",
			Params:     []ParamInfo{{Label: "setBezelStyle", Type: "usize"}},
			ReturnType: "void",
		},
		&MethodInfo{Selector: "state", ReturnType: "isize"},
		&MethodInfo{
			Selector:   "setState:",
			Params:     []ParamInfo{{Label: "setState", Type: "isize"}},
			ReturnType: "void",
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

	ensureClass("NSSlider", "NSControl",
		&MethodInfo{
			Selector:   "initWithFrame:",
			Params:     []ParamInfo{{Label: "frame", Type: "NSRect"}},
			ReturnType: "NSSlider",
		},
		&MethodInfo{
			Selector:   "setMinValue:",
			Params:     []ParamInfo{{Label: "setMinValue", Type: "f64"}},
			ReturnType: "void",
		},
		&MethodInfo{Selector: "minValue", ReturnType: "f64"},
		&MethodInfo{
			Selector:   "setMaxValue:",
			Params:     []ParamInfo{{Label: "setMaxValue", Type: "f64"}},
			ReturnType: "void",
		},
		&MethodInfo{Selector: "maxValue", ReturnType: "f64"},
		&MethodInfo{
			Selector:   "setContinuous:",
			Params:     []ParamInfo{{Label: "setContinuous", Type: "bool"}},
			ReturnType: "void",
		},
	)

	ensureClass("NSImage", "NSObject",
		&MethodInfo{
			Selector:   "initWithContentsOfFile:",
			Params:     []ParamInfo{{Label: "contentsOfFile", Type: "String"}},
			ReturnType: "NSImage?",
		},
		&MethodInfo{
			Selector:      "imageWithSystemSymbolName:accessibilityDescription:",
			IsClassMethod: true,
			Params: []ParamInfo{
				{Label: "imageWithSystemSymbolName", Type: "String"},
				{Label: "accessibilityDescription", Type: "String?"},
			},
			ReturnType:   "NSImage?",
			IntroducedIn: "11.0",
		},
	)

	ensureClass("NSImageView", "NSControl",
		&MethodInfo{
			Selector:   "initWithFrame:",
			Params:     []ParamInfo{{Label: "frame", Type: "NSRect"}},
			ReturnType: "NSImageView",
		},
		&MethodInfo{
			Selector:   "setImage:",
			Params:     []ParamInfo{{Label: "setImage", Type: "NSImage?"}},
			ReturnType: "void",
		},
		&MethodInfo{Selector: "image", ReturnType: "NSImage?"},
		&MethodInfo{
			Selector:   "setImageScaling:",
			Params:     []ParamInfo{{Label: "setImageScaling", Type: "usize"}},
			ReturnType: "void",
		},
	)

	ensureClass("NSColor", "NSObject",
		&MethodInfo{
			Selector:      "colorWithCalibratedRed:green:blue:alpha:",
			IsClassMethod: true,
			Params: []ParamInfo{
				{Label: "colorWithCalibratedRed", Type: "f64"},
				{Label: "green", Type: "f64"},
				{Label: "blue", Type: "f64"},
				{Label: "alpha", Type: "f64"},
			},
			ReturnType: "NSColor",
		},
	)

	ensureClass("NSAlert", "NSObject",
		&MethodInfo{
			Selector:   "setMessageText:",
			Params:     []ParamInfo{{Label: "setMessageText", Type: "String"}},
			ReturnType: "void",
		},
		&MethodInfo{
			Selector:   "setInformativeText:",
			Params:     []ParamInfo{{Label: "setInformativeText", Type: "String"}},
			ReturnType: "void",
		},
		&MethodInfo{
			Selector:   "addButtonWithTitle:",
			Params:     []ParamInfo{{Label: "addButtonWithTitle", Type: "String"}},
			ReturnType: "NSObject",
		},
		&MethodInfo{Selector: "runModal", ReturnType: "isize"},
	)

	ensureClass("NSOpenPanel", "NSObject",
		&MethodInfo{Selector: "openPanel", IsClassMethod: true, ReturnType: "NSOpenPanel"},
		&MethodInfo{
			Selector:   "setTitle:",
			Params:     []ParamInfo{{Label: "setTitle", Type: "String"}},
			ReturnType: "void",
		},
		&MethodInfo{
			Selector:   "setCanChooseFiles:",
			Params:     []ParamInfo{{Label: "setCanChooseFiles", Type: "bool"}},
			ReturnType: "void",
		},
		&MethodInfo{
			Selector:   "setCanChooseDirectories:",
			Params:     []ParamInfo{{Label: "setCanChooseDirectories", Type: "bool"}},
			ReturnType: "void",
		},
		&MethodInfo{
			Selector:   "setAllowsMultipleSelection:",
			Params:     []ParamInfo{{Label: "setAllowsMultipleSelection", Type: "bool"}},
			ReturnType: "void",
		},
		&MethodInfo{Selector: "runModal", ReturnType: "isize"},
		&MethodInfo{Selector: "URL", ReturnType: "NSURL?"},
	)

	ensureClass("NSSavePanel", "NSObject",
		&MethodInfo{Selector: "savePanel", IsClassMethod: true, ReturnType: "NSSavePanel"},
		&MethodInfo{
			Selector:   "setTitle:",
			Params:     []ParamInfo{{Label: "setTitle", Type: "String"}},
			ReturnType: "void",
		},
		&MethodInfo{
			Selector:   "setNameFieldStringValue:",
			Params:     []ParamInfo{{Label: "setNameFieldStringValue", Type: "String"}},
			ReturnType: "void",
		},
		&MethodInfo{Selector: "runModal", ReturnType: "isize"},
		&MethodInfo{Selector: "URL", ReturnType: "NSURL?"},
	)

	ensureClass("NSURL", "NSObject",
		&MethodInfo{Selector: "path", ReturnType: "String?"},
	)

	ensureClass("NSFileManager", "NSObject",
		&MethodInfo{Selector: "defaultManager", IsClassMethod: true, ReturnType: "NSFileManager"},
		&MethodInfo{
			Selector:   "fileExistsAtPath:",
			Params:     []ParamInfo{{Label: "fileExistsAtPath", Type: "String"}},
			ReturnType: "bool",
		},
		&MethodInfo{
			Selector:      "removeItemAtPath:error:",
			Params:        []ParamInfo{{Label: "removeItemAtPath", Type: "String"}},
			ReturnType:    "bool",
			ThrowsNSError: true,
		},
		&MethodInfo{
			Selector: "createDirectoryAtPath:withIntermediateDirectories:attributes:error:",
			Params: []ParamInfo{
				{Label: "createDirectoryAtPath", Type: "String"},
				{Label: "withIntermediateDirectories", Type: "bool"},
				{Label: "attributes", Type: "NSObject?"},
			},
			ReturnType:    "bool",
			ThrowsNSError: true,
		},
		&MethodInfo{
			Selector:      "contentsOfDirectoryAtPath:error:",
			Params:        []ParamInfo{{Label: "contentsOfDirectoryAtPath", Type: "String"}},
			ReturnType:    "[String]?",
			ThrowsNSError: true,
		},
		&MethodInfo{
			Selector: "moveItemAtPath:toPath:error:",
			Params: []ParamInfo{
				{Label: "moveItemAtPath", Type: "String"},
				{Label: "toPath", Type: "String"},
			},
			ReturnType:    "bool",
			ThrowsNSError: true,
		},
		&MethodInfo{
			Selector: "copyItemAtPath:toPath:error:",
			Params: []ParamInfo{
				{Label: "copyItemAtPath", Type: "String"},
				{Label: "toPath", Type: "String"},
			},
			ReturnType:    "bool",
			ThrowsNSError: true,
		},
		&MethodInfo{Selector: "currentDirectoryPath", ReturnType: "String"},
	)

	ensureClass("NSJSONSerialization", "NSObject",
		&MethodInfo{
			Selector:      "isValidJSONObject:",
			IsClassMethod: true,
			Params:        []ParamInfo{{Label: "isValidJSONObject", Type: "NSObject"}},
			ReturnType:    "bool",
			IntroducedIn:  "10.7",
		},
		&MethodInfo{
			Selector:      "JSONObjectWithData:options:error:",
			IsClassMethod: true,
			Params: []ParamInfo{
				{Label: "JSONObjectWithData", Type: "NSObject"},
				{Label: "options", Type: "usize"},
			},
			ReturnType:    "NSObject?",
			ThrowsNSError: true,
			IntroducedIn:  "10.7",
		},
		&MethodInfo{
			Selector:      "dataWithJSONObject:options:error:",
			IsClassMethod: true,
			Params: []ParamInfo{
				{Label: "dataWithJSONObject", Type: "NSObject"},
				{Label: "options", Type: "usize"},
			},
			ReturnType:    "NSObject?",
			ThrowsNSError: true,
			IntroducedIn:  "10.7",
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
		&MethodInfo{Selector: "processIdentifier", ReturnType: "i32"},
		&MethodInfo{Selector: "arguments", ReturnType: "[String]"},
	)

	ensureProto("NSObject", nil)
	ensureProto("NSApplicationDelegate", []string{"NSObject"},
		&MethodInfo{
			Selector:   "applicationDidFinishLaunching:",
			Optional:   true,
			Params:     []ParamInfo{{Label: "notification", Type: "NSNotification"}},
			ReturnType: "void",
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
		"NSImageScaleProportionallyUpOrDown": "usize",
		"NSJSONReadingMutableContainers":     "usize",
		"NSJSONReadingAllowFragments":        "usize",
		"NSJSONWritingPrettyPrinted":         "usize",
		"NSFileHandlingPanelOKButton":        "isize",
		"NSAlertFirstButtonReturn":           "isize",
	}
	for k, v := range defaultConstants {
		if _, ok := r.Constants[k]; !ok {
			r.Constants[k] = v
		}
	}
}
