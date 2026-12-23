package lsp

import (
	"bufio"
	"encoding/json"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"owift/internal/analyzer"
	"owift/internal/ast"
	"owift/internal/bridge"
	"owift/internal/config"
	"owift/internal/diagnostic"
	"owift/internal/owiftfmt"
	"owift/internal/parser"
)

// DepResolver resolves a package dependency root (same signature as cmd/owift's resolveDependencyRoot).
type DepResolver func(projectRoot, depName, depRel string) string

type docSnapshot struct {
	uri          string
	diskPath     string
	logicalPath  string
	modName      string
	projectRoot  string
	analysis     *analyzer.Result
	reg          *bridge.Registry
	diagnostics  []*diagnostic.Diagnostic
	logicalToAbs map[string]string // logical file path -> absolute disk path
}

// Server implements the Owift Language Server Protocol (LSP 3.17) over stdio.
type Server struct {
	in          *bufio.Reader
	out         io.Writer
	writeMu     sync.Mutex
	rootPath    string
	resolveDep  DepResolver
	docs        map[string]string       // uri -> latest buffer text
	snapshots   map[string]*docSnapshot // uri -> last analyzed snapshot
	shutdownReq bool
}

// NewServer creates a new Owift LSP server reading from in and writing to out.
func NewServer(in io.Reader, out io.Writer, resolveDep DepResolver) *Server {
	if resolveDep == nil {
		resolveDep = defaultDepResolver
	}
	return &Server{
		in:         bufio.NewReader(in),
		out:        out,
		resolveDep: resolveDep,
		docs:       make(map[string]string),
		snapshots:  make(map[string]*docSnapshot),
	}
}

// Serve runs the JSON-RPC message loop until EOF or exit notification.
func (s *Server) Serve() error {
	for {
		raw, err := readMessage(s.in)
		if err != nil {
			if err == io.EOF {
				return nil
			}
			return err
		}
		var msg Message
		if err := json.Unmarshal(raw, &msg); err != nil {
			continue
		}
		if stop := s.handleMessage(&msg); stop {
			return nil
		}
	}
}

func (s *Server) sendResponse(id json.RawMessage, result any, respErr *ResponseError) {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	_ = writeMessage(s.out, Message{
		JSONRPC: "2.0",
		ID:      id,
		Result:  result,
		Error:   respErr,
	})
}

func (s *Server) sendNotification(method string, params any) {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	raw, err := json.Marshal(params)
	if err != nil {
		return
	}
	_ = writeMessage(s.out, Message{
		JSONRPC: "2.0",
		Method:  method,
		Params:  raw,
	})
}

func (s *Server) handleMessage(msg *Message) bool {
	switch msg.Method {
	case "initialize":
		var params InitializeParams
		_ = json.Unmarshal(msg.Params, &params)
		if params.RootURI != "" {
			s.rootPath = uriToPath(params.RootURI)
		} else if params.RootPath != "" {
			s.rootPath = params.RootPath
		}
		s.sendResponse(msg.ID, InitializeResult{
			Capabilities: ServerCapabilities{
				TextDocumentSync:           1, // Full sync
				HoverProvider:              true,
				DefinitionProvider:         true,
				CodeActionProvider:         true,
				DocumentFormattingProvider: true,
				DocumentSymbolProvider:     true,
				SignatureHelpProvider: &SignatureHelpOptions{
					TriggerCharacters: []string{"(", ","},
				},
				CompletionProvider: &CompletionOptions{
					TriggerCharacters: []string{".", "<"},
				},
			},
			ServerInfo: &ServerInfo{
				Name:    "owift-lsp",
				Version: "0.3.0",
			},
		}, nil)

	case "initialized":
		// no-op

	case "shutdown":
		s.shutdownReq = true
		s.sendResponse(msg.ID, nil, nil)

	case "exit":
		return true

	case "textDocument/didOpen":
		var params DidOpenTextDocumentParams
		if json.Unmarshal(msg.Params, &params) == nil {
			s.docs[params.TextDocument.URI] = params.TextDocument.Text
			s.analyzeAndPublish(params.TextDocument.URI)
		}

	case "textDocument/didChange":
		var params DidChangeTextDocumentParams
		if json.Unmarshal(msg.Params, &params) == nil && len(params.ContentChanges) > 0 {
			s.docs[params.TextDocument.URI] = params.ContentChanges[len(params.ContentChanges)-1].Text
			s.analyzeAndPublish(params.TextDocument.URI)
		}

	case "textDocument/didSave":
		var params DidSaveTextDocumentParams
		if json.Unmarshal(msg.Params, &params) == nil {
			if params.Text != nil {
				s.docs[params.TextDocument.URI] = *params.Text
			}
			s.analyzeAndPublish(params.TextDocument.URI)
		}

	case "textDocument/didClose":
		var params DidCloseTextDocumentParams
		if json.Unmarshal(msg.Params, &params) == nil {
			delete(s.docs, params.TextDocument.URI)
			delete(s.snapshots, params.TextDocument.URI)
			s.sendNotification("textDocument/publishDiagnostics", PublishDiagnosticsParams{
				URI:         params.TextDocument.URI,
				Diagnostics: []LSPDiagnostic{},
			})
		}

	case "textDocument/hover":
		var params TextDocumentPositionParams
		if json.Unmarshal(msg.Params, &params) == nil {
			s.sendResponse(msg.ID, s.handleHover(params), nil)
		} else {
			s.sendResponse(msg.ID, nil, nil)
		}

	case "textDocument/definition":
		var params TextDocumentPositionParams
		if json.Unmarshal(msg.Params, &params) == nil {
			s.sendResponse(msg.ID, s.handleDefinition(params), nil)
		} else {
			s.sendResponse(msg.ID, nil, nil)
		}

	case "textDocument/completion":
		var params TextDocumentPositionParams
		if json.Unmarshal(msg.Params, &params) == nil {
			s.sendResponse(msg.ID, s.handleCompletion(params), nil)
		} else {
			s.sendResponse(msg.ID, CompletionList{Items: []CompletionItem{}}, nil)
		}

	case "textDocument/codeAction":
		var params CodeActionParams
		if json.Unmarshal(msg.Params, &params) == nil {
			s.sendResponse(msg.ID, s.handleCodeAction(params), nil)
		} else {
			s.sendResponse(msg.ID, []CodeAction{}, nil)
		}

	case "textDocument/formatting":
		var params DocumentFormattingParams
		if json.Unmarshal(msg.Params, &params) == nil {
			text := s.docs[params.TextDocument.URI]
			formatted := owiftfmt.Format(text)
			if formatted == text {
				s.sendResponse(msg.ID, []TextEdit{}, nil)
			} else {
				lines := strings.Split(text, "\n")
				endLine := len(lines) - 1
				endChar := len(lines[endLine])
				s.sendResponse(msg.ID, []TextEdit{{
					Range: Range{
						Start: Position{Line: 0, Character: 0},
						End:   Position{Line: endLine, Character: endChar},
					},
					NewText: formatted,
				}}, nil)
			}
		} else {
			s.sendResponse(msg.ID, []TextEdit{}, nil)
		}

	case "textDocument/documentSymbol":
		var params DocumentSymbolParams
		if json.Unmarshal(msg.Params, &params) == nil {
			s.sendResponse(msg.ID, s.handleDocumentSymbol(params), nil)
		} else {
			s.sendResponse(msg.ID, []DocumentSymbol{}, nil)
		}

	case "textDocument/signatureHelp":
		var params TextDocumentPositionParams
		if json.Unmarshal(msg.Params, &params) == nil {
			s.sendResponse(msg.ID, s.handleSignatureHelp(params), nil)
		} else {
			s.sendResponse(msg.ID, nil, nil)
		}

	default:
		if len(msg.ID) > 0 {
			s.sendResponse(msg.ID, nil, &ResponseError{
				Code:    -32601,
				Message: "method not found: " + msg.Method,
			})
		}
	}
	return false
}

func (s *Server) analyzeAndPublish(uri string) {
	snap := s.analyzeDocument(uri)
	if snap == nil {
		return
	}
	s.snapshots[uri] = snap

	lspDiags := make([]LSPDiagnostic, 0)
	for _, d := range snap.diagnostics {
		// Filter diagnostics belonging to the edited file
		if d.Pos.File != "" && d.Pos.File != snap.logicalPath && d.Pos.File != snap.diskPath {
			continue
		}
		line := d.Pos.Line - 1
		if line < 0 {
			line = 0
		}
		col := d.Pos.Col - 1
		if col < 0 {
			col = 0
		}
		length := d.Pos.Length
		if length <= 0 {
			length = 1
		}
		sev := 1 // Error
		if d.Severity == diagnostic.SeverityWarning {
			sev = 2 // Warning
		}
		msg := d.Message
		if d.Hint != "" {
			msg += "\nhint: " + d.Hint
		}
		lspDiags = append(lspDiags, LSPDiagnostic{
			Range: Range{
				Start: Position{Line: line, Character: col},
				End:   Position{Line: line, Character: col + length},
			},
			Severity: sev,
			Source:   "owift",
			Message:  msg,
		})
	}

	s.sendNotification("textDocument/publishDiagnostics", PublishDiagnosticsParams{
		URI:         uri,
		Diagnostics: lspDiags,
	})
}

func (s *Server) analyzeDocument(uri string) *docSnapshot {
	diskPath := uriToPath(uri)
	if diskPath == "" {
		return nil
	}
	absDisk, err := filepath.Abs(diskPath)
	if err == nil {
		diskPath = absDisk
	}

	projectRoot := findOwiftProjectRoot(filepath.Dir(diskPath))
	cfg := config.Default()

	type srcEntry struct {
		logical string
		disk    string
	}
	var entries []srcEntry
	seenDisk := make(map[string]bool)
	logicalToAbs := make(map[string]string)

	addEntry := func(logical, disk string) {
		abs, err := filepath.Abs(disk)
		if err != nil {
			abs = disk
		}
		if seenDisk[abs] {
			return
		}
		seenDisk[abs] = true
		logical = filepath.ToSlash(logical)
		logicalToAbs[logical] = abs
		entries = append(entries, srcEntry{logical: logical, disk: abs})
	}

	activeLogical := diskPath
	if projectRoot != "" {
		if raw, err := os.ReadFile(filepath.Join(projectRoot, "owift.toml")); err == nil {
			if parsed, pErr := config.Parse(string(raw)); pErr == nil {
				cfg = parsed
			}
		}
		// Load dependencies
		for depName, depRel := range cfg.Dependencies {
			depRoot := s.resolveDep(projectRoot, depName, depRel)
			depSrc := filepath.Join(depRoot, "src")
			_ = filepath.WalkDir(depSrc, func(p string, d fs.DirEntry, walkErr error) error {
				if walkErr != nil || d.IsDir() || !strings.HasSuffix(p, ".ow") || strings.HasSuffix(p, "_test.ow") {
					return nil
				}
				relInside, _ := filepath.Rel(depSrc, p)
				addEntry(filepath.Join(depName, relInside), p)
				return nil
			})
		}
		// Load project src/
		srcRoot := filepath.Join(projectRoot, "src")
		_ = filepath.WalkDir(srcRoot, func(p string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil || d.IsDir() || !strings.HasSuffix(p, ".ow") {
				return nil
			}
			// Include *_test.ow only if it's the active document
			if strings.HasSuffix(p, "_test.ow") && p != diskPath {
				return nil
			}
			rel, rErr := filepath.Rel(projectRoot, p)
			if rErr != nil {
				rel = p
			}
			addEntry(rel, p)
			return nil
		})
		if rel, rErr := filepath.Rel(projectRoot, diskPath); rErr == nil && !strings.HasPrefix(rel, "..") {
			activeLogical = filepath.ToSlash(rel)
		}
		addEntry(activeLogical, diskPath)
	} else {
		projectRoot = filepath.Dir(diskPath)
		activeLogical = filepath.Base(diskPath)
		addEntry(activeLogical, diskPath)
	}

	bag := diagnostic.NewBag()
	parsedFiles := make([]*ast.File, 0, len(entries))
	loadedMods := make(map[string]bool)

	readContent := func(disk string) (string, error) {
		u := pathToURI(disk)
		if text, ok := s.docs[u]; ok {
			return text, nil
		}
		if disk == diskPath {
			if text, ok := s.docs[uri]; ok {
				return text, nil
			}
		}
		b, err := os.ReadFile(disk)
		if err != nil {
			return "", err
		}
		return string(b), nil
	}

	for _, ent := range entries {
		content, rErr := readContent(ent.disk)
		if rErr != nil {
			continue
		}
		f := parser.Parse(ent.logical, content, bag)
		parsedFiles = append(parsedFiles, f)
		loadedMods[analyzer.DeriveModuleName(ent.logical)] = true
	}

	// Auto-load imported `std.*` modules
	var stdSrcDir string
	stdChecked := false
	queue := append([]*ast.File(nil), parsedFiles...)
	for len(queue) > 0 {
		f := queue[0]
		queue = queue[1:]
		for _, d := range f.Decls {
			imp, ok := d.(*ast.ImportDecl)
			if !ok || len(imp.Path) < 2 || imp.Path[0] != "std" {
				continue
			}
			modName := analyzer.ImportPathToModule(imp.Path)
			if loadedMods[modName] {
				continue
			}
			if !stdChecked {
				stdRoot := s.resolveDep(projectRoot, "std", "@std")
				cand := filepath.Join(stdRoot, "src")
				if st, err := os.Stat(cand); err == nil && st.IsDir() {
					stdSrcDir = cand
				}
				stdChecked = true
			}
			if stdSrcDir == "" {
				continue
			}
			relPath := filepath.Join(imp.Path[1:]...) + ".ow"
			stdDisk := filepath.Join(stdSrcDir, relPath)
			content, rErr := readContent(stdDisk)
			if rErr != nil {
				continue
			}
			logical := filepath.ToSlash(filepath.Join("std", relPath))
			logicalToAbs[logical] = stdDisk
			sf := parser.Parse(logical, content, bag)
			loadedMods[modName] = true
			parsedFiles = append(parsedFiles, sf)
			queue = append(queue, sf)
		}
	}

	reg := bridge.NewRegistry("12.0", cfg.Build.MacOSMin)
	bridge.ApplyBuiltins(reg)
	analysis := analyzer.NewChecker(bag, reg).CheckFiles(parsedFiles)

	return &docSnapshot{
		uri:          uri,
		diskPath:     diskPath,
		logicalPath:  activeLogical,
		modName:      analyzer.DeriveModuleName(activeLogical),
		projectRoot:  projectRoot,
		analysis:     analysis,
		reg:          reg,
		diagnostics:  bag.Diagnostics(),
		logicalToAbs: logicalToAbs,
	}
}

func findOwiftProjectRoot(startDir string) string {
	cur := startDir
	for cur != "" {
		if st, err := os.Stat(filepath.Join(cur, "owift.toml")); err == nil && !st.IsDir() {
			return cur
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			break
		}
		cur = parent
	}
	return ""
}

func defaultDepResolver(projectRoot, depName, depRel string) string {
	depRoot := depRel
	if !filepath.IsAbs(depRoot) {
		depRoot = filepath.Join(projectRoot, depRel)
	}
	if st, err := os.Stat(filepath.Join(depRoot, "src")); err == nil && st.IsDir() {
		return depRoot
	}
	lookupName := strings.TrimPrefix(depRel, "@std/")
	if depRel == "@std" {
		lookupName = depName
	}
	var libDirs []string
	if env := strings.TrimSpace(os.Getenv("OWIFT_HOME")); env != "" {
		libDirs = append(libDirs, filepath.Join(env, "libs"))
	}
	if exe, err := os.Executable(); err == nil {
		if resolved, rErr := filepath.EvalSymlinks(exe); rErr == nil {
			exe = resolved
		}
		libDirs = append(libDirs, filepath.Join(filepath.Dir(exe), "..", "libs"))
	}
	libDirs = append(libDirs, "/usr/local/owift/libs")
	if home, err := os.UserHomeDir(); err == nil {
		libDirs = append(libDirs, filepath.Join(home, ".owift", "libs"))
	}
	if cwd, err := os.Getwd(); err == nil {
		libDirs = append(libDirs, filepath.Join(cwd, "libs"))
	}
	for _, ld := range libDirs {
		direct := filepath.Join(ld, lookupName)
		if st, err := os.Stat(filepath.Join(direct, "src")); err == nil && st.IsDir() {
			return direct
		}
		for _, tier := range []string{"user", "vendor", "core"} {
			cand := filepath.Join(ld, tier, lookupName)
			if st, err := os.Stat(filepath.Join(cand, "src")); err == nil && st.IsDir() {
				return cand
			}
		}
	}
	return depRoot
}

func uriToPath(rawURI string) string {
	if !strings.HasPrefix(rawURI, "file://") {
		return rawURI
	}
	u, err := url.Parse(rawURI)
	if err != nil {
		return strings.TrimPrefix(rawURI, "file://")
	}
	return u.Path
}

func pathToURI(p string) string {
	abs, err := filepath.Abs(p)
	if err == nil {
		p = abs
	}
	u := &url.URL{Scheme: "file", Path: filepath.ToSlash(p)}
	return u.String()
}
