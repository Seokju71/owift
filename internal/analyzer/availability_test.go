package analyzer

import (
	"strings"
	"testing"

	"owift/internal/ast"
	"owift/internal/bridge"
	"owift/internal/diagnostic"
	"owift/internal/parser"
)

func TestVersionGuardUnguardedErrorAndAvailablePass(t *testing.T) {
	srcUnguarded := `
func f() -> void {
    let b = NSButton.buttonWithTitle("OK", target: nil, action: @sel(copy:));
}
`
	diags := diagnostic.NewBag()
	file := parser.Parse("avail.ow", srcUnguarded, diags)
	if diags.HasErrors() {
		t.Fatalf("unexpected parse errors: %v", diags.Diagnostics())
	}
	reg := bridge.NewRegistry("14.0", "10.9")
	bridge.ApplyBuiltins(reg)
	NewChecker(diags, reg).CheckFiles([]*ast.File{file})
	if !diags.HasErrors() {
		t.Fatalf("expected error for unguarded macOS 10.12 API on macos_min=10.9, got none")
	}
	found := false
	for _, d := range diags.Diagnostics() {
		if strings.Contains(d.Message, "requires macOS 10.12, but macos_min is 10.9") {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected version guard message, got: %v", diags.Diagnostics())
	}

	srcGuarded := `
func f() -> void {
    if @available(macOS 10.12) {
        let _ = NSButton.buttonWithTitle("OK", target: nil, action: @sel(copy:));
    }
}
`
	diags2 := diagnostic.NewBag()
	file2 := parser.Parse("avail_ok.ow", srcGuarded, diags2)
	if diags2.HasErrors() {
		t.Fatalf("unexpected parse errors: %v", diags2.Diagnostics())
	}
	reg2 := bridge.NewRegistry("14.0", "10.9")
	bridge.ApplyBuiltins(reg2)
	NewChecker(diags2, reg2).CheckFiles([]*ast.File{file2})
	if diags2.HasErrors() {
		t.Fatalf("expected guarded call to pass, got errors: %v", diags2.Diagnostics())
	}
}
