package lsp

import (
	"fmt"
	"sort"
	"strings"
	"unicode"

	"owift/internal/analyzer"
	"owift/internal/ast"
	"owift/internal/token"
)

// --- Code Actions (Quick Fix) ---

func (s *Server) handleCodeAction(params CodeActionParams) []CodeAction {
	actions := make([]CodeAction, 0)
	text := s.docs[params.TextDocument.URI]
	lines := strings.Split(text, "\n")

	for _, diag := range params.Context.Diagnostics {
		msg := diag.Message

		// 1. Remove trailing ';' after block statements or empty ';' statement
		if strings.Contains(msg, "unexpected ';'") || strings.Contains(msg, "trailing ';'") || strings.Contains(msg, "empty ';' statement") {
			editRange := diag.Range
			if diag.Range.Start.Line < len(lines) {
				ln := lines[diag.Range.Start.Line]
				if diag.Range.Start.Character < len(ln) && ln[diag.Range.Start.Character] == ';' {
					editRange.End = Position{Line: diag.Range.Start.Line, Character: diag.Range.Start.Character + 1}
				}
			}
			actions = append(actions, CodeAction{
				Title:       "Remove unnecessary ';'",
				Kind:        "quickfix",
				Diagnostics: []LSPDiagnostic{diag},
				Edit: &WorkspaceEdit{
					Changes: map[string][]TextEdit{
						params.TextDocument.URI: {{Range: editRange, NewText: ""}},
					},
				},
			})
			continue
		}

		// 2. Replace forbidden C bitwise operators with Owift keywords
		bitwiseMap := []struct {
			op  string
			rep string
		}{
			{"'&'", "bitand"},
			{"'|'", "bitor"},
			{"'^'", "xor"},
			{"'~'", "bitnot"},
			{"'<<'", "shl"},
			{"'>>'", "shr"},
		}
		for _, bw := range bitwiseMap {
			if strings.Contains(msg, "C bitwise operator "+bw.op) {
				actions = append(actions, CodeAction{
					Title:       fmt.Sprintf("Replace with '%s'", bw.rep),
					Kind:        "quickfix",
					Diagnostics: []LSPDiagnostic{diag},
					Edit: &WorkspaceEdit{
						Changes: map[string][]TextEdit{
							params.TextDocument.URI: {{Range: diag.Range, NewText: bw.rep}},
						},
					},
				})
				break
			}
		}

		// 3. Add missing 'override' modifier on method
		if strings.Contains(msg, "must be marked 'override'") && diag.Range.Start.Line < len(lines) {
			ln := lines[diag.Range.Start.Line]
			if idx := strings.Index(ln, "func "); idx >= 0 {
				insPos := Position{Line: diag.Range.Start.Line, Character: idx}
				actions = append(actions, CodeAction{
					Title:       "Add 'override' modifier",
					Kind:        "quickfix",
					Diagnostics: []LSPDiagnostic{diag},
					Edit: &WorkspaceEdit{
						Changes: map[string][]TextEdit{
							params.TextDocument.URI: {{
								Range:   Range{Start: insPos, End: insPos},
								NewText: "override ",
							}},
						},
					},
				})
			}
		}

		// 4. Replace ambiguous `[:]` with `Dict<String, String>{}`
		if strings.Contains(msg, "ambiguous empty dictionary literal '[:]'") {
			editRange := diag.Range
			editRange.End = Position{Line: diag.Range.Start.Line, Character: diag.Range.Start.Character + 3}
			actions = append(actions, CodeAction{
				Title:       "Replace '[:]' with 'Dict<String, String>{}'",
				Kind:        "quickfix",
				Diagnostics: []LSPDiagnostic{diag},
				Edit: &WorkspaceEdit{
					Changes: map[string][]TextEdit{
						params.TextDocument.URI: {{Range: editRange, NewText: "Dict<String, String>{}"}},
					},
				},
			})
		}
	}

	return actions
}

// --- Hover ---

func (s *Server) handleHover(params TextDocumentPositionParams) *Hover {
	snap := s.snapshots[params.TextDocument.URI]
	if snap == nil || snap.analysis == nil {
		return nil
	}
	text := s.docs[params.TextDocument.URI]
	word, qualifier := wordAndQualifierAt(text, params.Position)
	if word == "" {
		return nil
	}

	mod, ok := snap.analysis.Modules.Get(snap.modName)
	if !ok {
		return nil
	}

	// 1. Qualified reference: `modOrVar.member`
	if qualifier != "" {
		// 1a. Module alias or module name
		if targetMod := resolveModuleRef(snap, mod, qualifier); targetMod != nil {
			if sym, found := targetMod.Scope.Lookup(word); found {
				return markdownHover(formatSymbolSignature(sym, targetMod.Name))
			}
		}
		// 1b. Local/module variable member (field or method)
		if varType := resolveVarTypeAtPos(mod, snap, qualifier, params.Position.Line+1); varType != nil {
			if info := describeMemberOfType(snap, mod, varType, word); info != "" {
				return markdownHover(info)
			}
		}
		// 1c. Enum case: EnumName.caseName
		if sym, found := mod.Scope.Lookup(qualifier); found && sym.Kind == analyzer.SymEnum {
			if ed, ok := sym.Decl.(*ast.EnumDecl); ok {
				for _, ec := range ed.Cases {
					if ec.Name == word {
						return markdownHover(fmt.Sprintf("```owift\ncase %s.%s\n```", ed.Name, ec.Name))
					}
				}
			}
		}
		// 1d. Cocoa class method: NSWindow.foo
		if snap.reg != nil {
			if cls, ok := snap.reg.Classes[qualifier]; ok {
				for _, m := range cls.Methods {
					base := selectorBaseName(m.Selector)
					if base == word || m.Selector == word {
						return markdownHover(fmt.Sprintf("```owift\nfunc %s.%s(...) -> %s\n```\nCocoa bridge method (`%s`)", qualifier, base, m.ReturnType, m.Selector))
					}
				}
			}
		}
	}

	// 2. Module alias or module name itself
	if targetMod := resolveModuleRef(snap, mod, word); targetMod != nil {
		return markdownHover(fmt.Sprintf("```owift\nmodule %s\n```\nSource: `%s`", targetMod.Name, targetMod.RelPath))
	}

	// 3. Local variable / parameter at cursor line
	if localSym := findLocalDeclAtLine(mod.File, word, params.Position.Line+1); localSym != nil {
		return markdownHover(fmt.Sprintf("```owift\n%s %s: %s\n```", localSym.kind, localSym.name, analyzer.FormatType(localSym.typ)))
	}

	// 4. Current module top-level symbol
	if sym, found := mod.Scope.Lookup(word); found {
		return markdownHover(formatSymbolSignature(sym, mod.Name))
	}

	// 5. Built-in Owift functions & primitive types
	if doc, ok := builtinDocs[word]; ok {
		return markdownHover(doc)
	}

	// 6. Cocoa bridge class / struct / function
	if snap.reg != nil {
		if _, ok := snap.reg.Classes[word]; ok {
			return markdownHover(fmt.Sprintf("```owift\nclass %s\n```\nCocoa framework class", word))
		}
		if _, ok := snap.reg.Structs[word]; ok {
			return markdownHover(fmt.Sprintf("```owift\nobject %s\n```\nCocoa C struct", word))
		}
		if fn, ok := snap.reg.Functions[word]; ok {
			return markdownHover(fmt.Sprintf("```owift\nfunc %s(...) -> %s\n```\nCocoa C function", word, fn.ReturnType))
		}
	}

	return nil
}

// --- Go to Definition ---

func (s *Server) handleDefinition(params TextDocumentPositionParams) *Location {
	snap := s.snapshots[params.TextDocument.URI]
	if snap == nil || snap.analysis == nil {
		return nil
	}
	text := s.docs[params.TextDocument.URI]
	word, qualifier := wordAndQualifierAt(text, params.Position)
	if word == "" {
		return nil
	}

	mod, ok := snap.analysis.Modules.Get(snap.modName)
	if !ok {
		return nil
	}

	// 1. Qualified: `mod.sym` or `var.member` or `Enum.case`
	if qualifier != "" {
		if targetMod := resolveModuleRef(snap, mod, qualifier); targetMod != nil {
			if sym, found := targetMod.Scope.Lookup(word); found {
				return posToLocation(snap, sym.Pos)
			}
		}
		if varType := resolveVarTypeAtPos(mod, snap, qualifier, params.Position.Line+1); varType != nil {
			if pos, ok := findMemberPosOfType(snap, mod, varType, word); ok {
				return posToLocation(snap, pos)
			}
		}
		if sym, found := mod.Scope.Lookup(qualifier); found && sym.Kind == analyzer.SymEnum {
			if ed, ok := sym.Decl.(*ast.EnumDecl); ok {
				for _, ec := range ed.Cases {
					if ec.Name == word {
						return posToLocation(snap, ec.Pos)
					}
				}
			}
		}
	}

	// 2. Module alias or module name -> jump to top of module file
	if targetMod := resolveModuleRef(snap, mod, word); targetMod != nil {
		return posToLocation(snap, token.Pos{File: targetMod.RelPath, Line: 1, Col: 1, Length: 1})
	}

	// 3. Local variable / parameter
	if localSym := findLocalDeclAtLine(mod.File, word, params.Position.Line+1); localSym != nil {
		return posToLocation(snap, localSym.pos)
	}

	// 4. Current module top-level symbol
	if sym, found := mod.Scope.Lookup(word); found {
		return posToLocation(snap, sym.Pos)
	}

	return nil
}

// --- Completion ---

func (s *Server) handleCompletion(params TextDocumentPositionParams) CompletionList {
	items := make([]CompletionItem, 0)
	snap := s.snapshots[params.TextDocument.URI]
	text := s.docs[params.TextDocument.URI]

	linePrefix := getLinePrefix(text, params.Position)

	// 1. `import std.` completion
	trimmed := strings.TrimSpace(linePrefix)
	if strings.HasPrefix(trimmed, "import std.") {
		for _, m := range []struct{ name, doc string }{
			{"path", "Cross-module path manipulation (join, base, dir, ext, stem, clean, isAbs)"},
			{"fs", "File system & environment helpers (exists, readText, writeText, mkdir, remove, listDir, env)"},
			{"json", "Pure Owift JSON parser & serializer (JsonKind, JsonValue, parse, stringify)"},
			{"cf", "Safe CoreFoundation bridge helpers & RAII handle (CFHandle, takeString, readI32, release)"},
			{"regex", "NSRegularExpression wrapper (compile, isMatch, find, findAll, replaceAll)"},
			{"process", "External process execution & stdout/stderr capture (run, runShell, pid)"},
			{"http", "NSURLSession synchronous HTTP client (request, get, post, HttpResponse)"},
		} {
			items = append(items, CompletionItem{
				Label:         m.name,
				Kind:          CompletionKindModule,
				Detail:        "std." + m.name,
				Documentation: m.doc,
			})
		}
		return CompletionList{Items: items}
	}

	if snap == nil || snap.analysis == nil {
		return CompletionList{Items: items}
	}
	mod, ok := snap.analysis.Modules.Get(snap.modName)
	if !ok {
		return CompletionList{Items: items}
	}

	// 2. Dot-member completion: `ident.<prefix>`
	if recv, prefix, isDot := extractDotCompletionContext(linePrefix); isDot {
		// 2a. Module alias or module name
		if targetMod := resolveModuleRef(snap, mod, recv); targetMod != nil {
			targetMod.Scope.Symbols.Range(func(name string, sym *analyzer.Symbol) bool {
				if !sym.Exported {
					return true
				}
				if prefix != "" && !strings.HasPrefix(name, prefix) {
					return true
				}
				items = append(items, CompletionItem{
					Label:  name,
					Kind:   symbolCompletionKind(sym.Kind),
					Detail: formatSymbolOneLine(sym),
				})
				return true
			})
			sortCompletionItems(items)
			return CompletionList{Items: items}
		}

		// 2b. Enum cases
		if sym, found := mod.Scope.Lookup(recv); found && sym.Kind == analyzer.SymEnum {
			if ed, ok := sym.Decl.(*ast.EnumDecl); ok {
				for _, ec := range ed.Cases {
					if prefix == "" || strings.HasPrefix(ec.Name, prefix) {
						items = append(items, CompletionItem{
							Label:  ec.Name,
							Kind:   CompletionKindEnumMem,
							Detail: ed.Name + "." + ec.Name,
						})
					}
				}
				return CompletionList{Items: items}
			}
		}

		// 2c. Variable / receiver type members
		if varType := resolveVarTypeAtPos(mod, snap, recv, params.Position.Line+1); varType != nil {
			items = append(items, completeMembersOfType(snap, mod, varType, prefix)...)
			sortCompletionItems(items)
			return CompletionList{Items: items}
		}

		// 2d. Cocoa class static methods
		if snap.reg != nil {
			if cls, ok := snap.reg.Classes[recv]; ok {
				for _, m := range cls.Methods {
					base := selectorBaseName(m.Selector)
					if prefix == "" || strings.HasPrefix(base, prefix) {
						items = append(items, CompletionItem{
							Label:  base,
							Kind:   CompletionKindMethod,
							Detail: fmt.Sprintf("(%s) -> %s", m.Selector, m.ReturnType),
						})
					}
				}
				sortCompletionItems(items)
				return CompletionList{Items: items}
			}
		}
		return CompletionList{Items: items}
	}

	// 3. General identifier completion
	prefix := extractIdentPrefix(linePrefix)
	seen := make(map[string]bool)
	addItem := func(item CompletionItem) {
		if seen[item.Label] {
			return
		}
		if prefix != "" && !strings.HasPrefix(strings.ToLower(item.Label), strings.ToLower(prefix)) {
			return
		}
		seen[item.Label] = true
		items = append(items, item)
	}

	// Locals in enclosing function
	for _, loc := range collectLocalsAtLine(mod.File, params.Position.Line+1) {
		addItem(CompletionItem{
			Label:  loc.name,
			Kind:   CompletionKindVariable,
			Detail: analyzer.FormatType(loc.typ),
		})
	}

	// Imported aliases
	for alias, target := range mod.Aliases {
		addItem(CompletionItem{
			Label:  alias,
			Kind:   CompletionKindModule,
			Detail: "module " + target,
		})
	}

	// Current module symbols
	mod.Scope.Symbols.Range(func(name string, sym *analyzer.Symbol) bool {
		addItem(CompletionItem{
			Label:  name,
			Kind:   symbolCompletionKind(sym.Kind),
			Detail: formatSymbolOneLine(sym),
		})
		return true
	})

	// Owift built-in functions and types
	for name, detail := range builtinCompletionDetails {
		addItem(CompletionItem{
			Label:  name,
			Kind:   CompletionKindFunction,
			Detail: detail,
		})
	}
	for _, kw := range owiftKeywordsAndTypes {
		addItem(CompletionItem{
			Label: kw,
			Kind:  CompletionKindKeyword,
		})
	}

	// Cocoa bridge classes
	if snap.reg != nil {
		for clsName := range snap.reg.Classes {
			addItem(CompletionItem{
				Label:  clsName,
				Kind:   CompletionKindClass,
				Detail: "Cocoa class",
			})
		}
	}

	sortCompletionItems(items)
	return CompletionList{Items: items}
}

// --- Helpers ---

func markdownHover(md string) *Hover {
	return &Hover{
		Contents: MarkupContent{
			Kind:  "markdown",
			Value: md,
		},
	}
}

func posToLocation(snap *docSnapshot, pos token.Pos) *Location {
	if pos.Line <= 0 {
		return nil
	}
	targetURI := snap.uri
	if pos.File != "" {
		if abs, ok := snap.logicalToAbs[pos.File]; ok {
			targetURI = pathToURI(abs)
		} else if abs, ok := snap.logicalToAbs[strings.TrimPrefix(pos.File, "./")]; ok {
			targetURI = pathToURI(abs)
		}
	}
	line := pos.Line - 1
	col := pos.Col - 1
	if col < 0 {
		col = 0
	}
	length := pos.Length
	if length <= 0 {
		length = 1
	}
	return &Location{
		URI: targetURI,
		Range: Range{
			Start: Position{Line: line, Character: col},
			End:   Position{Line: line, Character: col + length},
		},
	}
}

func resolveModuleRef(snap *docSnapshot, mod *analyzer.ModuleInfo, name string) *analyzer.ModuleInfo {
	if resolved, ok := mod.Aliases[name]; ok {
		if tm, ok := snap.analysis.Modules.Get(resolved); ok {
			return tm
		}
	}
	if tm, ok := snap.analysis.Modules.Get(name); ok && tm.Name != mod.Name {
		return tm
	}
	return nil
}

func isIdentRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '@'
}

func wordAndQualifierAt(text string, pos Position) (word, qualifier string) {
	lines := strings.Split(text, "\n")
	if pos.Line < 0 || pos.Line >= len(lines) {
		return "", ""
	}
	runes := []rune(lines[pos.Line])
	col := pos.Character
	if col < 0 {
		return "", ""
	}
	if col >= len(runes) {
		col = len(runes) - 1
	}
	if col < 0 || !isIdentRune(runes[col]) {
		if col > 0 && isIdentRune(runes[col-1]) {
			col--
		} else {
			return "", ""
		}
	}
	start := col
	for start > 0 && isIdentRune(runes[start-1]) {
		start--
	}
	end := col + 1
	for end < len(runes) && isIdentRune(runes[end]) {
		end++
	}
	word = string(runes[start:end])

	// Check if preceded by `qualifier.` or `qualifier?.`
	qEnd := start
	if qEnd > 0 && runes[qEnd-1] == '.' {
		qEnd--
		if qEnd > 0 && runes[qEnd-1] == '?' {
			qEnd--
		}
		qStart := qEnd
		for qStart > 0 && isIdentRune(runes[qStart-1]) {
			qStart--
		}
		if qStart < qEnd {
			qualifier = string(runes[qStart:qEnd])
		}
	}
	return word, qualifier
}

func getLinePrefix(text string, pos Position) string {
	lines := strings.Split(text, "\n")
	if pos.Line < 0 || pos.Line >= len(lines) {
		return ""
	}
	runes := []rune(lines[pos.Line])
	col := pos.Character
	if col < 0 {
		return ""
	}
	if col > len(runes) {
		col = len(runes)
	}
	return string(runes[:col])
}

func extractDotCompletionContext(linePrefix string) (recv, prefix string, ok bool) {
	runes := []rune(linePrefix)
	i := len(runes)
	for i > 0 && isIdentRune(runes[i-1]) {
		i--
	}
	prefix = string(runes[i:])
	if i == 0 || runes[i-1] != '.' {
		return "", "", false
	}
	dotIdx := i - 1
	if dotIdx > 0 && runes[dotIdx-1] == '?' {
		dotIdx--
	}
	rEnd := dotIdx
	rStart := rEnd
	for rStart > 0 && isIdentRune(runes[rStart-1]) {
		rStart--
	}
	if rStart == rEnd {
		return "", "", false
	}
	return string(runes[rStart:rEnd]), prefix, true
}

func extractIdentPrefix(linePrefix string) string {
	runes := []rune(linePrefix)
	i := len(runes)
	for i > 0 && isIdentRune(runes[i-1]) {
		i--
	}
	return string(runes[i:])
}

type localBinding struct {
	name string
	kind string // "let", "var", "param"
	typ  ast.TypeExpr
	pos  token.Pos
}

func findLocalDeclAtLine(file *ast.File, name string, line int) *localBinding {
	for _, b := range collectLocalsAtLine(file, line) {
		if b.name == name {
			return &b
		}
	}
	return nil
}

func collectLocalsAtLine(file *ast.File, line int) []localBinding {
	if file == nil {
		return nil
	}
	var out []localBinding
	collectFromBlock := func(params []ast.Param, body *ast.BlockStmt, selfType ast.TypeExpr) {
		if selfType != nil {
			out = append(out, localBinding{name: "self", kind: "let", typ: selfType})
		}
		for _, p := range params {
			out = append(out, localBinding{name: p.Name, kind: "param", typ: p.Type, pos: p.Pos})
		}
		var walk func(stmt ast.Stmt)
		walk = func(stmt ast.Stmt) {
			if stmt == nil || stmt.Span().Line > line {
				return
			}
			switch s := stmt.(type) {
			case *ast.BlockStmt:
				for _, st := range s.Stmts {
					walk(st)
				}
			case *ast.VarDecl:
				k := "var"
				if s.IsLet {
					k = "let"
				}
				out = append(out, localBinding{name: s.Name, kind: k, typ: s.Type, pos: s.NamePos})
			case *ast.IfStmt:
				if s.IfLetName != "" {
					out = append(out, localBinding{name: s.IfLetName, kind: "let", pos: s.Pos})
				}
				walk(s.Then)
				walk(s.Else)
			case *ast.GuardStmt:
				if s.GuardLetName != "" {
					out = append(out, localBinding{name: s.GuardLetName, kind: "let", pos: s.Pos})
				}
				walk(s.Else)
			case *ast.ForStmt:
				out = append(out, localBinding{name: s.VarName, kind: "let", pos: s.Pos})
				walk(s.Body)
			case *ast.WhileStmt:
				walk(s.Body)
			case *ast.SwitchStmt:
				for _, sc := range s.Cases {
					for _, st := range sc.Body {
						walk(st)
					}
				}
			}
		}
		walk(body)
	}

	// Find the declaration whose start line is <= line and closest to line
	var bestFn *ast.FuncDecl
	var bestSelf ast.TypeExpr
	for _, d := range file.Decls {
		switch n := d.(type) {
		case *ast.FuncDecl:
			if n.Pos.Line <= line && (bestFn == nil || n.Pos.Line >= bestFn.Pos.Line) {
				bestFn = n
				bestSelf = nil
			}
		case *ast.ObjectDecl:
			for _, m := range n.Members {
				if fn, ok := m.(*ast.FuncDecl); ok && fn.Pos.Line <= line && (bestFn == nil || fn.Pos.Line >= bestFn.Pos.Line) {
					bestFn = fn
					bestSelf = &ast.NamedType{Name: n.Name}
				}
			}
		case *ast.ClassDecl:
			for _, m := range n.Members {
				if fn, ok := m.(*ast.FuncDecl); ok && fn.Pos.Line <= line && (bestFn == nil || fn.Pos.Line >= bestFn.Pos.Line) {
					bestFn = fn
					bestSelf = &ast.NamedType{Name: n.Name}
				}
			}
		}
	}
	if bestFn != nil {
		collectFromBlock(bestFn.Params, bestFn.Body, bestSelf)
	}
	return out
}

func resolveVarTypeAtPos(mod *analyzer.ModuleInfo, snap *docSnapshot, name string, line int) ast.TypeExpr {
	if loc := findLocalDeclAtLine(mod.File, name, line); loc != nil && loc.typ != nil {
		return loc.typ
	}
	if sym, ok := mod.Scope.Lookup(name); ok && sym.Type != nil {
		return sym.Type
	}
	return nil
}

func describeMemberOfType(snap *docSnapshot, mod *analyzer.ModuleInfo, t ast.TypeExpr, member string) string {
	if opt, ok := t.(*ast.OptionalType); ok {
		t = opt.Inner
	}
	nt, ok := t.(*ast.NamedType)
	if !ok {
		return ""
	}
	targetMod := mod
	if nt.Module != "" {
		if tm := resolveModuleRef(snap, mod, nt.Module); tm != nil {
			targetMod = tm
		}
	}
	if sym, ok := targetMod.Scope.Lookup(nt.Name); ok {
		switch decl := sym.Decl.(type) {
		case *ast.ObjectDecl:
			subst := analyzer.BuildTypeSubst(decl.TypeParams, nt.TypeArgs)
			for _, m := range decl.Members {
				switch mem := m.(type) {
				case *ast.VarDecl:
					if mem.Name == member {
						return fmt.Sprintf("```owift\nvar %s: %s\n```", mem.Name, analyzer.FormatType(analyzer.SubstituteType(mem.Type, subst)))
					}
				case *ast.FuncDecl:
					if mem.Name == member {
						return formatFuncSignatureWithSubst(mem, subst)
					}
				}
			}
		case *ast.ClassDecl:
			for _, m := range decl.Members {
				switch mem := m.(type) {
				case *ast.VarDecl:
					if mem.Name == member {
						return fmt.Sprintf("```owift\nvar %s: %s\n```", mem.Name, analyzer.FormatType(mem.Type))
					}
				case *ast.FuncDecl:
					if mem.Name == member {
						return formatFuncSignatureWithSubst(mem, nil)
					}
				}
			}
		}
	}
	return ""
}

func findMemberPosOfType(snap *docSnapshot, mod *analyzer.ModuleInfo, t ast.TypeExpr, member string) (token.Pos, bool) {
	if opt, ok := t.(*ast.OptionalType); ok {
		t = opt.Inner
	}
	nt, ok := t.(*ast.NamedType)
	if !ok {
		return token.Pos{}, false
	}
	targetMod := mod
	if nt.Module != "" {
		if tm := resolveModuleRef(snap, mod, nt.Module); tm != nil {
			targetMod = tm
		}
	}
	if sym, ok := targetMod.Scope.Lookup(nt.Name); ok {
		switch decl := sym.Decl.(type) {
		case *ast.ObjectDecl:
			for _, m := range decl.Members {
				switch mem := m.(type) {
				case *ast.VarDecl:
					if mem.Name == member {
						return mem.NamePos, true
					}
				case *ast.FuncDecl:
					if mem.Name == member {
						return mem.NamePos, true
					}
				}
			}
		case *ast.ClassDecl:
			for _, m := range decl.Members {
				switch mem := m.(type) {
				case *ast.VarDecl:
					if mem.Name == member {
						return mem.NamePos, true
					}
				case *ast.FuncDecl:
					if mem.Name == member {
						return mem.NamePos, true
					}
				}
			}
		}
	}
	return token.Pos{}, false
}

func completeMembersOfType(snap *docSnapshot, mod *analyzer.ModuleInfo, t ast.TypeExpr, prefix string) []CompletionItem {
	if opt, ok := t.(*ast.OptionalType); ok {
		t = opt.Inner
	}
	var out []CompletionItem
	add := func(label string, kind int, detail string) {
		if prefix != "" && !strings.HasPrefix(label, prefix) {
			return
		}
		out = append(out, CompletionItem{Label: label, Kind: kind, Detail: detail})
	}

	switch ty := t.(type) {
	case *ast.ArrayType:
		add("count", CompletionKindProperty, "usize")
		add("isEmpty", CompletionKindMethod, "() -> bool")
		add("append", CompletionKindMethod, "(elem) -> void")
		add("pop", CompletionKindMethod, "() -> Elem?")
		add("first", CompletionKindMethod, "() -> Elem?")
		add("last", CompletionKindMethod, "() -> Elem?")
		add("contains", CompletionKindMethod, "(elem) -> bool")
		add("join", CompletionKindMethod, "(sep: String) -> String")
		add("removeAt", CompletionKindMethod, "(index: i64) -> void")
		add("insert", CompletionKindMethod, "(index: i64, elem) -> void")
		add("clear", CompletionKindMethod, "() -> void")
	case *ast.DictType:
		add("count", CompletionKindProperty, "usize")
		add("isEmpty", CompletionKindMethod, "() -> bool")
		add("has", CompletionKindMethod, "(key) -> bool")
		add("keys", CompletionKindMethod, "() -> [Key]")
		add("values", CompletionKindMethod, "() -> [Value]")
		add("remove", CompletionKindMethod, "(key) -> void")
		add("clear", CompletionKindMethod, "() -> void")
	case *ast.CSliceType:
		add("ptr", CompletionKindField, "@cPtr<"+analyzer.FormatType(ty.Elem)+">")
		add("count", CompletionKindField, "i64")
	case *ast.NamedType:
		if ty.Name == "String" {
			add("len", CompletionKindMethod, "() -> i64")
			add("contains", CompletionKindMethod, "(sub: String) -> bool")
			add("hasPrefix", CompletionKindMethod, "(p: String) -> bool")
			add("hasSuffix", CompletionKindMethod, "(s: String) -> bool")
			add("split", CompletionKindMethod, "(sep: String) -> [String]")
			add("replace", CompletionKindMethod, "(old: String, new: String) -> String")
			add("trim", CompletionKindMethod, "() -> String")
			add("upper", CompletionKindMethod, "() -> String")
			add("lower", CompletionKindMethod, "() -> String")
			add("slice", CompletionKindMethod, "(start: i64, len: i64) -> String")
			add("indexOf", CompletionKindMethod, "(sub: String) -> i64")
			add("toInt", CompletionKindMethod, "() -> i64?")
			add("toFloat", CompletionKindMethod, "() -> f64?")
			return out
		}
		targetMod := mod
		if ty.Module != "" {
			if tm := resolveModuleRef(snap, mod, ty.Module); tm != nil {
				targetMod = tm
			}
		}
		if sym, ok := targetMod.Scope.Lookup(ty.Name); ok {
			switch decl := sym.Decl.(type) {
			case *ast.ObjectDecl:
				subst := analyzer.BuildTypeSubst(decl.TypeParams, ty.TypeArgs)
				for _, m := range decl.Members {
					switch mem := m.(type) {
					case *ast.VarDecl:
						add(mem.Name, CompletionKindField, analyzer.FormatType(analyzer.SubstituteType(mem.Type, subst)))
					case *ast.FuncDecl:
						add(mem.Name, CompletionKindMethod, formatFuncOneLine(mem, subst))
					}
				}
			case *ast.ClassDecl:
				for _, m := range decl.Members {
					switch mem := m.(type) {
					case *ast.VarDecl:
						add(mem.Name, CompletionKindField, analyzer.FormatType(mem.Type))
					case *ast.FuncDecl:
						add(mem.Name, CompletionKindMethod, formatFuncOneLine(mem, nil))
					}
				}
			}
		}
		if snap.reg != nil {
			if cls, ok := snap.reg.Classes[ty.Name]; ok {
				for _, m := range cls.Methods {
					add(selectorBaseName(m.Selector), CompletionKindMethod, fmt.Sprintf("(%s) -> %s", m.Selector, m.ReturnType))
				}
			}
		}
	}
	return out
}

func selectorBaseName(sel string) string {
	if idx := strings.IndexByte(sel, ':'); idx >= 0 {
		return sel[:idx]
	}
	return sel
}

func formatSymbolSignature(sym *analyzer.Symbol, modName string) string {
	switch decl := sym.Decl.(type) {
	case *ast.FuncDecl:
		return formatFuncSignatureWithSubst(decl, nil)
	case *ast.ObjectDecl:
		tp := ""
		if len(decl.TypeParams) > 0 {
			tp = "<" + strings.Join(decl.TypeParams, ", ") + ">"
		}
		return fmt.Sprintf("```owift\nobject %s%s\n```\nPure POD C struct in module `%s`", decl.Name, tp, modName)
	case *ast.ClassDecl:
		bases := ""
		if len(decl.Bases) > 0 {
			bases = " : " + strings.Join(decl.Bases, ", ")
		}
		return fmt.Sprintf("```owift\nclass %s%s\n```\nARC class in module `%s`", decl.Name, bases, modName)
	case *ast.ProtocolDecl:
		return fmt.Sprintf("```owift\nprotocol %s\n```\nProtocol in module `%s`", decl.Name, modName)
	case *ast.EnumDecl:
		return fmt.Sprintf("```owift\nenum %s\n```\nEnum in module `%s`", decl.Name, modName)
	case *ast.VarDecl:
		kw := "var"
		if decl.IsLet {
			kw = "let"
		}
		return fmt.Sprintf("```owift\n%s %s: %s\n```", kw, decl.Name, analyzer.FormatType(decl.Type))
	case *ast.ExternFuncDecl:
		return fmt.Sprintf("```owift\nextern \"%s\" func %s(...) -> %s\n```", decl.ABI, decl.Name, analyzer.FormatType(decl.ReturnType))
	}
	return fmt.Sprintf("```owift\n%s\n```", sym.Name)
}

func formatFuncSignatureWithSubst(fn *ast.FuncDecl, subst map[string]ast.TypeExpr) string {
	return fmt.Sprintf("```owift\n%s\n```", formatFuncOneLine(fn, subst))
}

func formatFuncOneLine(fn *ast.FuncDecl, subst map[string]ast.TypeExpr) string {
	var b strings.Builder
	if fn.NoARC {
		b.WriteString("@noarc ")
	}
	if fn.Mutating {
		b.WriteString("mutating ")
	}
	b.WriteString("func ")
	b.WriteString(fn.Name)
	if len(fn.TypeParams) > 0 {
		b.WriteString("<" + strings.Join(fn.TypeParams, ", ") + ">")
	}
	b.WriteString("(")
	for i, p := range fn.Params {
		if i > 0 {
			b.WriteString(", ")
		}
		if p.IsInout {
			b.WriteString("inout ")
		} else if p.IsVar {
			b.WriteString("var ")
		}
		b.WriteString(p.Name)
		b.WriteString(": ")
		b.WriteString(analyzer.FormatType(analyzer.SubstituteType(p.Type, subst)))
	}
	b.WriteString(") -> ")
	if fn.ReturnType == nil {
		b.WriteString("void")
	} else {
		b.WriteString(analyzer.FormatType(analyzer.SubstituteType(fn.ReturnType, subst)))
	}
	return b.String()
}

func formatSymbolOneLine(sym *analyzer.Symbol) string {
	switch d := sym.Decl.(type) {
	case *ast.FuncDecl:
		return formatFuncOneLine(d, nil)
	case *ast.ObjectDecl:
		if len(d.TypeParams) > 0 {
			return "object " + d.Name + "<" + strings.Join(d.TypeParams, ", ") + ">"
		}
		return "object " + d.Name
	case *ast.ClassDecl:
		return "class " + d.Name
	case *ast.EnumDecl:
		return "enum " + d.Name
	case *ast.VarDecl:
		return analyzer.FormatType(d.Type)
	default:
		return sym.Name
	}
}

func symbolCompletionKind(k analyzer.SymbolKind) int {
	switch k {
	case analyzer.SymFunc, analyzer.SymExternFunc:
		return CompletionKindFunction
	case analyzer.SymClass:
		return CompletionKindClass
	case analyzer.SymObject:
		return CompletionKindStruct
	case analyzer.SymProtocol:
		return CompletionKindInterface
	case analyzer.SymEnum:
		return CompletionKindEnum
	default:
		return CompletionKindVariable
	}
}

func sortCompletionItems(items []CompletionItem) {
	sort.Slice(items, func(i, j int) bool {
		return items[i].Label < items[j].Label
	})
}

var builtinDocs = map[string]string{
	"print":      "```owift\nfunc print(value: String) -> void\n```\nPrints a line to stdout.",
	"nslog":      "```owift\nfunc nslog(value: String) -> void\n```\nLogs a formatted message via NSLog.",
	"assert":     "```owift\nfunc assert(cond: bool, msg: String = \"\") -> void\n```\nAsserts that `cond` is true.",
	"assertEq":   "```owift\nfunc assertEq(a: T, b: T, msg: String = \"\") -> void\n```\nAsserts that `a == b`.",
	"readFile":   "```owift\nfunc readFile(path: String) -> (String?, NSError?)\n```\nReads UTF-8 file contents.",
	"writeFile":  "```owift\nfunc writeFile(path: String, text: String) -> (bool, NSError?)\n```\nWrites UTF-8 text atomically.",
	"fileExists": "```owift\nfunc fileExists(path: String) -> bool\n```\nChecks if a path exists on disk.",
	"args":       "```owift\nfunc args() -> [String]\n```\nReturns command-line arguments.",
	"nowMs":      "```owift\nfunc nowMs() -> i64\n```\nMonotonic timestamp in milliseconds.",
	"sleepMs":    "```owift\nfunc sleepMs(ms: i64) -> void\n```\nSleeps for `ms` milliseconds.",
	"i64":        "```owift\ni64 (int64_t)\n```\n64-bit signed integer.",
	"f32":        "```owift\nf32 (float)\n```\n32-bit IEEE 754 floating-point number.",
	"f64":        "```owift\nf64 (double)\n```\n64-bit IEEE 754 floating-point number.",
	"bool":       "```owift\nbool (BOOL)\n```\nBoolean type (`true` / `false`).",
	"String":     "```owift\nString (NSString *)\n```\nARC-managed UTF-8 string.",
	"void":       "```owift\nvoid\n```\nEmpty return type.",
	"Void":       "```owift\nVoid (alias for void)\n```\nEmpty return type alias.",
}

var builtinCompletionDetails = map[string]string{
	"print":      "(String) -> void",
	"nslog":      "(String) -> void",
	"assert":     "(bool [, String]) -> void",
	"assertEq":   "(a, b [, String]) -> void",
	"readFile":   "(String) -> (String?, NSError?)",
	"writeFile":  "(String, String) -> (bool, NSError?)",
	"fileExists": "(String) -> bool",
	"args":       "() -> [String]",
	"abs":        "(x) -> T",
	"min":        "(a, b) -> T",
	"max":        "(a, b) -> T",
	"clamp":      "(x, lo, hi) -> T",
	"nowMs":      "() -> i64",
	"sleepMs":    "(i64) -> void",
}

var owiftKeywordsAndTypes = []string{
	"func", "let", "var", "object", "class", "protocol", "enum", "case",
	"switch", "default", "guard", "if", "else", "for", "while", "in",
	"return", "break", "continue", "defer", "mutating", "inout", "override",
	"import", "as", "nil", "true", "false", "self", "super", "weak", "unowned",
	"@noarc", "@objc", "@cPtr", "@cSlice", "@cStr", "@cFn",
	"i8", "ui8", "i16", "ui16", "i32", "ui32", "i64", "ui64", "isize", "usize",
	"f32", "f64", "bool", "String", "void", "Void", "Dict",
}
