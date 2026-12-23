package lsp

import (
	"bytes"
	"testing"
)

func TestDocumentSymbolAndSignatureHelp(t *testing.T) {
	src := `flags Perm* : usize {
    case read = 1;
    case write = 2;
}

class Counter* : NSObject {
    var count*: i64;
    fn inc*(step: i64, clampMax: i64) -> i64 {
        return self.count + step;
    }
}

fn add*(a: i64, b: i64) -> i64 {
    return a + b;
}

fn main() -> void {
    let x = add(10, 20);
}
`
	uri := "file:///tmp/lsp_extra_test.ow"
	srv := NewServer(nil, &bytes.Buffer{}, nil)
	srv.docs[uri] = src
	srv.analyzeAndPublish(uri)

	syms := srv.handleDocumentSymbol(DocumentSymbolParams{TextDocument: TextDocumentIdentifier{URI: uri}})
	if len(syms) < 4 {
		t.Fatalf("expected >= 4 top-level symbols, got %d: %+v", len(syms), syms)
	}
	if syms[0].Name != "Perm" || syms[0].Detail != "flags" || len(syms[0].Children) != 2 {
		t.Fatalf("unexpected flags symbol: %+v", syms[0])
	}
	if syms[1].Name != "Counter" || len(syms[1].Children) != 2 {
		t.Fatalf("unexpected class symbol: %+v", syms[1])
	}

	// Cursor right after `add(10, ` on line 18 (0-indexed: line 17)
	sh := srv.handleSignatureHelp(TextDocumentPositionParams{
		TextDocument: TextDocumentIdentifier{URI: uri},
		Position:     Position{Line: 17, Character: 20},
	})
	if sh == nil || len(sh.Signatures) == 0 {
		t.Fatalf("expected signature help for add(, got nil")
	}
	if sh.ActiveParameter != 1 {
		t.Fatalf("expected activeParameter=1, got %d (label=%s)", sh.ActiveParameter, sh.Signatures[0].Label)
	}
	if sh.Signatures[0].Label != "fn add(a: i64, b: i64) -> i64" {
		t.Fatalf("unexpected signature label: %q", sh.Signatures[0].Label)
	}
}
