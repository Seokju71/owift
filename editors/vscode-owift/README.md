# Owift Language Support for VS Code (v0.3.0)

Syntax highlighting (`fn`, `flags`, `unsafe`, `bitcast`, `@available`, `@cArray`, `@effect`, `guard`, `try`, `Set`, `r"..."`, `b"..."`), bracket matching, comment toggling, code snippets, LSP integration (`owift.enableLSP`), and build/run/test/format commands for Owift (`.ow`).

## Commands

- **Owift: Run** (`owift run`) — runs in the integrated `Owift` terminal (also available via the editor title Play button)
- **Owift: Build** (`owift build`) — emits binary to `./dist/<name>`
- **Owift: Build (Release)** (`owift build --release`)
- **Owift: Build & Run App** (`owift build --app` + `open <app>`)
- **Owift: Test** (`owift test`)
- **Owift: Format** (`owift fmt`)
- **Owift: Check** (`owift check`)
- **Owift: Clean** (`owift clean`)

## Environment Override

Set `OWIFT_MACOS_MIN` (e.g. `export OWIFT_MACOS_MIN=10.14`) to override `[build].macos_min` globally for apps, single files, standalone library tests, and LSP diagnostics.
