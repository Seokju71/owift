# Owift 향후 개선 로드맵 (`doc/IMPROVEMENTS.md`)

> **현재 버전 / 기준 시점:** **v0.3.0** (`v0.2.5` 대비 P0~P4 완료: `try`/`return try`, `@cPtr<T>?`, `Set<T>`, 고차 메서드, 흐름 기반 옵셔널 좁히기, `objc_gen.go` 분할, `std` 순수 Owift화 `@objc` 55→9, `cocoa_ui` `@objc` 37→21)  
> **목적:** P0 핵심 언어 신뢰성 항목 완료 이후, 실용 베타/1.0 수준(85%+)으로 끌어올리기 위한 P1/P2 기술 백로그를 정리합니다.

---

## P0 — 핵심 언어 신뢰성 (우선순위 최상)

### 1. 프론트엔드 표현식 타입 체커 강화 — ✅ 완료 (Phase 1 & 2)
- **구현 내역 (`internal/analyzer/types.go`, `internal/analyzer/checker.go`):**
  - Phase 1: 변수/상수 선언 및 대입 타입 일치, `return` 타입 일치 (`void` vs 비-`void`, `Void` 별칭 허용), `if`/`while` 조건식 `bool` 검사, 함수·메서드·생성자·내장 함수 인자 개수(arity) 및 타입 일치, 비옵셔널 `nil` 및 미언래핑 `T?` 차단
  - Phase 2: 단항/이항 연산자 피연산자 타입 검사, 미선언 변수/함수 검사, 비-`void` 함수·클로저의 모든 분기 `return` 누락 검사
  - 단위 테스트(`TestAnalyzerPhase1TypeChecks`, `TestAnalyzerPhase2Checks`) 및 전체 예제(`gui_app`, `counter_app`, `dsp_core`, `edge_cases`, `algo_stress`) 통과 확인.

### 2. `switch` 문 및 `enum` 완전성(Exhaustiveness) 검사 — ✅ 완료
- **구현 내역:**
  - `switch` / `default` 하드 키워드, `SwitchStmt` / `SwitchCase` / `EnumShorthandExpr`(`.idle`) AST 및 파서 추가
  - `enum` `switch` 완전성(Exhaustiveness) 검사, 중복 `case`/`default` 차단, 미존재 케이스 차단, 패턴 타입 검사, `return` 경로 분석 연동
  - 코드 생성: 정수/`enum`/`bool`은 네이티브 C `switch` (암묵적 fallthrough 금지, 자동 `break;` 및 스코프 격리), `String`은 `_ow_str_eq` 기반 `if / else if / else` 체인 생성, 다중 패턴(`case .a, .b:`) 및 `Enum.case` / `.case` 축약형 지원
  - 단위 테스트(`TestAnalyzerSwitchAndEnumExhaustiveness`) 및 E2E 컴파일·실행 테스트(`TestSwitchEnumIntStringEndToEnd`) 통과 확인.

### 3. 내장 테스트 러너 (`owift test`) — ✅ 완료
- **구현 내역:**
  - `owift test [--verbose] [path]` CLI 명령 추가 (`cmd/owift/test_cmd.go`)
  - 프로젝트 모드(`*_test.ow` 자동 수집 + `src/` 모듈 및 `[dependencies]` 링크, 일반 빌드에서는 `*_test.ow` 자동 제외) 및 단일 파일 모드(`owift test foo_test.ow`) 지원
  - 파라미터 없는 `void` 함수(`fn test...() -> void`, `Void` 별칭 허용) 자동 수집 및 테스트 하네스(`codegen.GenerateTestRunner`) 생성
  - 내장 `assert(cond [, msg])`, `assertEq(a, b [, msg])` 정적 타입 검사 및 코드 생성 지원 (테스트 실패 시 파일·라인·메시지 출력 및 non-zero 종료 코드 반환)
  - Clang 헤더 검색을 `-iquote`로 개선해 `math.ow` 등 C 표준 헤더 동명 모듈 충돌 방지
  - E2E 테스트(`TestOwiftTestRunnerPassAndFail`) 통과 확인.

---

## P1 — 언어 표현력 및 표준 라이브러리 확장

### 4. 사용자 정의 제네릭 (`object`, `fn`) — ✅ 완료
- **구현 내역:**
  - `internal/ast/ast.go`, `internal/parser/parser.go`, `internal/lexer/lexer.go`: `object Name*<T, U>`, `fn name*<T>(...)` / `@noarc fn name*<T>(...)`, `Type<A, B>` 타입 인자, `callee<A, B>(...)` 제네릭 호출 파싱 및 중첩 제네릭(`Box<Pair<i64, f32>>`) `>>` 토큰 처리, `class Foo<T>` 명시적 차단
  - `internal/analyzer/generics.go`, `internal/analyzer/checker.go`, `internal/analyzer/types.go`: 제네릭 타입 파라미터 스코프, 타입 치환(`SubstituteType`), 호출부 타입 인자 추론(`swap(&a, &b)`), POD `object<T>` / `@noarc fn<T>`의 ARC 타입 인자 차단, 전이적 인스턴스화 수집(`expandTransitiveGenerics`)
  - `internal/codegen/generics.go`, `internal/codegen/objc_gen.go`: 구체 타입별 0-overhead C 단형화(`_ow_<mod>_<Name>_<T1>_<T2>`, `#ifndef _OW_MONO_...` 가드, `static inline` 메서드/함수), 크로스 모듈 및 호출자 로컬 타입 인자(`util.Box<Point>`) 지원
  - 단위 테스트(`TestAnalyzerGenericsValidAndNegative`) 및 멀티모듈 E2E 테스트(`TestGenericsMonomorphizationEndToEnd`) 통과 확인.

### 5. 에러 전파 문법 개선 (`try` / `?` 또는 `guard let`) — 🟡 1단계 완료 (`guard let` / `guard cond`)
- **1단계 구현 완료 (`guard let` + `guard cond`):**
  - `internal/token/token.go`: `GUARD` (`guard`) 키워드 추가
  - `internal/ast/ast.go`, `internal/parser/parser.go`: `GuardStmt` AST 및 `parseGuardStmt` 추가 (`guard let x = opt else { ... }`, `guard cond else { ... }`)
  - `internal/analyzer/types.go`, `internal/analyzer/checker.go`: `blockAlwaysExits`로 `else` 블록 탈출(`return`/`break`/`continue`) 강제, `else` 스코프 이후에 언래핑 변수 바인딩, 비옵셔널/`bool` 외 조건식 차단
  - `internal/codegen/objc_gen.go`: 값 타입 옵셔널(`.has_value`) 및 참조/ARC 옵셔널(`== nil`), `guard cond` 코드 생성
  - 단위 테스트(`TestAnalyzerGuardStmt`) 및 E2E 테스트(`TestGuardLetAndCondEndToEnd`), `go test ./...` 전체 통과 확인
- **후속 검토 항목 (필요 시 확장):**
  - `(T?, NSError?)` 반환 함수에 대한 조기 에러 반환 축약 문법(`try` 등)
  - `@cPtr<T>?` 옵셔널 포인터 또는 `nil` 체크 강제 린트 규칙

### 6. 표준 라이브러리(`libs/std` 또는 내장 모듈) 확충 — ✅ 완료
- **구현 내역:**
  - `cmd/owift/main.go` (`resolveStdImports`), `cmd/owift/test_cmd.go`: `owift.toml` 의존성 설정 없이 단일 파일 및 프로젝트/테스트(`owift test`)에서 `import std.*` 자동 해석 지원 (`$OWIFT_HOME/libs`, `<exe>/../libs`, `~/.owift/libs`, `./libs`)
  - `libs/core/std/` (`owift.toml` + `src/*.ow`) 6개 핵심 모듈 구현:
    - `std.path`: `join`, `base`, `dir`, `ext`, `stem`, `clean`, `isAbs`
    - `std.fs`: `exists`, `isDir`, `isFile`, `readText`, `writeText`, `mkdir`, `remove`, `move`, `copy`, `listDir`, `cwd`, `env`
    - `std.json`: 순수 Owift 재귀 하강 파서/직렬화기 (`0 @objc`), `enum JsonKind`, `JsonValue` (`parse`, `stringify`, `parseDict`, `stringifyDict`, `fromString`/`fromInt`/`fromFloat`/`fromBool`, `nullValue`, `emptyObject`/`emptyArray`, `set`, `push`, `get`, `at`, `keys`)
    - `std.regex`: `NSRegularExpression` 기반 `Regex` / `RegexMatch` (`compile`, `isMatch`, `find`, `findAll`, `replaceAll`)
    - `std.process`: `NSTask` 기반 `ProcessResult` (`run`, `runShell`, `pid`, `processArgs`)
    - `std.http`: `NSURLSession` 기반 동기 HTTP (`HttpResponse`, `request`, `get`, `post`)
  - 코드젠 보완 (`internal/codegen/objc_gen.go`): 크로스 모듈 `class` 반환 타입(`Optional`/`Array`/`Dict`/`Tuple`) 모듈 한정(`qualifyTypeInModule`) 및 값 타입 옵셔널 반환 래핑(`emitExprExpected`)
  - E2E 테스트(`TestStdLibEndToEnd`) 통과 확인.

### 7. `import` 세미콜론 공식 규칙 확정 (`SPEC_NOTES.md` #5) — ✅ 완료
- **구현 내역:** `import` 문은 세미콜론 생략을 공식 권장 스타일로 확정하고 기존 호환성을 위해 `;` 유무 모두 허용(`import a.b` / `import a.b;`)하도록 `doc/owift-SPEC.md` 및 `doc/MANUAL.md`에 반영.

---

## P2 — 개발 도구 및 생태계 (DX)

### 8. Owift Language Server (`owift lsp`) — ✅ 완료
- **구현 내역 (`internal/lsp/`, `cmd/owift/main.go`, `editors/vscode-owift/`):**
  1. **실시간 진단(Diagnostics):** 표준 LSP 3.17 JSON-RPC 2.0(stdio) 서버로 `didOpen`/`didChange`/`didSave` 시 저장 전 버퍼까지 `parser` + `analyzer`로 즉시 분석해 `publishDiagnostics` 전송 (`std.*` 및 `[dependencies]` 포함)
  2. **Quick Fix (`textDocument/codeAction`):** 블록 뒤 세미콜론(`;`) 제거, 금지된 C 비트 연산자(`&`/`|`/`^`/`~`/`<<`/`>>`) 자동 치환, 누락된 `override` 추가, `[:]` → `Dict<String, String>{}` 치환
  3. **정의 이동(Go to Definition) & 호버(Hover):** 모듈 별칭·크로스 모듈 심볼·로컬 변수/파라미터·제네릭 `object` 필드/메서드(치환된 타입 표시)·Cocoa 브리지 심볼 지원
  4. **자동완성(Completion):** `mod.`(공개 `*` 심볼), `var.`(타입별 필드·메서드·String/Array/Dict/`@cSlice`/제네릭/Cocoa 브리지), `import std.`, 일반 식별자/키워드 자동완성
  5. **VS Code 연동 (`editors/vscode-owift/`):** 외부 npm 의존성 없는 내장 stdio LSP 클라이언트 연결 (`owift.enableLSP` 설정)
  - 프로토콜 통합 테스트(`TestLSPDiagnosticsQuickFixHoverDefinitionCompletion`) 통과 확인.

### 9. 코드 포매터 (`owift fmt`) — ✅ 완료
- **구현 내역 (`internal/owiftfmt/`, `cmd/owift/fmt_cmd.go`, `internal/lsp/`):**
  - `owift fmt [--check | --stdout] [paths...]` CLI 명령 추가 (단일 파일·디렉터리 재귀 포매팅, CI용 `--check` 모드, `--stdout` 미리보기)
  - 4칸 들여쓰기, `switch` `case`/`default` 정렬, 연산자·제네릭 `<T, U>`·공개 접미사 `*`·단항 `-`/`!`/`&`·`import` 세미콜론 생략 정규화, 주석 및 `@objc { ... }` 블록 원형 보존, 멱등성(`Format(Format(x)) == Format(x)`) 보장
  - `owift lsp`에 `textDocument/formatting` 연동 및 VS Code 확장 `Format Document` 지원 추가
  - 단위 테스트(`TestFormatCanonicalAndIdempotent`) 통과 확인.

### 10. 연관값 `enum` (Tagged Union) — ✅ 완료
- **구현 내역:**
  - `internal/ast/ast.go`, `internal/parser/parser.go`: `EnumCase.Payload`, `EnumDecl.HasAssociatedValues()`, `EnumPatternExpr` AST 및 `case ok(i64);`, `case .ok(let v):`, `case Result.err(let msg):`, `case .rect(let w, let h):`, `case .err(_):` 패턴 파싱 추가
  - `internal/analyzer/checker.go`, `internal/analyzer/types.go`: 연관값 생성자 인자 개수/타입 검사, `switch` 바인딩 변수 타입 추론 및 완전성(Exhaustiveness) 검사 연동, ARC 페이로드 포함 시 POD `object`/`@noarc` 자동 차단(순수 POD 페이로드 `enum`은 `@noarc` 허용)
  - `internal/codegen/objc_gen.go`: 순수 POD `enum`은 0-overhead 태그드 C `struct`+`union`, ARC 페이로드 `enum`은 `__strong` 필드를 갖춘 ARC 안전 태그드 `struct` + `static inline` 생성자 및 `switch (tmp.tag)` 패턴 바인딩 코드 생성
  - 단위 테스트(`TestAnalyzerTaggedEnumValidAndNegative`) 및 멀티모듈 E2E 테스트(`TestTaggedEnumEndToEnd`) 통과 확인.

---

## 권장 실행 순서

| 순서 | 항목 | 기대 효과 |
| :---: | :--- | :--- |
| **1** | **P0-1. 프론트엔드 타입 체커 강화** | ✅ 완료 — `owift check` 신뢰도 급상승, Clang `[owift:internal-bug]` 제거 |
| **2** | **P0-2. `switch` 문 + `enum` 완전성 검사** | ✅ 완료 — 실전 제어 흐름/상태 머신 작성 생산성 향상 |
| **3** | **P0-3. `owift test` 내장 테스트 러너** | ✅ 완료 — Owift 자체 라이브러리(`libs/`)의 자동 회귀 테스트 기반 확보 |
| **4** | **P1-5 (1단계). `guard let` / `guard cond`** | ✅ 완료 — 옵셔널/조건 조기 탈출로 코드 중첩 대폭 감소 |
| **5** | **P1-7 + P1-6 (`import` 규칙 반영 + `libs/std` 자동 해석)** | ✅ 완료 — `@objc` 없이 `std.json`, `std.fs`, `std.path`, `std.regex`, `std.process`, `std.http` 활용 |
| **6** | **P1-4. 사용자 정의 제네릭 (POD `object`, `@noarc fn` 단형화)** | ✅ 완료 — 0-overhead 자료구조/DSP 제네릭 지원 (P1 완료!) |
| **7** | **P2-8. `owift lsp`** | ✅ 완료 — 실시간 진단·Quick Fix·Hover·Definition·Completion + VS Code 연동 |
| **8** | **P2-10. 연관값 `enum` (Tagged Union)** | ✅ 완료 — POD `struct`+`union` / ARC 안전 `struct` + `switch` 패턴 바인딩 |
| **9** | **P2-9. 코드 포매터 (`owift fmt`)** | ✅ 완료 — 4칸 표준 포매팅(`--check`/`--stdout`) + LSP/VS Code 문서 포매팅 연동 |

---

## P3 — Cocoa 호환성, 포인터 DX 및 코어 프레임워크 래퍼 (✅ 완료)

### 11. `if @available(macOS X.Y)` & `bridge` 버전 가드 — ✅ 완료
- `internal/token/token.go`, `internal/ast/ast.go`, `internal/parser/parser.go`, `internal/codegen/objc_gen.go`: `@available(macOS X.Y)` / `(macOS X.Y, *)` 문법 추가 (`if (@available(macOS X.Y, *))` 생성)
- `internal/analyzer/checker.go`: Cocoa 브릿지 `VersionGuard`(`IntroducedIn`)와 `macos_min` / `checkCtx.availVersion` 비교 후 무가드 호출 시 컴파일 타임 에러·힌트 진단 (`TestVersionGuardUnguardedErrorAndAvailablePass`)

### 12. `&state` / `(*ptr).field` 포인터 DX & 코드젠/CLI 보강 — ✅ 완료
- `parser.go`, `types.go`, `objc_gen.go`: `&state` → `@cPtr`/`@cPtr<T>` 주소 취하기 추론 및 `(*ptr).field` 포인터 역참조 지원
- 코드젠: 크로스 모듈 `extern "C"` 원시 C 이름 호출, `tuple`/`optional` `typedef` 이전 `@class` 전방 선언, `class`/`object` 메서드 튜플 반환 캐스트, `IOKit` → `<IOKit/IOKitLib.h>` 헤더 매핑
- CLI (`cmd/owift/main.go`): `[dependencies]` 소스 수집 시 `*_test.ow` 제외

### 13. `cocoa_ui` P0~P3 및 비-Cocoa 코어 프레임워크 래퍼 (`libs/core/`) — ✅ 완료
- `cocoa_ui`: `app.on_main`, `AppWindow` 수명주기/리사이즈/다중 창 유지, `Label`/`Button` 커스터마이징, `TextField`/`Checkbox`/`Slider`/`ImageView`, `dialog.ow`, `layout.ow`(`VStack`/`HStack`), `compat.ow` 런타임 `@available` 헬퍼(`macos_at_least`, `is_dark_mode`, `apply_window_appearance`, `system_symbol_image`), `-Werror=unguarded-availability` (`10.9`) 경고·에러 0건
- `owift_math`(`Accelerate`/`vDSP`), `owift_audio`(`AudioToolbox`/`CoreAudio`/`CoreMIDI`), `owift_net`(`Network` 10.14+ & POSIX 10.9+ 폴백), `owift_gfx`(`CoreGraphics`/`CoreImage`/`ImageIO`), `owift_sec`(`Security`), `owift_metal`(`Metal` 10.11+), `owift_io`(`IOKit`) 패키지 및 `examples/*_demo/` 6종 완성

---

## P4 — 언어 완성도 개선, `codegen` 분할 및 `std` 순수 Owift화 (✅ 완료)

### 14. P0/P1 버그 수정 및 Cocoa 브릿지 확장 — ✅ 완료
- `let _ = expr;` → `(void)(expr);` 다중 discard 허용 (`emit_stmt.go`)
- 타입 기반 컬렉션 변경 메서드 검사 중앙화 (`internal/analyzer/builtins.go`)
- `override`의 Cocoa 슈퍼클래스 및 상속 프로토콜 체인 재귀 탐색 (`checker.go`)
- 단독 `owift check`/`build`/`test` 패키지 self-import(`SetSelfPackage`) 및 지역 변수 모듈명 섀도잉 수정 (`resolveModuleRef`)
- `builtins.go` AppKit/Foundation 핵심 심볼 확장(`NSSlider`, `NSImageView`, `NSColor`, `NSAlert`, `NSOpenPanel`, `NSSavePanel`, `NSTextFieldCell`, `NSFileManager`, `NSJSONSerialization`, `NSData`, `NSString` 경로 메서드, `NSProcessInfo` 등) 및 `resolveBridgedMethod` 통합
- `cocoa_ui/src/controls.ow` `if @available(macOS 10.10)` 도그푸딩 (`controls.ow` `@objc` 20→4, `cocoa_ui` 전체 37→21)

### 15. 표현력·안전성 강화 및 `objc_gen.go` 모듈 분할 — ✅ 완료
- `try expr` / `return try expr;` 조기 에러 전파 (`(T?, NSError?)` / `(T, NSError?)`, 값 옵셔널 `._0.value` 자동 추출)
- `@cPtr<T>?` nullable C 포인터(`isTaggedOptional`), 흐름 기반 옵셔널 좁히기(`if x != nil`, `guard x != nil`)
- `[T].map`/`filter`/`reduce`, `Dict.mapValues`/`filter`, `Set<T>`(`NSSet`/`NSMutableSet`) 지원
- `internal/codegen/objc_gen.go`(~3,991줄) → 6개 파일 분할(`objc_gen.go`, `emit_decls.go`, `emit_stmt.go`, `emit_expr.go`, `emit_bridge.go`, `emit_collections.go`)

### 16. `std` 순수 Owift화 (`@objc` 55개 → 9개, 84% 감소) — ✅ 완료
- `std/src/json.ow` (**27→0**): 순수 Owift 재귀 하강 JSON 파서/직렬화기 (`enum JsonKind` 추가, 기존 API 호환 유지)
- `std/src/path.ow` (**7→0**): `NSString` 경로 브릿지 직접 호출
- `std/src/fs.ow` (**12→2**): `NSFileManager`/`readFile`/`writeFile`/`NSProcessInfo` 직접 호출 (`isDir`/`isFile`만 `&dirFlag` 유지)
- `std/src/process.ow` (**3→1**): `pid()`, `processArgs()` 순수 Owift화 (`run()` `@try/@catch`만 유지)
- 도그푸딩 중 컴파일러 수정: `ThrowsNSError` 자동 튜플 래핑(`emit_bridge.go`), `bridgeReturnType` `[T]`/`T?` 파싱, `String`→`NSString` 메서드 체인, 클래스 `var` 컬렉션 프로퍼티 가변 타입(`NSMutable*`), `String` 순서 비교(`<`, `<=`, `>`, `>=`)
- [owift-SPEC.md](owift-SPEC.md) 및 [LanguageCompletenessPlan.md](../LanguageCompletenessPlan.md) 동기화 완료

### 17. `@cArray<T, N>`, `std.cf` 및 `libs/core/` 래퍼 리팩터링 — ✅ 완료
- **`@cArray<T, N>` (고정 크기 C 스택 버퍼):** `token.go`, `ast.go`, `parser.go`, `analyzer/`, `codegen/`에 추가 (`typedef struct { T data[N]; }`, 기본 `{ 0 }` 초기화, `.count`/`.ptr`/`.asCStr()`, `buf[i]`, ARC 요소 금지)
- **`std.cf` (CoreFoundation 안전 브릿지 & RAII):** [cf.ow](../libs/core/std/src/cf.ow) 신규 추가 (`CFHandle` `deinit`/`dispose()`/`take()`, `wrapOwned`, `release`, `borrowString`, `takeString`, `takeDict`, `readI32`/`readI64`/`readF64`/`readBool`) 및 LSP 자동완성(`import std.cf`) 추가
- **브릿지/코드젠 보강:** `NSString.stringWithUTF8String:`, `NSOpenPanel`/`NSSavePanel.setTitle:`, `NSURL.path`, nullable 브릿지 반환 타입(`OptionalType` 변환), 비제네릭 `@cPtr`/`@cStr` nullable 처리, 클래스 `@cPtr?` `assign` 속성 수정
- **`libs/core/` 래퍼 현대화 (단일 shim + `@cArray` + `std.cf` + 브릿지 직접 호출):**
  - `cocoa_ui/src/dialog.ow` (`5→1`, `cocoa_ui` 전체 `37→17`)
  - `owift_io/src/iokit.ow` (`4→1`)
  - `owift_sec/src/keychain.ow` (`5→2`)
  - `owift_gfx/src/canvas.ow` (`7→2`, `std.cf.CFHandle` 적용) & `image.ow` (단일 shim 격리)
  - `owift_metal/src/compute.ow` (단일 shim 격리)
  - `owift_net/src/posix_tcp.ow` (`8→2`, `@cArray<i8, 4096>` 적용)
  - `owift_audio/src/midi.ow` (`4→2`, `std.cf.takeString` 적용)

---

## P5 — v1.0 마감 로드맵 (✅ 완료)

상세 체크리스트 및 완료 기준은 [LanguageCompletenessPlan.md](LanguageCompletenessPlan.md)의 **Phase 6 (P5)**를 따릅니다.

1. **문법·타입 정교화 (`P5-1`):** ✅ `try` 임의 하위 표현식(`foo(try bar())`), 값 옵셔널(`i64?` 등) 흐름 기반 좁히기, 제네릭 프로토콜 제약(`T: Proto`).
2. **`std` 세부 마감 및 내장 테스트화 (`P5-2`):** ✅ `std.json` `\uXXXX`/서로게이트 페어 디코딩(`fromCodePoint`), `std.regex` 단일 shim 축소(`@objc` 5→1, `std` 9→5), `owift test libs/core/std` (`5 passed, 0 failed`).
3. **비-Cocoa 코어 래퍼 경계 개선 (`P5-3`):** ✅ `owift_net`(`tcp.ow` 11→1), `owift_audio`(`out.ow` 7→1, `AudioUnit` 링크) 등 단일 shim 통합(전체 `@objc` 61→26) 및 6개 패키지 `owift test` PASS.
4. **동시성 모델 & 실전 앱 도그푸딩 (`P5-4`):** ✅ GCD 기반 콜백 캡처 안전성/동시성 명세([owift-SPEC.md](../spec/owift-SPEC.md) §12) 확정 및 `counter_app`(`8/8 PASS`), `gui_app`/`dsp_core`/`algo_stress`(`0 errors`) 검증 완료.
