package diagnostic

import (
	"errors"
	"strings"
	"testing"

	"owift/internal/token"
)

func TestBagSortDedupAndCaretRender(t *testing.T) {
	bag := NewBag()
	// Add out of order + duplicate
	bag.ErrorWithHint(
		token.Pos{File: "main.ow", Line: 2, Col: 13, Length: 4},
		"invalid suffix '*' in expression",
		"export '*' is only allowed on declarations",
	)
	bag.Errorf(token.Pos{File: "main.ow", Line: 1, Col: 5, Length: 3}, "duplicate symbol 'add'")
	bag.Errorf(token.Pos{File: "main.ow", Line: 1, Col: 5, Length: 3}, "duplicate symbol 'add'") // duplicate

	diags := bag.Diagnostics()
	if len(diags) != 2 {
		t.Fatalf("len(diags) = %d, want 2", len(diags))
	}
	if diags[0].Pos.Line != 1 || diags[1].Pos.Line != 2 {
		t.Fatalf("diagnostics not sorted by line: got %d, %d", diags[0].Pos.Line, diags[1].Pos.Line)
	}

	err := bag.Err()
	if err == nil {
		t.Fatalf("Err() = nil, want joined error")
	}
	if !errors.Is(err, diags[0]) || !errors.Is(err, diags[1]) {
		t.Fatalf("joined error does not wrap both diagnostics")
	}

	src := "let add = 1;\nlet x = foo*;\n"
	rendered := bag.Render(map[string]string{"main.ow": src})
	if !strings.Contains(rendered, "^~~~") {
		t.Fatalf("rendered output missing caret underline:\n%s", rendered)
	}
	if !strings.Contains(rendered, "hint: export '*' is only allowed on declarations") {
		t.Fatalf("rendered output missing hint:\n%s", rendered)
	}
}

func TestSourceMapLookup(t *testing.T) {
	sm := NewSourceMap()
	sm.Add(SourceMapping{
		GenFile: "build/main.m", GenLine: 25, GenCol: 1,
		SrcFile: "src/main.ow", SrcLine: 10, SrcCol: 5, SrcLen: 6,
		Origin: OriginObjCRaw,
	})
	sm.Add(SourceMapping{
		GenFile: "build/main.m", GenLine: 10, GenCol: 1,
		SrcFile: "src/main.ow", SrcLine: 3, SrcCol: 1, SrcLen: 4,
		Origin: OriginInternalBug,
	})
	sm.Add(SourceMapping{
		GenFile: "build/main.m", GenLine: 10, GenCol: 15,
		SrcFile: "src/main.ow", SrcLine: 3, SrcCol: 12, SrcLen: 3,
		Origin: OriginInternalBug,
	})

	// Exact match
	m, ok := sm.Lookup("build/main.m", 10, 15)
	if !ok || m.SrcLine != 3 || m.SrcCol != 12 {
		t.Fatalf("Lookup(10,15) = (%+v, %v), want SrcLine=3 SrcCol=12", m, ok)
	}

	// Between line 10 and line 25 -> maps to line 10 col 15 entry
	m, ok = sm.Lookup("build/main.m", 18, 4)
	if !ok || m.SrcLine != 3 || m.SrcCol != 12 {
		t.Fatalf("Lookup(18,4) = (%+v, %v), want SrcLine=3 SrcCol=12", m, ok)
	}

	// Inside raw objc block at line 27
	m, ok = sm.Lookup("build/main.m", 27, 8)
	if !ok || m.SrcLine != 10 || m.Origin != OriginObjCRaw {
		t.Fatalf("Lookup(27,8) = (%+v, %v), want SrcLine=10 OriginObjCRaw", m, ok)
	}

	// Before first mapping
	if _, ok := sm.Lookup("build/main.m", 1, 1); ok {
		t.Fatalf("Lookup(1,1) should return false")
	}
}
