<p align="center">
  <img src="assets/owl_icon.png" alt="Owift Owl Icon" width="120" />
</p>

<h1 align="center">Owift (v0.3.0)</h1>

<p align="center">
  <strong>Swift-style syntax transpiled to pure Objective-C (<code>.h</code>/<code>.m</code>) and C</strong><br />
  Targeting macOS 10.9 Mavericks through modern macOS with <code>-fobjc-arc</code>, real-time <code>@noarc</code> DSP boundaries, and zero external Go dependencies.
</p>

---

## Overview

**Owift** is a statically-checked language and transpiler written in Go (`go 1.19+`, standard library only) that compiles Swift-like `.ow` source files into clean Objective-C / C code built with Apple Clang.

It is designed for writing native macOS CLI tools, AppKit GUI apps, and lock-free/ARC-free real-time audio/DSP kernels in one cohesive language.

### Key Features

- **Clean & Predictable Syntax:** Explicit semicolons (`;`), keyword bitwise operators (`bitand`, `bitor`, `xor`, `bitnot`, `shl`, `shr`), 10-level Pratt parser, and no ambiguous trailing closures or ternary operators.
- **POD `object` vs ARC `class` & `protocol`:**
  - `object`: 100% pure Plain Old Data C `struct` value types with `Vec2()`, `Vec2(x: 1.0, y: 2.0)`, `Vec2(1.0, 2.0)` constructors and `mutating fn` support.
  - `class` & `protocol`: Single inheritance (`override`, `super.init()`, `deinit`), explicit protocol conformance, and Cocoa delegates (`NSApplicationDelegate`).
- **Real-Time `@noarc` Boundaries:** Compile-time enforcement banning ARC allocations, `String`, collections, `@objc`, and `defer` inside `@noarc` functions and `object` methods — guaranteeing zero `objc_retain`/`objc_release`/`objc_msgSend` symbols in DSP object files.
- **Built-in Safe Standard Primitives (no `@objc` needed):**
  - **Canonical `void` Type:** Lowercase `void` is the canonical empty return type (with `Void` retained as a soft alias for compatibility), matching `i8`–`i64`, `f32`/`f64`, and `bool`.
  - **Strings:** `+`, `==`, `!=`, `${expr:spec}` 64-bit safe interpolation, `length()`, `slice()`, `split()`, `replace()`, `trim()`, `toInt() -> i64?`, `toFloat() -> f64?`.
  - **Collections:** `[T]` and `Dict<K, V>` with bounds/nil-safe `isEmpty`, `contains`, `first`, `last`, `append`, `pop`, `removeAt`, `insert`, `clear`, `join`, `has`, `remove`, `keys`, `values`, plus `var` in-place mutability checks.
  - **CLI & File I/O / Error Helpers:** `args() -> [String]`, `readFile(path) -> (String?, NSError?)`, `writeFile(path, text) -> (bool, NSError?)`, `fileExists(path) -> bool`, `isDirectory(path) -> bool`, `isRegularFile(path) -> bool`, `makeError(domain, code, msg) -> NSError`.
  - **Pure C Math & Timing (`@noarc`-compatible):** `min`, `max`, `abs`, `clamp`, `nowMs`, `sleepMs`.
- **Auto-Resolved `std.*` Standard Library:** Import `std.path`, `std.fs`, `std.json`, `std.regex`, `std.process`, `std.http`, `std.cf`, `std.rt`, `std.strbuf`, `std.time`, `std.encoding`, `std.log`, and `std.args` directly in single-file or project mode without declaring `[dependencies]` in `owift.toml`.
- **Bundled macOS Vendor Libraries (`libs/vendor/`):** `clap` (CLAP 1.2.11 host/plugin wrapper), `miniaudio` (audio decoding/WAV), `stb` (`stb_image`/`stb_image_write`), and `cjson` (ANSI C JSON) are pre-bundled in the repo and `.pkg` installer with automatic `[c_libs]` path merging. Keep them **opt-in** in `[dependencies]` (avoid enabling unused ones, especially `miniaudio`, to prevent unnecessary compilation and linking).
- **Modern Control Flow, Generics & Tagged Enums:**
  - `guard let` / `guard cond` early exits.
  - `switch` with compile-time `enum` exhaustiveness checking (including `String` switches and associated-value tagged-union `enum`s).
  - User-defined generics (`object<T>`, `fn<T>`, `@noarc fn<T>`) with 0-overhead C monomorphization.
- **Built-in Developer Tooling:** `owift test` runner, `owift fmt` canonical 4-space formatter (`--check` / `--stdout`), and `owift lsp` (LSP 3.17 stdio server wired into VS Code).
- **Tuple Returns & Value Optionals:** Native C `struct` tuple returns (`_ow_tuple_*`) even when containing ARC objects, plus stack-allocated tagged optionals (`_ow_opt_*`) usable with `if let`, `??`, and `!`.
- **Cocoa Bridge, Availability Guards & `.app` Bundling:** `.bridgesupport` XML + `builtins.go` Cocoa mapping, compile-time `IntroducedIn` version-guard diagnostics, `if @available(macOS X.Y)` (and `(macOS X.Y, *)`) runtime checks, `@objc { ... }` raw blocks with `${val}` substitution, `owift build --app` macOS bundle packager with built-in Owl icon, and in-memory Source Map diagnostics (`^~~~`) without `#line` directives.
- **Typed C Pointers & Zero-Overhead Interop:** `@cPtr<T>`, `@cSlice<T>`, `inout`/`&`, address-of `&state` inference to `@cPtr`/`@cPtr<T>`, and `(*ptr).field` dereferencing for clean `@noarc` C/DSP callbacks without `@objc`.

---

## Quick Start

### Prerequisites

- **macOS 12+** host (for building the Go transpiler)
- **Go 1.19+**
- **Xcode / Command Line Tools** (Apple Clang at `/usr/bin/clang`)
- *Target binaries* compiled by `owift` support **macOS 10.9+** (`x86_64`), **macOS 11.0+** (`arm64`), or `universal` (`lipo`).

### Build the Transpiler

```bash
git clone https://github.com/Seokju71/owift.git
cd owift
make build     # outputs bin/owift
make test      # runs all unit and Clang end-to-end tests
```

### Create and Run an Owift Project

```bash
mkdir hello_owift && cd hello_owift
/path/to/owift/bin/owift init
./run.sh
```

Other useful CLI commands:

```bash
owift new my_tool                  # create a standalone .ow file
owift check src/main.ow            # fast frontend type/safety check (no Clang)
owift run -- arg1 arg2             # pass CLI arguments to args()
owift test                         # discover and run fn test...() -> void
owift fmt [--check | --stdout]     # format .ow files (4-space canonical style)
owift lsp                          # start LSP 3.17 server over stdio
owift build --release              # emit binary to ./dist/<name>
owift build --app                  # package as macOS ./<AppName>.app
owift install                      # install owift binary and std libs to /usr/local/owift
owift version                      # show owift, Apple Clang, and SDK info

# Override macos_min globally (apps, single files, and standalone libraries)
OWIFT_MACOS_MIN=10.14 owift build
OWIFT_MACOS_MIN=10.14 owift test libs/core/cocoa_ui
```

---

## Example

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

@noarc fn gain_stage*(sample: f32) -> f32 {
    return clamp(sample * (1.5 as f32), -1.0 as f32, 1.0 as f32);
}

fn main() -> void {
    var v = Vec2(x: 3.0, y: 4.0);
    v.translate(1.0, 2.0);

    let parsed = "42".toInt() ?? 0;
    let clipped = gain_stage(-0.9 as f32);
    print("lenSq=${v.lengthSq():.1f}, parsed=${parsed}, dsp=${clipped:.2f}");
}
```

---

## Repository Structure

| Path | Description |
| :--- | :--- |
| `cmd/owift/` | CLI entrypoint (`init`, `new`, `check`, `build`, `run`, `test`, `fmt`, `lsp`, `clean`, `install`, `version`) and embedded templates |
| `compiler/owiftc/` | Self-hosted native Owift compiler (`0.3.0-selfhosted`, no Go runtime; Stage 0 → 1 → 2 → 3 verified) |
| `internal/` | Lexer, Pratt parser, `.bridgesupport` resolver, semantic analyzer (incl. generics), Obj-C/C codegen, `owiftfmt`, LSP server, Clang driver, `.app` bundler |
| `libs/` | 3-tier shared libraries: `core/` (`std`, `cocoa_ui`, `owift_db`, `owift_math`, `owift_audio`, `owift_net`, `owift_gfx`, `owift_sec`, `owift_metal`, `owift_io`), `vendor/` (`clap`, `miniaudio`, `stb`, `cjson`), `user/` (personal shared libs) |
| `doc/` | Categorized documentation ([index](doc/README.md)): `manual/`, `spec/`, `roadmap/`, `improvements/`, `archive/` |
| `examples/` | Sample projects (`dsp_core`, `algo_stress`, `gui_app`, `counter_app`, `profile_window`, `edge_cases`, `audio_demo`, `gfx_demo`, `io_demo`, `metal_demo`, `net_demo`, `sec_demo`) |
| `editors/` | VS Code extension (`owift-0.3.0.vsix` / `vscode-owift` with LSP client) and TextMate bundle (`Owift.tmbundle`) |
| `testdata/` | Verification spikes and end-to-end test fixtures |

---

## Documentation

- [doc/README.md](doc/README.md) — Categorized documentation index with implemented (`[x]`) / planned (`[ ]`) checklist
- **User Manuals (`doc/manual/`):**
  - [doc/manual/MANUAL.md](doc/manual/MANUAL.md) — Language syntax, built-in APIs, CLI usage, and AI coding guide
  - [doc/manual/CORE_LIBS.md](doc/manual/CORE_LIBS.md) — `libs/core/` standard library (`std.*`) and framework wrapper API reference (v0.3.0)
  - [doc/manual/WRAPPING_GUIDE.md](doc/manual/WRAPPING_GUIDE.md) — Beginner-friendly guide to wrapping macOS frameworks and C libraries
- **AI Specifications (`doc/spec/`):**
  - [doc/spec/owift-SPEC.md](doc/spec/owift-SPEC.md) — Complete, implementation-verified language specification
  - [doc/spec/Owift-Module-Alias-Spec.md](doc/spec/Owift-Module-Alias-Spec.md) — Module alias (`import ... as ...`) specification (v1.0)
  - [doc/spec/CocoaSpec.md](doc/spec/CocoaSpec.md) — Cocoa (`cocoa_ui`) wrapper architecture, P0–P3 roadmap, and macOS 10.9+ compatibility verification
- **Development Roadmaps (`doc/roadmap/`):**
  - [doc/roadmap/IMPROVEMENTS.md](doc/roadmap/IMPROVEMENTS.md) — Completed milestones (P0–P4) and P5 roadmap
  - [doc/roadmap/LanguageCompletenessPlan.md](doc/roadmap/LanguageCompletenessPlan.md) — Language completeness plan (P0–P4 done, P5 planned)
  - [doc/roadmap/SelfHostingPlan.md](doc/roadmap/SelfHostingPlan.md) — Self-hosting compiler (`owiftc`) bootstrap plan (Phase 0–7 & Stage 2 → Stage 3 self-compilation achieved!)
  - [doc/roadmap/FrameworkWrapperPlan.md](doc/roadmap/FrameworkWrapperPlan.md) — Non-Cocoa macOS framework wrappers (`owift_audio`, `owift_net`, `owift_gfx`, `owift_sec`, `owift_metal`, `owift_io`, `owift_math`)
- **Improvements & Notes (`doc/improvements/`):**
  - [doc/improvements/Owift-Improvement-Ideas.md](doc/improvements/Owift-Improvement-Ideas.md) — Improvement ideas inspired by Topaz, Dmin, and Pawift
  - [doc/improvements/SPEC_NOTES.md](doc/improvements/SPEC_NOTES.md) — v0.2.5 implementation notes and improvement candidates
- **Archive (`doc/archive/`):**
  - [doc/archive/Owift-Roadmap.md](doc/archive/Owift-Roadmap.md) — Completed Stage 0–4 initial implementation roadmap
  - [doc/archive/Owift-V0-2-5.md](doc/archive/Owift-V0-2-5.md) — Historical v0.2.5 architecture and language specification

## License

See [LICENSE](LICENSE).
