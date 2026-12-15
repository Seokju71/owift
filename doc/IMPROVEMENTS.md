# Owift 향후 개선 로드맵 (`doc/IMPROVEMENTS.md`)

> **기준 시점:** v0.2.5+ (`f32`/Swift식 리터럴 문맥 추론, `inout`/`&`, `@cSlice<T>`, `@cPtr<T>`, `owift install`, `libarclite` 자동 보정, `typedef` 가드 반영 완료)  
> **목적:** 현재 언어 완성도(약 65~70%)를 실용 베타/1.0 수준(85%+)으로 끌어올리기 위한 우선순위별 기술 백로그를 정리합니다.

---

## P0 — 핵심 언어 신뢰성 (우선순위 최상)

### 1. 프론트엔드 표현식 타입 체커 강화
- **현재 한계:** `internal/analyzer/checker.go`가 가시성(`*`), `@noarc`/POD 규칙, 불변성(`let`/`var`/`inout`), 클로저 캡처 등 구조적 안전성 검사는 수행하지만, 일반 표현식의 타입 불일치는 Clang 컴파일 단계까지 넘어가 `[owift:internal-bug]`로 노출됩니다.
- **개선 항목:**
  - 변수/상수 선언(`let x: i32 = "hello";`) 및 대입(`x = true;`) 좌/우변 타입 호환성 검사
  - 함수·메서드 호출 시 인자 개수(arity) 및 각 인자 타입 일치 검사
  - `return` 문 반환 타입과 함수 시그니처 반환 타입 일치 검사
  - `if` / `while` 조건식이 `bool` 타입인지 검사
  - 이항 연산자(`+`, `-`, `*`, `/`, 비트 연산, 비교)의 피연산자 타입 호환성 검사
- **대상 파일:** `internal/analyzer/checker.go`, `internal/analyzer/analyzer_test.go`
- **완료 기준:** 대표적인 타입 오용 케이스들이 `owift check` 단계(Clang 호출 전)에서 명확한 `.ow` 진단 메시지로 차단됨.

### 2. `switch` 문 및 `enum` 완전성(Exhaustiveness) 검사
- **현재 한계:** `enum`은 `NS_ENUM`으로 지원되지만, 분기문이 `if / else if`뿐이어서 상태 머신·파서·이벤트 처리 코드가 장황해집니다.
- **목표 문법:**
  ```owift
  switch mode {
      case .idle:
          print("idle");
      case .running:
          print("running");
      default:
          print("other");
  }
  ```
- **개선 항목:**
  - `switch` / `default` 키워드 및 AST (`SwitchStmt`, `SwitchCase`) 추가
  - 암묵적 fallthrough 금지 (C `switch` 생성 시 각 case 끝 `break;` 자동 삽입)
  - `enum` 대상 `switch`에서 누락된 case가 있고 `default`가 없으면 컴파일 경고/에러
- **대상 파일:** `internal/token/token.go`, `internal/ast/ast.go`, `internal/parser/parser.go`, `internal/analyzer/checker.go`, `internal/codegen/objc_gen.go`
- **완료 기준:** 정수/`enum`/`String` `switch` 동작 및 `enum` 누락 검사 단위 테스트 통과.

### 3. 내장 테스트 러너 (`owift test`)
- **현재 한계:** Owift 코드 자체를 단위 테스트할 표준 CLI 명령(`owift test`)이 없어 매번 별도 `examples/` 실행 파일을 만들어야 합니다.
- **목표 동작:**
  - `*_test.ow` 파일 또는 `@test func test_xxx() -> Void` 함수를 자동 수집
  - 내장 `assert(cond)` / `assertEq(a, b)` 제공
  - `owift test [path]`로 컴파일·실행 후 통과/실패 요약 및 종료 코드 반환
- **대상 파일:** `cmd/owift/main.go`, `internal/codegen/objc_gen.go`
- **완료 기준:** `owift test` 한 번으로 프로젝트 내 모든 Owift 테스트 실행 및 실패 위치 출력.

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
