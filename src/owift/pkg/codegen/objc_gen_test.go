package codegen

import (
	"strings"
	"testing"

	"owift/pkg/lexer"
	"owift/pkg/parser"
)

func TestSafeIdent(t *testing.T) {
	if got := SafeIdent("id"); got != "_id" {
		t.Errorf("SafeIdent(\"id\") = %q, want \"_id\"", got)
	}
	if got := SafeIdent("description"); got != "_description" {
		t.Errorf("SafeIdent(\"description\") = %q, want \"_description\"", got)
	}
	if got := SafeIdent("count"); got != "count" {
		t.Errorf("SafeIdent(\"count\") = %q, want \"count\"", got)
	}
}

func TestGeneratePhase2Features(t *testing.T) {
	src := `let a = 10
var id = a + 2 * 3
let msg = "Hi " + "owift"
let info = "val=${id}"
print(info)
`
	p := parser.New(lexer.New("sample.ow", src))
	prog := p.ParseProgram()
	if len(p.Errors()) > 0 {
		t.Fatalf("unexpected parse errors: %v", p.Errors())
	}

	gen := New()
	out, err := gen.Generate(prog)
	if err != nil {
		t.Fatalf("Generate failed: %v", err)
	}

	expectedSnippets := []string{
		"#import <Cocoa/Cocoa.h>",
		"static inline NSString *owift_str_concat(",
		"@autoreleasepool",
		`#line 1 "sample.ow"`,
		"NSInteger a = 10;",
		"NSInteger _id = (a + (2 * 3));",
		`NSString * msg = owift_str_concat(@"Hi ", @"owift");`,
		`[NSString stringWithFormat:@"val=%ld", (long)(_id)]`,
		"static inline void owift_print(NSString *s)",
		`owift_print([NSString stringWithFormat:@"%@", (info ?: @"")]);`,
	}
	for _, want := range expectedSnippets {
		if !strings.Contains(out, want) {
			t.Errorf("generated Obj-C missing %q:\n%s", want, out)
		}
	}
}

func TestGenerateRejectsAssignToLet(t *testing.T) {
	src := `let x = 1
x = 2
`
	p := parser.New(lexer.New("mut.ow", src))
	prog := p.ParseProgram()
	if len(p.Errors()) > 0 {
		t.Fatalf("unexpected parse errors: %v", p.Errors())
	}
	gen := New()
	if _, err := gen.Generate(prog); err == nil {
		t.Fatalf("expected error assigning to immutable 'let' variable, got nil")
	}
}

func TestGeneratePhase3ControlFlowAndRecursion(t *testing.T) {
	src := `func fib(n: Int) -> Int {
    if n <= 1 {
        return n
    } else {
        return fib(n - 1) + fib(n - 2)
    }
}

var i = 0
for i < 5 {
    i = i + 1
}
for {
    break
}
let res = fib(6)
print(res)
`
	p := parser.New(lexer.New("phase3.ow", src))
	prog := p.ParseProgram()
	if len(p.Errors()) > 0 {
		t.Fatalf("unexpected parse errors: %v", p.Errors())
	}

	gen := New()
	out, err := gen.Generate(prog)
	if err != nil {
		t.Fatalf("Generate failed: %v", err)
	}

	expectedSnippets := []string{
		"static NSInteger fib(NSInteger n);",
		"static NSInteger fib(NSInteger n) {",
		"if ((n <= 1)) {",
		"return (fib((n - 1)) + fib((n - 2)));",
		"while ((i < 5)) {",
		"while (YES) {",
		"break;",
		"NSInteger res = fib(6);",
		`owift_print([NSString stringWithFormat:@"%ld", (long)(res)]);`,
	}
	for _, want := range expectedSnippets {
		if !strings.Contains(out, want) {
			t.Errorf("generated Obj-C missing %q:\n%s", want, out)
		}
	}
}

func TestGeneratePhase4MutualClassesAndARC(t *testing.T) {
	src := `class Author: NSObject {
    var name: String = "Ada"
    var book: Book? = nil
}

class Book: NSObject {
    var title: String = "Notes"
    weak var author: Author? = nil
}

let a = Author()
let b = Book()
a.book = b
b.author = a
print(b.author?.name)
`
	p := parser.New(lexer.New("phase4.ow", src))
	prog := p.ParseProgram()
	if len(p.Errors()) > 0 {
		t.Fatalf("unexpected parse errors: %v", p.Errors())
	}

	gen := New()
	out, err := gen.Generate(prog)
	if err != nil {
		t.Fatalf("Generate failed: %v", err)
	}

	expectedSnippets := []string{
		"@class Author, Book;",
		"@interface Author : NSObject",
		"@property (nonatomic, strong) Book * book;",
		"@interface Book : NSObject",
		"@property (nonatomic, weak) Author * author;",
		"@implementation Author",
		"- (instancetype)init {",
		"Author * a = [[Author alloc] init];",
		"[a setBook:b];",
		"[b setAuthor:a];",
		"[[b author] name]",
	}
	for _, want := range expectedSnippets {
		if !strings.Contains(out, want) {
			t.Errorf("generated Obj-C missing %q:\n%s", want, out)
		}
	}
}

func TestGeneratePhase5CocoaArraysSelectorAndObjCBlock(t *testing.T) {
	src := `import Cocoa
enum State { case idle, running }
let nums = [1, 2, 3]
let x = nums[0] + 5
var list = ["a", "b"]
let sel = Selector("onClick:")
let rect = NSMakeRect(0.0, 0.0, 100.0, 50.0)
let win = NSWindow(contentRect: rect, styleMask: NSTitledWindowMask, backing: NSBackingStoreBuffered, defer: false)
win.title = "Test"
@objc {
    NSLog(@"raw");
}
`
	p := parser.New(lexer.New("phase5.ow", src))
	prog := p.ParseProgram()
	if len(p.Errors()) > 0 {
		t.Fatalf("unexpected parse errors: %v", p.Errors())
	}

	gen := New()
	out, err := gen.Generate(prog)
	if err != nil {
		t.Fatalf("Generate failed: %v", err)
	}

	expectedSnippets := []string{
		"#import <Cocoa/Cocoa.h>",
		"typedef NS_ENUM(NSInteger, State) { StateIdle, StateRunning };",
		"NSArray * nums = @[@(1), @(2), @(3)];",
		"NSInteger x = ([nums[0] integerValue] + 5);",
		`NSMutableArray * list = [@[@"a", @"b"] mutableCopy];`,
		"SEL sel = @selector(onClick:);",
		"NSRect rect = NSMakeRect(0.0, 0.0, 100.0, 50.0);",
		"[[NSWindow alloc] initWithContentRect:rect styleMask:NSTitledWindowMask backing:NSBackingStoreBuffered defer:NO]",
		`[win setTitle:@"Test"];`,
		`NSLog(@"raw");`,
	}
	for _, want := range expectedSnippets {
		if !strings.Contains(out, want) {
			t.Errorf("generated Obj-C missing %q:\n%s", want, out)
		}
	}
	// Ensure no Xcode 7+ lightweight generics are ever emitted.
	if strings.Contains(out, "NSArray<") || strings.Contains(out, "NSMutableArray<") {
		t.Errorf("lightweight generics must not be emitted:\n%s", out)
	}
}

func TestObjCBlockSymbolInterpolation(t *testing.T) {
	src := `var id = 42
var count = 7
@objc {
    // $undeclared inside comment must be ignored
    NSLog(@"$notSubstituted %ld %ld", (long)$id, (long)$count);
}
`
	p := parser.New(lexer.New("interp.ow", src))
	prog := p.ParseProgram()
	if len(p.Errors()) > 0 {
		t.Fatalf("unexpected parse errors: %v", p.Errors())
	}

	gen := New()
	out, err := gen.Generate(prog)
	if err != nil {
		t.Fatalf("Generate failed: %v", err)
	}

	if !strings.Contains(out, `NSLog(@"$notSubstituted %ld %ld", (long)_id, (long)count);`) {
		t.Errorf("expected $id -> _id and $count -> count while preserving string literal:\n%s", out)
	}
}

func TestObjCBlockUndeclaredSymbolError(t *testing.T) {
	src := `let x = 1
@objc {
    NSLog(@"%ld", (long)$missingVar);
}
`
	p := parser.New(lexer.New("missing.ow", src))
	prog := p.ParseProgram()
	if len(p.Errors()) > 0 {
		t.Fatalf("unexpected parse errors: %v", p.Errors())
	}

	gen := New()
	_, err := gen.Generate(prog)
	if err == nil {
		t.Fatalf("expected error for undeclared $missingVar in @objc block, got nil")
	}
	if !strings.Contains(err.Error(), "$missingVar") {
		t.Errorf("expected error mentioning $missingVar, got: %v", err)
	}
}

func TestGenerateUnitSplitHeaderAndImpl(t *testing.T) {
	helperSrc := `func square(n: Int) -> Int {
    return n * n
}
class Box: NSObject {
    var val: Int = 1
}
`
	p := parser.New(lexer.New("helper.ow", helperSrc))
	prog := p.ParseProgram()
	if len(p.Errors()) > 0 {
		t.Fatalf("unexpected parse errors: %v", p.Errors())
	}

	gen := New()
	unit, err := gen.GenerateUnit(prog, "helper.h", false)
	if err != nil {
		t.Fatalf("GenerateUnit failed: %v", err)
	}

	if !strings.Contains(unit.Header, "NSInteger square(NSInteger n);") {
		t.Errorf("expected non-static prototype in header:\n%s", unit.Header)
	}
	if !strings.Contains(unit.Header, "@interface Box : NSObject") {
		t.Errorf("expected @interface in header:\n%s", unit.Header)
	}
	if !strings.Contains(unit.Impl, `#import "helper.h"`) {
		t.Errorf("expected #import \"helper.h\" in impl:\n%s", unit.Impl)
	}
	if strings.Contains(unit.Impl, "int main(") {
		t.Errorf("imported unit impl must not contain main():\n%s", unit.Impl)
	}
}

func TestStringPlusIntConcat(t *testing.T) {
	src := `let s = "Hello " + 2026
print(s)
`
	p := parser.New(lexer.New("strint.ow", src))
	prog := p.ParseProgram()
	if len(p.Errors()) > 0 {
		t.Fatalf("unexpected parse errors: %v", p.Errors())
	}
	gen := New()
	out, err := gen.Generate(prog)
	if err != nil {
		t.Fatalf("Generate failed: %v", err)
	}
	if !strings.Contains(out, `owift_str_concat(@"Hello ", [NSString stringWithFormat:@"%ld", (long)(2026)])`) {
		t.Errorf("expected coerced Int in owift_str_concat, got:\n%s", out)
	}
}

func TestObjCSugarAndCHeaders(t *testing.T) {
	src := `import <math.h>
import "local_c.h"
@objc_top {
    static int helper_fn(void) { return 7; }
}
let s = "42"
let n: Int = @objc(atoi($s.cstr))
let back: String = @objc(@str("ok"))
`
	p := parser.New(lexer.New("sugar.ow", src))
	prog := p.ParseProgram()
	if len(p.Errors()) > 0 {
		t.Fatalf("unexpected parse errors: %v", p.Errors())
	}
	gen := New()
	out, err := gen.Generate(prog)
	if err != nil {
		t.Fatalf("Generate failed: %v", err)
	}

	expected := []string{
		"#import <math.h>",
		`#import "local_c.h"`,
		"static inline NSString *owift_from_cstr(const char *s)",
		"static int helper_fn(void) { return 7; }",
		`NSInteger n = (atoi([(s ?: @"") UTF8String]));`,
		`NSString * back = (owift_from_cstr("ok"));`,
	}
	for _, want := range expected {
		if !strings.Contains(out, want) {
			t.Errorf("generated Obj-C missing %q:\n%s", want, out)
		}
	}
}

func TestPrintAndEchoCodeGen(t *testing.T) {
	src := `let n = 7
print("clean", n)
echo("logged", n)
`
	p := parser.New(lexer.New("log.ow", src))
	prog := p.ParseProgram()
	if len(p.Errors()) > 0 {
		t.Fatalf("unexpected parse errors: %v", p.Errors())
	}
	gen := New()
	out, err := gen.Generate(prog)
	if err != nil {
		t.Fatalf("Generate failed: %v", err)
	}
	if !strings.Contains(out, "static inline void owift_print(NSString *s)") {
		t.Errorf("expected owift_print helper:\n%s", out)
	}
	if !strings.Contains(out, `owift_print([NSString stringWithFormat:@"%@ %ld", (@"clean" ?: @""), (long)(n)]);`) {
		t.Errorf("expected owift_print call:\n%s", out)
	}
	if !strings.Contains(out, `NSLog(@"%@ %ld", (@"logged" ?: @""), (long)(n));`) {
		t.Errorf("expected NSLog call for echo:\n%s", out)
	}
}
