# Owift Unified Language Specification & AI Reference (`doc/SPEC.md`)

> **Target Audience:** AI coding agents and developers writing production Owift (`.ow`) programs.  
> **Consolidated Sources:** `spec/owift-SPEC.md` + `spec/Owift-Module-Alias-Spec.md` (v1.0) + `spec/CocoaSpec.md`.  
> **Scope:** Complete, implementation-verified specification of Owift (v0.4.0 with `try`/`return try` error propagation, flow-sensitive optional narrowing, `@cPtr<T>?`, `Set<T>`, collection higher-order methods, pure Owift `std.json`, `if @available(macOS X.Y)` version guards, `f32` contextual literal inference, `inout`/`&`, `@cSlice<T>`, `switch`/`enum` exhaustiveness, associated-value `enum` tagged unions, `guard let`/`guard cond`, user-defined POD `object<T>` & `fn<T>` monomorphization, auto-resolved `std.*` library, frontend static type checker, `owift test`, `owift fmt`, `owift lsp`, module alias rules, and Cocoa wrapper compatibility rules).  
> **Compilation Target:** Objective-C (`.h`/`.m`) + C hybrid compiled with Apple Clang (`/usr/bin/clang`, `-fobjc-arc`, `macos_min = "10.9"` on Intel / `"11.0"` on Apple Silicon `arm64`).

---

## 1. Quick-Start Rules for AI Agents (Hard Constraints)

Violating any rule below causes an immediate compile error. Never assume Swift, C, or Go conventions where Owift differs:

| Forbidden | Required Owift Syntax | Reason |
| :--- | :--- | :--- |
| `let x = 1` | `let x = 1;` | Every non-block statement requires `;` (except `import`, where `;` is optional). |
| `if a { ... };`, `defer { ... };`, `@objc { ... };` | No `;` after block statements; no empty `;;` | Trailing `;` after block statements and empty `;` are syntax errors. |
| `a & b`, `a \| b`, `a ^ b`, `~a`, `a << 2`, `a >> 1` | `a bitand b`, `a bitor b`, `a xor b`, `bitnot a`, `a shl 2`, `a shr 1` | C bitwise operators are banned outside `@objc { ... }`. Unary `&var` is ONLY for `inout` arguments. |
| `let x*: i32 = 0;`, `foo*()` | `fn foo*() -> i32 { ... }` | Export suffix `*` is only allowed immediately (no space) after top-level or direct type-member declaration names. |
| `t.0`, `pair().1` | `t._0`, `pair()._1`, or `let (a, b) = pair();` | Tuple fields are named `_0`, `_1`, ... |
| `cond ? a : b` | `if cond { ... } else { ... }` | Ternary operator does not exist. |
| `a < b < c`, `a = b = c`, `if a = b` | `a < b && b < c`; separate statements | Chained comparisons and assignment expressions are forbidden. |
| `[:]` | `Dict<String, i64>{}` | Empty dictionary requires explicit `Dict<K, V>{}`. |
| `{ $0 + 1 }`, `fn { ... }` | `(x: i64) -> i64 { x + 1 }` | Shorthand `$0` and trailing closures do not exist. |
| `i64??` | `i64?` | Nested optionals are forbidden. |
| `import *`, `using a.b`, `import a.b as c` | `import a.b` or `import a.b as ab` | No wildcard imports, no `using`, aliases must be >= 2 characters. |
| `String`, `[T]`, `class`, `print` inside `object` or `@noarc` | Pure POD primitives, `object`, `enum`, `@cPtr`, `@cSlice<T>`, `@cFn`, `extern "C"`, `@noarc` | `object` is 100% pure POD C `struct`; `@noarc` guarantees zero ARC/ObjC runtime calls. |
| `takeInout(&letVal)` or `takeInout(varVal)` | `var v = ...; takeInout(&v);` | `inout` requires mutable `var` (or `inout`) and explicit `&` at call site. |
| Capturing `inout` or `@cSlice<T>` in a closure | Use synchronously; pass POD `object` by value across async boundaries | `inout` and `@cSlice<T>` are non-escaping views. |
| Writing to non-`var` `buf: @cSlice<f32>` or `arr: [i64]` | `var buf: @cSlice<f32>` / `var arr: [i64]` | Parameters are read-only unless marked `var` (for collections/`@cSlice`) or `inout`. |
| Assuming `protocol P` inherits `NSObject` | `protocol P* : NSObject` | No implicit `<NSObject>` inheritance. |

---

## 2. CLI & Project Configuration (`owift.toml`)

### 2.1 CLI Commands
```bash
owift init                                # Create owift.toml, src/main.ow, run.sh
owift new   <name> [--lib]                # Create a standalone .ow file
owift check [file.ow]                     # Fast parse + semantic/safety check (no Clang)
owift build [--debug | --release] [--app] [--verbose] [file.ow]
owift run   [--debug | --release] [--verbose] [file.ow] [-- <prog_args...>]
owift test  [--verbose] [path]            # Run *_test.ow tests with assert/assertEq
owift fmt   [--check | --stdout] [paths...] # Format .ow files (4-space canonical style)
owift watch [file.ow]                     # Poll and re-run owift check on file changes
owift lsp                                 # Start LSP 3.17 server over stdio (VS Code / Neovim)
owift clean                               # Remove .owift-build/, ./<name>, ./<App>.app
owift install [--dir <path>]              # Install owift binary and libs/ to /usr/local/owift (or OWIFT_HOME)
owift version                             # Print version, Clang path, macOS SDK
owift --rebuild-cache                     # Rebuild Cocoa .bridgesupport cache
```
- **Single-file mode:** Pass a `.ow` file directly (`owift run hello.ow`, `owift check hello.ow`, `owift test foo_test.ow`) without needing `owift.toml`.
- **Project mode:** Run from a directory containing `owift.toml`. All non-test `.ow` files under `src/` and `[dependencies]` are compiled together. `owift test` additionally discovers `*_test.ow` files and executes all zero-arg `fn test...() -> void` functions.
- **Compiler:** Prefers Apple Clang (`/usr/bin/clang`); override via `OWIFT_CLANG`.
- **Environment override (`OWIFT_MACOS_MIN`):** Overrides `[build].macos_min` globally across project builds, single-file runs, standalone library `check`/`test` runs, `clang -mmacosx-version-min`, Cocoa bridge `IntroducedIn` guards, bundle `LSMinimumSystemVersion`, and `owift lsp` (applied in `config.Default()` and `config.Parse()` before `Validate()`).
- **Environment override (`OWIFT_ARCH`):** Overrides `[build].arch` (`"x86_64"`, `"arm64"`, `"universal"`). On Apple Silicon Macs (`darwin/arm64`), `config.Default()` defaults to `arch = "arm64"` and `macos_min = "11.0"`; setting `OWIFT_ARCH=arm64` without `OWIFT_MACOS_MIN` automatically raises `macos_min` to `"11.0"` if it was lower.
- **Build outputs:** `owift run` builds inside `.owift-build/`; `owift build` places the final binary at `./<package.name>`; `owift build --app` creates `./<bundle.name>.app`.

### 2.2 `owift.toml` Format
Uses a strict lightweight parser (no duplicate sections/keys, no `[[table_array]]`, no float/date literals):
```toml
[package]
name = "my_app"
entry = "src/main.ow"

[build]
macos_min = "10.9"                        # arm64 requires >= "11.0"
arch = "x86_64"                           # "x86_64" | "arm64" | "universal"
frameworks = ["Foundation", "AppKit"]     # Auto-adds #import <Fw/Fw.h> to generated headers
cflags = ["-O3", "-ffast-math"]           # Optional; appended after default -O2 / -O0 -g -DOWIFT_RT_GUARD

[c_libs]
include_dirs = []
lib_dirs = []
libs = []

[dependencies]
cocoa_ui = "core/cocoa_ui"                # Auto-merges [build].frameworks & [c_libs]; resolves explicit -> ./vendor -> global libs/{user,vendor,core}

[bundle]
name = "MyApp"
identifier = "com.owift.myapp"
# icon = "assets/app.png"                 # Optional (.icns or .png auto-converted)
```

---

## 3. Lexical Rules, Keywords & Directives

### 3.1 Comments & Literals
- Line comments: `// ...`
- Block comments: `/* ... */`
- Integers: decimal (`42`, `1_000_000`), hex (`0xFF`), binary (`0b1010`), octal (`0o755`), with optional explicit type suffixes (`10i32`, `1_000_000i64`, `10u32`, `5u64`, `ui32`, `ui64`).
- Floats: `3.14`, `1_000.5`, `1e-5`, with optional explicit suffixes (`0.5f32`, `1.25f64`). Default type is `f64`, with automatic contextual narrowing to `f32` (`float` literal `...f`) whenever expected type is `f32` (see Section 5.2).
- Strings: `"hello"`, with interpolation `"x=${x}, pi=${pi:.2f}"`, plus raw strings `r"a\nb${no_interp}"` (no escapes, no interpolation) and `@noarc`-safe byte strings `b"gain"` (`const char *`).
- Booleans & nil: `true`, `false`, `nil`.

### 3.2 Hard Keywords
`fn`, `let`, `var`, `class`, `object`, `protocol`, `enum`, `case`, `switch`, `default`, `guard`, `mutating`, `inout`, `override`, `defer`, `extern`, `as`, `in`, `if`, `else`, `for`, `while`, `return`, `break`, `continue`, `nil`, `true`, `false`, `self`, `Self`, `super`, `weak`, `unowned`, `import`, `bitand`, `bitor`, `xor`, `bitnot`, `shl`, `shr`.

### 3.3 `@` Directives
- `@objc { ... }` / `@objc(brw: a, mut: b, out: c) { ... }`: Raw Objective-C/C block (6-state scanner safely ignores braces inside comments/strings/chars; supports `${var}` substitution). Optional boundary contracts verify referenced identifiers exist and reject immutable `let` variables in `mut`/`out` (`E3002`).
- `@link("libname")`: File-level directive that appends `-l<libname>` during linking (deduplicated).
- `@export("c_name")`: Attribute placed before a top-level `fn` to emit the exact C symbol name instead of `_ow_<mod>_<name>`.
- `@noarc`: Marks a function as ARC-free / real-time safe.
- `@cPtr` / `@cPtr<T>`: Opaque C pointer (`void *`) or typed C pointer (`T *`, supporting `p[i]` indexing and `extern "C"` interop; non-ARC `T` only).
- `@cSlice<T>`: Non-owning C buffer view (`struct { T *ptr; int64_t len; }`).
- `@cArray<T, N>`: Fixed-size zero-initialized C stack buffer (`typedef struct { T data[N]; }`).
- `@cStr`: C string (`const char *`).
- `@cFn(Args...) -> Ret`: Pure C function pointer (`Ret (*)(Args...)`).
- `@sel(selectorName:)`: Objective-C selector literal (`@selector(selectorName:)`).
- `@available(macOS X.Y)` (or `(macOS X.Y, *)`): Runtime macOS availability guard used with `if @available(macOS X.Y) { ... } else { ... }`.
- `@effect(none | alloc | io)`: Effect contract placed directly before `extern "C" fn ...`; `@noarc` rejects calls to `@effect(alloc)` / `@effect(io)`.
- `b"..."`: Byte/C string literal (`const char *`, no interpolation, safe inside `@noarc` and POD `object`).
- `bitcast<T>(expr)`: Same-size scalar/POD bit reinterpretation (`_Static_assert` + `memcpy`).

---

## 4. Modules, Visibility (`*`) & Imports

- **Module naming:** Relative path under `src/` with `/`, `-`, `.` replaced by `_` (leading digit gets `m_` prefix). E.g. `src/audio/dsp-core.ow` → module `audio_dsp_core`.
- **Symbol mangling:** Top-level symbols compile to `_ow_<module>_<Symbol>`.
- **Export visibility (`*`):** Append `*` directly to a top-level or direct member declaration name (`fn foo*`, `object Vec2*`, `var rate*`) to export it in the `.h` header. Non-exported symbols are `static` / module-private.
- **Imports & Aliases:**
  ```owift
  import math_util
  import audio.dsp as dsp
  import std.json
  ```
  - Semicolon after `import` is optional (`import a.b` and `import a.b;` are both valid; omitting `;` is the canonical style).
  - **Automatic `std.*` resolution:** `import std.json`, `import std.fs`, `import std.path`, `import std.regex`, `import std.process`, `import std.http` are automatically resolved from `libs/core/std/src/` (via `$OWIFT_HOME/libs`, `<exe>/../libs`, `~/.owift/libs`, or `./libs`) in both single-file and project modes without declaring `[dependencies]` in `owift.toml`.
  - **Direct macOS framework imports:** Single-segment, unaliased imports matching a macOS SDK `.framework` (e.g. `import Cocoa`, `import Accelerate`, `import OpenGL`) that are not local Owift modules are automatically added to `[build].frameworks` (no `owift.toml` duplication needed) and excluded from module `#import "<mod>.h"` generation.
  - **Automatic package resolution from `import`:** Multi-segment imports (`import <pkg>.<mod>`) whose root segment is not a local module or `std` are automatically resolved via the 3-tier search (`./vendor/<pkg>` → `libs/{user,vendor,core}/<pkg>`, requiring `owift.toml`), recursively loading their `.ow` sources, transitive `[dependencies]`, `[build].frameworks`, and `[c_libs]` even when omitted from `[dependencies]`.
  - **Recursive `[dependencies]` loading:** Both `owift build`/`run`/`check` and `owift test` recursively load transitive `[dependencies]` via BFS with cycle/diamond deduplication, automatically merging each dependency's `.ow` sources, `[build].frameworks`, and `[c_libs]`.
  - Circular imports are rejected via DAG check.
  - Aliases are module-only, file-scoped, >= 2 chars, and cannot be shadowed by local/module symbols.
  - Member resolution priority for `X.Y`: `1. Module/Alias` → `2. Type` → `3. Variable`.

---

## 5. Type System & Contextual Float Inference

### 5.1 Built-in Types
| Owift Type | Soft Alias | C / Obj-C Mapping | Interpolation `${...}` |
| :--- | :--- | :--- | :--- |
| `i8` / `ui8` | - | `int8_t` / `uint8_t` | `%d` / `%u` |
| `i16` / `ui16` | - | `int16_t` / `uint16_t` | `%d` / `%u` |
| `i32` / `ui32` | - | `int32_t` / `uint32_t` | `%d` / `%u` |
| `i64` / `ui64` | - | `int64_t` / `uint64_t` | `%lld` / `%llu` |
| `isize` / `usize` | `int` / `uint` | `NSInteger` / `NSUInteger` | `%ld` / `%lu` |
| `f32` / `f64` | `float` / `double` | `float` / `double` | `%f` |
| `bool` | - | `BOOL` (`YES` / `NO`) | `%@` (`YES` / `NO`) |
| `String` | - | `NSString *` | `%@` |
| `void` | `Void` | `void` | - |
| `[T]` | - | `NSArray *` / `NSMutableArray *` (if `var`) | `%@` |
| `Dict<K, V>` | - | `NSDictionary *` / `NSMutableDictionary *` (if `var`) | `%@` |
| `(T0, T1, ...)` | - | `_ow_tuple_<Sanitized>` C `struct` | - |
| `T?` | - | `_ow_opt_<T>` (value types) / nullable pointer (ref types) | - |
| `@cPtr` / `@cPtr<T>` / `@cStr` | - | `void *` / `T *` / `const char *` | `%p` / `%p` / `%s` |
| `@cSlice<T>` | - | `_ow_cslice_<T>` (`{ T *ptr; int64_t len; }`) | - |
| `@cFn(A) -> R` | - | `R (*)(A)` | `%p` |

### 5.2 Contextual Float Literal Inference (`f32` & Swift-style Integer Literal Promotion)
- Float literals default to `f64`, **except** when the expected type is `f32` (`float`, `f32?`), in which case codegen automatically emits single-precision C `float` literals (`...f`) without needing `as f32`.
- Decimal integer literals in a floating-point context follow Swift's `ExpressibleByIntegerLiteral` behavior: `let b: f64 = 4 / 3;` emits `(4.0 / 3.0)` (`1.333333...`), `let c: f32 = 4 / 3;` emits `(4.0f / 3.0f)`, while untyped `let i = 4 / 3;` stays integer division `(4 / 3)` (`1`). Bitwise and `%` modulo operands always remain integer.
- **Best practice:** When float division is intended (especially in DSP formulas or untyped `let` expressions), prefer explicit decimal literals (`4.0 / 3.0`) to avoid accidental integer truncation.
- Variable/constant declarations: `let a: f32 = 1.0 - b1;`, `var z: f32 = -0.5;`
- Assignments & compound assignments: `z = 0.0;`, `z += 0.25;`, `buf[i] = x * 0.5;`
- Function, `object` method, `class` method, and single-expr closure returns: `return 1.0 - c;`, `return (0.25, 0.25);` for `(f32, f64)`
- Binary arithmetic/comparison/coalesce with an `f32` operand: `out < 0.5`, `x * 0.5 + 0.25`
- Function arguments, `object` constructor fields, and `object` method arguments expecting `f32`: `calc(0.1)`, `FilterState(a0: 0.75, b1: 0.25)`, `st.step(1.0)`

Explicit casting (`expr as Type`) remains available for conversions between typed variables (e.g. `i64Var as f32`).

---

## 6. Operator Precedence (10-Level Pratt Parser)

Highest (1) to lowest (10):
1. **Postfix:** `()`, `[]`, `.`, `?.`, `!` (left-assoc; `t._0` valid, `t.0` invalid)
2. **Unary:** `-`, `+`, `!`, `bitnot`, `&` (right-assoc; `&ident` is `inout` address-of only)
3. **Cast:** `as` (left-assoc)
4. **Multiplicative / Shift / Bit-And:** `*`, `/`, `%`, `shl`, `shr`, `bitand` (left-assoc)
5. **Additive / Bit-Or / Bit-Xor:** `+`, `-`, `bitor`, `xor` (left-assoc)
6. **Range:** `..<`, `...` (**non-associative**)
7. **Comparison:** `<`, `<=`, `>`, `>=`, `==`, `!=` (**non-associative**)
8. **Logical AND:** `&&` (left-assoc)
9. **Logical OR:** `||` (left-assoc)
10. **Nil-Coalescing:** `??` (right-assoc; evaluates LHS exactly once)
- **Statement-only:** `=`, `+=`, `-=`, `*=`, `/=`, `%=`

---

## 7. Functions, `inout`, Closures, Control Flow & `defer`

### 7.1 Functions & Tuple Returns
```owift
fn divide*(a: i64, b: i64) -> (i64, bool) {
    if b == 0 {
        return (0, false);
    }
    return (a / b, true);
}

let (q, ok) = divide(10, 2);
let first = divide(10, 2)._0;
```
- Tuples compile to native C `struct`s (`_ow_tuple_*`), even when containing ARC objects (`__strong` fields).
- External parameter labels are supported (`fn resize*(withWidth w: i32, height h: i32) -> void`).

### 7.2 `inout` Parameters & `&` Pass-by-Pointer
```owift
@noarc fn bump*(acc: inout f32, delta: f32) -> void {
    acc += delta;
}

@noarc fn step*(state: inout FilterState, x: f32) -> f32 {
    state.z1 = state.a0 * x + state.z1 * state.b1;
    return state.z1;
}

@noarc fn process*(state: inout FilterState, x: f32) -> f32 {
    state.reset();              // mutating method passes `state` pointer directly
    return step(&state, x);     // forwarding inout -> inout passes `state` without &&
}

// Call site:
var st = FilterState(a0: 0.5, b1: 0.5, z1: 0.0);
let out = process(&st, 1.0);
```
- Compiles to C pointer parameter (`T * name`). Inside the function, field access uses `->`, scalar reads/writes dereference `(*name)`, and forwarding `&param` passes the pointer directly.
- **Safety rules:**
  - Call site MUST prefix with `&`; passing `&` to non-`inout` is an error.
  - Operand of `&` MUST be a mutable `var` or `inout` (passing `let` is a compile error).
  - `inout` parameters **cannot be captured by closures** (non-escaping guarantee).

### 7.3 Closures
```owift
let add = (x: i64, y: i64) -> i64 { x + y };       // Single-expression implicit return
let cb = ([weak self] v: i32) -> void {
    print("v=${v}");
};
```
- Capture list supports `[weak self]` and `[unowned self]`.
- Closures are forbidden inside `@noarc` functions.

### 7.4 Control Flow, `if let`, `switch`, `for`, `while`, `defer`
```owift
if let val = maybeNum {
    print("got ${val}");
} else {
    print("none");
}

switch mode {
    case .idle:
        print("idle");
    case .running, .paused:
        print("active");
    default:
        print("other");
}

for i in 0..<10 {
    if i == 5 { continue; }
    if i == 8 { break; }
}

for item in items {
    print("${item}");
}

defer {
    print("runs on scope exit in LIFO order");
}
```
- **`if @available(macOS X.Y)` runtime availability guard:**
  ```owift
  if @available(macOS 10.14) {
      // macOS 10.14+ APIs allowed here even when macos_min = "10.9"
  } else {
      // Fallback for older macOS
  }
  ```
  - Also accepts the trailing wildcard form `if @available(macOS 10.14, *) { ... }`.
  - Emits native Clang `if (@available(macOS X.Y, *)) { ... }` and raises the analyzer's effective minimum macOS version inside the `then` branch.
- **`guard` early exit (`guard let` / `guard cond`):**
  ```owift
  fn unwrapPositive(x: i64?) -> i64 {
      guard let v = x else {
          return -1;
      }
      guard v > 0 else {
          return 0;
      }
      return v;
  }
  ```
  - The `else` block **must** exit the enclosing scope (`return`, `break`, or `continue`); falling through is a static compile error.
  - Variables bound via `guard let v = opt else { ... }` are in scope for all subsequent statements in the enclosing block (not inside the `else` block).
- **`switch` rules:**
  - Supports integers, `enum` (with `.case` shorthand, `Enum.case`, or associated-value binding `case .ok(let v):` / `case .err(_):`), `bool`, and `String`.
  - **No implicit fallthrough:** each `case` is isolated in its own scope and automatically terminates (use `case .a, .b:` to match multiple unit patterns).
  - **Enum exhaustiveness:** switching on an `enum` without `default:` requires all cases to be covered (checked statically by `owift check`).
- `defer` is forbidden inside `@noarc` functions. Single-line `defer stmt;` (e.g. `defer print("done");`) is supported alongside `defer { ... }`.
- Contextual `unsafe { ... }` blocks group low-level pointer/FFI operations without reserving `unsafe` as a hard keyword.
- **Delayed initialization `let`:** `let x: T;` (explicit type required) may be assigned exactly once before use across `if`/`else` branches. Reading before definite initialization or reassigning after initialization emits `E3002`.
- **Contextual `flags` declarations:** `flags WindowFlag* : usize { case titled = 1; case closable = 2; }` compiles to Objective-C `NS_OPTIONS` (macOS 10.9+ compatible; defaults to `usize` if raw type is omitted).

---

## 8. Types: `object`, `class`, `protocol`, `enum`

### 8.1 `object` (100% Pure POD Value Type)
```owift
object Vec2* {
    var x: f64;
    var y: f64;

    fn lengthSq*() -> f64 {
        return self.x * self.x + self.y * self.y;
    }

    mutating fn translate*(dx: f64, dy: f64) -> void {
        self.x += dx;
        self.y += dy;
    }
}
```
- Compiles to a plain C `struct` + C functions (`_ow_<mod>_Vec2_<method>`).
- Constructors: `Vec2()` (zero-init), `Vec2(x: 3.0, y: 4.0)` (labeled; omitted fields zero-initialized), `Vec2(3.0, 4.0)` (positional).
- `mutating fn` requires a mutable `var` or `inout` receiver (calling on `let` is a compile error).
- Strictly POD: ARC fields (`String`, `[T]`, `Dict`, `class`) and ARC calls are rejected at compile time by the analyzer; no inheritance, no protocol conformance.
- **Copy semantics:** Nested pure POD `object` fields are copied by value (full struct copy). However, if an `object` contains raw pointer/view fields (`@cPtr`, `@cPtr<T>`, `@cSlice<T>`), copying the `object` copies only the pointer address (the backing memory is shared).

### 8.1.1 User-Defined Generics (`object<T>` & `fn<T>` Monomorphization)
```owift
object Pair*<T, U> {
    var first*: T;
    var second*: U;

    fn getFirst*() -> T {
        return self.first;
    }
}

@noarc fn swap*<T>(a: inout T, b: inout T) -> void {
    let tmp: T = a;
    a = b;
    b = tmp;
}

var x: i64 = 1;
var y: i64 = 2;
swap<i64>(&x, &y);                  // Explicit type argument
swap(&x, &y);                       // Type argument inferred from arguments
let p = Pair<i64, f32>(first: x, second: 1.5);
let nested: Box<Pair<i64, f32>> = Box<Pair<i64, f32>>(value: p);
```
- **Monomorphization:** Concrete instantiations compile to zero-overhead C structs and `static inline` functions (`_ow_<mod>_Pair_i64_f32`, `_ow_<mod>_swap_i64`) with `#ifndef _OW_MONO_...` header guards.
- **Constraints:**
  - Generic `class<T>` is **not supported** (use POD `object<T>` or generic `fn<T>`).
  - Type arguments to POD `object<T>` and `@noarc fn<T>` must be non-ARC POD types (`Box<String>` is a compile error; regular non-`@noarc` `fn identity<T>(v: T) -> T` accepts ARC types such as `String`).
  - **Protocol constraints (`T: Proto`, `T: Proto1 + Proto2`):** Both generic `fn` and `object` accept protocol bounds (`fn render<T: Drawable>(item: T)`). Conformance is checked across class inheritance, user protocol inheritance, and registered Cocoa protocols (`E2001` on non-conforming types).
  - Export `*` attaches directly to the name before `<T>` (`object Box*<T>`, `fn swap*<T>`).

### 8.2 `class`, `protocol` & `enum` (Including Associated-Value Tagged Unions)
```owift
enum Mode* : i32 {
    case idle = 0;
    case running = 1;
}

enum Result* {
    case ok(i64);
    case err(String);
}

enum Shape* {
    case point;
    case circle(f64);
    case rect(f64, f64);
}
```
- `class`: single inheritance + multiple protocols, ARC reference semantics, `weak`/`unowned` properties, mandatory `override` on superclass overrides, `deinit`.
- `protocol`: explicit conformance checking for user-defined protocols; no implicit `<NSObject>`.
- **Plain `enum`:** maps 1:1 to `NS_ENUM`.
- **Associated-value `enum` (Tagged Union):**
  - Pure POD payload enums (like `Shape`) compile to a zero-overhead C `struct { Tag tag; union { ... } data; }` and are allowed inside `@noarc` functions and POD `object`s.
  - ARC-containing payload enums (like `Result`) compile to an ARC-safe C `struct { Tag tag; struct { ... __strong ... } data; }` and are rejected inside `@noarc` / POD `object`.
  - Construct values with `Result.ok(42)`, `Shape.rect(3.0, 4.0)`, or `Shape.point` (unit case); destructure exhaustively in `switch` via `case .ok(let v):`, `case Result.err(let msg):`, `case .err(_):`.
  - An enum cannot combine a raw type (`: i64`) with associated values.

---

## 9. Real-Time DSP & C Interop (`@noarc`, `@cSlice<T>`, `extern "C"`, `@objc`)

### 9.1 `@noarc` Functions
```owift
extern "C" fn expf(x: f32) -> f32;
extern "C" fn tanhf(x: f32) -> f32;

@noarc fn calc_coeff*(cutoff_norm: f32) -> f32 {
    return expf(-6.2831853 * cutoff_norm);
}
```
- **Forbidden inside `@noarc`:** `String` literals/interpolation, `[T]`/`Dict`, `class`, closures, `defer`, `@objc { ... }`, `print`/`nslog`/`args`/`readFile`/`writeFile`/`fileExists`, and calling non-`@noarc` Owift functions.
- **Allowed inside `@noarc`:** Primitives, POD `object`, `inout`, `@cSlice<T>`, `@cPtr`, `@cStr`, `@cFn`, `extern "C"`, other `@noarc` functions, and pure-C built-ins (`min`, `max`, `abs`, `clamp`, `nowMs`, `sleepMs`).

### 9.2 `@cSlice<T>` (Zero-Overhead C Buffer View)
```owift
@noarc fn process_block*(state: inout FilterState, var buf: @cSlice<f32>) -> void {
    for i in 0..<buf.count {
        let x: f32 = buf[i];
        buf[i] = x * state.a0 + 0.25;
        state.z1 = buf[i];
    }
}

@noarc fn wrap_buffer*(raw: @cPtr, n: i64) -> @cSlice<f32> {
    return @cSlice<f32>(ptr: raw, count: n);
}
```
- Compiles to stack value struct `typedef struct { T *ptr; int64_t len; } _ow_cslice_<T>;` (16 bytes, zero ARC/boxing).
- Properties & indexing:
  - `buf.count` (`i64`) → `((buf).len)`
  - `buf.ptr` (`@cPtr<T>`) → `((buf).ptr)`
  - `buf[i]` → `((buf).ptr[(i)])` (direct C pointer indexing; writing requires `var buf: @cSlice<T>`).
- **Safety rules:**
  - Element type `T` cannot contain ARC objects (`@cSlice<String>` is a compile error).
  - Non-escaping: `@cSlice<T>` variables cannot be captured by closures. For async/GCD work, pass POD `object` state by value and keep `inout`/`@cSlice<T>` mutations inside synchronous scopes.
- **Typed C Pointer Address-of & Dereference (`&state` / `(*ptr).field`):**
  - Taking `&x` of a variable infers `@cPtr` / `@cPtr<T>` (e.g. passing state structs to `@cFn` callbacks without `@objc`).
  - Inside `@noarc` / C-interop functions, `(*ptr).field` dereferences a typed `@cPtr<T>` pointer directly.

### 9.3 `@objc { ... }` Raw Escape Hatch
```owift
fn dispatch_audio(raw: @cPtr, n: i64) -> void {
    @objc {
        // Native C/Obj-C syntax (including &, |, <<, Cocoa selectors)
        NSLog(@"frames=%lld", (long long)${n});
    }
}
```

---

## 10. Built-in Functions & Standard Methods

### 10.1 Global Built-ins
- **Output (ARC):** `print(expr)` (`stdout` via `printf`), `nslog(expr)` (`stderr` via `NSLog`).
- **Unicode String Helper (ARC):** `fromCodePoint(cp: i64) -> String` (valid Unicode scalar values via UTF-32LE; returns `""` for invalid/surrogate code points).
- **CLI & File I/O (ARC):**
  - `args() -> [String]`
  - `readFile(path: String) -> (String?, NSError?)`
  - `writeFile(path: String, text: String) -> (bool, NSError?)`
  - `fileExists(path: String) -> bool`
- **Math & Time (`@noarc`-safe, pure C):**
  - `min(a, b)`, `max(a, b)`, `abs(x)`, `clamp(x, lo, hi)`
  - `nowMs() -> i64` (monotonic ms), `sleepMs(ms: i64) -> void`
- **Assertions & Testing:**
  - `assert(cond: bool [, msg: String]) -> void`
  - `assertEq(actual, expected [, msg: String]) -> void`
  - Under `owift test`, failed assertions record `FAIL <file>:<line>: <msg>` and mark the test failed while continuing subsequent tests; outside `owift test`, they print to `stderr` and `abort()`.

### 10.2 `String` Operators & Methods
- Operators: `+` (nil-safe concat), `==`, `!=` (content equality), `<`, `<=`, `>`, `>=` (lexicographical ordering via `compare:`).
- Interpolation format specifiers: `${x:.2f}`, `${n:04d}`, `${n:02X}`, `${x:e}`, `${x:g}`, `${s:10s}`, etc.
- Methods: `length()`, `isEmpty()`, `contains(sub)`, `startsWith(p)`, `endsWith(s)`, `indexOf(sub)` (`-1` if not found), `charCodeAt(i)` (`i64`, `-1` if out of range), `slice(start, len)`, `substringFrom(i)`, `substringTo(i)`, `replace(old, new)`, `remove(target)`, `split(sep) -> [String]`, `trim()`, `upper()`, `lower()`, `toInt() -> i64?`, `toFloat() -> f64?`.

### 10.3 Collection Methods
- **Array `[T]`:** `count`, `isEmpty()`, `contains(v)`, `first()`, `last()`, `join(sep)` (on `[String]`), `map(fn)`, `filter(pred)`, `reduce(init, fn)`; mutating (requires `var`): `append(v)`, `pop()`, `removeAt(i)`, `insert(i, v)`, `clear()`, `arr[i] = v`.
- **Dict `Dict<K, V>`:** `count`, `isEmpty()`, `has(k)`, `keys()`, `values()`, `mapValues(fn)`, `filter(pred)`; mutating (requires `var`): `remove(k)`, `clear()`, `dict[k] = v`.
- **Set `Set<T>`:** `Set<T>()`, `Set<T>(arr)` backed by `NSSet`/`NSMutableSet`; `count`, `isEmpty()`, `contains(v)`; mutating (requires `var`): `insert(v)`, `remove(v)`, `clear()`.
- Mutable `var` class properties of type `[T]`, `Dict<K, V>`, or `Set<T>` are lowered to `NSMutableArray *`, `NSMutableDictionary *`, and `NSMutableSet *` respectively.
- Mutating collection method restrictions apply only to `[T]` and `Dict<K, V>` receivers (centralized in `internal/analyzer/builtins.go`); user-defined `class`/`object` methods named `clear`, `append`, etc. are unaffected.
- Out-of-bounds/nil accesses are bounds-checked and return safe defaults (`0`/`nil`) rather than crashing.

### 10.4 Error Propagation (`try`), Discard (`_`), and Optional C Pointers (`@cPtr<T>?`)
- **Discard binding (`let _ = expr;`):** Evaluates `expr` as `(void)(expr);` without introducing a `_` variable, allowing multiple discards in the same scope.
- **Error propagation (`try expr` & `else err { ... }`):**
  - Inside a function returning a 2-tuple `(_, NSError?)`, `try expr` works both as a statement (`let v = try expr;`, `let _ = try expr;`, `try expr;`, `return try expr;`) **and in arbitrary sub-expressions** (`foo(try a(), try b())`, `(try a()) + (try b())`) via automatic statement hoisting with early `(zero, err)` return.
  - Outside `(_, NSError?)` functions, use `else err { ... }` to handle and exit on error inline:
    ```owift
    let text = readFile(path) else err {
        print("failed: ${err}");
        return "";
    };
    ```
- **Error Taint Analysis (`E4001`):** Force-unwrapping (`val!`) the first element of a `(T?, NSError?)` tuple before checking `err` (`if err == nil` / `if err != nil { return; }`) emits diagnostic code `E4001`.
- **Flow-sensitive optional narrowing:** After `if x != nil { ... }` or `guard x != nil else { return; }`, **both** reference/pointer optionals (`String?`, classes, `[T]?`, `Dict<K, V>?`, `Set<T>?`, `NSError?`, `@cPtr<T>?`) **and** tagged value optionals (`i64?`, `bool?`, POD `object?`, `enum?`) are automatically narrowed to `T` within the guarded scope. Tagged value optional `== nil` / `!= nil` comparisons lower to `!(x).has_value` / `(x).has_value`.
- **Optional C pointers (`@cPtr<T>?`):** Lowered directly to nullable C pointers (`T *`, never wrapped in tagged optional structs or marked `__strong`). Dereferencing (`*p`) requires unwrapping via `if let p = optPtr` or `guard let p = optPtr`.
- **Fixed-size C stack buffers (`@cArray<T, N>`):** Lowered to guarded value-type structs `typedef struct { T data[N]; } _ow_carray_<T>_<N>;`, always zero-initialized (`{ 0 }`), and restricted to non-ARC POD element types with positive compile-time length `N`. Supports `.count`, `.ptr` (`@cPtr<T>`), `.asCStr()` (`@cStr`), and `buf[i]` read/write.

### 10.5 Standard Library (`std.*`, Auto-Resolved)
No `owift.toml` dependency entry is required; import directly in single files or projects:

| Module | Key Exports | Foundation Backing |
| :--- | :--- | :--- |
| `std.path` | `join`, `base`, `dir`, `ext`, `stem`, `clean`, `isAbs` | `NSString` path APIs |
| `std.fs` | `exists`, `isDir`, `isFile`, `readText`, `writeText`, `mkdir`, `remove`, `move`, `copy`, `listDir`, `cwd`, `env` | `NSFileManager`, `NSProcessInfo` |
| `std.json` | `JsonKind`, `JsonValue`, `parse`, `stringify`, `parseDict`, `stringifyDict`, `fromString`/`fromInt`/`fromFloat`/`fromBool`, `nullValue`, `emptyObject`/`emptyArray`, `set`, `push` | Pure Owift (0 `@objc`) |
| `std.regex` | `Regex`, `RegexMatch`, `compile`, `isMatch`, `find`, `findAll`, `replaceAll` | `NSRegularExpression` |
| `std.process` | `ProcessResult`, `run`, `runShell`, `pid`, `processArgs` | `NSTask`, `NSProcessInfo` |
| `std.http` | `HttpResponse`, `request`, `get`, `post` | `NSURLSession` (macOS 10.9+) |
| `std.cf` | `CFHandle`, `wrapOwned`, `release`, `borrowString`, `takeString`, `takeDict`, `readI32`/`readI64`/`readF64`/`readBool` | CoreFoundation safe bridge |
| `std.rt` | `Arena4K`, `RingBufferF32`, `FixedString64` | Pure Owift (`@noarc`, `@cArray`) |
| `std.strbuf` | `StringBuilder`, `builder` (`append`, `appendLine`, `appendCode`, `toString`, `clear`) | `NSMutableString` (O(n)) |

> All `std.*` modules above are also embedded into the `owift` binary via `//go:embed` (`internal/stdlib`) as a fallback when `OWIFT_HOME`/`libs/` is absent.

---

## 11. Cocoa Bridge, Tooling (`owift lsp`, `owift fmt`) & Diagnostics

- **Language Server (`owift lsp`):** Standard LSP 3.17 JSON-RPC 2.0 server over stdio supporting real-time diagnostics on unsaved buffers, Quick Fixes (trailing `;`, C bitwise ops, missing `override`, `[:]`), Hover, Go to Definition, context-aware Completion (modules, generics, `std.*`, Cocoa bridge), and Document Formatting. Integrated into `editors/vscode-owift/` (`owift.enableLSP`).
- **Code Formatter (`owift fmt`):** Idempotent 4-space canonical formatter (`owift fmt [--check | --stdout] [paths...]`) preserving comments and `@objc { ... }` blocks, and wired to LSP `textDocument/formatting`.

- **Frontend Static Type Checker (`owift check`):**
  - Enforces `let`/`var` initialization & assignment types, `return` type matching (and missing `return` paths on non-`void` functions/closures), `bool` conditions on `if`/`while`, call arity & argument types, non-optional `nil` / un-unwrapped `T?` rejection, unary/binary operator operand types, undefined identifier/function checks, and `enum` `switch` exhaustiveness.
  - Preserves contextual literal inference (`let f: f32 = 4 / 3;`, `let m: Mode = .idle;`) and gradual typing for unbridged Cocoa APIs.
- **Cocoa Bridge & Version Guards:**
  - Classes/methods registered in `.bridgesupport` / `internal/bridge/builtins.go` (e.g. `NSApplication.sharedApplication()`, `NSWindow(...)`, `NSButton(...)`, `NSTextField(...)`, `win.setTitle(...)`, `@sel(onClick:)`) can be called directly in pure Owift syntax. Unbridged APIs can be wrapped in `@objc { ... }`.
  - **Compile-time `IntroducedIn` guard:** Calling a bridged Cocoa class or instance method whose `IntroducedIn` version exceeds both `macos_min` and any enclosing `if @available(macOS X.Y)` guard emits a compile-time error with a hint to guard or raise `macos_min`.
  - **`override` & protocol inheritance:** `override` checks walk both Cocoa superclass chains and inherited protocol chains (`ProtocolInfo.Inherits`).
  - **Package self-import:** Standalone `owift check` / `owift build` / `owift test` runs resolve `import <pkg_name>.<mod>` against the current project's `src/` modules using `[package] name` from `owift.toml`. Local variables shadow module names when resolving member calls.
- **Core Shared Framework Packages (`libs/core/`):**
  - `cocoa_ui` (AppKit 10.9+ baseline, `app.on_main`, `AppWindow` lifecycle, `Label`/`Button`/`TextField`/`Checkbox`/`Slider`/`ImageView`, `dialog.ow`, `layout.ow`, `compat.ow` `@available` helpers)
  - `owift_math` (`Accelerate` / `math.h` / `vDSP`: `vsmul`, `vadd`, `maxmgv`, `dotpr`, `vclr`, `conv`, `vsma`), `owift_audio` (`AudioToolbox`, `CoreAudio`, `CoreMIDI`), `owift_net` (`Network.framework` 10.14+ & POSIX 10.9+ fallback), `owift_gfx` (`CoreGraphics`, `CoreImage`, `ImageIO`), `owift_sec` (`Security`), `owift_metal` (`Metal` 10.11+), `owift_io` (`IOKit`).
- **Diagnostic Origin Tags & Structured Codes:** Clang errors are mapped back to `.ow` positions via in-memory Source Map (no `#line` directives) and tagged as:
  - `[owift:objc-raw]`: Error inside user `@objc { ... }` block
  - `[owift:ffi-mismatch]`: `extern "C"` signature mismatch
  - `[owift:internal-bug]`: Codegen/Clang mismatch in generated `.m`
  - `[owift:objc-linker]`: Missing framework or C library in `owift.toml`
- **Structured Owift diagnostic codes (`internal/diagnostic/codes.go`):**
  - `E1001`/`E1002`: Lexer & parser errors
  - `E2001`: Type, optional, and generic protocol constraint errors
  - `E3001`/`E3002`: Scope & immutability errors
  - `E4001`: Unchecked error taint (`val!` before checking `err`)
  - `E5001`/`E5002`: `@noarc` & pure POD `object` violations
  - `E6001`/`E6002`: Module & visibility errors
  - `W2001`: Unused `(T?, NSError?)` error tuple return value
  - `W2002`: Unreachable `default:` branch in an exhaustive `enum` `switch`
  - `W2003`: Large pure POD `object` (`> 64B` estimated) passed by value (consider `inout`)

---

## 12. Concurrency & Callback Capture Safety Model (v1.0 Baseline)

Because Owift targets **macOS 10.9 Mavericks+** with Objective-C ARC and zero external runtime, v1.0 adopts a **GCD-first, explicit-boundary concurrency model** (compiler-synthesized `async`/`await` coroutines are deferred post-v1.0):

1. **Non-escaping guarantees (`inout` & `@cSlice<T>`):** Parameters marked `inout` and values of type `@cSlice<T>` cannot be captured by closures, preventing dangling stack pointers across async GCD or Cocoa callbacks.
2. **ARC capture lists:** Use `[weak self]` or `[unowned self]` on escaping callbacks (`Button.onClick`, `TcpClient.on_receive`, GCD blocks) to avoid retain cycles.
3. **Real-time `@noarc` ↔ UI thread handoff:**
   - Real-time audio/DSP callbacks (`@noarc`, `@cFn`) must operate strictly on pure POD `object` state, `@cPtr<T>`, `@cSlice<T>`, `b"..."`, and `@effect(none)` `extern "C"` functions.
   - Any UI update triggered from a background queue or worker thread must marshal back to the main thread via `cocoa_ui.app.on_main(() -> void { ... })`.
4. **Shared mutable state:** Passing pure POD `object` values across threads copies by value (no shared ARC refcount traffic). When sharing `class` instances across GCD queues, ownership and synchronization remain the caller's responsibility via `dispatch_queue_t` or `NSLock` (wrapped in `@objc` helpers where needed).

---

## 13. Module Alias Rules (`import ... as ...`, Consolidated from `Owift-Module-Alias-Spec.md`)

- **File = Module (no `namespace` keyword):** Each `.ow` file is a module; directories form the module path (`src/audio/dsp.ow` → `import audio.dsp`).
- **Aliases apply to modules only:** Function, type, and variable aliases are forbidden. Disallowed forms include `import math_util.add as plus`, `import a, b`, `using ...`, `import *`, and symbol-level `import math_util.add`.
- **Naming & length rules:**
  - Recommended casing: modules/aliases `snake_case`, types `UpperCamelCase`, variables `lowerCamelCase`.
  - Alias length must be **≥ 2 characters** (`import audio.dsp as d` is an error).
  - By convention, default to the final path segment (e.g. `import audio.processing.dsp_filter as dsp_filter`).
- **File scope & collision rules:**
  - An alias is valid only within the file declaring it, cannot be reassigned or redeclared, and acts like a reserved identifier in that file.
  - Declaring a variable, function, or type with the same name as a file-local alias is a compile error.
  - Duplicate aliases in the same file are errors.
- **Dot (`X.Y`) resolution order:** `1. Module alias / module name` → `2. Type name (static member)` → `3. Variable (instance member)` → otherwise compile error.
- **Usage guidelines:** Omit `as` when the module path is already short (≤ 2 segments) or used only 1–2 times. Use `as` when the path is ≥ 3 segments or called frequently (≥ 5 times) in a file; never mix alias and full module path for the same module in one file.
- **Codegen & external `[dependencies]`:** Aliases exist only at compile time and never appear in generated C symbols or headers (`dsp.render()` → `_ow_audio_dsp_render(...)`). Dependency packages under `owift.toml` `[dependencies]` normalize `src/` files as `<pkg_name>.<mod>` (e.g. `cocoa_ui.controls` → module `cocoa_ui_controls`).
- **Standard alias error messages:**
  - Duplicate alias: `alias 'dsp' is already declared in this file`
  - Collision: `name 'dsp' conflicts with module alias 'dsp'`
  - Too short: `module alias must be at least 2 characters`
  - Missing module: `module 'audio.dsp' not found`
  - Forbidden syntax: `function alias is not supported; alias is only allowed for modules`

---

## 14. Cocoa Wrapper & macOS Version Compatibility (`cocoa_ui`, Consolidated from `CocoaSpec.md`)

- **macOS fragmentation handling (4 strategies):**
  1. **Baseline-First (10.9+):** Prefer stable macOS 10.9+ APIs inside wrappers (e.g. `[[NSButton alloc] initWithFrame:]` + setters rather than 10.12+ convenience constructors; abstract style masks such as `NSTitledWindowMask` / `NSWindowStyleMaskTitled`).
  2. **Compile-time `IntroducedIn` guard:** `internal/bridge/resolver.go` + analyzer reject unguarded Cocoa calls newer than `macos_min`, paired with Clang `-Wunguarded-availability`.
  3. **Runtime `@available` encapsulation:** Wrap OS-specific features (dark mode, SF Symbols, appearance) inside `cocoa_ui/src/compat.ow` using `if @available(macOS X.Y)` with safe no-op/fallback paths on older macOS.
  4. **Decoupled package distribution:** Ship `cocoa_ui` as a standalone package under `libs/core/cocoa_ui/` referenced via `[dependencies]` (keeping the compiler binary minimal).
- **Mandatory ARC & thread-safety guarantees:**
  1. `AppWindow` constructors must call `setReleasedWhenClosed(false)` to prevent ARC double-release crashes.
  2. `App` retains strong references to its `delegate` and active `windows` list so they survive local scope exit.
  3. Single-window apps default to `applicationShouldTerminateAfterLastWindowClosed = true` (configurable via `run_with_options`).
  4. Background / `@noarc` threads must marshal UI mutations to the main thread via `cocoa_ui.app.on_main(() -> void { ... })`.
- **`cocoa_ui` module layout:** `app.ow` (`App`, `run_app`, `on_main`, `Timer`), `window.ow` (`AppWindow`), `controls.ow` (`Label`, `Button`, `TextField`, `Checkbox`, `Slider`, `ImageView`, `ProgressBar`, `PopupButton`, `TextView`), `dialog.ow` (`open_file`, `open_directory`, `save_file`, `alert`, `confirm`), `layout.ow` (`VStack`, `HStack`), `compat.ow` (`macos_at_least`, `is_dark_mode`, `apply_window_appearance`, `system_symbol_image`), `clipboard.ow`, `menu.ow`.
