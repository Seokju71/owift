package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestStdLibEndToEnd(t *testing.T) {
	repoRoot, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}

	tmpBinDir := t.TempDir()
	owiftBin := filepath.Join(tmpBinDir, "owift")
	buildCmd := exec.Command("go", "build", "-o", owiftBin, ".")
	if out, err := buildCmd.CombinedOutput(); err != nil {
		t.Fatalf("failed to build owift binary: %v\n%s", err, string(out))
	}

	workDir := t.TempDir()
	testFile := filepath.Join(workDir, "std_all_test.ow")
	testSrc := `import std.path as path
import std.fs as fs;
import std.json as json
import std.regex as regex;
import std.process as proc
import std.http as http

func test_std_path() -> void {
    let joined = path.join("/tmp/owift", "demo.txt");
    assertEq(path.base(joined), "demo.txt");
    assertEq(path.ext(joined), "txt");
    assertEq(path.stem(joined), "demo");
    assertEq(path.dir(joined), "/tmp/owift");
    assert(path.isAbs(joined));
}

func test_std_fs() -> void {
    let dir = path.join(fs.cwd(), "owift_std_fs_tmp");
    assert(fs.mkdir(dir));
    assert(fs.isDir(dir));

    let file = path.join(dir, "hello.txt");
    assert(fs.writeText(file, "hello owift"));
    assert(fs.exists(file));
    assert(fs.isFile(file));

    guard let content = fs.readText(file) else {
        assert(false, "readText returned nil");
        return;
    }
    assertEq(content, "hello owift");

    guard let entries = fs.listDir(dir) else {
        assert(false, "listDir returned nil");
        return;
    }
    assertEq(entries.count, 1);
    assertEq(entries[0], "hello.txt");

    assert(fs.remove(dir));
    assert(!fs.exists(dir));
    assert(fs.env("PATH") != nil);
}

func test_std_json() -> void {
    let raw = "{\"name\":\"owift\",\"version\":3,\"ok\":true,\"items\":[10,20]}";
    guard let root = json.parse(raw) else {
        assert(false, "json.parse failed");
        return;
    }
    assert(root.isObject());

    guard let nameVal = root.get("name") else {
        assert(false, "missing name");
        return;
    }
    assertEq(nameVal.asString() ?? "", "owift");

    guard let verVal = root.get("version") else {
        assert(false, "missing version");
        return;
    }
    assertEq(verVal.asInt() ?? 0, 3);

    guard let okVal = root.get("ok") else {
        assert(false, "missing ok");
        return;
    }
    assert(okVal.asBool() ?? false);

    guard let itemsVal = root.get("items") else {
        assert(false, "missing items");
        return;
    }
    assert(itemsVal.isArray());
    assertEq(itemsVal.len(), 2);
    assertEq(itemsVal.at(1)?.asInt() ?? 0, 20);

    let obj = json.emptyObject();
    assert(json.set(obj, "lang", json.fromString("owift")));
    assert(json.set(obj, "count", json.fromInt(42)));
    guard let serialized = json.stringify(obj, false) else {
        assert(false, "stringify failed");
        return;
    }
    guard let reparsed = json.parse(serialized) else {
        assert(false, "reparse failed");
        return;
    }
    assertEq(reparsed.get("lang")?.asString() ?? "", "owift");
    assertEq(reparsed.get("count")?.asInt() ?? 0, 42);
}

func test_std_regex() -> void {
    assert(regex.isMatch("[0-9]+", "abc123xyz"));
    assertEq(regex.find("[0-9]+", "abc123xyz") ?? "", "123");
    let all = regex.findAll("[a-z]+", "12abc34def56");
    assertEq(all.count, 2);
    assertEq(all[0], "abc");
    assertEq(all[1], "def");
    assertEq(regex.replaceAll("[0-9]+", "a1b22", "#") ?? "", "a#b#");
}

func test_std_process() -> void {
    assert(proc.pid() > 0);
    guard let res = proc.run("/bin/echo", ["owift-std"]) else {
        assert(false, "proc.run failed");
        return;
    }
    assert(res.ok());
    assertEq(res.exitCode, 0);
    assertEq(res.stdout, "owift-std\n");

    guard let sh = proc.runShell("exit 7") else {
        assert(false, "runShell failed");
        return;
    }
    assert(!sh.ok());
    assertEq(sh.exitCode, 7);
}

func test_std_http_types() -> void {
    let bad = http.get("://not a valid url");
    assert(!bad.ok());
    assert(bad.error != nil);
}
`
	if err := os.WriteFile(testFile, []byte(testSrc), 0o644); err != nil {
		t.Fatal(err)
	}

	testCmd := exec.Command(owiftBin, "test", "std_all_test.ow")
	testCmd.Dir = workDir
	testCmd.Env = append(os.Environ(), "OWIFT_HOME="+repoRoot)
	out, err := testCmd.CombinedOutput()
	if err != nil {
		t.Fatalf("owift test std_all_test.ow failed: %v\n%s", err, string(out))
	}
	outStr := string(out)
	for _, want := range []string{
		"[PASS] std_all_test.test_std_path",
		"[PASS] std_all_test.test_std_fs",
		"[PASS] std_all_test.test_std_json",
		"[PASS] std_all_test.test_std_regex",
		"[PASS] std_all_test.test_std_process",
		"[PASS] std_all_test.test_std_http_types",
		"Tests: 6 passed, 0 failed",
	} {
		if !strings.Contains(outStr, want) {
			t.Errorf("expected %q in output, got:\n%s", want, outStr)
		}
	}

	// Also verify single-file `owift run` without owift.toml
	singleFile := filepath.Join(workDir, "hello_std.ow")
	singleSrc := `import std.json as json
import std.path as path;

func main() -> void {
    let d = Dict<String, String>{"hello": "world"};
    let s = json.stringifyDict(d, false) ?? "{}";
    let p = path.join("/usr", "local");
    print("${p}:${s}");
}
`
	if err := os.WriteFile(singleFile, []byte(singleSrc), 0o644); err != nil {
		t.Fatal(err)
	}
	runCmd := exec.Command(owiftBin, "run", "hello_std.ow")
	runCmd.Dir = workDir
	runCmd.Env = append(os.Environ(), "OWIFT_HOME="+repoRoot)
	runOut, err := runCmd.CombinedOutput()
	if err != nil {
		t.Fatalf("owift run hello_std.ow failed: %v\n%s", err, string(runOut))
	}
	if !strings.Contains(string(runOut), `/usr/local:{"hello":"world"}`) {
		t.Errorf("unexpected output from owift run hello_std.ow:\n%s", string(runOut))
	}
}
