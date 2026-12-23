package parser

import (
	"fmt"
	"strings"

	"owift/internal/ast"
	"owift/internal/diagnostic"
	"owift/internal/lexer"
	"owift/internal/token"
	"owift/internal/util"
)

// Precedence levels matching SPEC §4.4 (10-level Pratt table, lowest -> highest).
const (
	precNone       = 0
	precCoalesce   = 1  // ?? (right-assoc)
	precOr         = 2  // || (left-assoc)
	precAnd        = 3  // && (left-assoc)
	precCompare    = 4  // < <= > >= == != (non-assoc)
	precRange      = 5  // ..< ... (non-assoc)
	precAddBitOr   = 6  // + - bitor xor (left-assoc)
	precMulBitAnd  = 7  // * / % shl shr bitand (left-assoc)
	precCast       = 8  // as (left-assoc)
	precUnary      = 9  // - ! + bitnot (right-assoc)
	precPostfix    = 10 // () [] . ?. ! (left-assoc)
)

// Parser parses an Owift token stream into an AST.
type Parser struct {
	file   string
	tokens []token.Token
	pos    int
	diags  *diagnostic.Bag

	// Dedicated brace-depth stack for tracking defer { ... } block boundaries (SPEC §4.1).
	deferBraceStack *util.Stack[int]
	braceDepth      int
	curFile         *ast.File
}

// Parse lexes and parses an Owift source file.
func Parse(file, src string, diags *diagnostic.Bag) *ast.File {
	if diags == nil {
		diags = diagnostic.NewBag()
	}
	l := lexer.New(file, src, diags)
	toks := l.Tokenize()
	p := &Parser{
		file:            file,
		tokens:          toks,
		diags:           diags,
		deferBraceStack: util.NewStack[int](),
	}
	return p.parseFile()
}

func (p *Parser) cur() token.Token {
	if p.pos >= len(p.tokens) {
		return token.Token{Kind: token.EOF}
	}
	return p.tokens[p.pos]
}

func (p *Parser) peek(offset int) token.Token {
	idx := p.pos + offset
	if idx < 0 || idx >= len(p.tokens) {
		return token.Token{Kind: token.EOF}
	}
	return p.tokens[idx]
}

func (p *Parser) advance() token.Token {
	tok := p.cur()
	if p.pos < len(p.tokens) {
		p.pos++
	}
	return tok
}

func (p *Parser) expect(kind token.Kind) (token.Token, bool) {
	if p.cur().Kind == kind {
		return p.advance(), true
	}
	p.diags.Errorf(p.cur().Pos, "expected %s, got %s (%q)", kind, p.cur().Kind, p.cur().Literal)
	return p.cur(), false
}

// expectSemicolon enforces explicit semicolons on non-block statements and rejects `;;`.
func (p *Parser) expectSemicolon() {
	if p.cur().Kind != token.SEMICOLON {
		p.diags.Errorf(p.cur().Pos, "expected ';' after statement, got %s (%q)", p.cur().Kind, p.cur().Literal)
		return
	}
	p.advance()
	for p.cur().Kind == token.SEMICOLON {
		p.diags.Errorf(p.cur().Pos, "empty statement ';' is not allowed")
		p.advance()
	}
}

// forbidTrailingSemicolonAfterBlock enforces SPEC §4.1: block statements must not end with ';'.
func (p *Parser) forbidTrailingSemicolonAfterBlock(construct string) {
	if p.cur().Kind == token.SEMICOLON {
		p.diags.ErrorWithHint(
			p.cur().Pos,
			fmt.Sprintf("unexpected ';' after %s block", construct),
			"block statements end with '}' without a trailing semicolon",
		)
		p.advance()
	}
}

// parseExportSuffix parses an adjacent '*' export marker when allowed.
// If allowExport is false and an adjacent '*' is found, reports an error and consumes it.
func (p *Parser) parseExportSuffix(allowExport bool, context string) bool {
	if p.cur().Kind == token.STAR && p.cur().NoSpaceBefore {
		starTok := p.advance()
		if !allowExport {
			p.diags.ErrorWithHint(
				starTok.Pos,
				fmt.Sprintf("export suffix '*' is not allowed in %s", context),
				"export '*' is only permitted on top-level and type member declarations",
			)
			return false
		}
		return true
	}
	return false
}

// synchronize advances to the next safe recovery boundary (SPEC §5.1).
func (p *Parser) synchronize() {
	for p.cur().Kind != token.EOF {
		switch p.cur().Kind {
		case token.FUNC, token.CLASS, token.OBJECT, token.PROTOCOL,
			token.ENUM, token.IMPORT, token.EXTERN, token.AT_OBJC, token.AT_NOARC,
			token.RBRACE:
			return
		case token.SEMICOLON:
			p.advance()
			return
		}
		p.advance()
	}
}

func (p *Parser) parseFile() *ast.File {
	file := &ast.File{Path: p.file}
	p.curFile = file
	for p.cur().Kind != token.EOF {
		if p.cur().Kind == token.SEMICOLON {
			p.diags.Errorf(p.cur().Pos, "empty statement ';' is not allowed")
			p.advance()
			continue
		}
		// Reject `using ...` (Module Alias Spec §2.3)
		if p.cur().Kind == token.IDENT && p.cur().Literal == "using" {
			p.diags.ErrorWithHint(
				p.cur().Pos,
				"'using' directive is not supported",
				"use 'import <module>' or 'import <module> as <alias>' instead",
			)
			p.synchronize()
			continue
		}
		// Handle file-level @link("libname") without triggering synchronize()
		if p.cur().Kind == token.AT_LINK {
			p.advance()
			p.expect(token.LPAREN)
			if tok, ok := p.expect(token.STRING); ok && tok.Literal != "" {
				file.Links = append(file.Links, tok.Literal)
			}
			p.expect(token.RPAREN)
			if p.cur().Kind == token.SEMICOLON {
				p.advance()
			}
			continue
		}
		decl := p.parseTopLevelDecl()
		if decl != nil {
			file.Decls = append(file.Decls, decl)
		} else {
			p.synchronize()
		}
	}
	return file
}

func (p *Parser) parseTopLevelDecl() ast.Decl {
	switch p.cur().Kind {
	case token.IMPORT:
		return p.parseImportDecl()
	case token.AT_NOARC:
		p.advance()
		if p.cur().Kind == token.FUNC {
			return p.parseFuncDecl(true, true, false, false, false)
		}
		p.diags.Errorf(p.cur().Pos, "@noarc is only allowed on fn or init declarations")
		return nil
	case token.FUNC:
		return p.parseFuncDecl(true, false, false, false, false)
	case token.CLASS:
		return p.parseClassDecl()
	case token.OBJECT:
		return p.parseObjectDecl()
	case token.PROTOCOL:
		return p.parseProtocolDecl()
	case token.ENUM:
		return p.parseEnumDecl()
	case token.AT_LINK:
		p.advance() // consume '@link'
		p.expect(token.LPAREN)
		if tok, ok := p.expect(token.STRING); ok && tok.Literal != "" {
			if p.curFile != nil {
				p.curFile.Links = append(p.curFile.Links, tok.Literal)
			}
		}
		p.expect(token.RPAREN)
		if p.cur().Kind == token.SEMICOLON {
			p.advance()
		}
		return nil
	case token.AT_EXPORT:
		p.advance() // consume '@export'
		p.expect(token.LPAREN)
		expName := ""
		if tok, ok := p.expect(token.STRING); ok {
			expName = tok.Literal
		}
		p.expect(token.RPAREN)
		noARC := false
		if p.cur().Kind == token.AT_NOARC {
			p.advance()
			noARC = true
		}
		if p.cur().Kind == token.FUNC {
			fn := p.parseFuncDecl(true, noARC, false, false, false)
			if fn != nil {
				fn.ExportName = expName
				fn.Exported = true
			}
			return fn
		}
		p.diags.ErrorWithHintCode(diagnostic.CodeParseError, p.cur().Pos, "@export is only allowed on top-level fn declarations", "place @export(\"c_name\") directly before fn ...")
		return nil
	case token.AT_EFFECT:
		eff := p.parseEffectAttr()
		if p.cur().Kind == token.EXTERN {
			ext := p.parseExternFuncDecl()
			if ext != nil {
				ext.Effect = eff
			}
			return ext
		}
		p.diags.ErrorWithHintCode(diagnostic.CodeParseError, p.cur().Pos, "@effect is only allowed on extern declarations", "place @effect(none|alloc|io) directly before extern \"C\" fn ...")
		return nil
	case token.EXTERN:
		return p.parseExternFuncDecl()
	case token.AT_OBJC:
		return p.parseRawObjCStmt()
	case token.LET, token.VAR, token.WEAK, token.UNOWNED:
		return p.parseVarOrTupleDecl(true)
	default:
		if p.cur().Kind == token.IDENT && p.cur().Literal == "flags" {
			decl := p.parseEnumDecl()
			if decl != nil {
				decl.IsFlags = true
				if decl.RawType == nil {
					decl.RawType = &ast.NamedType{Name: "usize"}
				}
			}
			return decl
		}
		if p.cur().Kind == token.IDENT && p.cur().Literal == "func" {
			p.diags.ErrorWithHintCode(
				diagnostic.CodeParseError,
				p.cur().Pos,
				"'func' is not a valid keyword at top level",
				"use 'fn' to declare functions in Owift",
			)
		} else {
			p.diags.Errorf(p.cur().Pos, "unexpected token %s (%q) at top level", p.cur().Kind, p.cur().Literal)
		}
		p.advance()
		return nil
	}
}

func (p *Parser) parseImportDecl() *ast.ImportDecl {
	start := p.advance() // consume 'import'
	decl := &ast.ImportDecl{Pos: start.Pos}

	if p.cur().Kind == token.STAR {
		p.diags.ErrorWithHint(
			p.cur().Pos,
			"wildcard import 'import *' is not supported",
			"import modules explicitly by path (e.g. 'import audio.dsp')",
		)
		p.advance()
		if p.cur().Kind == token.SEMICOLON {
			p.advance()
		}
		return decl
	}

	first, ok := p.expect(token.IDENT)
	if !ok {
		return nil
	}
	decl.Path = append(decl.Path, first.Literal)

	for p.cur().Kind == token.DOT {
		p.advance()
		seg, ok := p.expect(token.IDENT)
		if !ok {
			return nil
		}
		decl.Path = append(decl.Path, seg.Literal)
	}

	if p.cur().Kind == token.AS {
		p.advance()
		aliasTok, ok := p.expect(token.IDENT)
		if !ok {
			return nil
		}
		if len(aliasTok.Literal) < 2 {
			p.diags.ErrorWithHint(
				aliasTok.Pos,
				"module alias must be at least 2 characters",
				"choose a descriptive snake_case alias of 2 or more characters",
			)
		}
		decl.Alias = aliasTok.Literal
		decl.AliasPos = aliasTok.Pos
	}

	if p.cur().Kind == token.COMMA {
		p.diags.ErrorWithHint(
			p.cur().Pos,
			"multiple imports on a single line are not supported",
			"write each import on its own line",
		)
		for p.cur().Kind != token.EOF && p.cur().Kind != token.SEMICOLON &&
			p.cur().Kind != token.IMPORT && p.cur().Kind != token.FUNC &&
			p.cur().Kind != token.CLASS && p.cur().Kind != token.OBJECT {
			p.advance()
		}
	}

	// Semicolon after import is optional so both Module Alias Spec and explicit-semicolon style work.
	if p.cur().Kind == token.SEMICOLON {
		p.advance()
	}
	return decl
}

func (p *Parser) parseVarOrTupleDecl(allowExport bool) ast.Decl {
	startPos := p.cur().Pos
	isWeak := false
	isUnowned := false
	if p.cur().Kind == token.WEAK {
		isWeak = true
		p.advance()
	} else if p.cur().Kind == token.UNOWNED {
		isUnowned = true
		p.advance()
	}

	isLet := false
	switch p.cur().Kind {
	case token.LET:
		isLet = true
		p.advance()
	case token.VAR:
		p.advance()
	default:
		p.diags.Errorf(p.cur().Pos, "expected 'let' or 'var', got %s", p.cur().Kind)
		return nil
	}

	// Tuple destructuring: let (a, b) = expr;
	if p.cur().Kind == token.LPAREN {
		p.advance()
		var names []string
		for p.cur().Kind != token.RPAREN && p.cur().Kind != token.EOF {
			id, ok := p.expect(token.IDENT)
			if !ok {
				break
			}
			// Reject export '*' inside tuple destructuring
			p.parseExportSuffix(false, "tuple destructuring")
			names = append(names, id.Literal)
			if p.cur().Kind == token.COMMA {
				p.advance()
			} else {
				break
			}
		}
		p.expect(token.RPAREN)
		p.expect(token.ASSIGN)
		initExpr := p.parseExpr(precNone)
		p.expectSemicolon()
		return &ast.TupleDestructDecl{
			Pos:   startPos,
			IsLet: isLet,
			Names: names,
			Init:  initExpr,
		}
	}

	nameTok, ok := p.expect(token.IDENT)
	if !ok {
		return nil
	}
	exported := p.parseExportSuffix(allowExport, "local declaration")

	var typeExpr ast.TypeExpr
	if p.cur().Kind == token.COLON {
		p.advance()
		typeExpr = p.parseType()
	}

	var initExpr ast.Expr
	if p.cur().Kind == token.ASSIGN {
		p.advance()
		initExpr = p.parseExpr(precNone)
		if p.cur().Kind == token.ELSE {
			p.advance()
			var elseErrName string
			if errTok, ok := p.expect(token.IDENT); ok {
				elseErrName = errTok.Literal
			}
			elseErrBody := p.parseBlock(false)
			p.forbidTrailingSemicolonAfterBlock("else")
			return &ast.VarDecl{
				Pos:         startPos,
				IsLet:       isLet,
				IsWeak:      isWeak,
				IsUnowned:   isUnowned,
				Exported:    exported,
				Name:        nameTok.Literal,
				NamePos:     nameTok.Pos,
				Type:        typeExpr,
				Init:        initExpr,
				ElseErrName: elseErrName,
				ElseErrBody: elseErrBody,
			}
		}
	}

	p.expectSemicolon()
	return &ast.VarDecl{
		Pos:       startPos,
		IsLet:     isLet,
		IsWeak:    isWeak,
		IsUnowned: isUnowned,
		Exported:  exported,
		Name:      nameTok.Literal,
		NamePos:   nameTok.Pos,
		Type:      typeExpr,
		Init:      initExpr,
	}
}

func (p *Parser) parseFuncDecl(allowExport, noARC, mutating, override, inProtocol bool) *ast.FuncDecl {
	start := p.advance() // consume 'func'
	nameTok, ok := p.expect(token.IDENT)
	if !ok {
		return nil
	}
	ctx := "local function"
	if allowExport {
		ctx = "declaration"
	}
	exported := p.parseExportSuffix(allowExport, ctx)
	typeParams, typeConstraints := p.parseTypeParamsWithConstraints()

	params := p.parseParamList()

	var retType ast.TypeExpr
	if p.cur().Kind == token.ARROW {
		p.advance()
		retType = p.parseType()
	}

	decl := &ast.FuncDecl{
		Pos:             start.Pos,
		Exported:        exported,
		NoARC:           noARC,
		Mutating:        mutating,
		Override:        override,
		Name:            nameTok.Literal,
		NamePos:         nameTok.Pos,
		TypeParams:      typeParams,
		TypeConstraints: typeConstraints,
		Params:          params,
		ReturnType:      retType,
	}

	if inProtocol {
		p.expectSemicolon()
		return decl
	}

	if p.cur().Kind == token.LBRACE {
		decl.Body = p.parseBlock(false)
		p.forbidTrailingSemicolonAfterBlock("fn")
	} else {
		p.expectSemicolon()
	}
	return decl
}

func (p *Parser) parseInitDecl(allowExport, noARC, override bool) *ast.InitDecl {
	start := p.advance() // consume 'init'
	exported := p.parseExportSuffix(allowExport, "init declaration")
	params := p.parseParamList()
	body := p.parseBlock(false)
	p.forbidTrailingSemicolonAfterBlock("init")
	return &ast.InitDecl{
		Pos:      start.Pos,
		Exported: exported,
		NoARC:    noARC,
		Override: override,
		Params:   params,
		Body:     body,
	}
}

func (p *Parser) parseParamList() []ast.Param {
	var params []ast.Param
	if _, ok := p.expect(token.LPAREN); !ok {
		return params
	}
	for p.cur().Kind != token.RPAREN && p.cur().Kind != token.EOF {
		paramPos := p.cur().Pos
		isVar := false
		if p.cur().Kind == token.VAR {
			isVar = true
			p.advance()
		}
		first, ok := p.expect(token.IDENT)
		if !ok {
			break
		}
		label := ""
		name := first.Literal
		// Support external label + internal name: `withWidth width: i32` or `_ x: i32`
		if p.cur().Kind == token.IDENT {
			label = first.Literal
			second := p.advance()
			name = second.Literal
		}
		p.expect(token.COLON)
		isInout := false
		if p.cur().Kind == token.INOUT {
			isInout = true
			p.advance()
		}
		typ := p.parseType()
		params = append(params, ast.Param{
			Pos:     paramPos,
			IsVar:   isVar,
			IsInout: isInout,
			Label:   label,
			Name:    name,
			Type:    typ,
		})
		if p.cur().Kind == token.COMMA {
			p.advance()
		} else {
			break
		}
	}
	p.expect(token.RPAREN)
	return params
}

func (p *Parser) parseTypeParams() []string {
	params, _ := p.parseTypeParamsWithConstraints()
	return params
}

func (p *Parser) parseTypeParamsWithConstraints() ([]string, map[string][]string) {
	if p.cur().Kind != token.LT {
		return nil, nil
	}
	openPos := p.advance().Pos // consume '<'
	var params []string
	var constraints map[string][]string
	for p.cur().Kind != token.GT && p.cur().Kind != token.EOF {
		tok, ok := p.expect(token.IDENT)
		if !ok {
			break
		}
		params = append(params, tok.Literal)
		if p.cur().Kind == token.COLON {
			p.advance() // consume ':'
			for {
				pTok, ok := p.expect(token.IDENT)
				if !ok {
					break
				}
				if constraints == nil {
					constraints = make(map[string][]string)
				}
				constraints[tok.Literal] = append(constraints[tok.Literal], pTok.Literal)
				if p.cur().Kind == token.PLUS {
					p.advance()
				} else {
					break
				}
			}
		}
		if p.cur().Kind == token.COMMA {
			p.advance()
		} else {
			break
		}
	}
	if len(params) == 0 {
		p.diags.Errorf(openPos, "generic type parameter list '<>' cannot be empty")
	}
	p.expect(token.GT)
	return params, constraints
}

func (p *Parser) parseTypeArgs() []ast.TypeExpr {
	openPos := p.advance().Pos // consume '<'
	var args []ast.TypeExpr
	for p.cur().Kind != token.GT && p.cur().Kind != token.EOF {
		t := p.parseType()
		if t != nil {
			args = append(args, t)
		}
		if p.cur().Kind == token.COMMA {
			p.advance()
		} else {
			break
		}
	}
	if len(args) == 0 {
		p.diags.Errorf(openPos, "generic type argument list '<>' cannot be empty")
	}
	p.expect(token.GT)
	return args
}

// isGenericCallLookahead returns true if the upcoming `< ... >` is a well-formed
// generic type argument list immediately followed by `(`.
func (p *Parser) isGenericCallLookahead() bool {
	if p.cur().Kind != token.LT {
		return false
	}
	angleDepth := 0
	parenDepth := 0
	bracketDepth := 0
	for i := 0; ; i++ {
		tok := p.peek(i)
		switch tok.Kind {
		case token.EOF, token.SEMICOLON, token.LBRACE, token.RBRACE:
			return false
		case token.LT:
			angleDepth++
		case token.GT:
			angleDepth--
			if angleDepth == 0 {
				if parenDepth != 0 || bracketDepth != 0 || i == 1 {
					return false
				}
				return p.peek(i+1).Kind == token.LPAREN
			}
			if angleDepth < 0 {
				return false
			}
		case token.LPAREN:
			parenDepth++
		case token.RPAREN:
			parenDepth--
			if parenDepth < 0 {
				return false
			}
		case token.LBRACKET:
			bracketDepth++
		case token.RBRACKET:
			bracketDepth--
			if bracketDepth < 0 {
				return false
			}
		case token.IDENT, token.DOT, token.COMMA, token.ARROW, token.QUESTION,
			token.AT_CPTR, token.AT_CSTR, token.AT_CSLICE, token.AT_CFN, token.SELF_TYPE:
			// valid token inside a type expression
		default:
			return false
		}
	}
}

func (p *Parser) parseClassDecl() *ast.ClassDecl {
	start := p.advance() // consume 'class'
	nameTok, ok := p.expect(token.IDENT)
	if !ok {
		return nil
	}
	exported := p.parseExportSuffix(true, "class declaration")

	if p.cur().Kind == token.LT {
		p.diags.ErrorWithHint(
			p.cur().Pos,
			"generic 'class' is not supported",
			"use POD 'object<T>' or generic 'func<T>' for zero-overhead monomorphization",
		)
		_ = p.parseTypeParams()
	}

	var bases []string
	if p.cur().Kind == token.COLON {
		p.advance()
		for {
			b, ok := p.expect(token.IDENT)
			if !ok {
				break
			}
			bases = append(bases, b.Literal)
			if p.cur().Kind == token.COMMA {
				p.advance()
			} else {
				break
			}
		}
	}

	members := p.parseTypeMembers(false)
	p.forbidTrailingSemicolonAfterBlock("class")
	return &ast.ClassDecl{
		Pos:      start.Pos,
		Exported: exported,
		Name:     nameTok.Literal,
		NamePos:  nameTok.Pos,
		Bases:    bases,
		Members:  members,
	}
}

func (p *Parser) parseObjectDecl() *ast.ObjectDecl {
	start := p.advance() // consume 'object'
	nameTok, ok := p.expect(token.IDENT)
	if !ok {
		return nil
	}
	exported := p.parseExportSuffix(true, "object declaration")
	typeParams, typeConstraints := p.parseTypeParamsWithConstraints()

	if p.cur().Kind == token.COLON {
		p.diags.ErrorWithHint(
			p.cur().Pos,
			"object types cannot inherit classes or adopt protocols",
			"object is a pure POD C struct; use 'class' if inheritance or protocol adoption is required",
		)
		for p.cur().Kind != token.LBRACE && p.cur().Kind != token.EOF {
			p.advance()
		}
	}

	members := p.parseTypeMembers(false)
	p.forbidTrailingSemicolonAfterBlock("object")
	return &ast.ObjectDecl{
		Pos:             start.Pos,
		Exported:        exported,
		Name:            nameTok.Literal,
		NamePos:         nameTok.Pos,
		TypeParams:      typeParams,
		TypeConstraints: typeConstraints,
		Members:         members,
	}
}

func (p *Parser) parseProtocolDecl() *ast.ProtocolDecl {
	start := p.advance() // consume 'protocol'
	nameTok, ok := p.expect(token.IDENT)
	if !ok {
		return nil
	}
	exported := p.parseExportSuffix(true, "protocol declaration")

	var bases []string
	if p.cur().Kind == token.COLON {
		p.advance()
		for {
			b, ok := p.expect(token.IDENT)
			if !ok {
				break
			}
			bases = append(bases, b.Literal)
			if p.cur().Kind == token.COMMA {
				p.advance()
			} else {
				break
			}
		}
	}

	members := p.parseTypeMembers(true)
	p.forbidTrailingSemicolonAfterBlock("protocol")
	return &ast.ProtocolDecl{
		Pos:      start.Pos,
		Exported: exported,
		Name:     nameTok.Literal,
		NamePos:  nameTok.Pos,
		Bases:    bases,
		Members:  members,
	}
}

func (p *Parser) parseTypeMembers(inProtocol bool) []ast.Decl {
	var members []ast.Decl
	if _, ok := p.expect(token.LBRACE); !ok {
		return members
	}
	p.braceDepth++
	for p.cur().Kind != token.RBRACE && p.cur().Kind != token.EOF {
		if p.cur().Kind == token.SEMICOLON {
			p.diags.Errorf(p.cur().Pos, "empty statement ';' is not allowed")
			p.advance()
			continue
		}
		noARC := false
		override := false
		mutating := false
		for {
			if p.cur().Kind == token.AT_NOARC {
				noARC = true
				p.advance()
				continue
			}
			if p.cur().Kind == token.OVERRIDE {
				override = true
				p.advance()
				continue
			}
			if p.cur().Kind == token.MUTATING {
				mutating = true
				p.advance()
				continue
			}
			break
		}

		switch {
		case p.cur().Kind == token.FUNC:
			if fn := p.parseFuncDecl(true, noARC, mutating, override, inProtocol); fn != nil {
				members = append(members, fn)
			}
		case p.cur().Kind == token.IDENT && p.cur().Literal == "init":
			if initD := p.parseInitDecl(true, noARC, override); initD != nil {
				members = append(members, initD)
			}
		case p.cur().Kind == token.IDENT && p.cur().Literal == "deinit":
			dPos := p.advance().Pos
			body := p.parseBlock(false)
			p.forbidTrailingSemicolonAfterBlock("deinit")
			members = append(members, &ast.DeinitDecl{Pos: dPos, Body: body})
		case p.cur().Kind == token.LET || p.cur().Kind == token.VAR ||
			p.cur().Kind == token.WEAK || p.cur().Kind == token.UNOWNED:
			if v := p.parseVarOrTupleDecl(true); v != nil {
				members = append(members, v)
			}
		default:
			p.diags.Errorf(p.cur().Pos, "unexpected token %s (%q) in type body", p.cur().Kind, p.cur().Literal)
			p.advance()
		}
	}
	if _, ok := p.expect(token.RBRACE); ok {
		p.braceDepth--
	}
	return members
}

func (p *Parser) parseEnumDecl() *ast.EnumDecl {
	start := p.advance() // consume 'enum'
	nameTok, ok := p.expect(token.IDENT)
	if !ok {
		return nil
	}
	exported := p.parseExportSuffix(true, "enum declaration")

	var rawType ast.TypeExpr
	if p.cur().Kind == token.COLON {
		p.advance()
		rawType = p.parseType()
	}

	decl := &ast.EnumDecl{
		Pos:      start.Pos,
		Exported: exported,
		Name:     nameTok.Literal,
		NamePos:  nameTok.Pos,
		RawType:  rawType,
	}

	if _, ok := p.expect(token.LBRACE); !ok {
		return decl
	}
	p.braceDepth++
	for p.cur().Kind != token.RBRACE && p.cur().Kind != token.EOF {
		if p.cur().Kind != token.CASE {
			p.diags.Errorf(p.cur().Pos, "expected 'case' in enum body, got %s", p.cur().Kind)
			p.advance()
			continue
		}
		casePos := p.advance().Pos
		cName, ok := p.expect(token.IDENT)
		if !ok {
			break
		}
		var payload []ast.TypeExpr
		if p.cur().Kind == token.LPAREN {
			openPos := p.advance().Pos
			for p.cur().Kind != token.RPAREN && p.cur().Kind != token.EOF {
				pt := p.parseType()
				if pt != nil {
					payload = append(payload, pt)
				}
				if p.cur().Kind == token.COMMA {
					p.advance()
				} else {
					break
				}
			}
			if len(payload) == 0 {
				p.diags.Errorf(openPos, "enum case '%s' associated value list '()' cannot be empty", cName.Literal)
			}
			p.expect(token.RPAREN)
			if decl.RawType != nil {
				p.diags.Errorf(casePos, "enum '%s' with associated values cannot have a raw type", decl.Name)
			}
		}
		var val ast.Expr
		if p.cur().Kind == token.ASSIGN {
			if len(payload) > 0 {
				p.diags.Errorf(p.cur().Pos, "enum case '%s' cannot have both associated values and a raw value", cName.Literal)
			}
			p.advance()
			val = p.parseExpr(precNone)
		}
		p.expectSemicolon()
		decl.Cases = append(decl.Cases, ast.EnumCase{
			Pos:     casePos,
			Name:    cName.Literal,
			Value:   val,
			Payload: payload,
		})
	}
	if _, ok := p.expect(token.RBRACE); ok {
		p.braceDepth--
	}
	p.forbidTrailingSemicolonAfterBlock("enum")
	return decl
}

func (p *Parser) parseEffectAttr() string {
	start := p.advance() // consume '@effect'
	if _, ok := p.expect(token.LPAREN); !ok {
		return ""
	}
	effTok, ok := p.expect(token.IDENT)
	if !ok {
		return ""
	}
	p.expect(token.RPAREN)
	switch effTok.Literal {
	case "none", "alloc", "io":
		return effTok.Literal
	default:
		p.diags.ErrorfCode(diagnostic.CodeParseError, start.Pos, "unknown @effect '%s' (expected 'none', 'alloc', or 'io')", effTok.Literal)
		return ""
	}
}

func (p *Parser) parseExternFuncDecl() *ast.ExternFuncDecl {
	start := p.advance() // consume 'extern'
	abi := "C"
	if p.cur().Kind == token.STRING {
		abi = p.advance().Literal
	}
	p.expect(token.FUNC)
	nameTok, ok := p.expect(token.IDENT)
	if !ok {
		return nil
	}
	exported := p.parseExportSuffix(true, "extern declaration")

	var params []ast.Param
	variadic := false
	if _, ok := p.expect(token.LPAREN); ok {
		for p.cur().Kind != token.RPAREN && p.cur().Kind != token.EOF {
			if p.cur().Kind == token.RANGE_FULL {
				p.advance()
				variadic = true
				break
			}
			paramPos := p.cur().Pos
			pName, ok := p.expect(token.IDENT)
			if !ok {
				break
			}
			p.expect(token.COLON)
			pType := p.parseType()
			params = append(params, ast.Param{
				Pos:  paramPos,
				Name: pName.Literal,
				Type: pType,
			})
			if p.cur().Kind == token.COMMA {
				p.advance()
			} else {
				break
			}
		}
		p.expect(token.RPAREN)
	}

	var retType ast.TypeExpr
	if p.cur().Kind == token.ARROW {
		p.advance()
		retType = p.parseType()
	}
	p.expectSemicolon()
	return &ast.ExternFuncDecl{
		Pos:        start.Pos,
		ABI:        abi,
		Exported:   exported,
		Name:       nameTok.Literal,
		NamePos:    nameTok.Pos,
		Params:     params,
		Variadic:   variadic,
		ReturnType: retType,
	}
}

func (p *Parser) parseRawObjCStmt() *ast.RawObjCStmt {
	start := p.advance() // consume '@objc'
	var brw, mut, out []string
	if p.cur().Kind == token.LPAREN {
		p.advance() // consume '('
		for p.cur().Kind != token.RPAREN && p.cur().Kind != token.EOF {
			modeTok, ok := p.expect(token.IDENT)
			if !ok {
				break
			}
			p.expect(token.COLON)
			nameTok, ok := p.expect(token.IDENT)
			if !ok {
				break
			}
			switch modeTok.Literal {
			case "brw":
				brw = append(brw, nameTok.Literal)
			case "mut":
				mut = append(mut, nameTok.Literal)
			case "out":
				out = append(out, nameTok.Literal)
			default:
				p.diags.ErrorfCode(diagnostic.CodeParseError, modeTok.Pos, "unknown @objc contract mode %q (expected 'brw', 'mut', or 'out')", modeTok.Literal)
			}
			if p.cur().Kind == token.COMMA {
				p.advance()
			} else {
				break
			}
		}
		p.expect(token.RPAREN)
	}
	rawTok, ok := p.expect(token.RAW_OBJC)
	if !ok {
		return nil
	}
	p.forbidTrailingSemicolonAfterBlock("@objc")
	return &ast.RawObjCStmt{
		Pos:            start.Pos,
		Body:           rawTok.Literal,
		Interpolations: lexer.ExtractRawObjCInterpolations(rawTok.Literal),
		Brw:            brw,
		Mut:            mut,
		Out:            out,
	}
}

// --- Type Parsing ---

func (p *Parser) parseType() ast.TypeExpr {
	typ := p.parsePrimaryType()
	if typ == nil {
		return nil
	}
	if p.cur().Kind == token.COALESCE {
		qPos := p.advance().Pos
		p.diags.ErrorWithHint(
			qPos,
			"nested optional type '??' is not supported",
			"use a single optional level (T?) instead",
		)
		return &ast.OptionalType{Pos: qPos, Inner: typ}
	}
	if p.cur().Kind == token.QUESTION {
		qPos := p.advance().Pos
		typ = &ast.OptionalType{Pos: qPos, Inner: typ}
		// SPEC §4.3: Nested optionals (i64??) are forbidden in v0.2.5.
		if p.cur().Kind == token.QUESTION || p.cur().Kind == token.COALESCE {
			p.diags.ErrorWithHint(
				p.cur().Pos,
				"nested optional type '??' is not supported",
				"use a single optional level (T?) instead",
			)
			for p.cur().Kind == token.QUESTION || p.cur().Kind == token.COALESCE {
				p.advance()
			}
		}
	}
	return typ
}

func (p *Parser) parsePrimaryType() ast.TypeExpr {
	switch p.cur().Kind {
	case token.AT_CPTR:
		tok := p.advance()
		if p.cur().Kind == token.LT {
			p.advance()
			elem := p.parseType()
			p.expect(token.GT)
			return &ast.CPtrType{Pos: tok.Pos, Elem: elem}
		}
		return &ast.NamedType{Pos: tok.Pos, Name: tok.Literal}

	case token.AT_CSTR:
		tok := p.advance()
		return &ast.NamedType{Pos: tok.Pos, Name: tok.Literal}

	case token.AT_CSLICE:
		start := p.advance()
		p.expect(token.LT)
		elem := p.parseType()
		p.expect(token.GT)
		return &ast.CSliceType{Pos: start.Pos, Elem: elem}

	case token.AT_CARRAY:
		start := p.advance()
		p.expect(token.LT)
		elem := p.parseType()
		p.expect(token.COMMA)
		lenTok, ok := p.expect(token.INT)
		var arrLen int64
		if ok {
			for _, ch := range lenTok.Literal {
				if ch >= '0' && ch <= '9' {
					arrLen = arrLen*10 + int64(ch-'0')
				}
			}
		}
		p.expect(token.GT)
		return &ast.CArrayType{Pos: start.Pos, Elem: elem, Len: arrLen}

	case token.AT_CFN:
		start := p.advance()
		p.expect(token.LPAREN)
		var params []ast.TypeExpr
		for p.cur().Kind != token.RPAREN && p.cur().Kind != token.EOF {
			params = append(params, p.parseType())
			if p.cur().Kind == token.COMMA {
				p.advance()
			} else {
				break
			}
		}
		p.expect(token.RPAREN)
		p.expect(token.ARROW)
		ret := p.parseType()
		return &ast.FuncType{Pos: start.Pos, IsCFn: true, Params: params, Return: ret}

	case token.LBRACKET:
		start := p.advance()
		elem := p.parseType()
		p.expect(token.RBRACKET)
		return &ast.ArrayType{Pos: start.Pos, Elem: elem}

	case token.LPAREN:
		start := p.advance()
		var elems []ast.TypeExpr
		for p.cur().Kind != token.RPAREN && p.cur().Kind != token.EOF {
			elems = append(elems, p.parseType())
			if p.cur().Kind == token.COMMA {
				p.advance()
			} else {
				break
			}
		}
		p.expect(token.RPAREN)
		// Function/closure type: (A, B) -> R
		if p.cur().Kind == token.ARROW {
			p.advance()
			ret := p.parseType()
			return &ast.FuncType{Pos: start.Pos, IsCFn: false, Params: elems, Return: ret}
		}
		if len(elems) == 1 {
			return elems[0]
		}
		return &ast.TupleType{Pos: start.Pos, Elems: elems}

	case token.SELF_TYPE:
		tok := p.advance()
		return &ast.NamedType{Pos: tok.Pos, Name: "Self"}

	case token.IDENT:
		tok := p.advance()
		// Dict<K, V>
		if tok.Literal == "Dict" && p.cur().Kind == token.LT {
			p.advance()
			keyT := p.parseType()
			p.expect(token.COMMA)
			valT := p.parseType()
			p.expect(token.GT)
			return &ast.DictType{Pos: tok.Pos, Key: keyT, Value: valT}
		}
		// Module-qualified type: mod.Type or mod.Type<A, B>
		if p.cur().Kind == token.DOT {
			p.advance()
			typeTok, ok := p.expect(token.IDENT)
			if !ok {
				return &ast.NamedType{Pos: tok.Pos, Name: tok.Literal}
			}
			nt := &ast.NamedType{Pos: tok.Pos, Module: tok.Literal, Name: typeTok.Literal}
			if p.cur().Kind == token.LT {
				nt.TypeArgs = p.parseTypeArgs()
			}
			return nt
		}
		nt := &ast.NamedType{Pos: tok.Pos, Name: tok.Literal}
		if p.cur().Kind == token.LT {
			nt.TypeArgs = p.parseTypeArgs()
		}
		return nt

	default:
		p.diags.Errorf(p.cur().Pos, "expected type, got %s (%q)", p.cur().Kind, p.cur().Literal)
		return nil
	}
}

// --- Statements ---

// parseBlock parses `{ stmt* }`. If allowImplicitReturn is true (closure body),
// a single trailing expression without `;` before `}` is accepted.
func (p *Parser) parseBlock(allowImplicitReturn bool) *ast.BlockStmt {
	openTok, ok := p.expect(token.LBRACE)
	if !ok {
		return &ast.BlockStmt{Pos: openTok.Pos}
	}
	p.braceDepth++
	blk := &ast.BlockStmt{Pos: openTok.Pos}

	for p.cur().Kind != token.RBRACE && p.cur().Kind != token.EOF {
		if p.cur().Kind == token.SEMICOLON {
			p.diags.Errorf(p.cur().Pos, "empty statement ';' is not allowed")
			p.advance()
			continue
		}
		stmt := p.parseStmt(allowImplicitReturn)
		if stmt != nil {
			blk.Stmts = append(blk.Stmts, stmt)
		} else {
			p.synchronize()
		}
	}

	if closeTok, ok := p.expect(token.RBRACE); ok {
		blk.EndPos = closeTok.Pos
		p.braceDepth--
	}
	return blk
}

func (p *Parser) parseStmt(allowImplicitReturn bool) ast.Stmt {
	switch p.cur().Kind {
	case token.LET, token.VAR, token.WEAK, token.UNOWNED:
		d := p.parseVarOrTupleDecl(false) // local declarations forbid '*'
		if s, ok := d.(ast.Stmt); ok {
			return s
		}
		return nil

	case token.FUNC:
		// Local nested function: forbid export '*'
		p.parseFuncDecl(false, false, false, false, false)
		return nil

	case token.IF:
		return p.parseIfStmt()

	case token.GUARD:
		return p.parseGuardStmt()

	case token.FOR:
		return p.parseForStmt()

	case token.WHILE:
		return p.parseWhileStmt()

	case token.SWITCH:
		return p.parseSwitchStmt()

	case token.RETURN:
		start := p.advance()
		var val ast.Expr
		if p.cur().Kind != token.SEMICOLON && p.cur().Kind != token.RBRACE && p.cur().Kind != token.EOF {
			val = p.parseExpr(precNone)
		}
		p.expectSemicolon()
		return &ast.ReturnStmt{Pos: start.Pos, Value: val}

	case token.BREAK:
		start := p.advance()
		p.expectSemicolon()
		return &ast.BreakStmt{Pos: start.Pos}

	case token.CONTINUE:
		start := p.advance()
		p.expectSemicolon()
		return &ast.ContinueStmt{Pos: start.Pos}

	case token.DEFER:
		return p.parseDeferStmt()

	case token.AT_OBJC:
		return p.parseRawObjCStmt()

	case token.LBRACE:
		blk := p.parseBlock(false)
		p.forbidTrailingSemicolonAfterBlock("block")
		return blk

	default:
		if p.cur().Kind == token.IDENT && p.cur().Literal == "unsafe" && p.peek(1).Kind == token.LBRACE {
			p.advance() // consume contextual 'unsafe'
			blk := p.parseBlock(false)
			p.forbidTrailingSemicolonAfterBlock("unsafe")
			return blk
		}
		expr := p.parseExpr(precNone)
		if expr == nil {
			p.advance()
			return nil
		}
		// Statement-level assignment (SPEC §4.4)
		if isAssignOp(p.cur().Kind) {
			opTok := p.advance()
			rhs := p.parseExpr(precNone)
			// Reject chained assignment: a = b = c
			if isAssignOp(p.cur().Kind) {
				p.diags.ErrorWithHint(
					p.cur().Pos,
					"chained assignment is not allowed",
					"assignments are statements, not expressions",
				)
			}
			p.expectSemicolon()
			return &ast.AssignStmt{
				Pos:    opTok.Pos,
				Target: expr,
				Op:     opTok.Kind,
				Value:  rhs,
			}
		}

		// Closure single-expression implicit return (no trailing ';' before '}')
		if allowImplicitReturn && p.cur().Kind == token.RBRACE {
			return &ast.ExprStmt{Pos: expr.Span(), Expr: expr}
		}
		p.expectSemicolon()
		return &ast.ExprStmt{Pos: expr.Span(), Expr: expr}
	}
}

func (p *Parser) parseDeferStmt() *ast.DeferStmt {
	start := p.advance() // consume 'defer'
	if p.cur().Kind != token.LBRACE {
		st := p.parseStmt(false)
		var stmts []ast.Stmt
		if st != nil {
			stmts = append(stmts, st)
		}
		return &ast.DeferStmt{
			Pos:  start.Pos,
			Body: &ast.BlockStmt{Pos: start.Pos, Stmts: stmts},
		}
	}
	expectedDepth := p.braceDepth
	p.deferBraceStack.Push(expectedDepth)

	body := p.parseBlock(false)

	if savedDepth, ok := p.deferBraceStack.Pop(); ok && p.braceDepth != savedDepth {
		p.diags.Errorf(start.Pos, "mismatched brace depth in defer block")
	}
	// SPEC §4.1: `defer { ... };` is forbidden.
	p.forbidTrailingSemicolonAfterBlock("defer")
	return &ast.DeferStmt{Pos: start.Pos, Body: body}
}

func (p *Parser) parseIfStmt() *ast.IfStmt {
	start := p.advance() // consume 'if'
	stmt := &ast.IfStmt{Pos: start.Pos}

	if p.cur().Kind == token.LET {
		p.advance()
		nameTok, ok := p.expect(token.IDENT)
		if ok {
			stmt.IfLetName = nameTok.Literal
		}
		p.expect(token.ASSIGN)
		stmt.IfLetExpr = p.parseExpr(precNone)
	} else if p.cur().Kind == token.AT_AVAILABLE {
		p.advance()
		p.expect(token.LPAREN)
		platTok, ok := p.expect(token.IDENT)
		if ok && platTok.Literal != "macOS" {
			p.diags.Errorf(platTok.Pos, "unsupported platform %q in @available (expected 'macOS')", platTok.Literal)
		}
		ver := ""
		if p.cur().Kind == token.FLOAT || p.cur().Kind == token.INT {
			ver = p.advance().Literal
			for p.cur().Kind == token.DOT {
				p.advance()
				if p.cur().Kind == token.INT {
					ver += "." + p.advance().Literal
				} else {
					break
				}
			}
		} else {
			p.diags.Errorf(p.cur().Pos, "expected macOS version number in @available (e.g. macOS 11.0)")
		}
		if p.cur().Kind == token.COMMA {
			p.advance()
			if p.cur().Kind == token.STAR {
				p.advance()
			}
		}
		p.expect(token.RPAREN)
		stmt.AvailableVersion = ver
	} else {
		stmt.Cond = p.parseExpr(precNone)
		if isAssignOp(p.cur().Kind) {
			p.diags.ErrorWithHint(
				p.cur().Pos,
				"assignment inside 'if' condition is not allowed",
				"use '==' for comparison or 'if let x = opt' for optional binding",
			)
			p.advance()
			p.parseExpr(precNone)
		}
	}

	stmt.Then = p.parseBlock(false)
	if p.cur().Kind == token.ELSE {
		p.advance()
		if p.cur().Kind == token.IF {
			stmt.Else = p.parseIfStmt()
		} else {
			stmt.Else = p.parseBlock(false)
			p.forbidTrailingSemicolonAfterBlock("else")
		}
	} else {
		p.forbidTrailingSemicolonAfterBlock("if")
	}
	return stmt
}

func (p *Parser) parseGuardStmt() *ast.GuardStmt {
	start := p.advance() // consume 'guard'
	stmt := &ast.GuardStmt{Pos: start.Pos}

	if p.cur().Kind == token.LET {
		p.advance()
		nameTok, ok := p.expect(token.IDENT)
		if ok {
			stmt.GuardLetName = nameTok.Literal
		}
		p.expect(token.ASSIGN)
		stmt.GuardLetExpr = p.parseExpr(precNone)
	} else {
		stmt.Cond = p.parseExpr(precNone)
		if isAssignOp(p.cur().Kind) {
			p.diags.ErrorWithHint(
				p.cur().Pos,
				"assignment inside 'guard' condition is not allowed",
				"use '==' for comparison or 'guard let x = opt else { ... }' for optional binding",
			)
			p.advance()
			p.parseExpr(precNone)
		}
	}

	p.expect(token.ELSE)
	stmt.Else = p.parseBlock(false)
	p.forbidTrailingSemicolonAfterBlock("else")
	return stmt
}

func (p *Parser) parseForStmt() *ast.ForStmt {
	start := p.advance() // consume 'for'
	nameTok, _ := p.expect(token.IDENT)
	p.expect(token.IN)
	iter := p.parseExpr(precNone)
	body := p.parseBlock(false)
	p.forbidTrailingSemicolonAfterBlock("for")
	return &ast.ForStmt{
		Pos:     start.Pos,
		VarName: nameTok.Literal,
		Iter:    iter,
		Body:    body,
	}
}

func (p *Parser) parseWhileStmt() *ast.WhileStmt {
	start := p.advance() // consume 'while'
	cond := p.parseExpr(precNone)
	body := p.parseBlock(false)
	p.forbidTrailingSemicolonAfterBlock("while")
	return &ast.WhileStmt{
		Pos:  start.Pos,
		Cond: cond,
		Body: body,
	}
}

func (p *Parser) parseSwitchStmt() *ast.SwitchStmt {
	start := p.advance() // consume 'switch'
	val := p.parseExpr(precNone)
	p.expect(token.LBRACE)

	var cases []ast.SwitchCase
	for p.cur().Kind != token.RBRACE && p.cur().Kind != token.EOF {
		switch p.cur().Kind {
		case token.CASE:
			caseTok := p.advance()
			var patterns []ast.Expr
			for {
				pat := p.parseSwitchPattern()
				if pat != nil {
					patterns = append(patterns, pat)
				}
				if p.cur().Kind == token.COMMA {
					p.advance()
					continue
				}
				break
			}
			p.expect(token.COLON)
			var body []ast.Stmt
			for p.cur().Kind != token.CASE && p.cur().Kind != token.DEFAULT &&
				p.cur().Kind != token.RBRACE && p.cur().Kind != token.EOF {
				if st := p.parseStmt(false); st != nil {
					body = append(body, st)
				}
			}
			cases = append(cases, ast.SwitchCase{
				Pos:      caseTok.Pos,
				Patterns: patterns,
				Body:     body,
			})

		case token.DEFAULT:
			defTok := p.advance()
			p.expect(token.COLON)
			var body []ast.Stmt
			for p.cur().Kind != token.CASE && p.cur().Kind != token.DEFAULT &&
				p.cur().Kind != token.RBRACE && p.cur().Kind != token.EOF {
				if st := p.parseStmt(false); st != nil {
					body = append(body, st)
				}
			}
			cases = append(cases, ast.SwitchCase{
				Pos:       defTok.Pos,
				IsDefault: true,
				Body:      body,
			})

		default:
			p.diags.Errorf(p.cur().Pos, "expected 'case' or 'default' inside switch statement, got %s", p.cur().Kind)
			p.advance()
		}
	}

	p.expect(token.RBRACE)
	p.forbidTrailingSemicolonAfterBlock("switch")
	return &ast.SwitchStmt{
		Pos:   start.Pos,
		Value: val,
		Cases: cases,
	}
}

func (p *Parser) parseSwitchPattern() ast.Expr {
	// Shorthand associated-value pattern: `.ok(let v)` or `.rect(let w, let h)` or `.ok(_)`
	if p.cur().Kind == token.DOT && p.peek(1).Kind == token.IDENT && p.peek(2).Kind == token.LPAREN {
		dotTok := p.advance()
		caseTok := p.advance()
		bindings := p.parseEnumPatternBindings()
		return &ast.EnumPatternExpr{
			Pos:      dotTok.Pos,
			CaseName: caseTok.Literal,
			Bindings: bindings,
		}
	}
	// Qualified associated-value pattern: `Result.ok(let v)` or `mod.Result.ok(let v)`
	if p.cur().Kind == token.IDENT && p.peek(1).Kind == token.DOT && p.peek(2).Kind == token.IDENT {
		if p.peek(3).Kind == token.LPAREN && p.isEnumBindingListAt(4) {
			enumTok := p.advance()
			p.advance() // '.'
			caseTok := p.advance()
			bindings := p.parseEnumPatternBindings()
			return &ast.EnumPatternExpr{
				Pos:      enumTok.Pos,
				EnumExpr: &ast.IdentExpr{Pos: enumTok.Pos, Name: enumTok.Literal},
				CaseName: caseTok.Literal,
				Bindings: bindings,
			}
		}
		if p.peek(3).Kind == token.DOT && p.peek(4).Kind == token.IDENT && p.peek(5).Kind == token.LPAREN && p.isEnumBindingListAt(6) {
			modTok := p.advance()
			p.advance() // '.'
			enumTok := p.advance()
			p.advance() // '.'
			caseTok := p.advance()
			bindings := p.parseEnumPatternBindings()
			return &ast.EnumPatternExpr{
				Pos: modTok.Pos,
				EnumExpr: &ast.MemberExpr{
					Pos:    enumTok.Pos,
					Object: &ast.IdentExpr{Pos: modTok.Pos, Name: modTok.Literal},
					Member: enumTok.Literal,
				},
				CaseName: caseTok.Literal,
				Bindings: bindings,
			}
		}
	}
	return p.parseExpr(precNone)
}

func (p *Parser) isEnumBindingListAt(offset int) bool {
	i := offset
	if p.peek(i).Kind == token.RPAREN {
		return false
	}
	for {
		if p.peek(i).Kind == token.LET {
			i++
		}
		if p.peek(i).Kind != token.IDENT {
			return false
		}
		i++
		if p.peek(i).Kind == token.COMMA {
			i++
			continue
		}
		return p.peek(i).Kind == token.RPAREN
	}
}

func (p *Parser) parseEnumPatternBindings() []string {
	var bindings []string
	p.expect(token.LPAREN)
	for p.cur().Kind != token.RPAREN && p.cur().Kind != token.EOF {
		if p.cur().Kind == token.LET {
			p.advance()
		}
		idTok, ok := p.expect(token.IDENT)
		if !ok {
			break
		}
		bindings = append(bindings, idTok.Literal)
		if p.cur().Kind == token.COMMA {
			p.advance()
		} else {
			break
		}
	}
	p.expect(token.RPAREN)
	return bindings
}

// --- 10-Level Pratt Expression Parser ---

func (p *Parser) parseExpr(minPrec int) ast.Expr {
	left := p.parsePrefixExpr()
	if left == nil {
		return nil
	}

	for {
		tok := p.cur()

		// Reject ternary `cond ? a : b` (SPEC §1)
		if tok.Kind == token.QUESTION {
			p.diags.ErrorWithHint(
				tok.Pos,
				"ternary operator '? :' is not supported",
				"use an explicit 'if / else' statement instead",
			)
			return left
		}

		// Detect illegal suffix '*' in expressions (e.g. `let y = foo*;`)
		if tok.Kind == token.STAR && tok.NoSpaceBefore && isExprTerminator(p.peek(1).Kind) {
			p.diags.ErrorWithHint(
				tok.Pos,
				"export suffix '*' is not allowed in expressions",
				"export '*' is only permitted on declarations, not references or calls",
			)
			p.advance()
			return left
		}

		// Level 1 Postfix operators: (), <T>(...), [], ., ?., !
		if precPostfix > minPrec {
			switch tok.Kind {
			case token.LPAREN:
				left = p.parseCallExpr(left)
				continue
			case token.LT:
				if p.isGenericCallLookahead() {
					typeArgs := p.parseTypeArgs()
					call := p.parseCallExpr(left)
					call.TypeArgs = typeArgs
					left = call
					continue
				}
			case token.LBRACKET:
				left = p.parseIndexExpr(left)
				continue
			case token.DOT, token.Q_DOT:
				left = p.parseMemberExpr(left)
				continue
			case token.BANG:
				bTok := p.advance()
				left = &ast.ForceUnwrapExpr{Pos: bTok.Pos, Expr: left}
				continue
			}
		}

		// Level 3 Cast: `expr as Type`
		if tok.Kind == token.AS && precCast > minPrec {
			asTok := p.advance()
			typ := p.parseType()
			left = &ast.CastExpr{Pos: asTok.Pos, Expr: left, Type: typ}
			continue
		}

		prec, assoc := infixPrecedence(tok.Kind)
		if prec == precNone || prec <= minPrec {
			break
		}

		opTok := p.advance()
		nextMin := prec
		if assoc == assocRight {
			nextMin = prec - 1
		}
		right := p.parseExpr(nextMin)

		// Enforce non-associativity for Level 6 (range) and Level 7 (comparison)
		if assoc == assocNone {
			nextPrec, _ := infixPrecedence(p.cur().Kind)
			if nextPrec == prec {
				if prec == precCompare {
					p.diags.ErrorWithHint(
						p.cur().Pos,
						"chained comparison operators are not allowed",
						"combine comparisons explicitly with '&&' (e.g. a < b && b < c)",
					)
				} else {
					p.diags.Errorf(p.cur().Pos, "chained range operators are not allowed")
				}
			}
		}

		left = &ast.BinaryExpr{
			Pos:   opTok.Pos,
			Left:  left,
			Op:    opTok.Kind,
			Right: right,
		}
	}

	return left
}

func (p *Parser) parsePrefixExpr() ast.Expr {
	tok := p.cur()
	switch tok.Kind {
	case token.MINUS, token.PLUS, token.BANG, token.BITNOT, token.AMP, token.STAR:
		op := p.advance()
		operand := p.parseExpr(precUnary - 1) // right-associative unary
		return &ast.UnaryExpr{Pos: op.Pos, Op: op.Kind, Operand: operand}

	case token.TRY:
		tok := p.advance()
		operand := p.parseExpr(precUnary - 1)
		return &ast.TryExpr{Pos: tok.Pos, Expr: operand}

	case token.INT:
		p.advance()
		return &ast.IntLit{Pos: tok.Pos, Raw: tok.Literal}

	case token.FLOAT:
		p.advance()
		return &ast.FloatLit{Pos: tok.Pos, Raw: tok.Literal}

	case token.TRUE:
		p.advance()
		return &ast.BoolLit{Pos: tok.Pos, Value: true}

	case token.FALSE:
		p.advance()
		return &ast.BoolLit{Pos: tok.Pos, Value: false}

	case token.NIL:
		p.advance()
		return &ast.NilLit{Pos: tok.Pos}

	case token.STRING:
		p.advance()
		return &ast.StringLit{Pos: tok.Pos, Value: tok.Literal}

	case token.BYTE_STRING:
		p.advance()
		return &ast.ByteStringLit{Pos: tok.Pos, Value: tok.Literal}

	case token.STRING_START:
		return p.parseInterpString()

	case token.AT_CSLICE:
		start := p.advance()
		p.expect(token.LT)
		elem := p.parseType()
		p.expect(token.GT)
		args := p.parseCallArgs()
		var ptrExpr, countExpr ast.Expr
		for i, a := range args {
			switch a.Label {
			case "ptr":
				ptrExpr = a.Value
			case "count", "len":
				countExpr = a.Value
			case "":
				if i == 0 && ptrExpr == nil {
					ptrExpr = a.Value
				} else if countExpr == nil {
					countExpr = a.Value
				}
			}
		}
		if ptrExpr == nil || countExpr == nil {
			p.diags.ErrorWithHint(
				start.Pos,
				"@cSlice initializer requires ptr and count arguments",
				"use @cSlice<T>(ptr: rawPtr, count: len) or @cSlice<T>(rawPtr, len)",
			)
		}
		return &ast.CSliceInitExpr{Pos: start.Pos, Elem: elem, Ptr: ptrExpr, Count: countExpr}

	case token.SELF:
		p.advance()
		return &ast.SelfExpr{Pos: tok.Pos, IsSuper: false}

	case token.SUPER:
		p.advance()
		return &ast.SelfExpr{Pos: tok.Pos, IsSuper: true}

	case token.IDENT:
		// Check for Dict<K, V>{ ... } literal
		if tok.Literal == "Dict" && p.peek(1).Kind == token.LT {
			return p.parseDictLit()
		}
		// Check for bitcast<T>(expr)
		if tok.Literal == "bitcast" && p.peek(1).Kind == token.LT {
			p.advance() // consume 'bitcast'
			p.advance() // consume '<'
			targetT := p.parseType()
			p.expect(token.GT)
			p.expect(token.LPAREN)
			inner := p.parseExpr(precNone)
			p.expect(token.RPAREN)
			return &ast.BitcastExpr{Pos: tok.Pos, Type: targetT, Expr: inner}
		}
		p.advance()
		return &ast.IdentExpr{Pos: tok.Pos, Name: tok.Literal}

	case token.LPAREN:
		// Local lookahead: is this a closure `([weak self] a: T) -> R { ... }`?
		if p.isClosureLookahead() {
			return p.parseClosureExpr()
		}
		return p.parseParenOrTupleExpr()

	case token.LBRACKET:
		return p.parseArrayLit()

	case token.AT_SEL:
		return p.parseSelectorExpr()

	case token.DOT:
		dotTok := p.advance()
		nameTok, _ := p.expect(token.IDENT)
		return &ast.EnumShorthandExpr{Pos: dotTok.Pos, Name: nameTok.Literal}

	default:
		p.diags.Errorf(tok.Pos, "unexpected token %s (%q) in expression", tok.Kind, tok.Literal)
		return nil
	}
}

func (p *Parser) parseSelectorExpr() *ast.SelectorExpr {
	start := p.advance() // '@sel'
	p.expect(token.LPAREN)
	var b strings.Builder
	for p.cur().Kind != token.RPAREN && p.cur().Kind != token.EOF {
		if p.cur().Kind == token.IDENT || p.cur().Kind == token.COLON {
			b.WriteString(p.advance().Literal)
		} else {
			p.diags.Errorf(p.cur().Pos, "unexpected token %s inside @sel(...)", p.cur().Kind)
			p.advance()
		}
	}
	p.expect(token.RPAREN)
	return &ast.SelectorExpr{Pos: start.Pos, Name: b.String()}
}

func (p *Parser) parseInterpString() *ast.InterpStringExpr {
	startTok := p.advance() // STRING_START
	expr := &ast.InterpStringExpr{Pos: startTok.Pos}
	if startTok.Literal != "" {
		expr.Parts = append(expr.Parts, &ast.StringLit{Pos: startTok.Pos, Value: startTok.Literal})
	}
	for p.cur().Kind != token.EOF {
		if p.cur().Kind == token.INTERP_START {
			p.advance()
			inner := p.parseExpr(precNone)
			if p.cur().Kind == token.COLON {
				colonPos := p.advance().Pos
				var fmtBuf strings.Builder
				for p.cur().Kind != token.INTERP_END && p.cur().Kind != token.EOF {
					fmtBuf.WriteString(p.advance().Literal)
				}
				if inner != nil {
					inner = &ast.FormattedExpr{
						Pos:    colonPos,
						Expr:   inner,
						Format: fmtBuf.String(),
					}
				}
			}
			if inner != nil {
				expr.Parts = append(expr.Parts, inner)
			}
			p.expect(token.INTERP_END)
		} else if p.cur().Kind == token.STRING_PART {
			seg := p.advance()
			if seg.Literal != "" {
				expr.Parts = append(expr.Parts, &ast.StringLit{Pos: seg.Pos, Value: seg.Literal})
			}
		} else if p.cur().Kind == token.STRING_END {
			end := p.advance()
			if end.Literal != "" {
				expr.Parts = append(expr.Parts, &ast.StringLit{Pos: end.Pos, Value: end.Literal})
			}
			break
		} else {
			p.diags.Errorf(p.cur().Pos, "unexpected token %s inside interpolated string", p.cur().Kind)
			break
		}
	}
	return expr
}

func (p *Parser) parseParenOrTupleExpr() ast.Expr {
	start := p.advance() // '('
	if p.cur().Kind == token.RPAREN {
		p.advance()
		return &ast.TupleExpr{Pos: start.Pos}
	}
	first := p.parseExpr(precNone)
	if p.cur().Kind == token.COMMA {
		elems := []ast.Expr{first}
		for p.cur().Kind == token.COMMA {
			p.advance()
			if p.cur().Kind == token.RPAREN {
				break
			}
			elems = append(elems, p.parseExpr(precNone))
		}
		p.expect(token.RPAREN)
		return &ast.TupleExpr{Pos: start.Pos, Elems: elems}
	}
	p.expect(token.RPAREN)
	return first
}

// isClosureLookahead checks if the current '(' starts a closure `(...) -> Type { ... }`.
func (p *Parser) isClosureLookahead() bool {
	if p.cur().Kind != token.LPAREN {
		return false
	}
	depth := 0
	for i := p.pos; i < len(p.tokens); i++ {
		switch p.tokens[i].Kind {
		case token.LPAREN:
			depth++
		case token.RPAREN:
			depth--
			if depth == 0 {
				return i+1 < len(p.tokens) && p.tokens[i+1].Kind == token.ARROW
			}
		case token.EOF:
			return false
		}
	}
	return false
}

func (p *Parser) parseClosureExpr() *ast.ClosureExpr {
	start := p.advance() // '('
	expr := &ast.ClosureExpr{Pos: start.Pos}

	// Optional capture list: `[weak self]` or `[unowned self]`
	if p.cur().Kind == token.LBRACKET {
		p.advance()
		for p.cur().Kind != token.RBRACKET && p.cur().Kind != token.EOF {
			cPos := p.cur().Pos
			kind := ""
			if p.cur().Kind == token.WEAK || p.cur().Kind == token.UNOWNED {
				kind = p.advance().Literal
			}
			var name string
			if p.cur().Kind == token.SELF {
				name = p.advance().Literal
			} else if tok, ok := p.expect(token.IDENT); ok {
				name = tok.Literal
			}
			expr.Capture = append(expr.Capture, ast.CaptureItem{Pos: cPos, Kind: kind, Name: name})
			if p.cur().Kind == token.COMMA {
				p.advance()
			} else {
				break
			}
		}
		p.expect(token.RBRACKET)
		if p.cur().Kind == token.COMMA {
			p.advance()
		}
	}

	// Parameters
	for p.cur().Kind != token.RPAREN && p.cur().Kind != token.EOF {
		pPos := p.cur().Pos
		nameTok, ok := p.expect(token.IDENT)
		if !ok {
			break
		}
		p.expect(token.COLON)
		typ := p.parseType()
		expr.Params = append(expr.Params, ast.Param{Pos: pPos, Name: nameTok.Literal, Type: typ})
		if p.cur().Kind == token.COMMA {
			p.advance()
		} else {
			break
		}
	}
	p.expect(token.RPAREN)
	p.expect(token.ARROW)
	expr.ReturnType = p.parseType()
	expr.Body = p.parseBlock(true) // allow single-expression implicit return
	return expr
}

func (p *Parser) parseArrayLit() *ast.ArrayLit {
	start := p.advance() // '['
	// Reject ambiguous empty dict literal `[:]` (SPEC §4.3)
	if p.cur().Kind == token.COLON && p.peek(1).Kind == token.RBRACKET {
		p.diags.ErrorWithHint(
			start.Pos,
			"ambiguous empty dictionary literal '[:]' is not supported",
			"use explicit 'Dict<KeyType, ValueType>{}' instead",
		)
		p.advance() // ':'
		p.advance() // ']'
		return &ast.ArrayLit{Pos: start.Pos}
	}

	lit := &ast.ArrayLit{Pos: start.Pos}
	for p.cur().Kind != token.RBRACKET && p.cur().Kind != token.EOF {
		lit.Elems = append(lit.Elems, p.parseExpr(precNone))
		if p.cur().Kind == token.COMMA {
			p.advance()
		} else {
			break
		}
	}
	p.expect(token.RBRACKET)
	return lit
}

func (p *Parser) parseDictLit() *ast.DictLit {
	start := p.advance() // 'Dict'
	p.expect(token.LT)
	keyT := p.parseType()
	p.expect(token.COMMA)
	valT := p.parseType()
	p.expect(token.GT)

	lit := &ast.DictLit{
		Pos:       start.Pos,
		KeyType:   keyT,
		ValueType: valT,
	}
	p.expect(token.LBRACE)
	for p.cur().Kind != token.RBRACE && p.cur().Kind != token.EOF {
		k := p.parseExpr(precNone)
		p.expect(token.COLON)
		v := p.parseExpr(precNone)
		lit.Entries = append(lit.Entries, ast.DictEntry{Key: k, Value: v})
		if p.cur().Kind == token.COMMA {
			p.advance()
		} else {
			break
		}
	}
	p.expect(token.RBRACE)
	return lit
}

func (p *Parser) parseCallArgs() []ast.CallArg {
	var args []ast.CallArg
	if _, ok := p.expect(token.LPAREN); !ok {
		return args
	}
	for p.cur().Kind != token.RPAREN && p.cur().Kind != token.EOF {
		argPos := p.cur().Pos
		label := ""
		if (p.cur().Kind == token.IDENT || p.cur().Kind >= token.FUNC) && p.peek(1).Kind == token.COLON {
			label = p.advance().Literal
			p.advance() // ':'
		}
		val := p.parseExpr(precNone)
		args = append(args, ast.CallArg{Pos: argPos, Label: label, Value: val})
		if p.cur().Kind == token.COMMA {
			p.advance()
		} else {
			break
		}
	}
	p.expect(token.RPAREN)
	return args
}

func (p *Parser) parseCallExpr(callee ast.Expr) *ast.CallExpr {
	openPos := p.cur().Pos
	return &ast.CallExpr{Pos: openPos, Callee: callee, Args: p.parseCallArgs()}
}

func (p *Parser) parseIndexExpr(obj ast.Expr) *ast.IndexExpr {
	openTok := p.advance() // '['
	idx := p.parseExpr(precNone)
	p.expect(token.RBRACKET)
	return &ast.IndexExpr{Pos: openTok.Pos, Object: obj, Index: idx}
}

func (p *Parser) parseMemberExpr(obj ast.Expr) *ast.MemberExpr {
	dotTok := p.advance()
	optional := dotTok.Kind == token.Q_DOT

	// SPEC §4.3: Reject numeric tuple access `t.0` -> must use `t._0`.
	if p.cur().Kind == token.INT {
		intTok := p.advance()
		p.diags.ErrorWithHint(
			intTok.Pos,
			fmt.Sprintf("numeric tuple member access '.%s' is forbidden", intTok.Literal),
			fmt.Sprintf("use '._%s' instead (e.g. t._%s)", intTok.Literal, intTok.Literal),
		)
		return &ast.MemberExpr{Pos: dotTok.Pos, Object: obj, Member: "_" + intTok.Literal, Optional: optional}
	}

	// Allow `init` or any identifier as member name (e.g., `super.init()`, `t._0`, `obj.render`)
	memTok, ok := p.expect(token.IDENT)
	member := ""
	if ok {
		member = memTok.Literal
	}
	return &ast.MemberExpr{
		Pos:      dotTok.Pos,
		Object:   obj,
		Member:   member,
		Optional: optional,
	}
}

type assocKind int

const (
	assocLeft assocKind = iota
	assocRight
	assocNone
)

func infixPrecedence(k token.Kind) (int, assocKind) {
	switch k {
	case token.COALESCE:
		return precCoalesce, assocRight
	case token.OR_OR:
		return precOr, assocLeft
	case token.AND_AND:
		return precAnd, assocLeft
	case token.LT, token.LTE, token.GT, token.GTE, token.EQ, token.NEQ:
		return precCompare, assocNone
	case token.RANGE_HALF, token.RANGE_FULL:
		return precRange, assocNone
	case token.PLUS, token.MINUS, token.BITOR, token.XOR:
		return precAddBitOr, assocLeft
	case token.STAR, token.SLASH, token.PERCENT, token.SHL, token.SHR, token.BITAND:
		return precMulBitAnd, assocLeft
	default:
		return precNone, assocLeft
	}
}

func isAssignOp(k token.Kind) bool {
	switch k {
	case token.ASSIGN, token.PLUS_EQ, token.MINUS_EQ, token.STAR_EQ, token.SLASH_EQ, token.PERCENT_EQ:
		return true
	}
	return false
}

func isExprTerminator(k token.Kind) bool {
	switch k {
	case token.SEMICOLON, token.RPAREN, token.RBRACE, token.RBRACKET, token.COMMA, token.EOF:
		return true
	}
	return false
}
