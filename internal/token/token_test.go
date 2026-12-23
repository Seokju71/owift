package token

import "testing"

func TestLookupIdent(t *testing.T) {
	if got := LookupIdent("fn"); got != FUNC {
		t.Fatalf("LookupIdent(fn) = %v, want FUNC", got)
	}
	if got := LookupIdent("func"); got != IDENT {
		t.Fatalf("LookupIdent(func) = %v, want IDENT", got)
	}
	if got := LookupIdent("bitand"); got != BITAND {
		t.Fatalf("LookupIdent(bitand) = %v, want BITAND", got)
	}
	if got := LookupIdent("protocol"); got != PROTOCOL {
		t.Fatalf("LookupIdent(protocol) = %v, want PROTOCOL", got)
	}
	if got := LookupIdent("Self"); got != SELF_TYPE {
		t.Fatalf("LookupIdent(Self) = %v, want SELF_TYPE", got)
	}
	// Soft types must stay IDENT
	for _, soft := range []string{"i32", "int", "String", "Dict", "void", "Void"} {
		if got := LookupIdent(soft); got != IDENT {
			t.Fatalf("LookupIdent(%q) = %v, want IDENT", soft, got)
		}
		if !IsSoftTypeName(soft) {
			t.Fatalf("IsSoftTypeName(%q) = false, want true", soft)
		}
	}
	if canon, ok := CanonicalSoftType("int"); !ok || canon != "isize" {
		t.Fatalf("CanonicalSoftType(int) = (%q, %v), want (isize, true)", canon, ok)
	}
	if canon, ok := CanonicalSoftType("void"); !ok || canon != "void" {
		t.Fatalf("CanonicalSoftType(void) = (%q, %v), want (void, true)", canon, ok)
	}
	if canon, ok := CanonicalSoftType("Void"); !ok || canon != "void" {
		t.Fatalf("CanonicalSoftType(Void) = (%q, %v), want (void, true)", canon, ok)
	}
}

func TestLookupAtKeyword(t *testing.T) {
	cases := map[string]Kind{
		"objc":  AT_OBJC,
		"noarc": AT_NOARC,
		"cPtr":  AT_CPTR,
		"cStr":  AT_CSTR,
		"cFn":   AT_CFN,
	}
	for name, want := range cases {
		if got, ok := LookupAtKeyword(name); !ok || got != want {
			t.Fatalf("LookupAtKeyword(%q) = (%v, %v), want (%v, true)", name, got, ok, want)
		}
	}
	if _, ok := LookupAtKeyword("unknown"); ok {
		t.Fatalf("LookupAtKeyword(unknown) should be false")
	}
}
