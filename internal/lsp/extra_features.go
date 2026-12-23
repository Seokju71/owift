package lsp

import (
	"fmt"
	"strings"
	"unicode"

	"owift/internal/analyzer"
	"owift/internal/ast"
	"owift/internal/token"
)

// LSP SymbolKind constants (subset used by Owift).
const (
	symKindClass    = 5
	symKindMethod   = 6
	symKindProperty = 7
	symKindEnum     = 10
	symKindInterface = 11
	symKindFunction = 12
	symKindVariable = 13
	symKindStruct   = 23
	symKindEnumMem  = 22
)

func posRange(p token.Pos, nameLen int) Range {
	line := p.Line - 1
	if line < 0 {
		line = 0
	}
	col := p.Col - 1
	if col < 0 {
		col = 0
	}
	if nameLen < 1 {
		nameLen = 1
	}
	return Range{
		Start: Position{Line: line, Character: col},
		End:   Position{Line: line, Character: col + nameLen},
	}
}

func (s *Server) handleDocumentSymbol(params DocumentSymbolParams) []DocumentSymbol {
	snap := s.snapshots[params.TextDocument.URI]
	if snap == nil || snap.analysis == nil {
		return []DocumentSymbol{}
	}
	mod, ok := snap.analysis.Modules.Get(snap.modName)
	if !ok || mod.File == nil {
		return []DocumentSymbol{}
	}

	var out []DocumentSymbol
	for _, d := range mod.File.Decls {
		switch n := d.(type) {
		case *ast.FuncDecl:
			r := posRange(n.NamePos, len(n.Name))
			out = append(out, DocumentSymbol{
				Name:           n.Name,
				Detail:         formatFuncSig(n),
				Kind:           symKindFunction,
				Range:          r,
				SelectionRange: r,
			})
		case *ast.ExternFuncDecl:
			r := posRange(n.NamePos, len(n.Name))
			out = append(out, DocumentSymbol{
				Name:           n.Name,
				Detail:         "extern fn",
				Kind:           symKindFunction,
				Range:          r,
				SelectionRange: r,
			})
		case *ast.ClassDecl:
			r := posRange(n.NamePos, len(n.Name))
			out = append(out, DocumentSymbol{
				Name:           n.Name,
				Kind:           symKindClass,
				Range:          r,
				SelectionRange: r,
				Children:       collectMemberSymbols(n.Members),
			})
		case *ast.ObjectDecl:
			r := posRange(n.NamePos, len(n.Name))
			out = append(out, DocumentSymbol{
				Name:           n.Name,
				Detail:         "POD object",
				Kind:           symKindStruct,
				Range:          r,
				SelectionRange: r,
				Children:       collectMemberSymbols(n.Members),
			})
		case *ast.ProtocolDecl:
			r := posRange(n.NamePos, len(n.Name))
			out = append(out, DocumentSymbol{
				Name:           n.Name,
				Kind:           symKindInterface,
				Range:          r,
				SelectionRange: r,
				Children:       collectMemberSymbols(n.Members),
			})
		case *ast.EnumDecl:
			r := posRange(n.NamePos, len(n.Name))
			detail := "enum"
			if n.IsFlags {
				detail = "flags"
			}
			var children []DocumentSymbol
			for _, ec := range n.Cases {
				cr := posRange(ec.Pos, len(ec.Name))
				children = append(children, DocumentSymbol{
					Name:           ec.Name,
					Kind:           symKindEnumMem,
					Range:          cr,
					SelectionRange: cr,
				})
			}
			out = append(out, DocumentSymbol{
				Name:           n.Name,
				Detail:         detail,
				Kind:           symKindEnum,
				Range:          r,
				SelectionRange: r,
				Children:       children,
			})
		case *ast.VarDecl:
			r := posRange(n.NamePos, len(n.Name))
			detail := ""
			if n.Type != nil {
				detail = analyzer.FormatType(n.Type)
			}
			out = append(out, DocumentSymbol{
				Name:           n.Name,
				Detail:         detail,
				Kind:           symKindVariable,
				Range:          r,
				SelectionRange: r,
			})
		}
	}
	if out == nil {
		return []DocumentSymbol{}
	}
	return out
}

func collectMemberSymbols(members []ast.Decl) []DocumentSymbol {
	var children []DocumentSymbol
	for _, m := range members {
		switch mm := m.(type) {
		case *ast.FuncDecl:
			r := posRange(mm.NamePos, len(mm.Name))
			children = append(children, DocumentSymbol{
				Name:           mm.Name,
				Detail:         formatFuncSig(mm),
				Kind:           symKindMethod,
				Range:          r,
				SelectionRange: r,
			})
		case *ast.VarDecl:
			r := posRange(mm.NamePos, len(mm.Name))
			detail := ""
			if mm.Type != nil {
				detail = analyzer.FormatType(mm.Type)
			}
			children = append(children, DocumentSymbol{
				Name:           mm.Name,
				Detail:         detail,
				Kind:           symKindProperty,
				Range:          r,
				SelectionRange: r,
			})
		}
	}
	return children
}

func formatFuncSig(fn *ast.FuncDecl) string {
	var parts []string
	for _, p := range fn.Params {
		tStr := "_"
		if p.Type != nil {
			tStr = analyzer.FormatType(p.Type)
		}
		if p.IsInout {
			tStr = "inout " + tStr
		}
		parts = append(parts, fmt.Sprintf("%s: %s", p.Name, tStr))
	}
	ret := "void"
	if fn.ReturnType != nil {
		ret = analyzer.FormatType(fn.ReturnType)
	}
	return fmt.Sprintf("(%s) -> %s", strings.Join(parts, ", "), ret)
}

func (s *Server) handleSignatureHelp(params TextDocumentPositionParams) *SignatureHelp {
	text := s.docs[params.TextDocument.URI]
	snap := s.snapshots[params.TextDocument.URI]
	if text == "" || snap == nil || snap.analysis == nil {
		return nil
	}
	mod, ok := snap.analysis.Modules.Get(snap.modName)
	if !ok {
		return nil
	}

	callee, activeParam, found := findCallContext(text, params.Position.Line, params.Position.Character)
	if !found || callee == "" {
		return nil
	}

	// Support `mod.fn(` and unqualified `fn(`
	lookupMod := mod
	fnName := callee
	if dot := strings.LastIndex(callee, "."); dot >= 0 {
		prefix := callee[:dot]
		fnName = callee[dot+1:]
		if resolved, isAlias := mod.Aliases[prefix]; isAlias {
			if tm, exists := snap.analysis.Modules.Get(resolved); exists {
				lookupMod = tm
			}
		} else if tm, exists := snap.analysis.Modules.Get(prefix); exists {
			lookupMod = tm
		}
	}

	sym, exists := lookupMod.Scope.Lookup(fnName)
	if !exists {
		return nil
	}
	var fnParams []ast.Param
	var retType ast.TypeExpr
	switch d := sym.Decl.(type) {
	case *ast.FuncDecl:
		fnParams = d.Params
		retType = d.ReturnType
	case *ast.ExternFuncDecl:
		fnParams = d.Params
		retType = d.ReturnType
	default:
		return nil
	}

	var paramInfos []ParameterInformation
	var paramLabels []string
	for _, p := range fnParams {
		tStr := "_"
		if p.Type != nil {
			tStr = analyzer.FormatType(p.Type)
		}
		if p.IsInout {
			tStr = "inout " + tStr
		}
		lbl := fmt.Sprintf("%s: %s", p.Name, tStr)
		paramLabels = append(paramLabels, lbl)
		paramInfos = append(paramInfos, ParameterInformation{Label: lbl})
	}
	ret := "void"
	if retType != nil {
		ret = analyzer.FormatType(retType)
	}
	if activeParam >= len(paramInfos) && len(paramInfos) > 0 {
		activeParam = len(paramInfos) - 1
	}
	return &SignatureHelp{
		Signatures: []SignatureInformation{{
			Label:      fmt.Sprintf("fn %s(%s) -> %s", fnName, strings.Join(paramLabels, ", "), ret),
			Parameters: paramInfos,
		}},
		ActiveSignature: 0,
		ActiveParameter: activeParam,
	}
}

func findCallContext(text string, line, char int) (string, int, bool) {
	lines := strings.Split(text, "\n")
	if line < 0 || line >= len(lines) {
		return "", 0, false
	}
	offset := 0
	for i := 0; i < line; i++ {
		offset += len(lines[i]) + 1
	}
	col := char
	if col > len(lines[line]) {
		col = len(lines[line])
	}
	offset += col
	if offset > len(text) {
		offset = len(text)
	}

	depth := 0
	commas := 0
	openIdx := -1
	for i := offset - 1; i >= 0; i-- {
		ch := text[i]
		if ch == ')' {
			depth++
		} else if ch == '(' {
			if depth == 0 {
				openIdx = i
				break
			}
			depth--
		} else if ch == ',' && depth == 0 {
			commas++
		} else if ch == ';' || ch == '{' || ch == '}' {
			if depth == 0 {
				break
			}
		}
	}
	if openIdx <= 0 {
		return "", 0, false
	}
	end := openIdx
	for end > 0 && unicode.IsSpace(rune(text[end-1])) {
		end--
	}
	start := end
	for start > 0 {
		r := rune(text[start-1])
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '.' {
			start--
		} else {
			break
		}
	}
	if start == end {
		return "", 0, false
	}
	return text[start:end], commas, true
}
