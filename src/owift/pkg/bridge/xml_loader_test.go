package bridge

import (
	"io/ioutil"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"owift/pkg/lexer"
	"owift/pkg/parser"
)

const sampleBridgeSupportXML = `<?xml version="1.0" encoding="UTF-8"?>
<signatures version="1.0">
  <class name="NSWindow">
    <method selector="setTitle:" class_method="false">
      <arg type="@"/>
      <retval type="v"/>
    </method>
    <method selector="center" class_method="false">
      <retval type="v"/>
    </method>
  </class>
  <function name="NSMakeRect">
    <arg type="d"/>
    <arg type="d"/>
    <arg type="d"/>
    <arg type="d"/>
    <retval type="{CGRect={CGPoint=dd}{CGSize=dd}}"/>
  </function>
  <constant name="NSTitledWindowMask" type="Q"/>
</signatures>
`

func TestBridgeSupportXMLAndGobCache(t *testing.T) {
	dict := NewDictionary()
	if err := dict.LoadXMLBytes([]byte(sampleBridgeSupportXML)); err != nil {
		t.Fatalf("LoadXMLBytes failed: %v", err)
	}

	if !dict.HasClass("NSWindow") {
		t.Fatalf("expected NSWindow in dictionary")
	}
	if !dict.HasMethod("NSWindow", "setTitle:") {
		t.Errorf("expected NSWindow.setTitle: in dictionary")
	}
	if dict.HasMethod("NSWindow", "setTitl:") {
		t.Errorf("did not expect typo selector NSWindow.setTitl: in dictionary")
	}

	tmpDir, err := ioutil.TempDir("", "owift_bridge_")
	if err != nil {
		t.Fatalf("TempDir failed: %v", err)
	}
	defer os.RemoveAll(tmpDir)

	gobPath := filepath.Join(tmpDir, "cocoa_10_9.gob")
	if err := dict.SaveGob(gobPath); err != nil {
		t.Fatalf("SaveGob failed: %v", err)
	}

	loaded, err := LoadGob(gobPath)
	if err != nil {
		t.Fatalf("LoadGob failed: %v", err)
	}
	if !loaded.HasMethod("NSWindow", "setTitle:") || !loaded.HasMethod("NSWindow", "center") {
		t.Errorf("loaded gob missing expected NSWindow methods")
	}
}

func TestValidateProgramCatchesTypo(t *testing.T) {
	dict := NewDictionary()
	if err := dict.LoadXMLBytes([]byte(sampleBridgeSupportXML)); err != nil {
		t.Fatalf("LoadXMLBytes failed: %v", err)
	}

	src := `import Cocoa
let win = NSWindow()
win.setTitle("OK")
win.setTitl("Typo")
`
	p := parser.New(lexer.New("06_error.ow", src))
	prog := p.ParseProgram()
	if len(p.Errors()) > 0 {
		t.Fatalf("unexpected parse errors: %v", p.Errors())
	}

	errs := dict.ValidateProgram(prog)
	if len(errs) != 1 {
		t.Fatalf("expected 1 validation error, got %d: %v", len(errs), errs)
	}
	if errs[0].Pos.Line != 4 {
		t.Errorf("expected error on line 4, got line %d", errs[0].Pos.Line)
	}
	if !strings.Contains(errs[0].Error(), "setTitl:") {
		t.Errorf("expected error to mention 'setTitl:', got %q", errs[0].Error())
	}
}
