package compiler

import (
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"owift/internal/analyzer"
	"owift/internal/ast"
	"owift/internal/codegen"
	"owift/internal/config"
	"owift/internal/diagnostic"
	"owift/internal/parser"
)

func TestBuildIncrementalAndRunEndToEnd(t *testing.T) {
	src := `
fn add*(a: i64, b: i64) -> i64 {
    return a + b;
}

fn main() -> void {
    let sum = add(20, 22);
    let pi: f64 = 3.1315;
    let msg = "sum=${sum}, pi=${pi:.2f}, pad=${sum:04d}, hex=${sum:02X}";
    defer {
        print(msg);
    }
}
`
	bag := diagnostic.NewBag()
	f := parser.Parse("src/main.ow", src, bag)
	if bag.HasErrors() {
		t.Fatalf("parse errors: %v", bag.Err())
	}
	res := analyzer.NewChecker(bag, nil).CheckFiles([]*ast.File{f})
	if bag.HasErrors() {
		t.Fatalf("analyzer errors: %v", bag.Err())
	}

	sm := diagnostic.NewSourceMap()
	gen := codegen.NewGenerator(sm, res)
	mod, _ := res.Modules.Get("main")
	unit := gen.GenerateModule(mod, true)

	tmp := t.TempDir()
	outBin := filepath.Join(tmp, "demo_bin")
	opts := Options{
		BuildDir:  filepath.Join(tmp, ".owift-build"),
		OutputBin: outBin,
		Config:    config.Default(),
		SourceMap: sm,
		Sources:   map[string]string{"src/main.ow": src},
	}

	// First build compiles 1 object
	r1, err := Build([]*codegen.GeneratedUnit{unit}, opts, bag)
	if err != nil {
		t.Fatalf("first build failed: %v\nstderr:\n%s", err, r1.RawStderr)
	}
	if r1.CompiledObjs != 1 || r1.CachedObjs != 0 {
		t.Fatalf("first build stats: compiled=%d cached=%d, want 1/0", r1.CompiledObjs, r1.CachedObjs)
	}

	// Second build hits SHA-256 cache (0 compiled, 1 cached)
	r2, err := Build([]*codegen.GeneratedUnit{unit}, opts, bag)
	if err != nil {
		t.Fatalf("second build failed: %v", err)
	}
	if r2.CompiledObjs != 0 || r2.CachedObjs != 1 {
		t.Fatalf("second build stats: compiled=%d cached=%d, want 0/1", r2.CompiledObjs, r2.CachedObjs)
	}

	// Execute generated binary and check output
	out, err := exec.Command(outBin).CombinedOutput()
	if err != nil {
		t.Fatalf("running built binary failed: %v\noutput: %s", err, string(out))
	}
	if !strings.Contains(string(out), "sum=42, pi=3.13, pad=0042, hex=2A") {
		t.Fatalf("expected 'sum=42, pi=3.13, pad=0042, hex=2A' in output, got: %s", string(out))
	}
}

func TestClangStderrReverseMapping(t *testing.T) {
	sm := diagnostic.NewSourceMap()
	sm.Add(diagnostic.SourceMapping{
		GenFile: "main.m", GenLine: 14, GenCol: 1,
		SrcFile: "src/main.ow", SrcLine: 5, SrcCol: 5, SrcLen: 10,
		Origin: diagnostic.OriginObjCRaw,
	})

	stderr := `.owift-build/main.m:14:9: error: use of undeclared identifier 'bad_c_var'
Undefined symbols for architecture x86_64: "_missing_sym"`

	bag := diagnostic.NewBag()
	ParseClangStderr(stderr, sm, bag)

	diags := bag.Diagnostics()
	if len(diags) != 2 {
		t.Fatalf("len(diags) = %d, want 2", len(diags))
	}

	foundRaw := false
	foundLinker := false
	for _, d := range diags {
		if d.Origin == diagnostic.OriginObjCRaw && d.Pos.File == "src/main.ow" && d.Pos.Line == 5 {
			foundRaw = true
		}
		if d.Origin == diagnostic.OriginObjCLinker && strings.Contains(d.Hint, "owift.toml") {
			foundLinker = true
		}
	}
	if !foundRaw || !foundLinker {
		t.Fatalf("expected OriginObjCRaw and OriginObjCLinker diagnostics, got: %+v", diags)
	}
}

func TestBuiltinStringOperatorsAndMethodsEndToEnd(t *testing.T) {
	src := `
fn main() -> void {
    let joined = "  Hello, " + "Owift World!  ";
    let trimmed = joined.trim();
    let sliced = trimmed.slice(7, 5);
    let removed = trimmed.remove(" World!");
    let replaced = removed.replace("Owift", "macOS");
    let parts = "a,b,c".split(",");
    let idx = trimmed.indexOf("Owift");
    let miss = trimmed.indexOf("Rust");
    let eq = sliced == "Owift";
    let neq = sliced != "Swift";
    let has = trimmed.contains("Owift") && trimmed.startsWith("Hello") && trimmed.endsWith("!");

    // Edge cases: nil concat, nil == nil, out-of-bounds & negative slice/substring
    let nilStr: String? = nil;
    let nilStr2: String? = nil;
    let safeConcat = ("ok:" + nilStr) + (nilStr2 + "!");
    let nilEq = nilStr == nilStr2;
    let oobSlice = trimmed.slice(100, 10);
    let negSlice = trimmed.slice(-2, 5);
    let oobFrom = trimmed.substringFrom(999);
    let negTo = trimmed.substringTo(-5);
    print("joined=${replaced}|slice=${sliced}|len=${sliced.length()}|parts=${parts.count}:${parts[1]}|idx=${idx}:${miss}|eq=${eq}:${neq}:${has}|up=${sliced.upper()}|lo=${sliced.lower()}|edge=${safeConcat}:${nilEq}:${oobSlice}:${negSlice}:${oobFrom}:${negTo}");
}
`
	bag := diagnostic.NewBag()
	f := parser.Parse("src/str_test.ow", src, bag)
	if bag.HasErrors() {
		t.Fatalf("parse errors: %v", bag.Err())
	}
	res := analyzer.NewChecker(bag, nil).CheckFiles([]*ast.File{f})
	if bag.HasErrors() {
		t.Fatalf("analyzer errors: %v", bag.Err())
	}

	sm := diagnostic.NewSourceMap()
	gen := codegen.NewGenerator(sm, res)
	mod, _ := res.Modules.Get("str_test")
	unit := gen.GenerateModule(mod, true)

	tmp := t.TempDir()
	outBin := filepath.Join(tmp, "str_test_bin")
	_, err := Build([]*codegen.GeneratedUnit{unit}, Options{
		BuildDir:  filepath.Join(tmp, ".owift-build"),
		OutputBin: outBin,
		Config:    config.Default(),
		SourceMap: sm,
		Sources:   map[string]string{"src/str_test.ow": src},
	}, bag)
	if err != nil {
		t.Fatalf("build failed: %v\ndiags:\n%v\nsource:\n%s", err, bag.Err(), unit.Source)
	}

	out, err := exec.Command(outBin).CombinedOutput()
	if err != nil {
		t.Fatalf("run failed: %v\n%s", err, string(out))
	}
	want := "joined=Hello, macOS|slice=Owift|len=5|parts=3:b|idx=7:-1|eq=YES:YES:YES|up=OWIFT|lo=owift|edge=ok:!:YES::Hel::"
	if !strings.Contains(string(out), want) {
		t.Fatalf("got output:\n%s\nwant substring:\n%s", string(out), want)
	}
}

func TestBuiltinCollectionsMethodsAndEdgeCasesEndToEnd(t *testing.T) {
	src := `
fn main() -> void {
    var nums: [i64] = [10, 20, 30];
    nums.insert(1, 15);
    nums.insert(-5, 5);
    nums.insert(999, 40);
    let popped = nums.pop();
    nums.removeAt(0);
    nums.removeAt(999);
    nums[999] = 123;
    let oobRead = nums[999];
    let has20 = nums.contains(20);
    let f = nums.first();
    let l = nums.last();

    var empty: [i64] = [];
    let emptyPop = empty.pop();
    let emptyFirst = empty.first();

    let joined = ["a", "b", "c"].join("-");

    var d = Dict<String, i64>{"x": 1, "y": 2};
    let hasX = d.has("x");
    d.remove("x");
    let hasXAfter = d.has("x");
    let nilKey: String? = nil;
    d[nilKey] = 99;
    let nilHas = d.has(nilKey);
    let ks = d.keys();
    let vs = d.values();
    d.clear();

    print("pop=${popped}|fl=${f}:${l}|oob=${oobRead}|has20=${has20}|emp=${emptyPop}:${emptyFirst}:${empty.isEmpty()}|join=${joined}|dict=${hasX}:${hasXAfter}:${nilHas}:${ks.count}:${vs[0]}:${d.isEmpty()}");
}
`
	bag := diagnostic.NewBag()
	f := parser.Parse("src/col_e2e.ow", src, bag)
	if bag.HasErrors() {
		t.Fatalf("parse errors: %v", bag.Err())
	}
	res := analyzer.NewChecker(bag, nil).CheckFiles([]*ast.File{f})
	if bag.HasErrors() {
		t.Fatalf("analyzer errors: %v", bag.Err())
	}

	sm := diagnostic.NewSourceMap()
	gen := codegen.NewGenerator(sm, res)
	mod, _ := res.Modules.Get("col_e2e")
	unit := gen.GenerateModule(mod, true)

	tmp := t.TempDir()
	outBin := filepath.Join(tmp, "col_e2e_bin")
	_, err := Build([]*codegen.GeneratedUnit{unit}, Options{
		BuildDir:  filepath.Join(tmp, ".owift-build"),
		OutputBin: outBin,
		Config:    config.Default(),
		SourceMap: sm,
		Sources:   map[string]string{"src/col_e2e.ow": src},
	}, bag)
	if err != nil {
		t.Fatalf("build failed: %v\ndiags:\n%v\nsource:\n%s", err, bag.Err(), unit.Source)
	}

	out, err := exec.Command(outBin).CombinedOutput()
	if err != nil {
		t.Fatalf("run failed: %v\n%s", err, string(out))
	}
	want := "pop=40|fl=10:30|oob=0|has20=YES|emp=0:0:YES|join=a-b-c|dict=YES:NO:NO:1:2:YES"
	if !strings.Contains(string(out), want) {
		t.Fatalf("got output:\n%s\nwant substring:\n%s", string(out), want)
	}
}

func TestStringParsingToIntToFloatEdgeCases(t *testing.T) {
	src := `
fn main() -> void {
    let a = "42".toInt() ?? -1;
    let b = "  -123  ".toInt() ?? -1;
    let zero = "0".toInt() ?? -1;
    let bad1 = "abc".toInt() ?? -1;
    let bad2 = "12abc".toInt() ?? -1;
    let bad3 = "3.14".toInt() ?? -1;
    let bad4 = "".toInt() ?? -1;
    let over = "99999999999999999999999999".toInt() ?? -1;
    let nilS: String? = nil;
    let nilInt = nilS.toInt() ?? -1;

    var ifLetRes: i64 = -9;
    if let parsed = "77".toInt() {
        ifLetRes = parsed;
    }

    let f1 = "3.1415".toFloat() ?? -1.0;
    let f2 = " -1.5e2 ".toFloat() ?? -1.0;
    let fBad1 = "3.14px".toFloat() ?? -1.0;
    let fBad2 = "NaN".toFloat() ?? -1.0;
    let fBad3 = "inf".toFloat() ?? -1.0;
    let fNil = nilS.toFloat() ?? -1.0;

    print("int=${a}:${b}:${zero}:${bad1}:${bad2}:${bad3}:${bad4}:${over}:${nilInt}:${ifLetRes}|flt=${f1:.2f}:${f2:.1f}:${fBad1:.1f}:${fBad2:.1f}:${fBad3:.1f}:${fNil:.1f}");
}
`
	bag := diagnostic.NewBag()
	f := parser.Parse("src/parse_num.ow", src, bag)
	if bag.HasErrors() {
		t.Fatalf("parse errors: %v", bag.Err())
	}
	res := analyzer.NewChecker(bag, nil).CheckFiles([]*ast.File{f})
	if bag.HasErrors() {
		t.Fatalf("analyzer errors: %v", bag.Err())
	}

	sm := diagnostic.NewSourceMap()
	gen := codegen.NewGenerator(sm, res)
	mod, _ := res.Modules.Get("parse_num")
	unit := gen.GenerateModule(mod, true)

	tmp := t.TempDir()
	outBin := filepath.Join(tmp, "parse_num_bin")
	_, err := Build([]*codegen.GeneratedUnit{unit}, Options{
		BuildDir:  filepath.Join(tmp, ".owift-build"),
		OutputBin: outBin,
		Config:    config.Default(),
		SourceMap: sm,
		Sources:   map[string]string{"src/parse_num.ow": src},
	}, bag)
	if err != nil {
		t.Fatalf("build failed: %v\ndiags:\n%v\nsource:\n%s", err, bag.Err(), unit.Source)
	}

	out, err := exec.Command(outBin).CombinedOutput()
	if err != nil {
		t.Fatalf("run failed: %v\n%s", err, string(out))
	}
	want := "int=42:-123:0:-1:-1:-1:-1:-1:-1:77|flt=3.14:-150.0:-1.0:-1.0:-1.0:-1.0"
	if !strings.Contains(string(out), want) {
		t.Fatalf("got output:\n%s\nwant substring:\n%s", string(out), want)
	}
}

func TestPODObjectConstructorsAndMethodsEndToEnd(t *testing.T) {
	src := `
object Vec2* {
    var x: f64;
    var y: f64;

    fn lengthSq*() -> f64 {
        return self.x * self.x + self.y * self.y;
    }

    mutating fn translate*(dx: f64, dy: f64) -> f64 {
        self.x += dx;
        self.y += dy;
        return self.lengthSq();
    }
}

@noarc fn move_in_noarc*(dx: f64, dy: f64) -> Vec2 {
    var v = Vec2(x: 1.0, y: 2.0);
    v.translate(dx, dy);
    return v;
}

fn main() -> void {
    let z = Vec2();
    let partial = Vec2(y: 5.0);
    var v = Vec2(3.0, 4.0);
    var copyV = v;
    let newLenSq = copyV.translate(3.0, 4.0);
    let dspV = move_in_noarc(9.0, 8.0);
    print("z=${z.x:.1f}:${z.y:.1f}|p=${partial.x:.1f}:${partial.y:.1f}|orig=${v.lengthSq():.1f}|copy=${newLenSq:.1f}|noarc=${dspV.x:.1f}:${dspV.y:.1f}");
}
`
	bag := diagnostic.NewBag()
	f := parser.Parse("src/pod_e2e.ow", src, bag)
	if bag.HasErrors() {
		t.Fatalf("parse errors: %v", bag.Err())
	}
	res := analyzer.NewChecker(bag, nil).CheckFiles([]*ast.File{f})
	if bag.HasErrors() {
		t.Fatalf("analyzer errors: %v", bag.Err())
	}

	sm := diagnostic.NewSourceMap()
	gen := codegen.NewGenerator(sm, res)
	mod, _ := res.Modules.Get("pod_e2e")
	unit := gen.GenerateModule(mod, true)

	tmp := t.TempDir()
	outBin := filepath.Join(tmp, "pod_e2e_bin")
	_, err := Build([]*codegen.GeneratedUnit{unit}, Options{
		BuildDir:  filepath.Join(tmp, ".owift-build"),
		OutputBin: outBin,
		Config:    config.Default(),
		SourceMap: sm,
		Sources:   map[string]string{"src/pod_e2e.ow": src},
	}, bag)
	if err != nil {
		t.Fatalf("build failed: %v\ndiags:\n%v\nsource:\n%s", err, bag.Err(), unit.Source)
	}

	out, err := exec.Command(outBin).CombinedOutput()
	if err != nil {
		t.Fatalf("run failed: %v\n%s", err, string(out))
	}
	want := "z=0.0:0.0|p=0.0:5.0|orig=25.0|copy=100.0|noarc=10.0:10.0"
	if !strings.Contains(string(out), want) {
		t.Fatalf("got output:\n%s\nwant substring:\n%s", string(out), want)
	}
}

func TestBuiltinArgsAndFileIOEdgeCases(t *testing.T) {
	src := `
fn main() -> void {
    let argv = args();
    let argc = argv.count;
    let a1 = argv[1];
    let a2 = argv[2];
    let targetPath = argv[3];

    let nilStr: String? = nil;

    let (wOk, wErr) = writeFile(targetPath, "한글 Owift 😀\nline2");
    let ex1 = fileExists(targetPath);
    let exMissing = fileExists("/nonexistent_owift_path_98765.txt");
    let exEmpty = fileExists("");
    let exNil = fileExists(nilStr);

    let (rContent, rErr) = readFile(targetPath);
    let matchContent = (rContent ?? "") == "한글 Owift 😀\nline2";

    let (rEmpty, rEmptyErr) = readFile("");
    let (rNil, rNilErr) = readFile(nilStr);
    let (rMiss, rMissErr) = readFile("/nonexistent_owift_path_98765.txt");

    let (wEmpty, wEmptyErr) = writeFile("", "x");
    let (wNilPath, wNilPathErr) = writeFile(nilStr, "x");
    let (wBadDir, wBadDirErr) = writeFile("/nonexistent_owift_dir_98765/a.txt", "x");

    let (wNilText, wNilTextErr) = writeFile(targetPath, nilStr);
    let (rAfterNil, rAfterNilErr) = readFile(targetPath);
    let emptyRoundTrip = (rAfterNil ?? "bad") == "";

    print("argc=${argc}|a=${a1}:${a2}|w=${wOk}:${wErr == nil}|ex=${ex1}:${exMissing}:${exEmpty}:${exNil}|r=${matchContent}:${rErr == nil}|rEdge=${rEmpty == nil}:${rEmptyErr != nil}:${rNil == nil}:${rNilErr != nil}:${rMiss == nil}:${rMissErr != nil}|wEdge=${wEmpty}:${wEmptyErr != nil}:${wNilPath}:${wNilPathErr != nil}:${wBadDir}:${wBadDirErr != nil}|nilText=${wNilText}:${wNilTextErr == nil}:${emptyRoundTrip}:${rAfterNilErr == nil}");
}
`
	bag := diagnostic.NewBag()
	f := parser.Parse("src/io_e2e.ow", src, bag)
	if bag.HasErrors() {
		t.Fatalf("parse errors: %v", bag.Err())
	}
	res := analyzer.NewChecker(bag, nil).CheckFiles([]*ast.File{f})
	if bag.HasErrors() {
		t.Fatalf("analyzer errors: %v", bag.Err())
	}

	sm := diagnostic.NewSourceMap()
	gen := codegen.NewGenerator(sm, res)
	mod, _ := res.Modules.Get("io_e2e")
	unit := gen.GenerateModule(mod, true)

	tmp := t.TempDir()
	outBin := filepath.Join(tmp, "io_e2e_bin")
	_, err := Build([]*codegen.GeneratedUnit{unit}, Options{
		BuildDir:  filepath.Join(tmp, ".owift-build"),
		OutputBin: outBin,
		Config:    config.Default(),
		SourceMap: sm,
		Sources:   map[string]string{"src/io_e2e.ow": src},
	}, bag)
	if err != nil {
		t.Fatalf("build failed: %v\ndiags:\n%v\nsource:\n%s", err, bag.Err(), unit.Source)
	}

	testFile := filepath.Join(tmp, "sample.txt")
	out, err := exec.Command(outBin, "hello", "world", testFile).CombinedOutput()
	if err != nil {
		t.Fatalf("run failed: %v\n%s", err, string(out))
	}
	want := "argc=4|a=hello:world|w=YES:YES|ex=YES:NO:NO:NO|r=YES:YES|rEdge=YES:YES:YES:YES:YES:YES|wEdge=NO:YES:NO:YES:NO:YES|nilText=YES:YES:YES:YES"
	if !strings.Contains(string(out), want) {
		t.Fatalf("got output:\n%s\nwant substring:\n%s", string(out), want)
	}
}

func TestBuiltinMathAndTimeEdgeCases(t *testing.T) {
	src := `
var evalCount: i64 = 0;

fn bump(v: i64) -> i64 {
    evalCount += 1;
    return v;
}

@noarc fn dsp_clamp_abs*(x: f32) -> f32 {
    return clamp(abs(x), 0.0 as f32, 1.0 as f32);
}

fn main() -> void {
    let m1 = min(10, 3);
    let m2 = max(-5, 7);
    let mf = min(1.5, 2.5);
    let c1 = clamp(15, 0, 10);
    let c2 = clamp(-3, 0, 10);
    let cInv = clamp(5, 10, 0);
    let cInvHi = clamp(20, 10, 0);

    // Single-evaluation check (no macro double evaluation)
    let se = min(bump(4), bump(9));
    let ec = evalCount;

    // abs on 64-bit, float, f32, unsigned, INT64_MIN saturation
    let aBig = abs(-5000000000);
    let aFlt = abs(-3.25);
    let aF32 = dsp_clamp_abs(-2.5 as f32);
    let u: ui64 = 42;
    let aU = abs(u);
    let minI64: i64 = -9223372036854775807 - 1;
    let aMin = abs(minI64);
    let aMinOk = aMin == 9223372036854775807;

    // Timing: sleepMs(<=0) returns immediately, sleepMs(20) advances nowMs()
    let t0 = nowMs();
    sleepMs(0);
    sleepMs(-10);
    sleepMs(20);
    let elapsed = nowMs() - t0;
    let timeOk = elapsed >= 15;

    print("m=${m1}:${m2}:${mf:.1f}|c=${c1}:${c2}:${cInv}:${cInvHi}|se=${se}:${ec}|abs=${aBig}:${aFlt:.2f}:${aF32:.1f}:${aU}:${aMinOk}|time=${timeOk}");
}
`
	bag := diagnostic.NewBag()
	f := parser.Parse("src/math_time_e2e.ow", src, bag)
	if bag.HasErrors() {
		t.Fatalf("parse errors: %v", bag.Err())
	}
	res := analyzer.NewChecker(bag, nil).CheckFiles([]*ast.File{f})
	if bag.HasErrors() {
		t.Fatalf("analyzer errors: %v", bag.Err())
	}

	sm := diagnostic.NewSourceMap()
	gen := codegen.NewGenerator(sm, res)
	mod, _ := res.Modules.Get("math_time_e2e")
	unit := gen.GenerateModule(mod, true)

	tmp := t.TempDir()
	outBin := filepath.Join(tmp, "math_time_e2e_bin")
	_, err := Build([]*codegen.GeneratedUnit{unit}, Options{
		BuildDir:  filepath.Join(tmp, ".owift-build"),
		OutputBin: outBin,
		Config:    config.Default(),
		SourceMap: sm,
		Sources:   map[string]string{"src/math_time_e2e.ow": src},
	}, bag)
	if err != nil {
		t.Fatalf("build failed: %v\ndiags:\n%v\nsource:\n%s", err, bag.Err(), unit.Source)
	}

	out, err := exec.Command(outBin).CombinedOutput()
	if err != nil {
		t.Fatalf("run failed: %v\n%s", err, string(out))
	}
	want := "m=3:7:1.5|c=10:0:5:10|se=4:2|abs=5000000000:3.25:1.0:42:YES|time=YES"
	if !strings.Contains(string(out), want) {
		t.Fatalf("got output:\n%s\nwant substring:\n%s", string(out), want)
	}
}

func TestDeferMutatesOuterVarEndToEnd(t *testing.T) {
	src := `
fn work() -> i64 {
    var cleaned: i64 = 0;
    var label: String? = "held";
    {
        defer {
            cleaned += 1;
            label = nil;
        }
        cleaned += 10;
    }
    if label == nil {
        cleaned += 100;
    }
    return cleaned;
}

fn main() -> void {
    var mainFlag: bool = false;
    {
        defer {
            mainFlag = true;
        }
    }
    print("work=${work()}|mainFlag=${mainFlag}");
}
`
	bag := diagnostic.NewBag()
	f := parser.Parse("src/defer_mut_e2e.ow", src, bag)
	if bag.HasErrors() {
		t.Fatalf("parse errors: %v", bag.Err())
	}
	res := analyzer.NewChecker(bag, nil).CheckFiles([]*ast.File{f})
	if bag.HasErrors() {
		t.Fatalf("analyzer errors: %v", bag.Err())
	}

	sm := diagnostic.NewSourceMap()
	gen := codegen.NewGenerator(sm, res)
	mod, _ := res.Modules.Get("defer_mut_e2e")
	unit := gen.GenerateModule(mod, true)

	tmp := t.TempDir()
	outBin := filepath.Join(tmp, "defer_mut_e2e_bin")
	_, err := Build([]*codegen.GeneratedUnit{unit}, Options{
		BuildDir:  filepath.Join(tmp, ".owift-build"),
		OutputBin: outBin,
		Config:    config.Default(),
		SourceMap: sm,
		Sources:   map[string]string{"src/defer_mut_e2e.ow": src},
	}, bag)
	if err != nil {
		t.Fatalf("build failed: %v\ndiags:\n%v\nsource:\n%s", err, bag.Err(), unit.Source)
	}

	out, err := exec.Command(outBin).CombinedOutput()
	if err != nil {
		t.Fatalf("run failed: %v\n%s", err, string(out))
	}
	want := "work=111|mainFlag=YES"
	if !strings.Contains(string(out), want) {
		t.Fatalf("got output:\n%s\nwant substring:\n%s", string(out), want)
	}
}

func TestSwitchEnumIntStringEndToEnd(t *testing.T) {
	src := `
enum Mode {
    case idle;
    case running;
    case paused;
    case stopped;
}

fn modeLabel(m: Mode) -> String {
    switch m {
        case .idle:
            return "IDLE";
        case .running, .paused:
            return "ACTIVE";
        case .stopped:
            return "STOP";
    }
}

fn intBucket(n: i64) -> String {
    var out = "";
    switch n {
        case 0:
            out = "zero";
        case 1, 2, 3:
            out = "small";
        default:
            out = "big";
    }
    return out;
}

fn greetLang(code: String) -> String {
    switch code {
        case "ko", "kr":
            return "안녕";
        case "en":
            return "hello";
        default:
            return "?";
    }
}

fn main() -> void {
    let m1: Mode = .idle;
    let m2 = Mode.paused;
    let m3: Mode = .stopped;
    print("m=${modeLabel(m1)}:${modeLabel(m2)}:${modeLabel(m3)}|i=${intBucket(0)}:${intBucket(2)}:${intBucket(9)}|s=${greetLang("kr")}:${greetLang("en")}:${greetLang("jp")}");
}
`
	bag := diagnostic.NewBag()
	f := parser.Parse("src/switch_e2e.ow", src, bag)
	if bag.HasErrors() {
		t.Fatalf("parse errors: %v", bag.Err())
	}
	res := analyzer.NewChecker(bag, nil).CheckFiles([]*ast.File{f})
	if bag.HasErrors() {
		t.Fatalf("analyzer errors: %v", bag.Err())
	}

	sm := diagnostic.NewSourceMap()
	gen := codegen.NewGenerator(sm, res)
	mod, _ := res.Modules.Get("switch_e2e")
	unit := gen.GenerateModule(mod, true)

	tmp := t.TempDir()
	outBin := filepath.Join(tmp, "switch_e2e_bin")
	_, err := Build([]*codegen.GeneratedUnit{unit}, Options{
		BuildDir:  filepath.Join(tmp, ".owift-build"),
		OutputBin: outBin,
		Config:    config.Default(),
		SourceMap: sm,
		Sources:   map[string]string{"src/switch_e2e.ow": src},
	}, bag)
	if err != nil {
		t.Fatalf("build failed: %v\ndiags:\n%v\nsource:\n%s", err, bag.Err(), unit.Source)
	}

	out, err := exec.Command(outBin).CombinedOutput()
	if err != nil {
		t.Fatalf("run failed: %v\n%s", err, string(out))
	}
	want := "m=IDLE:ACTIVE:STOP|i=zero:small:big|s=안녕:hello:?"
	if !strings.Contains(string(out), want) {
		t.Fatalf("got output:\n%s\nwant substring:\n%s", string(out), want)
	}
}

func TestGuardLetAndCondEndToEnd(t *testing.T) {
	src := `
fn parsePositive(x: i64?) -> i64 {
    guard let v = x else {
        return -1;
    }
    guard v > 0 else {
        return 0;
    }
    return v * 2;
}

fn greetOpt(name: String?) -> String {
    guard let n = name else {
        return "anon";
    }
    return "hi," + n;
}

fn sumUntilNeg(vals: [i64]) -> i64 {
    var total: i64 = 0;
    for v in vals {
        guard v != 0 else {
            continue;
        }
        guard v > 0 else {
            break;
        }
        total = total + v;
    }
    return total;
}

fn main() -> void {
    let a = parsePositive("bad".toInt());
    let b = parsePositive("-5".toInt());
    let c = parsePositive("7".toInt());
    let s1 = greetOpt(nil);
    let s2 = greetOpt("owift");
    let loopSum = sumUntilNeg([3, 0, 4, -1, 100]);
    print("p=${a}:${b}:${c}|s=${s1}:${s2}|sum=${loopSum}");
}
`
	bag := diagnostic.NewBag()
	f := parser.Parse("src/guard_e2e.ow", src, bag)
	if bag.HasErrors() {
		t.Fatalf("parse errors: %v", bag.Err())
	}
	res := analyzer.NewChecker(bag, nil).CheckFiles([]*ast.File{f})
	if bag.HasErrors() {
		t.Fatalf("analyzer errors: %v", bag.Err())
	}

	sm := diagnostic.NewSourceMap()
	gen := codegen.NewGenerator(sm, res)
	mod, _ := res.Modules.Get("guard_e2e")
	unit := gen.GenerateModule(mod, true)

	tmp := t.TempDir()
	outBin := filepath.Join(tmp, "guard_e2e_bin")
	_, err := Build([]*codegen.GeneratedUnit{unit}, Options{
		BuildDir:  filepath.Join(tmp, ".owift-build"),
		OutputBin: outBin,
		Config:    config.Default(),
		SourceMap: sm,
		Sources:   map[string]string{"src/guard_e2e.ow": src},
	}, bag)
	if err != nil {
		t.Fatalf("build failed: %v\ndiags:\n%v\nsource:\n%s", err, bag.Err(), unit.Source)
	}

	out, err := exec.Command(outBin).CombinedOutput()
	if err != nil {
		t.Fatalf("run failed: %v\n%s", err, string(out))
	}
	want := "p=-1:0:14|s=anon:hi,owift|sum=7"
	if !strings.Contains(string(out), want) {
		t.Fatalf("got output:\n%s\nwant substring:\n%s", string(out), want)
	}
}

func TestPortedElseErrByteStringAndBitcastEndToEnd(t *testing.T) {
	src := `
@noarc fn float_bits*(x: f32) -> ui32 {
    return bitcast<ui32>(x);
}

@noarc fn dsp_label*() -> @cStr {
    return b"gain_stage";
}

fn read_or_fallback*(path: String) -> String {
    let text = readFile(path) else err {
        let _e = err;
        return "fallback";
    }
    return text;
}

fn main() -> Void {
    let argv = args();
    let p = argv[1];
    let _w = writeFile(p, "ok-data");
    let okText = read_or_fallback(p);
    let missText = read_or_fallback("/nonexistent_owift_else_err_999.txt");
    let bits = float_bits(1.0 as f32);
    let rt = bitcast<f32>(bits);
    let lbl = dsp_label();
    print("ok=${okText}|miss=${missText}|bits=0x${bits:08X}|rt=${rt:.1f}|lbl=${lbl}");
}
`
	bag := diagnostic.NewBag()
	f := parser.Parse("src/ported_e2e.ow", src, bag)
	if bag.HasErrors() {
		t.Fatalf("parse errors: %v", bag.Err())
	}
	res := analyzer.NewChecker(bag, nil).CheckFiles([]*ast.File{f})
	if bag.HasErrors() {
		t.Fatalf("analyzer errors: %v", bag.Err())
	}

	sm := diagnostic.NewSourceMap()
	gen := codegen.NewGenerator(sm, res)
	mod, _ := res.Modules.Get("ported_e2e")
	unit := gen.GenerateModule(mod, true)

	tmp := t.TempDir()
	outBin := filepath.Join(tmp, "ported_e2e_bin")
	_, err := Build([]*codegen.GeneratedUnit{unit}, Options{
		BuildDir:  filepath.Join(tmp, ".owift-build"),
		OutputBin: outBin,
		Config:    config.Default(),
		SourceMap: sm,
		Sources:   map[string]string{"src/ported_e2e.ow": src},
	}, bag)
	if err != nil {
		t.Fatalf("build failed: %v\ndiags:\n%v\nsource:\n%s", err, bag.Err(), unit.Source)
	}

	testFile := filepath.Join(tmp, "data.txt")
	out, err := exec.Command(outBin, testFile).CombinedOutput()
	if err != nil {
		t.Fatalf("run failed: %v\n%s", err, string(out))
	}
	want := "ok=ok-data|miss=fallback|bits=0x3F800000|rt=1.0|lbl=gain_stage"
	if !strings.Contains(string(out), want) {
		t.Fatalf("got output:\n%s\nwant substring:\n%s", string(out), want)
	}
}

func TestCompileArgsIncludesCustomCFlags(t *testing.T) {
	cfg := config.Default()
	cfg.Build.CFlags = []string{"-O3", "-ffast-math", "-march=native"}

	opts := Options{
		BuildDir: ".owift-build",
		Release:  true,
		Config:   cfg,
	}
	args := compileArgs(opts, "x86_64", "11.0", "main.m", "main_x86_64.o")
	joined := strings.Join(args, " ")
	if !strings.Contains(joined, "-O2 -O3 -ffast-math -march=native") {
		t.Fatalf("expected custom cflags after default -O2, got: %v", args)
	}

	opts.Release = false
	debugArgs := compileArgs(opts, "x86_64", "11.0", "main.m", "main_x86_64.o")
	debugJoined := strings.Join(debugArgs, " ")
	if !strings.Contains(debugJoined, "-O0 -g -DOWIFT_RT_GUARD -O3 -ffast-math -march=native") {
		t.Fatalf("expected custom cflags after default debug flags, got: %v", debugArgs)
	}
}
