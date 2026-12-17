# Owift 향후 개선 로드맵 (`doc/IMPROVEMENTS.md`)

> **기준 시점:** v0.2.5+ (`f32`/Swift식 리터럴 문맥 추론, `inout`/`&`, `@cSlice<T>`, `@cPtr<T>`, `owift install`, `libarclite` 자동 보정, `typedef` 가드, **P0-1/2/3 완료**: 정적 타입 체커, `switch`/`enum` 완전성 검사, `owift test`)  
> **목적:** P0 핵심 언어 신뢰성 항목 완료 이후, 실용 베타/1.0 수준(85%+)으로 끌어올리기 위한 P1/P2 기술 백로그를 정리합니다.

---

## P0 — 핵심 언어 신뢰성 (우선순위 최상)

### 1. 프론트엔드 표현식 타입 체커 강화 — ✅ 완료 (Phase 1 & 2)
- **구현 내역 (`internal/analyzer/types.go`, `internal/analyzer/checker.go`):**
  - Phase 1: 변수/상수 선언 및 대입 타입 일치, `return` 타입 일치 (`Void` vs 비-`Void`), `if`/`while` 조건식 `bool` 검사, 함수·메서드·생성자·내장 함수 인자 개수(arity) 및 타입 일치, 비옵셔널 `nil` 및 미언래핑 `T?` 차단
  - Phase 2: 단항/이항 연산자 피연산자 타입 검사, 미선언 변수/함수 검사, 비-`Void` 함수·클로저의 모든 분기 `return` 누락 검사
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
  - 파라미터 없는 `Void` 함수(`func test...() -> Void`) 자동 수집 및 테스트 하네스(`codegen.GenerateTestRunner`) 생성
  - 내장 `assert(cond [, msg])`, `assertEq(a, b [, msg])` 정적 타입 검사 및 코드 생성 지원 (테스트 실패 시 파일·라인·메시지 출력 및 non-zero 종료 코드 반환)
  - Clang 헤더 검색을 `-iquote`로 개선해 `math.ow` 등 C 표준 헤더 동명 모듈 충돌 방지
  - E2E 테스트(`TestOwiftTestRunnerPassAndFail`) 통과 확인.

---

## P1 — 언어 표현력 및 표준 라이브러리 확장

### 4. 사용자 정의 제네릭 (`object`, `func`)
- **현재 한계:** 제네릭은 `[T]`, `Dict<K, V>`, `@cSlice<T>`, `@cPtr<T>` 4종 내장 타입만 지원합니다.
- **개선 방향 (단형화 / Monomorphization):**
  - POD `object RingBuffer<T>` 및 `@noarc func swap<T>(a: inout T, b: inout T) -> Void` 지원
  - 호출/인스턴스화 시점에 구체 타입별 C `struct`/함수(`_ow_mod_RingBuffer_f32`)로 단형화해 0-overhead 유지
- **대상 파일:** `internal/ast/ast.go`, `internal/parser/parser.go`, `internal/analyzer/checker.go`, `internal/codegen/objc_gen.go`

### 5. 에러 전파 문법 개선 (`try` / `?` 또는 `guard let`)
- **현재 한계:** `(T?, NSError?)` 튜플을 매 호출마다 수동으로 분해·검사해야 합니다.
- **개선 후보:**
  - `guard let v = opt else { return ...; }` 조기 탈출 구문 추가 (가독성 향상, 구현 난이도 낮음)
  - `(T?, NSError?)` 반환 함수에 대한 조기 에러 반환 축약 문법 검토
  - `@cPtr<T>?` 옵셔널 포인터 또는 `nil` 체크 강제 린트 규칙 검토 (원시 포인터 역참조 세그폴트 방지)
- **대상 파일:** `internal/parser/parser.go`, `internal/codegen/objc_gen.go`

### 6. 표준 라이브러리(`libs/std` 또는 내장 모듈) 확충
- **현재 한계:** 기본 문자열/컬렉션/파일 I/O/수학 외의 실전 기능은 `@objc { ... }` 블록에 의존해야 합니다.
- **우선 확충 후보 (`~/.owift/libs/` 배포 활용):**
  - `std.json`: `NSJSONSerialization` 기반 JSON 파싱/직렬화
  - `std.path` / `std.fs`: 디렉터리 목록, 경로 결합, 파일 삭제/이동, 환경 변수(`env`)
  - `std.http`: `NSURLSession` 기반 간단한 동기/비동기 HTTP 요청
  - `std.regex`: `NSRegularExpression` 래퍼
  - `std.process`: 외부 프로세스 실행 및 stdout 캡처

### 7. `import` 세미콜론 공식 규칙 확정 (`SPEC_NOTES.md` #5)
- **현재 한계:** `import` 뒤 `;`를 선택 허용하여 호환성을 유지 중입니다.
- **개선 방향:** v0.3.0에서 공식 스타일(세미콜론 생략 통일 또는 필수 통일)을 하나로 확정하고 린터/포매터와 맞춥니다.

---

## P2 — 개발 도구 및 생태계 (DX)

### 8. Owift Language Server (`owift lsp`)
- **목표:** VS Code 및 TextMate/Neovim에서 실시간 편집 경험 제공
- **단계별 기능:**
  1. 실시간 진단(Diagnostics) — `parser` + `analyzer` 결과를 저장 전에도 즉시 표시
  2. Quick Fix — 블록 뒤 세미콜론(`if { ... };`) 자동 제거 등 Owift 전용 규칙 즉시 수정
  3. 정의 이동(Go to Definition) 및 호버 타입 정보(Hover)
  4. 모듈 멤버·메서드·Cocoa 브리지 자동완성(Completion)
- **대상 위치:** `internal/lsp/` + `cmd/owift/main.go` (`owift lsp`) + `editors/vscode-owift/`

### 9. 코드 포매터 (`owift fmt`)
- **목표:** AST 또는 토큰 스트림 기반 일관된 코드 포매팅(들여쓰기, 세미콜론, 공백 규칙 통일).
- **대상 위치:** `internal/fmt/` + `cmd/owift/main.go` (`owift fmt`)

### 10. 연관값 `enum` (Tagged Union)
- **목표:** `enum Result { case ok(i64); case err(String); }`를 태그드 C `struct` + `union`(또는 ARC 안전 struct)으로 지원하고 `switch` 패턴 매칭과 결합.

---

## 권장 실행 순서

| 순서 | 항목 | 기대 효과 |
| :---: | :--- | :--- |
| **1** | **P0-1. 프론트엔드 타입 체커 강화** | `owift check` 신뢰도 급상승, Clang `[owift:internal-bug]` 제거 |
| **2** | **P0-2. `switch` 문 + `enum` 완전성 검사** | 실전 제어 흐름/상태 머신 작성 생산성 향상 |
| **3** | **P0-3. `owift test` 내장 테스트 러너** | Owift 자체 라이브러리(`libs/`)의 자동 회귀 테스트 기반 확보 |
| **4** | **P1-5. `guard let`** | 옵셔널/에러 처리 코드의 중첩 대폭 감소 |
| **5** | **P1-6. `libs/std` (json, fs, process)** | `@objc` 없이 실전 CLI/앱 개발 가능 범위 확대 |
| **6** | **P2-8. `owift lsp`** | VS Code/에디터 실시간 진단·자동완성으로 DX 완성 |
