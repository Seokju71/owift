package parser

import (
	"fmt"
	"strconv"
	"strings"

	"owift/pkg/ast"
	"owift/pkg/lexer"
	"owift/pkg/token"
)

// CompileError represents a syntax or parse error with source position.
type CompileError struct {
	Pos     token.Position
	Message string
}

func (e CompileError) Error() string {
	return fmt.Sprintf("%s: error: %s", e.Pos.String(), e.Message)
}

const (
	_ int = iota
	LOWEST
	OR          // ||
	AND         // &&
	BITOR       // |
	BITAND      // &
	EQUALS      // == !=
	LESSGREATER // < > <= >=
	SUM         // + -
	PRODUCT     // * / %
	PREFIX      // -X !X
	CALL        // fn(X) obj.prop arr[i]
)

var precedences = map[token.TokenType]int{
	token.OR:       OR,
	token.AND:      AND,
	token.PIPE:     BITOR,
	token.AMP:      BITAND,
	token.EQ:       EQUALS,
	token.NOT_EQ:   EQUALS,
	token.LT:       LESSGREATER,
	token.GT:       LESSGREATER,
	token.LTE:      LESSGREATER,
	token.GTE:      LESSGREATER,
	token.PLUS:     SUM,
	token.MINUS:    SUM,
	token.ASTERISK: PRODUCT,
	token.SLASH:    PRODUCT,
	token.PERCENT:  PRODUCT,
	token.LPAREN:   CALL,
	token.DOT:      CALL,
	token.QUESTION: CALL,
	token.LBRACKET: CALL,
}

type (
	prefixParseFn func() ast.Expression
	infixParseFn  func(ast.Expression) ast.Expression
)

// Parser parses a token stream into an AST while collecting errors into []CompileError.
type Parser struct {
	l         *lexer.Lexer
	curToken  token.Token
	peekToken token.Token
	errors    []CompileError

	prefixParseFns map[token.TokenType]prefixParseFn
	infixParseFns  map[token.TokenType]infixParseFn
}

// New creates a new Parser reading from l.
func New(l *lexer.Lexer) *Parser {
	p := &Parser{
		l:              l,
		errors:         []CompileError{},
		prefixParseFns: make(map[token.TokenType]prefixParseFn),
		infixParseFns:  make(map[token.TokenType]infixParseFn),
	}

	p.registerPrefix(token.IDENT, p.parseIdentifier)
	p.registerPrefix(token.SELF, p.parseIdentifier)
	p.registerPrefix(token.SUPER, p.parseIdentifier)
	p.registerPrefix(token.INT, p.parseIntLiteral)
	p.registerPrefix(token.FLOAT, p.parseFloatLiteral)
	p.registerPrefix(token.TRUE, p.parseBoolLiteral)
	p.registerPrefix(token.FALSE, p.parseBoolLiteral)
	p.registerPrefix(token.NIL, p.parseNilLiteral)
	p.registerPrefix(token.STRING, p.parseStringLiteral)
	p.registerPrefix(token.MINUS, p.parsePrefixExpression)
	p.registerPrefix(token.BANG, p.parsePrefixExpression)
	p.registerPrefix(token.LPAREN, p.parseGroupedExpression)
	p.registerPrefix(token.LBRACKET, p.parseArrayLiteral)
	p.registerPrefix(token.OBJC_EXPR, p.parseObjCExpression)

	p.registerInfix(token.PLUS, p.parseBinaryExpression)
	p.registerInfix(token.MINUS, p.parseBinaryExpression)
	p.registerInfix(token.ASTERISK, p.parseBinaryExpression)
	p.registerInfix(token.SLASH, p.parseBinaryExpression)
	p.registerInfix(token.PERCENT, p.parseBinaryExpression)
	p.registerInfix(token.PIPE, p.parseBinaryExpression)
	p.registerInfix(token.AMP, p.parseBinaryExpression)
	p.registerInfix(token.EQ, p.parseBinaryExpression)
	p.registerInfix(token.NOT_EQ, p.parseBinaryExpression)
	p.registerInfix(token.LT, p.parseBinaryExpression)
	p.registerInfix(token.GT, p.parseBinaryExpression)
	p.registerInfix(token.LTE, p.parseBinaryExpression)
	p.registerInfix(token.GTE, p.parseBinaryExpression)
	p.registerInfix(token.AND, p.parseBinaryExpression)
	p.registerInfix(token.OR, p.parseBinaryExpression)
	p.registerInfix(token.LPAREN, p.parseCallExpression)
	p.registerInfix(token.DOT, p.parseMemberExpression)
	p.registerInfix(token.QUESTION, p.parseOptionalMemberExpression)
	p.registerInfix(token.LBRACKET, p.parseIndexExpression)

	// Prime curToken and peekToken.
	p.nextToken()
	p.nextToken()
	return p
}

// Errors returns all syntax errors collected during parsing.
func (p *Parser) Errors() []CompileError {
	return p.errors
}

func (p *Parser) addError(pos token.Position, format string, args ...interface{}) {
	p.errors = append(p.errors, CompileError{
		Pos:     pos,
		Message: fmt.Sprintf(format, args...),
	})
}

func (p *Parser) registerPrefix(t token.TokenType, fn prefixParseFn) {
	p.prefixParseFns[t] = fn
}

func (p *Parser) registerInfix(t token.TokenType, fn infixParseFn) {
	p.infixParseFns[t] = fn
}

func (p *Parser) nextToken() {
	p.curToken = p.peekToken
	p.peekToken = p.l.NextToken()
}

func (p *Parser) skipSeparators() {
	for p.curToken.Type == token.NEWLINE || p.curToken.Type == token.SEMICOLON {
		p.nextToken()
	}
}

func (p *Parser) synchronize() {
	for p.curToken.Type != token.EOF &&
		p.curToken.Type != token.NEWLINE &&
		p.curToken.Type != token.SEMICOLON {
		p.nextToken()
	}
}

func (p *Parser) curPrecedence() int {
	if prec, ok := precedences[p.curToken.Type]; ok {
		return prec
	}
	return LOWEST
}

func (p *Parser) peekPrecedence() int {
	if prec, ok := precedences[p.peekToken.Type]; ok {
		return prec
	}
	return LOWEST
}

// ParseProgram parses the entire source file into an AST Program.
func (p *Parser) ParseProgram() *ast.Program {
	prog := &ast.Program{
		Statements: []ast.Statement{},
	}

	p.skipSeparators()
	for p.curToken.Type != token.EOF {
		stmt := p.parseStatement()
		if stmt != nil {
			prog.Statements = append(prog.Statements, stmt)
		}
		p.nextToken()
		p.skipSeparators()
	}

	return prog
}

func (p *Parser) parseStatement() ast.Statement {
	switch p.curToken.Type {
	case token.LET, token.VAR:
		return p.parseVarDeclStatement()
	case token.IF:
		return p.parseIfStatement()
	case token.FOR:
		return p.parseForStatement()
	case token.BREAK:
		return &ast.BreakStmt{Position: p.curToken.Pos}
	case token.CONTINUE:
		return &ast.ContinueStmt{Position: p.curToken.Pos}
	case token.FUNC:
		return p.parseFuncDeclStatement()
	case token.RETURN:
		return p.parseReturnStatement()
	case token.CLASS:
		return p.parseClassDeclStatement()
	case token.IMPORT:
		return p.parseImportStatement()
	case token.OBJC_BLOCK:
		return &ast.ObjCBlockStmt{Position: p.curToken.Pos, Code: p.curToken.Literal}
	case token.OBJC_TOP:
		return &ast.ObjCTopBlockStmt{Position: p.curToken.Pos, Code: p.curToken.Literal}
	case token.ENUM:
		return p.parseEnumDeclStatement()
	case token.IDENT:
		if p.peekToken.Type == token.ASSIGN {
			return p.parseAssignStatement()
		}
		return p.parseExprStatement()
	default:
		return p.parseExprStatement()
	}
}

func (p *Parser) parseTypeName() (string, bool) {
	if p.peekToken.Type != token.IDENT {
		return "", false
	}
	p.nextToken()
	typeName := p.curToken.Literal
	if p.peekToken.Type == token.QUESTION {
		p.nextToken() // consume optional '?'
	}
	return typeName, true
}

func (p *Parser) parseClassDeclStatement() ast.Statement {
	startPos := p.curToken.Pos

	if p.peekToken.Type != token.IDENT {
		p.addError(p.peekToken.Pos, "expected class name after 'class', got %q", p.peekToken.Literal)
		p.synchronize()
		return nil
	}
	p.nextToken()
	className := p.curToken.Literal

	superClass := "NSObject"
	protocols := []string{}

	if p.peekToken.Type == token.COLON {
		p.nextToken() // ':'
		if p.peekToken.Type != token.IDENT {
			p.addError(p.peekToken.Pos, "expected superclass or protocol name after ':', got %q", p.peekToken.Literal)
			p.synchronize()
			return nil
		}
		p.nextToken()
		superClass = p.curToken.Literal

		for p.peekToken.Type == token.COMMA {
			p.nextToken() // ','
			if p.peekToken.Type != token.IDENT {
				p.addError(p.peekToken.Pos, "expected protocol name after ',', got %q", p.peekToken.Literal)
				p.synchronize()
				return nil
			}
			p.nextToken()
			protocols = append(protocols, p.curToken.Literal)
		}
	}

	if p.peekToken.Type != token.LBRACE {
		p.addError(p.peekToken.Pos, "expected '{' to start class '%s', got %q", className, p.peekToken.Literal)
		p.synchronize()
		return nil
	}
	p.nextToken() // '{'
	p.nextToken() // first token inside class body
	p.skipSeparators()

	cls := &ast.ClassDeclStmt{
		Position:   startPos,
		Name:       className,
		SuperClass: superClass,
		Protocols:  protocols,
		Properties: []*ast.PropertyDecl{},
		Methods:    []*ast.FuncDeclStmt{},
	}

	for p.curToken.Type != token.RBRACE && p.curToken.Type != token.EOF {
		switch p.curToken.Type {
		case token.WEAK, token.VAR, token.LET:
			prop := p.parsePropertyDecl()
			if prop != nil {
				cls.Properties = append(cls.Properties, prop)
			}
		case token.FUNC:
			fnStmt := p.parseFuncDeclStatement()
			if fn, ok := fnStmt.(*ast.FuncDeclStmt); ok && fn != nil {
				cls.Methods = append(cls.Methods, fn)
			}
		default:
			p.addError(p.curToken.Pos, "unexpected token %q inside class '%s'", p.curToken.Literal, className)
			p.synchronize()
		}
		p.nextToken()
		p.skipSeparators()
	}

	if p.curToken.Type != token.RBRACE {
		p.addError(p.curToken.Pos, "expected '}' to close class '%s'", className)
	}

	return cls
}

func (p *Parser) parsePropertyDecl() *ast.PropertyDecl {
	startPos := p.curToken.Pos
	isWeak := false
	if p.curToken.Type == token.WEAK {
		isWeak = true
		if p.peekToken.Type != token.VAR && p.peekToken.Type != token.LET {
			p.addError(p.peekToken.Pos, "expected 'var' or 'let' after 'weak', got %q", p.peekToken.Literal)
			p.synchronize()
			return nil
		}
		p.nextToken()
	}
	isMutable := p.curToken.Type == token.VAR

	if p.peekToken.Type != token.IDENT {
		p.addError(p.peekToken.Pos, "expected property name, got %q", p.peekToken.Literal)
		p.synchronize()
		return nil
	}
	p.nextToken()
	name := p.curToken.Literal

	typeName := ""
	if p.peekToken.Type == token.COLON {
		p.nextToken() // ':'
		tn, ok := p.parseTypeName()
		if !ok {
			p.addError(p.peekToken.Pos, "expected type name for property '%s', got %q", name, p.peekToken.Literal)
			p.synchronize()
			return nil
		}
		typeName = tn
	}

	var defaultVal ast.Expression
	if p.peekToken.Type == token.ASSIGN {
		p.nextToken() // '='
		p.nextToken() // value expr
		defaultVal = p.parseExpression(LOWEST)
		if defaultVal == nil {
			p.synchronize()
			return nil
		}
	}

	return &ast.PropertyDecl{
		Position:     startPos,
		IsWeak:       isWeak,
		IsMutable:    isMutable,
		Name:         name,
		TypeName:     typeName,
		DefaultValue: defaultVal,
	}
}

func (p *Parser) parseBlockStatement() *ast.BlockStmt {
	block := &ast.BlockStmt{
		Position:   p.curToken.Pos,
		Statements: []ast.Statement{},
	}

	p.nextToken() // move past '{'
	p.skipSeparators()

	for p.curToken.Type != token.RBRACE && p.curToken.Type != token.EOF {
		stmt := p.parseStatement()
		if stmt != nil {
			block.Statements = append(block.Statements, stmt)
		}
		p.nextToken()
		p.skipSeparators()
	}

	if p.curToken.Type != token.RBRACE {
		p.addError(p.curToken.Pos, "expected '}' to close block")
	}

	return block
}

func (p *Parser) parseIfStatement() ast.Statement {
	startPos := p.curToken.Pos
	p.nextToken() // start of condition

	cond := p.parseExpression(LOWEST)
	if cond == nil {
		p.synchronize()
		return nil
	}

	if p.peekToken.Type != token.LBRACE {
		p.addError(p.peekToken.Pos, "expected '{' after if condition, got %q", p.peekToken.Literal)
		p.synchronize()
		return nil
	}
	p.nextToken() // '{'
	consequence := p.parseBlockStatement()

	var alternative ast.Statement
	if p.peekToken.Type == token.ELSE {
		p.nextToken() // 'else'
		if p.peekToken.Type == token.IF {
			p.nextToken() // 'if'
			alternative = p.parseIfStatement()
		} else if p.peekToken.Type == token.LBRACE {
			p.nextToken() // '{'
			alternative = p.parseBlockStatement()
		} else {
			p.addError(p.peekToken.Pos, "expected '{' or 'if' after 'else', got %q", p.peekToken.Literal)
			p.synchronize()
			return nil
		}
	}

	return &ast.IfStmt{
		Position:    startPos,
		Condition:   cond,
		Consequence: consequence,
		Alternative: alternative,
	}
}

func (p *Parser) parseForStatement() ast.Statement {
	startPos := p.curToken.Pos

	// Case 1: `for { ... }` (infinite loop)
	if p.peekToken.Type == token.LBRACE {
		p.nextToken() // '{'
		body := p.parseBlockStatement()
		return &ast.ForStmt{
			Position: startPos,
			Kind:     ast.ForInfinite,
			Body:     body,
		}
	}

	p.nextToken() // first token after 'for'

	// Case 2: `for item in collection { ... }` (Fast Enumeration)
	if p.curToken.Type == token.IDENT && p.peekToken.Type == token.IN {
		itemName := p.curToken.Literal
		p.nextToken() // 'in'
		p.nextToken() // start of collection expr
		coll := p.parseExpression(LOWEST)
		if coll == nil {
			p.synchronize()
			return nil
		}
		if p.peekToken.Type != token.LBRACE {
			p.addError(p.peekToken.Pos, "expected '{' after for-in collection, got %q", p.peekToken.Literal)
			p.synchronize()
			return nil
		}
		p.nextToken() // '{'
		body := p.parseBlockStatement()
		return &ast.ForStmt{
			Position:   startPos,
			Kind:       ast.ForIn,
			ItemName:   itemName,
			Collection: coll,
			Body:       body,
		}
	}

	// Case 3: `for cond { ... }` (while-style condition loop)
	cond := p.parseExpression(LOWEST)
	if cond == nil {
		p.synchronize()
		return nil
	}
	if p.peekToken.Type != token.LBRACE {
		p.addError(p.peekToken.Pos, "expected '{' after for condition, got %q", p.peekToken.Literal)
		p.synchronize()
		return nil
	}
	p.nextToken() // '{'
	body := p.parseBlockStatement()
	return &ast.ForStmt{
		Position:  startPos,
		Kind:      ast.ForCondition,
		Condition: cond,
		Body:      body,
	}
}

func (p *Parser) parseFuncDeclStatement() ast.Statement {
	startPos := p.curToken.Pos

	if p.peekToken.Type != token.IDENT {
		p.addError(p.peekToken.Pos, "expected function name after 'func', got %q", p.peekToken.Literal)
		p.synchronize()
		return nil
	}
	p.nextToken()
	name := p.curToken.Literal

	if p.peekToken.Type != token.LPAREN {
		p.addError(p.peekToken.Pos, "expected '(' after function name '%s', got %q", name, p.peekToken.Literal)
		p.synchronize()
		return nil
	}
	p.nextToken() // '('

	params := []ast.Param{}
	if p.peekToken.Type != token.RPAREN {
		for {
			if p.peekToken.Type != token.IDENT {
				p.addError(p.peekToken.Pos, "expected parameter name, got %q", p.peekToken.Literal)
				p.synchronize()
				return nil
			}
			p.nextToken()
			paramPos := p.curToken.Pos
			paramName := p.curToken.Literal

			if p.peekToken.Type != token.COLON {
				p.addError(p.peekToken.Pos, "expected ':' after parameter '%s', got %q", paramName, p.peekToken.Literal)
				p.synchronize()
				return nil
			}
			p.nextToken() // ':'

			paramType, ok := p.parseTypeName()
			if !ok {
				p.addError(p.peekToken.Pos, "expected type name for parameter '%s', got %q", paramName, p.peekToken.Literal)
				p.synchronize()
				return nil
			}

			params = append(params, ast.Param{
				Position: paramPos,
				Name:     paramName,
				TypeName: paramType,
			})

			if p.peekToken.Type == token.COMMA {
				p.nextToken() // ','
				continue
			}
			break
		}
	}

	if p.peekToken.Type != token.RPAREN {
		p.addError(p.peekToken.Pos, "expected ')' after parameters of '%s', got %q", name, p.peekToken.Literal)
		p.synchronize()
		return nil
	}
	p.nextToken() // ')'

	returnType := ""
	if p.peekToken.Type == token.ARROW {
		p.nextToken() // '->'
		rt, ok := p.parseTypeName()
		if !ok {
			p.addError(p.peekToken.Pos, "expected return type after '->', got %q", p.peekToken.Literal)
			p.synchronize()
			return nil
		}
		returnType = rt
	}

	if p.peekToken.Type != token.LBRACE {
		p.addError(p.peekToken.Pos, "expected '{' to start body of function '%s', got %q", name, p.peekToken.Literal)
		p.synchronize()
		return nil
	}
	p.nextToken() // '{'
	body := p.parseBlockStatement()

	return &ast.FuncDeclStmt{
		Position:   startPos,
		Name:       name,
		Params:     params,
		ReturnType: returnType,
		Body:       body,
	}
}

func (p *Parser) parseReturnStatement() ast.Statement {
	startPos := p.curToken.Pos
	if p.peekToken.Type == token.NEWLINE ||
		p.peekToken.Type == token.SEMICOLON ||
		p.peekToken.Type == token.RBRACE ||
		p.peekToken.Type == token.EOF {
		return &ast.ReturnStmt{
			Position: startPos,
			Value:    nil,
		}
	}
	p.nextToken()
	val := p.parseExpression(LOWEST)
	if val == nil {
		p.synchronize()
		return nil
	}
	return &ast.ReturnStmt{
		Position: startPos,
		Value:    val,
	}
}

func (p *Parser) parseVarDeclStatement() ast.Statement {
	startPos := p.curToken.Pos
	isMutable := p.curToken.Type == token.VAR

	if p.peekToken.Type != token.IDENT {
		p.addError(p.peekToken.Pos, "expected identifier after '%s', got %q", p.curToken.Literal, p.peekToken.Literal)
		p.synchronize()
		return nil
	}
	p.nextToken()
	name := p.curToken.Literal

	typeName := ""
	if p.peekToken.Type == token.COLON {
		p.nextToken() // ':'
		tn, ok := p.parseTypeName()
		if !ok {
			p.addError(p.peekToken.Pos, "expected type name after ':', got %q", p.peekToken.Literal)
			p.synchronize()
			return nil
		}
		typeName = tn
	}

	if p.peekToken.Type != token.ASSIGN {
		p.addError(p.peekToken.Pos, "expected '=' in variable declaration for '%s', got %q", name, p.peekToken.Literal)
		p.synchronize()
		return nil
	}
	p.nextToken() // '='
	p.nextToken() // start of value expression

	val := p.parseExpression(LOWEST)
	if val == nil {
		p.synchronize()
		return nil
	}

	return &ast.VarDeclStmt{
		Position:  startPos,
		IsMutable: isMutable,
		Name:      name,
		TypeName:  typeName,
		Value:     val,
	}
}

func (p *Parser) parseAssignStatement() ast.Statement {
	startPos := p.curToken.Pos
	name := p.curToken.Literal

	p.nextToken() // '='
	p.nextToken() // start of value expression

	val := p.parseExpression(LOWEST)
	if val == nil {
		p.synchronize()
		return nil
	}

	return &ast.AssignStmt{
		Position: startPos,
		Name:     name,
		Value:    val,
	}
}

func (p *Parser) parseExprStatement() ast.Statement {
	startPos := p.curToken.Pos
	expr := p.parseExpression(LOWEST)
	if expr == nil {
		p.synchronize()
		return nil
	}
	if p.peekToken.Type == token.ASSIGN {
		p.nextToken() // '='
		p.nextToken() // value expr
		val := p.parseExpression(LOWEST)
		if val == nil {
			p.synchronize()
			return nil
		}
		if mem, ok := expr.(*ast.MemberExpr); ok {
			return &ast.MemberAssignStmt{
				Position: startPos,
				Target:   mem,
				Value:    val,
			}
		}
		if ident, ok := expr.(*ast.IdentExpr); ok {
			return &ast.AssignStmt{
				Position: startPos,
				Name:     ident.Name,
				Value:    val,
			}
		}
		p.addError(startPos, "invalid assignment target")
		return nil
	}
	return &ast.ExprStmt{
		Position: startPos,
		Expr:     expr,
	}
}

func (p *Parser) parseExpression(precedence int) ast.Expression {
	prefix := p.prefixParseFns[p.curToken.Type]
	if prefix == nil {
		p.addError(p.curToken.Pos, "unexpected token %q (%s)", p.curToken.Literal, p.curToken.Type)
		return nil
	}

	leftExp := prefix()
	if leftExp == nil {
		return nil
	}

	for p.peekToken.Type != token.EOF &&
		p.peekToken.Type != token.NEWLINE &&
		p.peekToken.Type != token.SEMICOLON &&
		precedence < p.peekPrecedence() {
		infix := p.infixParseFns[p.peekToken.Type]
		if infix == nil {
			return leftExp
		}
		p.nextToken()
		leftExp = infix(leftExp)
		if leftExp == nil {
			return nil
		}
	}

	return leftExp
}

func (p *Parser) parseIdentifier() ast.Expression {
	return &ast.IdentExpr{
		Position: p.curToken.Pos,
		Name:     p.curToken.Literal,
	}
}

func (p *Parser) parseIntLiteral() ast.Expression {
	val, err := strconv.ParseInt(p.curToken.Literal, 10, 64)
	if err != nil {
		p.addError(p.curToken.Pos, "invalid integer literal %q: %v", p.curToken.Literal, err)
		return nil
	}
	return &ast.IntLiteral{
		Position: p.curToken.Pos,
		Value:    val,
		Raw:      p.curToken.Literal,
	}
}

func (p *Parser) parseFloatLiteral() ast.Expression {
	val, err := strconv.ParseFloat(p.curToken.Literal, 64)
	if err != nil {
		p.addError(p.curToken.Pos, "invalid float literal %q: %v", p.curToken.Literal, err)
		return nil
	}
	return &ast.FloatLiteral{
		Position: p.curToken.Pos,
		Value:    val,
		Raw:      p.curToken.Literal,
	}
}

func (p *Parser) parseBoolLiteral() ast.Expression {
	return &ast.BoolLiteral{
		Position: p.curToken.Pos,
		Value:    p.curToken.Type == token.TRUE,
	}
}

func (p *Parser) parseNilLiteral() ast.Expression {
	return &ast.NilLiteral{Position: p.curToken.Pos}
}

func (p *Parser) parseStringLiteral() ast.Expression {
	pos := p.curToken.Pos
	raw := p.curToken.Literal

	if !strings.Contains(raw, "${") {
		return &ast.StringLiteral{
			Position: pos,
			Value:    strings.Replace(raw, "\\$", "$", -1),
		}
	}

	parts := []ast.StringPart{}
	hasExpr := false
	i := 0
	litStart := 0

	for i < len(raw) {
		if raw[i] == '\\' && i+1 < len(raw) && raw[i+1] == '$' {
			i += 2
			continue
		}
		if raw[i] == '$' && i+1 < len(raw) && raw[i+1] == '{' {
			if i > litStart {
				text := strings.Replace(raw[litStart:i], "\\$", "$", -1)
				parts = append(parts, ast.StringPart{IsExpr: false, Text: text})
			}
			exprStart := i + 2
			depth := 1
			j := exprStart
			for j < len(raw) && depth > 0 {
				if raw[j] == '{' {
					depth++
				} else if raw[j] == '}' {
					depth--
				}
				if depth > 0 {
					j++
				}
			}
			if depth != 0 {
				p.addError(pos, "unterminated string interpolation '${...}'")
				return nil
			}
			exprSrc := strings.TrimSpace(raw[exprStart:j])
			subLexer := lexer.New(pos.File, exprSrc)
			subParser := New(subLexer)
			expr := subParser.parseExpression(LOWEST)
			if len(subParser.Errors()) > 0 || expr == nil {
				for _, subErr := range subParser.Errors() {
					p.addError(pos, "in string interpolation: %s", subErr.Message)
				}
				return nil
			}
			parts = append(parts, ast.StringPart{IsExpr: true, Expr: expr})
			hasExpr = true
			i = j + 1
			litStart = i
			continue
		}
		i++
	}

	if litStart < len(raw) {
		text := strings.Replace(raw[litStart:], "\\$", "$", -1)
		parts = append(parts, ast.StringPart{IsExpr: false, Text: text})
	}

	if !hasExpr {
		return &ast.StringLiteral{
			Position: pos,
			Value:    strings.Replace(raw, "\\$", "$", -1),
		}
	}

	return &ast.StringInterpExpr{
		Position: pos,
		Parts:    parts,
	}
}

func (p *Parser) parsePrefixExpression() ast.Expression {
	pos := p.curToken.Pos
	op := p.curToken.Literal
	p.nextToken()
	right := p.parseExpression(PREFIX)
	if right == nil {
		return nil
	}
	return &ast.PrefixExpr{
		Position: pos,
		Operator: op,
		Right:    right,
	}
}

func (p *Parser) parseGroupedExpression() ast.Expression {
	p.nextToken()
	expr := p.parseExpression(LOWEST)
	if expr == nil {
		return nil
	}
	if p.peekToken.Type != token.RPAREN {
		p.addError(p.peekToken.Pos, "expected ')' to close grouped expression, got %q", p.peekToken.Literal)
		return nil
	}
	p.nextToken()
	return expr
}

func (p *Parser) parseBinaryExpression(left ast.Expression) ast.Expression {
	pos := p.curToken.Pos
	op := p.curToken.Literal
	prec := p.curPrecedence()
	p.nextToken()
	right := p.parseExpression(prec)
	if right == nil {
		return nil
	}
	return &ast.BinaryExpr{
		Position: pos,
		Left:     left,
		Operator: op,
		Right:    right,
	}
}

func (p *Parser) parseCallArgument() (ast.CallArg, bool) {
	label := ""
	if p.curToken.Type == token.IDENT && p.peekToken.Type == token.COLON {
		label = p.curToken.Literal
		p.nextToken() // ':'
		p.nextToken() // value expression
	}
	val := p.parseExpression(LOWEST)
	if val == nil {
		return ast.CallArg{}, false
	}
	return ast.CallArg{Label: label, Value: val}, true
}

func (p *Parser) parseCallExpression(fn ast.Expression) ast.Expression {
	pos := p.curToken.Pos
	args := []ast.CallArg{}

	if p.peekToken.Type == token.RPAREN {
		p.nextToken()
		return &ast.CallExpr{
			Position: pos,
			Function: fn,
			Args:     args,
		}
	}

	p.nextToken()
	firstArg, ok := p.parseCallArgument()
	if !ok {
		return nil
	}
	args = append(args, firstArg)

	for p.peekToken.Type == token.COMMA {
		p.nextToken() // ','
		p.nextToken() // next arg
		arg, ok := p.parseCallArgument()
		if !ok {
			return nil
		}
		args = append(args, arg)
	}

	if p.peekToken.Type != token.RPAREN {
		p.addError(p.peekToken.Pos, "expected ')' after call arguments, got %q", p.peekToken.Literal)
		return nil
	}
	p.nextToken()

	return &ast.CallExpr{
		Position: pos,
		Function: fn,
		Args:     args,
	}
}

func (p *Parser) parseMemberExpression(obj ast.Expression) ast.Expression {
	pos := p.curToken.Pos
	if p.peekToken.Type != token.IDENT {
		p.addError(p.peekToken.Pos, "expected property or method name after '.', got %q", p.peekToken.Literal)
		return nil
	}
	p.nextToken()
	return &ast.MemberExpr{
		Position: pos,
		Object:   obj,
		Property: p.curToken.Literal,
		Optional: false,
	}
}

func (p *Parser) parseOptionalMemberExpression(obj ast.Expression) ast.Expression {
	pos := p.curToken.Pos
	if p.peekToken.Type != token.DOT {
		p.addError(p.peekToken.Pos, "expected '.' after '?' for optional chaining, got %q", p.peekToken.Literal)
		return nil
	}
	p.nextToken() // '.'
	if p.peekToken.Type != token.IDENT {
		p.addError(p.peekToken.Pos, "expected property or method name after '?.', got %q", p.peekToken.Literal)
		return nil
	}
	p.nextToken()
	return &ast.MemberExpr{
		Position: pos,
		Object:   obj,
		Property: p.curToken.Literal,
		Optional: true,
	}
}

func (p *Parser) parseObjCExpression() ast.Expression {
	return &ast.ObjCExpr{
		Position: p.curToken.Pos,
		Code:     p.curToken.Literal,
	}
}

func (p *Parser) parseImportStatement() ast.Statement {
	startPos := p.curToken.Pos
	if p.peekToken.Type == token.IDENT {
		p.nextToken()
		return &ast.ImportStmt{
			Position: startPos,
			Name:     p.curToken.Literal,
		}
	}
	if p.peekToken.Type == token.STRING {
		p.nextToken()
		name := p.curToken.Literal
		if strings.HasSuffix(name, ".h") {
			return &ast.ImportStmt{
				Position: startPos,
				Name:     name,
				IsHeader: true,
			}
		}
		return &ast.ImportStmt{
			Position: startPos,
			Name:     name,
			IsFile:   true,
		}
	}
	if p.peekToken.Type == token.LT {
		p.nextToken() // '<'
		var parts []string
		for p.peekToken.Type != token.GT &&
			p.peekToken.Type != token.NEWLINE &&
			p.peekToken.Type != token.EOF {
			p.nextToken()
			parts = append(parts, p.curToken.Literal)
		}
		if p.peekToken.Type != token.GT || len(parts) == 0 {
			p.addError(p.peekToken.Pos, "expected system header path terminated by '>' after 'import <'")
			p.synchronize()
			return nil
		}
		p.nextToken() // '>'
		return &ast.ImportStmt{
			Position:       startPos,
			Name:           strings.Join(parts, ""),
			IsSystemHeader: true,
		}
	}
	p.addError(p.peekToken.Pos, "expected framework identifier, <header.h>, or file string after 'import', got %q", p.peekToken.Literal)
	p.synchronize()
	return nil
}

func (p *Parser) parseEnumDeclStatement() ast.Statement {
	startPos := p.curToken.Pos
	if p.peekToken.Type != token.IDENT {
		p.addError(p.peekToken.Pos, "expected enum name after 'enum', got %q", p.peekToken.Literal)
		p.synchronize()
		return nil
	}
	p.nextToken()
	name := p.curToken.Literal

	if p.peekToken.Type != token.LBRACE {
		p.addError(p.peekToken.Pos, "expected '{' after enum '%s', got %q", name, p.peekToken.Literal)
		p.synchronize()
		return nil
	}
	p.nextToken() // '{'
	p.nextToken()
	p.skipSeparators()

	cases := []string{}
	for p.curToken.Type != token.RBRACE && p.curToken.Type != token.EOF {
		if p.curToken.Type != token.CASE {
			p.addError(p.curToken.Pos, "expected 'case' inside enum '%s', got %q", name, p.curToken.Literal)
			p.synchronize()
			p.nextToken()
			p.skipSeparators()
			continue
		}
		for {
			if p.peekToken.Type != token.IDENT {
				p.addError(p.peekToken.Pos, "expected case identifier in enum '%s', got %q", name, p.peekToken.Literal)
				p.synchronize()
				break
			}
			p.nextToken()
			cases = append(cases, p.curToken.Literal)
			if p.peekToken.Type == token.COMMA {
				p.nextToken()
				continue
			}
			break
		}
		p.nextToken()
		p.skipSeparators()
	}

	if p.curToken.Type != token.RBRACE {
		p.addError(p.curToken.Pos, "expected '}' to close enum '%s'", name)
	}

	return &ast.EnumDeclStmt{
		Position: startPos,
		Name:     name,
		Cases:    cases,
	}
}

func (p *Parser) parseArrayLiteral() ast.Expression {
	pos := p.curToken.Pos
	elems := []ast.Expression{}

	if p.peekToken.Type == token.RBRACKET {
		p.nextToken()
		return &ast.ArrayLiteral{Position: pos, Elements: elems}
	}

	p.nextToken()
	first := p.parseExpression(LOWEST)
	if first == nil {
		return nil
	}
	elems = append(elems, first)

	for p.peekToken.Type == token.COMMA {
		p.nextToken() // ','
		p.nextToken() // next elem
		el := p.parseExpression(LOWEST)
		if el == nil {
			return nil
		}
		elems = append(elems, el)
	}

	if p.peekToken.Type != token.RBRACKET {
		p.addError(p.peekToken.Pos, "expected ']' to close array literal, got %q", p.peekToken.Literal)
		return nil
	}
	p.nextToken()

	return &ast.ArrayLiteral{Position: pos, Elements: elems}
}

func (p *Parser) parseIndexExpression(left ast.Expression) ast.Expression {
	pos := p.curToken.Pos
	p.nextToken()
	idx := p.parseExpression(LOWEST)
	if idx == nil {
		return nil
	}
	if p.peekToken.Type != token.RBRACKET {
		p.addError(p.peekToken.Pos, "expected ']' after index expression, got %q", p.peekToken.Literal)
		return nil
	}
	p.nextToken()
	return &ast.IndexExpr{
		Position: pos,
		Left:     left,
		Index:    idx,
	}
}
