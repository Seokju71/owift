package lsp

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func sendLSP(t *testing.T, w io.Writer, msg any) {
	t.Helper()
	if err := writeMessage(w, msg); err != nil {
		t.Fatalf("writeMessage failed: %v", err)
	}
}

func recvLSP(t *testing.T, r *bufio.Reader) Message {
	t.Helper()
	raw, err := readMessage(r)
	if err != nil {
		t.Fatalf("readMessage failed: %v", err)
	}
	var m Message
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatalf("unmarshal response failed: %v\nraw=%s", err, string(raw))
	}
	return m
}

func TestLSPDiagnosticsQuickFixHoverDefinitionCompletion(t *testing.T) {
	// Set up a temporary Owift project with owift.toml + src/helper.ow + src/main.ow
	projDir := t.TempDir()
	srcDir := filepath.Join(projDir, "src")
	if err := os.MkdirAll(srcDir, 0o755); err != nil {
		t.Fatal(err)
	}
	toml := `[package]
name = "lsp_demo"
entry = "src/main.ow"

[build]
macos_min = "11.0"
`
	helperSrc := `object Box*<T> {
    var value*: T;

    func get*() -> T {
        return self.value;
    }
}

func add*(a: i64, b: i64) -> i64 {
    return a + b;
}

func secret() -> i64 {
    return 0;
}
`
	mainPath := filepath.Join(srcDir, "main.ow")
	helperPath := filepath.Join(srcDir, "helper.ow")
	if err := os.WriteFile(filepath.Join(projDir, "owift.toml"), []byte(toml), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(helperPath, []byte(helperSrc), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(mainPath, []byte(""), 0o644); err != nil {
		t.Fatal(err)
	}

	c2sR, c2sW := io.Pipe()
	s2cR, s2cW := io.Pipe()

	srv := NewServer(c2sR, s2cW, nil)
	done := make(chan error, 1)
	go func() {
		done <- srv.Serve()
		_ = s2cW.Close()
	}()

	reader := bufio.NewReader(s2cR)
	mainURI := pathToURI(mainPath)

	// 1. Initialize
	sendLSP(t, c2sW, map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "initialize",
		"params": map[string]any{
			"rootUri": pathToURI(projDir),
		},
	})
	initResp := recvLSP(t, reader)
	if initResp.Error != nil {
		t.Fatalf("initialize error: %+v", initResp.Error)
	}
	sendLSP(t, c2sW, map[string]any{
		"jsonrpc": "2.0",
		"method":  "initialized",
		"params":  map[string]any{},
	})

	// 2. didOpen with trailing semicolon after `if` and C bitwise `&`
	badCode := `func main() -> void {
    if true {
        print("hi");
    };
    let x: i64 = 1 & 2;
    let _ = x;
}
`
	sendLSP(t, c2sW, map[string]any{
		"jsonrpc": "2.0",
		"method":  "textDocument/didOpen",
		"params": map[string]any{
			"textDocument": map[string]any{
				"uri":        mainURI,
				"languageId": "owift",
				"version":    1,
				"text":       badCode,
			},
		},
	})
	diagMsg := recvLSP(t, reader)
	if diagMsg.Method != "textDocument/publishDiagnostics" {
		t.Fatalf("expected publishDiagnostics, got %q", diagMsg.Method)
	}
	var pub PublishDiagnosticsParams
	if err := json.Unmarshal(diagMsg.Params, &pub); err != nil {
		t.Fatal(err)
	}
	if len(pub.Diagnostics) < 2 {
		t.Fatalf("expected at least 2 diagnostics, got %+v", pub.Diagnostics)
	}

	// 3. Quick Fix (codeAction) for those diagnostics
	sendLSP(t, c2sW, map[string]any{
		"jsonrpc": "2.0",
		"id":      2,
		"method":  "textDocument/codeAction",
		"params": map[string]any{
			"textDocument": map[string]any{"uri": mainURI},
			"range":        pub.Diagnostics[0].Range,
			"context":      map[string]any{"diagnostics": pub.Diagnostics},
		},
	})
	caResp := recvLSP(t, reader)
	caBytes, _ := json.Marshal(caResp.Result)
	caStr := string(caBytes)
	if !strings.Contains(caStr, "Remove unnecessary ';'") {
		t.Errorf("expected semicolon quickfix in %s", caStr)
	}
	if !strings.Contains(caStr, "Replace with 'bitand'") {
		t.Errorf("expected bitwise quickfix in %s", caStr)
	}

	// 4. didChange with valid multi-module code (unsaved buffer!)
	goodCode := `import helper

func main() -> void {
    let bx: helper.Box<i64> = helper.Box<i64>(value: 42);
    let sum: i64 = helper.add(bx.get(), 1);
    print("${sum}");
}
`
	sendLSP(t, c2sW, map[string]any{
		"jsonrpc": "2.0",
		"method":  "textDocument/didChange",
		"params": map[string]any{
			"textDocument":   map[string]any{"uri": mainURI, "version": 2},
			"contentChanges": []map[string]any{{"text": goodCode}},
		},
	})
	clearMsg := recvLSP(t, reader)
	var clearPub PublishDiagnosticsParams
	_ = json.Unmarshal(clearMsg.Params, &clearPub)
	if len(clearPub.Diagnostics) != 0 {
		t.Fatalf("expected 0 diagnostics for valid code, got %+v", clearPub.Diagnostics)
	}

	// 5. Hover on `helper.add` (line 4, character 27 -> "add")
	sendLSP(t, c2sW, map[string]any{
		"jsonrpc": "2.0",
		"id":      3,
		"method":  "textDocument/hover",
		"params": map[string]any{
			"textDocument": map[string]any{"uri": mainURI},
			"position":     map[string]any{"line": 4, "character": 27},
		},
	})
	hoverResp := recvLSP(t, reader)
	var hover Hover
	_ = json.Unmarshal(mustJSON(hoverResp.Result), &hover)
	if !strings.Contains(hover.Contents.Value, "func add(a: i64, b: i64) -> i64") {
		t.Errorf("unexpected hover result for helper.add: %q", hover.Contents.Value)
	}

	// 6. Go to Definition on `helper.add`
	sendLSP(t, c2sW, map[string]any{
		"jsonrpc": "2.0",
		"id":      4,
		"method":  "textDocument/definition",
		"params": map[string]any{
			"textDocument": map[string]any{"uri": mainURI},
			"position":     map[string]any{"line": 4, "character": 27},
		},
	})
	defResp := recvLSP(t, reader)
	defBytes, _ := json.Marshal(defResp.Result)
	if !strings.Contains(string(defBytes), "helper.ow") {
		t.Errorf("expected definition in helper.ow, got: %s", string(defBytes))
	}

	// 7. Completion after `helper.` and `bx.`
	compCode := `import helper

func main() -> void {
    let bx: helper.Box<i64> = helper.Box<i64>(value: 42);
    helper.
    bx.
}
`
	sendLSP(t, c2sW, map[string]any{
		"jsonrpc": "2.0",
		"method":  "textDocument/didChange",
		"params": map[string]any{
			"textDocument":   map[string]any{"uri": mainURI, "version": 3},
			"contentChanges": []map[string]any{{"text": compCode}},
		},
	})
	_ = recvLSP(t, reader) // publishDiagnostics

	sendLSP(t, c2sW, map[string]any{
		"jsonrpc": "2.0",
		"id":      5,
		"method":  "textDocument/completion",
		"params": map[string]any{
			"textDocument": map[string]any{"uri": mainURI},
			"position":     map[string]any{"line": 4, "character": 11}, // after `helper.`
		},
	})
	compModResp := recvLSP(t, reader)
	compModStr := string(mustJSON(compModResp.Result))
	if !strings.Contains(compModStr, `"label":"add"`) || !strings.Contains(compModStr, `"label":"Box"`) {
		t.Errorf("expected exported helper symbols in completion: %s", compModStr)
	}
	if strings.Contains(compModStr, `"label":"secret"`) {
		t.Errorf("did not expect private symbol 'secret' in module completion: %s", compModStr)
	}

	sendLSP(t, c2sW, map[string]any{
		"jsonrpc": "2.0",
		"id":      6,
		"method":  "textDocument/completion",
		"params": map[string]any{
			"textDocument": map[string]any{"uri": mainURI},
			"position":     map[string]any{"line": 5, "character": 7}, // after `bx.`
		},
	})
	compObjResp := recvLSP(t, reader)
	var compList CompletionList
	_ = json.Unmarshal(mustJSON(compObjResp.Result), &compList)
	foundGet := false
	for _, it := range compList.Items {
		if it.Label == "get" && strings.Contains(it.Detail, "-> i64") {
			foundGet = true
		}
	}
	if !foundGet {
		t.Errorf("expected substituted generic method 'get() -> i64' in completion: %+v", compList.Items)
	}

	// 8. Shutdown & Exit
	sendLSP(t, c2sW, map[string]any{"jsonrpc": "2.0", "id": 7, "method": "shutdown"})
	_ = recvLSP(t, reader)
	sendLSP(t, c2sW, map[string]any{"jsonrpc": "2.0", "method": "exit"})
	_ = c2sW.Close()

	if err := <-done; err != nil {
		t.Fatalf("server exited with error: %v", err)
	}
}

func mustJSON(v any) []byte {
	var buf bytes.Buffer
	_ = json.NewEncoder(&buf).Encode(v)
	return buf.Bytes()
}
