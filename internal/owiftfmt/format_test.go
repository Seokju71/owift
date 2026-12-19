package owiftfmt

import (
	"testing"

	"owift/internal/diagnostic"
	"owift/internal/parser"
)

func TestFormatCanonicalAndIdempotent(t *testing.T) {
	input := `import std.json as json;
import   std.path   as   path


object Pair*<T,U>{
var first*:T;
var second*:U;
mutating func setFirst*(v:T)->void{
self.first=v;
}
}

enum Result*{
case ok(i64);
case err(String);
}

@noarc func swap*<T>(a:inout T,b:inout T)->void{
let tmp:T=a;
a=b;
b=tmp;
}

func demo(r:Result)->i64{
// comment preserved
var x:i64=-10;
var y:i64=20;
swap<i64>(&x,&y);
let d=Dict<String,String>{};
@objc {
    int raw_c = 1+2; // untouched
}
switch r{
case .ok(let v):
return v+x;
case .err(let msg):
print("err: ${msg}");
return -1;
}
}
`

	want := `import std.json as json
import std.path as path

object Pair*<T, U> {
    var first*: T;
    var second*: U;
    mutating func setFirst*(v: T) -> void {
        self.first = v;
    }
}

enum Result* {
    case ok(i64);
    case err(String);
}

@noarc func swap*<T>(a: inout T, b: inout T) -> void {
    let tmp: T = a;
    a = b;
    b = tmp;
}

func demo(r: Result) -> i64 {
    // comment preserved
    var x: i64 = -10;
    var y: i64 = 20;
    swap<i64>(&x, &y);
    let d = Dict<String, String>{};
    @objc {
    int raw_c = 1+2; // untouched
    }
    switch r {
    case .ok(let v):
        return v + x;
    case .err(let msg):
        print("err: ${msg}");
        return -1;
    }
}
`

	got := Format(input)
	if got != want {
		t.Fatalf("Format mismatch:\n--- GOT ---\n%s\n--- WANT ---\n%s", got, want)
	}

	// Idempotency check
	got2 := Format(got)
	if got2 != got {
		t.Fatalf("Format is not idempotent:\n--- 1st ---\n%s\n--- 2nd ---\n%s", got, got2)
	}

	// Formatted output must parse cleanly with zero errors
	bag := diagnostic.NewBag()
	parser.Parse("formatted.ow", got, bag)
	if bag.HasErrors() {
		t.Fatalf("formatted code failed to parse:\n%s", bag.Render(map[string]string{"formatted.ow": got}))
	}
}
