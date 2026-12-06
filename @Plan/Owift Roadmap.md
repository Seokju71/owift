# `owift` 트랜스파일러 단계별 구현 작업지시문 (Antigravity / Coding Agent)

## 0. 에이전트 공통 실행 규칙 및 절대 원칙
1. **단계별 순차 실행:** 전체를 한 번에 끝내려 하지 말고 **Stage 0 -> Stage 1 -> Stage 2 -> Stage 3 -> Stage 4** 순서로 한 단계씩 구현하고 검증을 마친 뒤 다음 단계로 진행한다.
2. **검증 없는 다음 단계 진입 금지:** 각 Stage 종료 시 반드시 컴파일(`go build ./...`)과 단위/회귀 테스트(`go test ./...`) 및 해당 단계의 검증 명령을 실행하고 결과를 확인한다.
3. **변경 범위 최소화:** 현재 Stage와 직접 관련된 파일만 생성/수정하며, 무관한 기존 코드를 임의로 리팩터링하지 않는다.
4. **스펙 정합성 유지:** `SPEC.md`의 확정 규칙과 충돌하는 코드는 작성하지 않으며, 구현 중 발견된 엣지 케이스나 모호성은 즉시 `SPEC.md`의 해당 섹션에도 반영한다.

---

## 1. 언어 및 아키텍처 핵심 확정 규칙
- **타겟 및 출력:** Swift 스타일 문법 -> 순수 Objective-C(`.m`/`.h`) 및 C 하이브리드 트랜스파일러 (`-fobjc-arc`, `macos_min = "10.9"` 호환 고려, Apple Clang `/usr/bin/clang` 기본 우선 선택).
- **외부 노출(`export`) 마커:** 선언부 이름 및 타입 멤버 이름 직후의 `*` 접미사만 export로 인정한다. 표현식 문맥의 접미사 `*`는 에러로 처리하고, 동일 스코프 내 `*` 유무만 다른 중복 심볼 선언은 에러로 차단한다.
- **`object` 메모리 모델:** 필드와 메서드 모두 ARC 객체(`String`, `class`, `[T]`, `Dict`, 클로저 캡처/보간) 생성·보유·반환을 금지하는 **100% 순수 POD 값 타입**으로 취급한다.
- **튜플 반환 및 접근:** ARC 포함 튜플도 `_ow_tuple_<SanitizedTypes>` C `struct` 반환으로 통일한다. 구조 분해 `let (a, b) = t;` 및 `t._0` 접근을 지원하고, `t.0`은 금지한다. ARC 필드를 가진 튜플의 `union`, 가변 인자, `memcpy`/`memset` 사용은 정적 에러로 차단한다.
- **`@noarc` 및 `defer` 규칙:**
  - `@noarc` 내부에서는 ARC 객체, 힙 할당, 캡처 클로저, `@objc { ... }` 블록, `defer` 구문을 모두 금지한다. `extern "C"` / `@cFn` 호출은 외부 C 경계 책임으로 명시한다.
  - 일반 스코프의 `defer { ... }` 뒤에는 세미콜론(`;`)을 붙이지 않으며, 파서가 블록 깊이 스택으로 경계를 추적한다.
- **`@objc` Raw 모드:** `Normal`, `LineComment`, `BlockComment`, `String`, `Char`, `Interp` 6상태 스캐너로 중괄호 깊이를 추적한다.
- **진단 및 좌표계:** `#line` 지시자 대신 **인메모리 Source Map** 단일 좌표계로 Clang 에러를 역매핑하고, `errors.Join` 기반 다중 에러 수집 및 캐럿 진단을 제공한다.

---

## 2. 단계별 구현 로드맵 (Stage 0 ~ Stage 4)

### Stage 0: 리스크 선검증 (`T-spike 1~3` 프로토타입 및 검증)
- **목표:** 본 구현 전 메모리 모델과 실시간 C 경계의 핵심 가정을 프로토타입으로 검증한다.
- **수행 작업:**
  1. `T-spike 1`: ARC 객체(`NSString *`, `NSError *` 등)를 포함한 `_ow_tuple_...` C `struct` 반환 및 호출부(`let (a, b) = fn();`, 중첩 호출 등) 프로토타입을 작성하고 `clang -fobjc-arc`로 컴파일·실행하여 소유권/해제 동작과 메모리 누수 여부를 검증한다.
  2. `T-spike 2`: 순수 POD `object` 프로토타입을 작성해 값 복사 및 상태 전달이 의도대로 동작하는지 검증한다.
  3. `T-spike 3`: `@noarc` 대상 함수가 ARC/런타임 심볼 없이 순수 C 연산으로 생성되는지 컴파일 및 심볼 확인(`nm` 등)으로 검증한다.
- **완료 조건:** `T-spike 1~3` 검증 스크립트/예제가 통과하고 검증 결과 요약이 남는다.

### Stage 1: 프론트엔드 & 진단 기반 (`go.mod`, `token`, `lexer`, `parser`, `diagnostic`)
- **목표:** 토큰화, 렉싱, 파싱, 에러 수집 및 Source Map 역매핑 기반을 구축한다.
- **수행 작업:**
  1. `go.mod` 및 `internal/util/collections.go` (`OrderedMap[K, V]`, `Stack[T]`) 작성.
  2. `internal/token/token.go` 및 `internal/lexer/lexer.go` 구현 (`@objc` Raw 6상태 스캐너, 접미사 `*` 토큰화, 비트 연산자 키워드/기호 규칙).
  3. `internal/parser/parser.go` 및 `internal/ast/ast.go` 구현 (10단계 Pratt 파서, 선언부/멤버 `*` 파싱, `defer` 블록 깊이 매칭 및 `;` 규칙, 튜플 구조 분해 및 `t._0` 파싱, 파서 복구 경계).
  4. `internal/diagnostic/reporter.go` 및 `internal/diagnostic/sourcemap.go` 구현 (`errors.Join` 다중 에러 출력, 소스 라인 캐럿 렌더링, Source Map 역매핑).
  5. `testdata/`에 정상 케이스와 `*_error.ow` 네거티브 테스트 추가.
- **완료 조건:** `go test ./internal/token ./internal/lexer ./internal/parser ./internal/diagnostic` 통과.

### Stage 2: 의미 분석 & 코드 생성 (`bridge`, `analyzer`, `codegen`)
- **목표:** 타입 검사, 브리지 매핑, `_ow_` 맹글링, `.h`/`.m` 코드 생성을 완성한다.
- **수행 작업:**
  1. `internal/bridge/` 구현 (`.bridgesupport` 파싱/캐시 + `builtins.go` 폴백, 셀렉터 및 `NSError **` 래핑 해석).
  2. `internal/analyzer/scope.go` 및 `internal/analyzer/checker.go` 구현 (모듈 DAG, `*` 가시성 및 중복 이름 충돌 검사, `object` POD 정적 검사, `protocol` 명시적 계승 검사, 튜플 `struct` 맹글링 및 금지 용도 차단, `@noarc` 제약 검사).
  3. `internal/codegen/safe_ident.go` 및 `internal/codegen/objc_gen.go` 구현 (`_ow_<module>_<Symbol>` 맹글링, `_ow_tuple_...` struct 생성, 64비트 무절삭 `${...}` 문자열 보간, `defer` 블록 코드 생성, Source Map 기록).
- **완료 조건:** `go test ./internal/bridge ./internal/analyzer ./internal/codegen` 통과.

### Stage 3: 빌드 드라이버 & CLI (`config`, `compiler/clang.go`, `compiler/bundle.go`, `cmd/owift`)
- **목표:** 증분 빌드, `clang` 컴파일/링크/에러 역매핑, `.app` 번들 패키징, CLI 서브커맨드를 완성한다.
- **수행 작업:**
  1. `internal/config/toml.go` 구현 (`owift.toml` 파싱, 인라인 주석/중복 키/아키텍처-최소버전 정합성 검증, `[dependencies]` 공유 패키지 경로, `[bundle]` 앱 번들 설정).
  2. `internal/compiler/clang.go` 구현 (Apple Clang 우선 선택, SHA-256 증분 빌드 캐시, `clang` 엄격 플래그, `stderr` 파싱 및 Source Map 역매핑).
  3. `internal/compiler/bundle.go` 구현 (`owift build --app` 시 `<AppName>.app` 번들 생성, `Info.plist`, `.png`/`.icns` 아이콘 및 기본 로우폴리 Owl `.icns` 내장).
  4. `cmd/owift/main.go` 및 내장 템플릿(`init` + `run.sh`, `new`, `check`, `build`, `run`, `clean`, `version`) 구현. (`build`는 `./<name>`, `run`은 `.owift-build/<name>` 출력 분리)
  5. 전체 `testdata/`(정상 + `*_error.ow`) 회귀 테스트 구성 및 실행.
- **완료 조건:** `go build ./...` 및 `go test ./...` 전체 통과.

### Stage 4: 소형 실전 검증 (GUI 앱, DSP 코어, 알고리즘 스트레스, 에디터 지원)
- **목표:** `owift`로 실제 맥용 GUI 앱, `@noarc` DSP 코어, 복합 알고리즘/자료구조 예제를 만들어 언어의 실용성과 완성도를 검증한다.
- **수행 작업:**
  1. `examples/dsp_core/`: `@noarc` 함수, POD `object`, `import ... as ...`로 샘플 버퍼 처리 및 GCD 스레드 간 값 복사 전달 검증 (`nm` ARC 심볼 0건).
  2. `examples/algo_stress/`: 재귀, 루프, 비트 연산, 튜플 구조 분해, `var` 가변 리스트(버블 정렬·이진 탐색), `Dict` 빈도 카운터(`??` 단일 평가), 다중 문장 클로저, `class` 연결 리스트, `defer` LIFO 검증.
  3. `libs/cocoa_ui/` + `examples/gui_app/`, `examples/counter_app/`: 2계층 하이브리드 공유 Cocoa 래퍼(`compat.ow`, `app.ow`, `controls.ow`)로 `@objc` 블록 없이 순수 Owift GUI 앱 및 `.app` 번들(`OwiftCounter.app`) 빌드·실행 검증.
  4. `editors/`: VS Code 확장(`owift-0.2.5.vsix`) 및 TextMate 번들(`Owift.tmbundle`) 제작·검증.
  5. 사용 과정에서 드러난 문법·코드젠 개선 사항을 `SPEC_NOTES.md`, `MANUAL.md`, `CocoaSpec.md`, `FrameworkWrapperPlan.md`로 정리.
- **완료 조건:** 전체 `go test ./...`, `verify_spikes.sh`, `examples/*` 빌드·실행 확인 완료.

---

## 3. 현재 상태
- **Stage 0 ~ Stage 4 구현 및 검증 완료.**
- 이후 확장은 [CocoaSpec.md](file:///Users/sjhome/Downloads/OwiftProject/CocoaSpec.md) 및 [FrameworkWrapperPlan.md](file:///Users/sjhome/Downloads/OwiftProject/FrameworkWrapperPlan.md)의 로드맵을 기준으로 진행한다.