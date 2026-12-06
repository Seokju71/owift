package bridge

import (
	"strings"
	"testing"
)

func TestXMLPriorityBuiltinsCacheAndResolve(t *testing.T) {
	sampleXML := `<?xml version="1.0"?>
<signatures version="1.0">
  <class name="NSString">
    <method selector="stringWithContentsOfFile:encoding:error:" class_method="true">
      <arg index="0" type="@"/>
      <arg index="1" type="Q"/>
      <arg index="2" type="^@"/>
      <retval type="@"/>
    </method>
  </class>
</signatures>`

	reg := NewRegistry("12.3", "10.9")
	if err := ParseBridgeSupportXML(strings.NewReader(sampleXML), reg); err != nil {
		t.Fatalf("ParseBridgeSupportXML failed: %v", err)
	}
	ApplyBuiltins(reg)

	// Verify XML priority on stringWithContentsOfFile:encoding:error:
	m := reg.Classes["NSString"].Methods["stringWithContentsOfFile:encoding:error:"]
	if m == nil || !m.FromXML || !m.ThrowsNSError {
		t.Fatalf("expected XML method with ThrowsNSError=true, got %+v", m)
	}

	// Verify selector resolution + NSError** wrapping
	rc, err := reg.ResolveMethod("NSString", "stringWithContentsOfFile", []string{"", "encoding"}, true)
	if err != nil {
		t.Fatalf("ResolveMethod failed: %v", err)
	}
	if !rc.WrapNSError || rc.Selector != "stringWithContentsOfFile:encoding:error:" {
		t.Fatalf("unexpected resolved call: %+v", rc)
	}

	// Verify macOS version guard (NSButton buttonWithTitle:target:action: introduced in 10.12 > 10.9)
	rcBtn, err := reg.ResolveMethod("NSButton", "buttonWithTitle", []string{"title", "target", "action"}, true)
	if err != nil {
		t.Fatalf("ResolveMethod NSButton failed: %v", err)
	}
	if rcBtn.VersionGuard != "10.12" {
		t.Fatalf("VersionGuard = %q, want 10.12", rcBtn.VersionGuard)
	}

	// Verify gob cache round-trip
	tmp := t.TempDir()
	if _, err := SaveCache(tmp, reg); err != nil {
		t.Fatalf("SaveCache failed: %v", err)
	}
	loaded, err := LoadCache(tmp, "12.3", "10.9")
	if err != nil {
		t.Fatalf("LoadCache failed: %v", err)
	}
	if loaded.Classes["NSString"] == nil || loaded.Structs["NSRect"] == nil {
		t.Fatalf("loaded cache missing expected classes/structs")
	}
}
