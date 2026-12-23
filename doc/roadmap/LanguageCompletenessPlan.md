# Owift 언어 완성도 개선 계획서 (`LanguageCompletenessPlan.md`)

- **작성 기준:** Owift v0.2.5+ (`d8567a1`) → **현재 버전: Owift v0.3.0**
- **관련 문서:** [CocoaSpec.md](CocoaSpec.md), [FrameworkWrapperPlan.md](FrameworkWrapperPlan.md), [doc/owift-SPEC.md](doc/owift-SPEC.md), [doc/IMPROVEMENTS.md](doc/IMPROVEMENTS.md)
- **우선순위 기준:** **이미 만들어진 코드·패키지(`libs/core/`), 예제(`examples/`), 테스트(`owift test`)에 직접적인 영향(컴파일 실패, 오탐, 워크어라운드 강제)을 주는 항목부터** 우선 해결합니다.

---

## 1. 기존 코드 영향도 매트릭스

| 순위 | 항목 | 영향 받는 기존 코드 | 현재 증상 / 워크어라운드 |
| :---: | :--- | :--- | :--- |
| **P0-1** | `let _ = expr;` 중복 바인딩 버그 | `examples/counter_app/src/cocoa_p2_test.ow` 등 모든 테스트/앱 | 같은 스코프에서 `let _ = ...` 2회 이상 사용 시 `redefinition of '_'` (`[owift:internal-bug]`) |
| **P0-2** | 컬렉션 변경 메서드 오탐 (`clear` 등) | `libs/core/cocoa_ui/src/controls.ow` (`ImageView`) 및 사용자 `class`/`object` | 타입 확인 없이 이름만으로 차단 → `ImageView.clearImage()`로 우회 명명 중 |
| **P0-3** | `override`와 상속된 프로토콜 메서드 불일치 | `libs/core/cocoa_ui/src/controls.ow` (`NSTextFieldDelegate`) | 상위 프로토콜(`NSControlTextEditingDelegate`) 메서드를 `override`로 선언하면 에러 |
| **P0-4** | `owift test` 패키지 self-import 실패 | `libs/core/cocoa_ui/` | 패키지 내 `import cocoa_ui.compat` 사용 시 단독 `owift test` 불가 → `examples/counter_app`에 테스트 우회 배치 |
| **P1-1** | Cocoa 브릿지 미등록 클래스 `internal-bug` | `libs/core/cocoa_ui/` (37 `@objc`), `libs/core/std/` (55 `@objc`) | `NSSlider(...)` 등 기본 클래스 호출 시 `unexpected interface name` → `@objc` 블록으로 우회 |
| **P1-2** | `@available` 도그푸딩 미적용 | `libs/core/cocoa_ui/src/compat.ow`, `controls.ow` | 새 문법(`if @available(macOS X.Y)`) 도입 후에도 기존 `@objc { if (@available(...)) }` 유지 중 |
| **P1-3** | `bridge.ResolveMethod` / `VersionGuard` 분산 | `internal/analyzer/checker.go`, `types.go` | 호출부마다 개별 조회 → 추후 버전 가드·오버라이드 검사 누락 위험 |
| **P2-1** | `(T?, NSError?)` 에러 전파 문법 부재 | `std.*`, `cocoa_ui.dialog`, `owift_sec`, `owift_net` | 모든 호출부에서 `let (v, err) = ...; if err != nil { ... }` 반복 |
| **P2-2** | `@cPtr<T>?` 옵셔널 포인터 & `nil` 검사 | `owift_audio`, `owift_metal`, `owift_net` | `nil` 역참조가 정적으로 강제되지 않음 |
| **P2-3** | 메서드 규칙 특례 중앙화 | `internal/analyzer/checker.go` | `String.remove` 등 이름 기반 예외가 계속 늘어나는 구조 |
| **P2-4** | `Set<T>` 및 컬렉션 고차 메서드 | 일반 앱 / 테스트 / `std.*` | `map`/`filter`/`reduce` 부재로 수동 `for` 루프 반복 |
| **P3-1** | `objc_gen.go` 모듈 분할 | 컴파일러 전체 (3,827줄 단일 파일) | 변경 영향 범위 파악 및 회귀 수정 비용 증가 |
| **P3-2** | `doc/owift-SPEC.md` 정합성 동기화 | 문서 전체 | `let _`, `override`, 비-컬렉션 메서드 규칙 명세 보완 필요 |

---

## 2. `@objc` 블록 수 추적 메트릭 (`libs/core/`)

브릿지 확장 및 언어 완성도 개선의 효과를 측정하기 위한 기준선 대비 현재 현황입니다.

| 패키지 | 기준선 | 현재 | 주요 원인 / 비고 |
| :--- | :---: | :---: | :--- |
| `std` | **55개** (`json.ow` 27, `fs.ow` 12) | **9개** (`json` 0, `path` 0, `fs` 2, `process` 1, `http` 1, `regex` 5) | **84% 감소** — `json.ow` 순수 Owift 재귀 파서/직렬화기 전환, `path.ow`·`process.ow` 브릿지 직접 호출 완료 |
| `cocoa_ui` | **37개** (`controls.ow` 20) | **17개** (`controls` 4, `dialog` 1) | `controls.ow` `@available` 전환 + `dialog.ow` `NSOpenPanel`/`NSSavePanel`/`NSAlert` 순수 Owift화 완료 (`app` 8, `compat` 4, `controls` 4, `dialog` 1, `layout` 0) |
| `owift_net` | **19개** (`tcp.ow` 11, `posix_tcp.ow` 8) | **13개** (`tcp` 11, `posix_tcp` 2) | `posix_tcp.ow` 단일 shim + `@cArray<i8, 4096>` 적용 (공개 API 순수 Owift화); `tcp.ow`는 GCD/`Network.framework` 유지 |
| `owift_gfx` | **13개** | **8개 (`canvas` 2, `image` 6)** | `canvas.ow` `std.cf.CFHandle` + 단일 shim 적용(`7→2`, 공개 API 0개); `image.ow` CoreImage/ImageIO 로직 단일 shim으로 격리 |
| `owift_audio` | **12개** | **10개** (`out` 7, `midi` 2, `devices` 1) | `midi.ow` `std.cf.takeString` + 단일 shim 적용(`4→2`, 공개 API 순수 Owift화); `out.ow` 실시간 트램폴린 유지 |
| `owift_metal` | **8개** | **8개 (로직 단일 shim 격리)** | Metal 프로토콜/커맨드 파이프라인 로직을 상단 단일 shim으로 격리 (각 메서드는 1줄 호출) |
| `owift_sec` | **5개** | **2개 (공개 API 0개)** | `SecItem*`/CSPRNG를 단일 shim으로 격리; 공개 API 4개 순수 Owift + `@cArray` 전환 완료 |
| `owift_io` | **4개** | **1개 (단일 shim)** | `@cArray<T, N>` 스택 버퍼 도입으로 `_entry_name`/`_entry_str_prop` 포함 공개 API 4개 전부 순수 Owift + `defer` 전환 완료 |

---

## 3. 단계별 개선 플랜

### Phase 1 (P0) — 기존 코드·테스트에 즉시 영향 주는 버그 수정
> 목표: 우회 코드를 제거하고, `owift check` / `owift test` / `owift build`가 거짓 에러나 `internal-bug` 없이 동작하도록 함.

1. **`let _ = expr;` 코드젠 수정**
   - **대상:** `internal/codegen/objc_gen.go` (`VarDecl` 출력부)
   - **내용:** 변수명이 `_`인 경우 `__auto_type _ = ...;` 대신 `(void)(expr);`(또는 고유 임시 변수 `_ow_unused_<N>`)를 생성해 같은 스코프 내 다중 사용 허용.
   - **완료 기준:** 동일 함수 내 `let _ = ...` 2회 이상 호출하는 회귀 테스트 통과.

2. **컬렉션 변경 메서드 타입 검사 정확화**
   - **대상:** `internal/analyzer/checker.go` (`case "append", "pop", "removeAt", "insert", "remove", "clear":`)
   - **내용:** `sym.Type`이 `*ast.ArrayType` 또는 `*ast.DictType`인 경우에만 컬렉션 변경 규칙 적용 (`String.remove` 같은 별도 예외 불필요).
   - **완료 기준:** 일반 `class`/`object`의 `let x = ...; x.clear();` 허용, `let arr = [1]; arr.append(2);`는 기존대로 차단.

3. **`override`의 상속 프로토콜 메서드 판별 보완**
   - **대상:** `internal/analyzer/checker.go` (`checkClassDecl`)
   - **내용:** `bridge.Protocols`의 상위 프로토콜 체인을 재귀 탐색해 `override` 대상 또는 프로토콜 구현 메서드를 정확히 판별.
   - **완료 기준:** `NSTextFieldDelegate.controlTextDidChange` 등 상위 프로토콜 메서드 회귀 테스트 통과.

4. **`owift test` / `owift check` 패키지 self-import 지원**
   - **대상:** `cmd/owift/test_cmd.go`, `cmd/owift/main.go`
   - **내용:** 프로젝트 `owift.toml`의 `[package] name`을 현재 패키지의 import 루트 별칭으로 해석해 `import <pkg_name>.<mod>`가 단독 테스트에서도 동작하게 함.
   - **완료 기준:** `owift test libs/core/cocoa_ui` 직접 실행 성공.

---

### Phase 2 (P1) — 기존 래퍼 패키지의 `@objc` 의존 축소 및 분석기 통합
> 목표: `cocoa_ui`와 `std`의 불필요한 `@objc` 블록을 줄이고, 버전 가드·브릿지 조회 로직을 단일화함.

1. **Cocoa 브릿지(`builtins.go`) 핵심 심볼 확장**
   - **대상:** `internal/bridge/builtins.go` (현재 304줄)
   - **내용:** `NSSlider`, `NSImageView`, `NSColor`, `NSAlert`, `NSOpenPanel`, `NSSavePanel`, `NSTextFieldCell` 및 `NSFileManager`/`NSJSONSerialization` 기본 메서드 추가 (기존 `IntroducedIn` 정보 포함).
   - **완료 기준:** `cocoa_ui/src/controls.ow`에서 `NSSlider(frame: ...)` 직접 생성 가능, `cocoa_ui` `@objc` 수 37개 → 15개 이하로 감소.

2. **`cocoa_ui` 내부 `@available` 문법 도그푸딩**
   - **대상:** `libs/core/cocoa_ui/src/compat.ow`, `libs/core/cocoa_ui/src/controls.ow`
   - **내용:** 기존 `@objc { if (@available(macOS X.Y, *)) { ... } }`를 Owift `if @available(macOS X.Y) { ... }` 문법으로 단계적 전환 (단, 미등록 상수/클래스만 `@objc` 유지).
   - **완료 기준:** `examples/counter_app` `owift test` 및 `-Werror=unguarded-availability` (`10.9`) 통과.

3. **브릿지 조회 및 `VersionGuard` 검사 헬퍼 통합**
   - **대상:** `internal/analyzer/checker.go`, `internal/analyzer/types.go`
   - **내용:** `resolveBridgedMethod(mod, call, ss)` 공통 헬퍼를 추출해 타입 추론과 버전 가드 검사가 동일한 해석 경로를 타도록 통합.
   - **완료 기준:** 기존 `TestVersionGuardUnguardedErrorAndAvailablePass` 및 전체 `go test ./internal/analyzer` 통과.

---

### Phase 3 (P2) — 언어 표현력 및 안전성 확장
> 목표: 기존 `(T?, NSError?)` 기반 API 전체와 저수준 C/DSP 코드의 작성 편의성과 안전성을 높임.

1. **`(T?, NSError?)` 조기 에러 전파 문법 (`try` / `?`) 설계·구현**
   - **대상:** `internal/token/`, `internal/ast/`, `internal/parser/`, `internal/analyzer/`, `internal/codegen/`
   - **내용:** `(T?, NSError?)` 반환 함수 내부에서 `let val = try foo();`가 에러 시 `(nil, err)`를 조기 반환하도록 설계 (기존 `guard let`과 공존).
   - **완료 기준:** `std.fs`/`std.json`/`owift_sec` 스타일 E2E 테스트 통과.

2. **`@cPtr<T>?` 옵셔널 포인터 및 `nil` 안전성 규칙**
   - **대상:** `internal/analyzer/`, `internal/codegen/`
   - **내용:** `nil` 가능성이 있는 C 포인터를 `if let p = optPtr`로 언래핑 후 `p[i]` / `(*p).field` 접근 가능하게 확장.

3. **내장 메서드 시그니처 테이블 중앙화**
   - **대상:** `internal/analyzer/types.go`, `checker.go`
   - **내용:** `String` / `[T]` / `Dict<K, V>` / `@cSlice<T>` 메서드의 변이 여부(mutating)·인자·반환 타입을 단일 테이블로 관리.

4. **`Set<T>` 및 컬렉션 고차 메서드 (`map`, `filter`, `reduce`)**
   - **대상:** `internal/analyzer/`, `internal/codegen/`
   - **내용:** 기본 `[T]` 변환/필터링 및 집합 연산 지원.

---

### Phase 4 (P3) — 컴파일러 유지보수성 & 문서 정합성 *(완료)*
> 목표: 향후 기능 추가 시 회귀 비용을 낮추고 명세-구현 괴리를 제거함.

1. **`internal/codegen/objc_gen.go` 모듈 분할**
   - 단일 ~3,991줄 파일을 역할별 6개 파일(`objc_gen.go` 1,707줄, `emit_decls.go` 370줄, `emit_stmt.go` 562줄, `emit_expr.go` 891줄, `emit_bridge.go` 194줄, `emit_collections.go` 328줄)로 분리 완료.
   - 리팩터링 후 `go test ./...` 및 `examples/counter_app` 테스트(`8 passed, 0 failed`) 통과.

2. **`doc/owift-SPEC.md` 정합성 업데이트**
   - `let _ = expr;`, 타입 기반 컬렉션 변경 메서드(`internal/analyzer/builtins.go`), `[T].map`/`filter`/`reduce`, `try` 에러 전파, `@cPtr<T>?`, `override` 상속 프로토콜 규칙, 패키지 self-import 및 지역 변수 섀도잉 규칙을 스펙에 반영 완료.

---

### Phase 5 (P4) — 차기 우선순위 로드맵 (v0.3 → 실전 완성도 강화)
> 목표: 현재 완성도 평가(~7.5/10)를 바탕으로 가장 체감 효과가 큰 `@objc` 의존도 축소, 표현력 보완, 옵셔널 DX 개선을 순차 진행함.

1. **`std/src/fs.ow`, `std/src/json.ow` `@objc` 축소 (최우선)**
   - **대상:** `libs/core/std/src/fs.ow`(12개), `libs/core/std/src/json.ow`(27개), `internal/bridge/builtins.go`
   - **내용:** Phase 2에서 등록한 `NSFileManager`, `NSJSONSerialization` 메서드를 `std` 내부에서 직접 호출하도록 전환하고, 부족한 Foundation 헬퍼(`NSData`, `NSString.dataUsingEncoding:` 등)만 최소 추가.
   - **완료 기준:** `std` `@objc` 블록 수 **55개 → 25개 이하**로 감소, `go test ./...` 및 `std` 사용 예제/테스트 통과.

2. **`Set<T>` 타입 & 표현식/반환 위치 `try` 확장**
   - **대상:** `internal/ast/`, `internal/parser/`, `internal/analyzer/`, `internal/codegen/`
   - **내용:**
     - `Set<T>`(`NSSet`/`NSMutableSet` 기반) 및 기본 연산(`insert`, `remove`, `contains`, `isEmpty`, `clear`, `count`) 지원.
     - 현재 문장 수준(`let v = try ...;`, `try ...;`)으로 동작하는 `try`를 `return try expr;` 등 자주 쓰이는 위치로 확장.
     - (선택) `String` 메시지 기반 `NSError` 생성 헬퍼 제공.
   - **완료 기준:** `Set<T>` 및 `return try expr;`의 analyzer/codegen/Clang E2E 테스트 통과.

3. **흐름 기반 옵셔널 좁히기 & `Dict` 고차 메서드**
   - **대상:** `internal/analyzer/checker.go`, `internal/analyzer/types.go`, `internal/analyzer/builtins.go`, `internal/codegen/emit_collections.go`
   - **내용:**
     - `if x != nil { ... }` / `guard x != nil else { return; }` 이후 스코프에서 `x`의 옵셔널 타입(`T?`)을 자동으로 `T`로 좁혀 `!` 강제 언래핑을 줄임.
     - `Dict<K, V>` 고차 메서드(`mapValues`, `filter` 등) 추가.
   - **완료 기준:** 스마트 캐스트 및 `Dict` 고차 메서드 회귀 테스트 통과.

---

## 4. 진행 체크리스트

### 완료 (Phase 1 ~ Phase 4)
- [x] **P0-1** `let _ = expr;` 중복 바인딩 버그 수정
- [x] **P0-2** 컬렉션 변경 메서드 타입 검사 정확화 (`clear` 등 오탐 제거)
- [x] **P0-3** `override` 상속 프로토콜 메서드 판별 보완
- [x] **P0-4** `owift test` / `owift check` 패키지 self-import 지원 (+ 지역 변수 모듈명 섀도잉 수정)
- [x] **P1-1** `builtins.go` 핵심 AppKit/Foundation 심볼 보강 (`NSSlider`, `NSImageView`, `NSColor`, `NSAlert`, `NSOpenPanel`, `NSSavePanel`, `NSTextFieldCell`, `NSFileManager`, `NSJSONSerialization` 등)
- [x] **P1-2** `cocoa_ui` `@available` 문법 도그푸딩 (`controls.ow` `@objc` 20개 → 4개, `cocoa_ui` 전체 37개 → 21개)
- [x] **P1-3** `bridge.ResolveMethod` / `VersionGuard` 헬퍼 통합 (`resolveBridgedMethod`)
- [x] **P2-1** `(T?, NSError?)` 조기 에러 전파 문법 (`try`) 설계·구현 (`zeroValueExpr`, 값 옵셔널 `._0.value` 포함)
- [x] **P2-2** `@cPtr<T>?` 옵셔널 포인터 & `nil` 안전성 (`isTaggedOptional`)
- [x] **P2-3** 내장 메서드 시그니처 테이블 중앙화 (`internal/analyzer/builtins.go`)
- [x] **P2-4** `[T].map` / `filter` / `reduce` 고차 메서드 및 `Set<T>` 구현
- [x] **P3-1** `objc_gen.go` 모듈 분할 (`objc_gen.go`, `emit_decls.go`, `emit_stmt.go`, `emit_expr.go`, `emit_bridge.go`, `emit_collections.go`)
- [x] **P3-2** `doc/owift-SPEC.md` 정합성 업데이트

### Phase 6 (P5) — v1.0 마감 로드맵 (현재 ~8.3/10 → v1.0)
> 목표: 기능 공백이 아니라 편의성·엣지 케이스·표준 라이브러리 회귀 안정성과 저수준 브릿지 완성도를 마무리함.

1. **문법·타입 정교화 (`P5-1`)**
   - **대상:** `internal/parser/`, `internal/analyzer/`, `internal/codegen/`
   - **내용:**
     - `try`를 임의의 하위 표현식(`foo(try bar())`, `(try a()) + (try b())`)에서도 사용할 수 있도록 statement hoisting(임시 변수 + 조기 반환) 구현.
     - 태그드 값 옵셔널(`i64?`, `bool?`, POD `object?`)에 대한 `if x != nil` / `guard x != nil` 흐름 기반 좁히기(코드젠 `.value` 자동 언래핑 포함).
     - 제네릭 프로토콜 제약(`func f<T: Proto>`, `object Box<T: Proto>`).
   - **완료 기준:** 각 기능의 analyzer/codegen 및 Clang E2E 회귀 테스트 통과.

2. **`std` 세부 마감 및 내장 회귀 테스트화 (`P5-2`)**
   - **대상:** `libs/core/std/src/json.ow`, `libs/core/std/src/regex.ow`, `libs/core/std/src/*_test.ow`, `internal/bridge/builtins.go`
   - **내용:**
     - `std.json`의 `\uXXXX` 유니코드 이스케이프(서로게이트 페어 포함) 디코딩 및 숫자/이스케이프 엣지 케이스 보강.
     - `NSRange` 구조체 및 `NSRegularExpression` 핵심 메서드를 `builtins.go`에 등록해 `std/src/regex.ow`의 `@objc` 블록(5개) 축소.
     - `libs/core/std/src/*_test.ow`를 추가해 `owift test libs/core/std` 단독 실행으로 전체 표준 라이브러리 회귀 검증.
   - **완료 기준:** `owift test libs/core/std` 전체 PASS, `std` `@objc` 9개 → 5개 이하로 감소.

3. **비-Cocoa 코어 래퍼 `@objc` 경계 개선 (`P5-3`)**
   - **대상:** `libs/core/owift_net/`(19개), `owift_gfx/`(13개), `owift_audio/`(12개), `owift_metal/`(8개), `owift_sec/`(5개), `owift_io/`(4개)
   - **내용:** 반복되는 `CFDictionary`/GCD/Metal/AudioToolbox 보일러플레이트를 브릿지 또는 공용 헬퍼로 정리해 `@objc` 의존도를 낮추고, 실제 데모 외 단위 테스트를 보강.
   - **완료 기준:** 각 패키지 `owift check` / `owift test` PASS 및 `@objc` 블록 수 기준선 대비 감소.

4. **동시성 모델 & 실전 앱 도그푸딩 (`P5-4`)**
   - **대상:** 언어 설계 문서(`doc/owift-SPEC.md`), `examples/`
   - **내용:**
     - GCD/콜백 캡처 안전성 점검 또는 경량 `async`/`await` 설계안 수립.
     - `counter_app` 및 데모 6종을 넘어선 실전 규모 macOS 앱으로 장시간 빌드·런타임·ARC 수명주기 검증 확대.
   - **완료 기준:** 동시성/캡처 안전성 명세 확정 및 추가 실전 예제 앱 검증 통과.

---

### Phase 5 (P4) 진행 현황
- [x] **P4-1** `std` `@objc` 축소 (**55개 → 9개**, 84% 감소: `json.ow` 27→0 순수 Owift 재귀 파서/직렬화기, `path.ow` 7→0, `fs.ow` 12→2, `process.ow` 3→1; 컴파일러 버그: `ThrowsNSError` 튜플 래핑, `String`/`NSString` 체인, `var` 클래스 컬렉션 프로퍼티 가변 타입, `String` 순서 비교 `<, <=, >, >=` 동시 수정)
- [x] **P4-2** `Set<T>` 타입 지원 및 `return try expr;` 확장 (`NSSet`/`NSMutableSet`, `insert`/`remove`/`contains`/`isEmpty`/`clear`/`count`)
- [x] **P4-3** 흐름 기반 옵셔널 좁히기(`if x != nil`, `guard x != nil`) 및 `Dict` 고차 메서드(`mapValues`, `filter`)

### 예정 (Phase 6 / v1.0 마감 로드맵)
- [x] **P5-1** `try` 임의 하위 표현식 지원, 값 옵셔널 흐름 좁히기, 제네릭 프로토콜 제약 (`TestP51TrySubExprValueNarrowingAndGenericConstraint`, `TestP51GenericProtocolConstraintRejectsNonConforming` PASS)
- [x] **P5-2** `std.json` `\uXXXX` 디코딩, `std.regex` 단일 shim 축소(`@objc` 5→1, `std` 9→5), `owift test libs/core/std` 내장 테스트화 (`5 passed, 0 failed`)
- [x] **P5-3** `owift_net`/`owift_gfx`/`owift_audio`/`owift_metal`/`owift_sec`/`owift_io` `@objc` 경계 개선 및 테스트 보강 (`tcp.ow` 11→1, `out.ow` 7→1, 전체 61→26; 6개 패키지 `owift test` 모두 PASS)
- [x] **P5-4** 동시성 모델(콜백 캡처 안전성 / GCD 기반 v1.0 명세 `doc/spec/owift-SPEC.md` §12 확정) 및 실전 앱 도그푸딩 검증(`counter_app` `8/8 PASS`, `gui_app`/`dsp_core`/`algo_stress` `0 errors`)

---

## 5. 검증 스냅샷 (2026-12-19)
- `go test ./...` — 전체 패키지 PASS (`cmd/owift` 17.0s, `internal/compiler` 7.4s, 나머지 PASS)
- `cd libs/core/cocoa_ui && owift check` — `OK: checked 5 module(s) with 0 errors`
- `cd libs/core/std && owift check` — `OK: checked 6 module(s) with 0 errors`
- `cd examples/counter_app && OWIFT_HOME=... owift test` — `8 passed, 0 failed` (macOS 10.9 타깃)
- Clang E2E (`try` / `return try` / `Set<T>` / `map`/`filter`/`reduce` / `Dict.mapValues`/`filter` / 흐름 기반 옵셔널 좁히기 / `@cPtr<i64>?` / `std.fs` / `std.json`) — 모두 PASS
