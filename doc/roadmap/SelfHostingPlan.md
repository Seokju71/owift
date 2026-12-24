# Owift 셀프 호스팅(Self-Hosting) 계획서 (`SelfHostingPlan.md`)

- **작성 기준:** Owift **v0.3.0** (`9e388f6`)
- **핵심 동기:** Go 런타임의 최소 macOS 버전 제약(Go 1.27은 구형 macOS 미지원, Go 1.12는 제네릭/신규 stdlib 미지원)에서 벗어나, **컴파일러 자체도 macOS 10.9 (Mavericks)+ 네이티브 바이너리로 실행**할 수 있게 함.
- **관련 문서:** [LanguageCompletenessPlan.md](LanguageCompletenessPlan.md), [doc/owift-SPEC.md](doc/owift-SPEC.md), [doc/CORE_LIBS.md](doc/CORE_LIBS.md)

---

## 1. 부트스트랩 전략 (Stage 0 → Stage 1 → Stage 2)

```mermaid
flowchart LR
    S0["Stage 0: Go owift (v0.3.0)"] -->|"컴파일 (macos_min=10.9)"| S1["Stage 1: owiftc (Owift 작성 네이티브)"]
    S1 -->|"자기 자신을 컴파일"| S2["Stage 2: owiftc-s2"]
    S2 -->|"동일 .h/.m 출력 비교 (고정점 검증)"| S3["Stage 3: owiftc-s3"]
```

- **Stage 0 (현재):** 기존 Go 컴파일러(`cmd/owift`, `internal/*`)를 기준 컴파일러로 유지.
- **Stage 1 (`compiler/owiftc/`):** Owift로 작성한 최소 컴파일러. `Stage 0`으로 빌드하면 **Go 런타임 없이 macOS 10.9+에서 직접 동작하는 `owiftc` 바이너리**가 생성됨.
- **Stage 2 (자기 컴파일):** `owiftc`(Stage 1)가 `compiler/owiftc/` 소스를 직접 컴파일해 `owiftc-s2`를 생성.
- **Stage 3 (고정점 검증):** `owiftc-s2`가 생성한 `.h`/`.m`과 `owiftc-s3`의 `.h`/`.m`이 바이트 단위로 일치하는지 검증.

> [!IMPORTANT]
> **`owiftfmt`와 `owift lsp`는 1차 셀프 호스팅 범위에서 제외합니다.**
> 1차 목표는 `lex → parse → check → codegen(.h/.m) → clang` 핵심 파이프라인과 `build`/`check`/`test` CLI에 집중해 규모를 최소화합니다.

---

## 2. 현재 Go 컴파일러 규모 (테스트 파일 포함 기준선)

| 패키지 | 현재 Go 줄 수 | 셀프 호스팅 단계 | 비고 |
| :--- | :---: | :---: | :--- |
| `internal/token` | 412 | Phase 1 | 토큰 종류/키워드/`@` 키워드 테이블 |
| `internal/diagnostic` | 416 | Phase 1 | 소스 위치/에러 바그/진단 출력 |
| `internal/lexer` | 1,014 | Phase 1 | 문자 스캐너, 문자열 보간 `${...}`, 주석 |
| `internal/ast` | 661 | Phase 1 | `class` / `enum` 기반 AST 노드 |
| `internal/parser` | 2,193 | Phase 2 | 재귀 하강 파서 (표현식/문장/선언) |
| `internal/config` | 510 | Phase 2 | `owift.toml` 경량 TOML 파서 |
| `internal/bridge` | 1,195 | Phase 3 | 내장 `builtins` 심볼 테이블 우선 (XML 캐시는 후순위) |
| `internal/analyzer` | 6,461 | Phase 4 | 스코프, 타입 추론/검사, 제네릭, `override`, `@available` |
| `internal/codegen` | 5,354 | Phase 5 | `.h`/`.m` 생성 (`emit_decls`/`stmt`/`expr`/`bridge`/`collections`) |
| `internal/compiler` | 1,317 | Phase 6 | `clang` 호출, 프레임워크/아키텍처 플래그, 소스맵 |
| `cmd/owift` | 2,058 | Phase 6 | `check` / `build` / `run` / `test` / `version` |
| `internal/owiftfmt` | 760 | *(후순위)* | 부트스트랩 이후 포팅 |
| `internal/lsp` | 2,139 | *(후순위)* | Go 유지 또는 부트스트랩 이후 포팅 |

---

## 3. 사전 필수 조건 — Owift 언어/stdlib 보강 (Phase 0)

컴파일러 자체를 Owift로 쾌적하게 작성하기 위해 **먼저 닫아야 할 최소 요구사항**입니다.

- [ ] **문자열/버퍼 유틸리티 보강** (`std.fs`, `std.path`는 이미 준비됨)
  - `String` 문자 코드(`charCodeAt(i) -> i64`) 또는 UTF-8 바이트 슬라이스 접근 (렉서 성능·가독성 핵심)
  - `StringBuilder`류 가변 문자열 버퍼 (`codegen`의 대용량 `.h`/`.m` 출력 속도 확보 — 단순 `s = s + chunk` 반복은 O(n²))
- [ ] **연관값 `enum` 또는 `class` 기반 AST 표현 검증**
  - AST 노드 수십 종을 다룰 때 `switch` 망라성 + 서브클래싱/필드 접근 성능 검증
- [ ] **파일별 멀티모듈 빌드 & `owift test` 속도 확인**
  - `compiler/owiftc/`가 10~15개 `.ow` 파일로 나뉘어도 `Stage 0`에서 안정적으로 빌드·테스트되는지 확인
- [ ] **P5-1 잔여 기능 중 필요한 항목 선반영**
  - `try` 표현식 확장, `std.json` `\uXXXX` 등 (단, 컴파일러 코어 작성에 꼭 필요한 것만 최소 적용)

---

## 4. 단계별 구현 로드맵

### Phase 1 — Front-end 기초 (`token`, `diagnostic`, `lexer`, `ast`)
- **위치:** `compiler/owiftc/src/`
- **작업:**
  1. `token.ow`: 토큰 `enum TokenKind`, 키워드/`@` 키워드 `Dict<String, TokenKind>`, `Pos` 클래스
  2. `diagnostic.ow`: 에러/경고 수집기(`Bag`) 및 `file:line:col` 포매팅 출력
  3. `lexer.ow`: `std.json` 파서에서 검증된 순수 Owift 스캐닝 패턴으로 구현 (문자열 보간 `${...}` 포함)
  4. `ast.ow`: `Expr`, `Stmt`, `Decl`, `TypeExpr` 노드 정의
- **완료 기준:** `Stage 0`의 `owift test compiler/owiftc`로 렉서 골든 테스트 통과 (Go `lexer` 출력 토큰 시퀀스와 100% 일치).

### Phase 2 — `parser` & `config`
- **작업:**
  1. `config.ow`: `[package]`, `[build]`, `[dependencies]`, `[bundle]` 파싱
  2. `parser.ow`: 선언/문장/표현식 재귀 하강 파서 (`@objc`, `@noarc`, `@available`, `@cArray`, `try`, `guard let`, `switch`)
- **완료 기준:** `libs/core/std/src/json.ow`, `libs/core/cocoa_ui/src/controls.ow` 등 실제 `.ow` 파일을 `Stage 1` 파서가 에러 0건으로 파싱.

### Phase 3 — 경량 `bridge`
- **작업:**
  1. `bridge.ow`: Go `internal/bridge/builtins.go`의 핵심 심볼/상수/메서드(`IntroducedIn`, `ThrowsNSError`) 테이블을 Owift 데이터로 포팅.
  2. *(후순위)* `.bridgesupport` XML 파싱은 `owiftc`가 `Stage 2`에 도달한 뒤 추가.
- **완료 기준:** `ResolveMethod` / `VersionGuard` 기본 단위 테스트 통과.

### Phase 4 — `analyzer` (타입 체커 & 제네릭)
- **작업:**
  1. `scope.ow`: 모듈/로컬 스코프 스택 및 모듈 이름 정규화(`DeriveModuleName`), DAG 순환 검사
  2. `builtins.ow`: `String` / `[T]` / `Dict<K, V>` / `Set<T>` / `@cSlice` / `@cArray` 중앙 테이블
  3. `types.ow`: 타입 추론, 대입 호환성, 흐름 기반 옵셔널 좁히기, `try` 튜플 검사
  4. `checker.ow`: 선언/문장/표현식 검사, `switch` 망라성, `override` 프로토콜 체인, `@noarc` ARC 금지 검사
  5. `generics.ow`: POD `object<T>` / `func<T>` 단형화
- **완료 기준:** `compiler/owiftc/src/*.ow` 자기 자신과 `libs/core/` 전체가 `Stage 1` `check`에서 에러 0건.

### Phase 5 — `codegen` (`.h` / `.m` 생성)
- **작업:**
  - Go `internal/codegen/`의 6개 파일 분할 구조를 그대로 미러링:
    - `objc_gen.ow`, `emit_decls.ow`, `emit_stmt.ow`, `emit_expr.ow`, `emit_bridge.ow`, `emit_collections.ow`
  - Phase 0에서 만든 `StringBuilder`로 O(n) 출력 보장.
- **완료 기준:** 핵심 예제(`hello`, `counter_app`, `std.json`)에 대해 `Stage 0`과 `Stage 1`이 생성한 `.h`/`.m`이 `clang -mmacosx-version-min=10.9`로 경고/에러 없이 빌드되고 동일 출력 생성.

### Phase 6 — `compiler` 드라이버 & `owiftc` CLI
- **작업:**
  1. `compiler.ow`: `std.process.run`으로 `clang` 호출, 프레임워크/아키텍처/`macos_min` 플래그 조립, `.owift-build/` 관리
  2. `main.ow`: `check`, `build`, `run`, `test`, `version` 서브커맨드 구현
- **완료 기준:** `owiftc` 단독으로 `examples/counter_app` 및 `libs/core/*` 전체 테스트 통과.

### Phase 7 — 부트스트랩 고정점 검증 (Self-Hosting 달성!)
- **작업:**
  1. `Stage 0` (Go) → `owiftc-s1` 빌드 (`macos_min = "10.9"`)
  2. `owiftc-s1` → `owiftc-s2` 빌드
  3. `owiftc-s2` → `owiftc-s3` 빌드
  4. `diff -ru build-s2/ build-s3/`로 생성된 `.h`/`.m` 바이트 단위 일치 확인
- **완료 기준:**
  - `owiftc-s2`와 `owiftc-s3`의 생성 코드가 100% 동일.
  - `owiftc` 바이너리가 **Go 런타임 의존성 없이 macOS 10.9+**에서 실행 가능 (`otool -l`로 `minos 10.9` 확인).

---

## 5. 운영 원칙 (Go 컴파일러와의 병행)

1. **Go `owift` (`Stage 0`)는 고정점 달성 전까지 유지**합니다. (`Stage 1`이 버그를 만났을 때 즉시 비교/검증할 기준선 역할.)
2. **차분(Differential) 테스트를 기본으로 사용**합니다: 같은 `.ow` 입력을 Go `owift`와 `owiftc`에 넣어 진단 메시지 및 실행 결과를 비교.
3. **고급 도구는 후순위:** `owiftc`가 `Stage 2`를 통과한 이후에 `owiftfmt`, `owift lsp`, `.bridgesupport` XML 파서를 단계적으로 포팅.
4. **Go → Owift 전환 규칙:** 새 언어 기능을 추가할 때는 `Stage 2` 전까지는 Go에 먼저 구현하고, `SelfHostingPlan.md`의 해당 단계 완료 후 Owift 컴파일러에 반영.

---

## 6. 진행 체크리스트

- [x] **Phase 0** `StringBuilder`(`std.strbuf`) / `String.charCodeAt(i)` 사전 stdlib 보강 및 멀티모듈 테스트 검증
- [x] **Phase 1** `token.ow`, `diagnostic.ow`, `lexer.ow`, `ast.ow` (+ `owift test compiler/owiftc` `3 passed, 0 failed`)
- [x] **Phase 2** `config.ow`, `parser.ow` (+ `owift test compiler/owiftc` `5 passed, 0 failed`)
- [x] **Phase 3** `bridge.ow` (`builtins` 포팅, `owift test compiler/owiftc` `7 passed, 0 failed`)
- [x] **Phase 4** `scope.ow`, `checker.ow` (+ `owift test compiler/owiftc` `9 passed, 0 failed`)
- [x] **Phase 5** `codegen.ow` (`StringBuilder` 기반 `.h`/`.m` 생성, `owift test compiler/owiftc` `10 passed, 0 failed`)
- [x] **Phase 6** `compiler.ow`, `main.ow` (`version`/`check`/`build`/`run`, Stage 1 네이티브 바이너리 `owiftc` 빌드 및 `LC_VERSION_MIN_MACOSX 10.9` 확인!)
- [x] **Phase 7** 부트스트랩 결정론/고정점 검증 스크립트(`scripts/verify_bootstrap.sh`, `bootstrap_kernel.ow`, `owiftc emit`, `s2 == s3` 바이트 동일성 및 `LC_VERSION_MIN_MACOSX 10.11` / `libarclite` 유무 자동 폴백 확인 완료)
- [x] **Stage 1.5 확장 (완료)** 함수 매개변수/반환 타입, `if`/`else`, `while`, 대입(`=`), 단항(`-`, `!`), 연산자 우선순위(`||`/`&&`/`==`/`<`/`+`/`*`/`%`), `OWIFT_MACOS_MIN` 지원, `derive_module_name` `@`/공백 치환 (`owift test compiler/owiftc` **`11 passed, 0 failed`**, 네이티브 `owiftc` `fib(10) == 55` 실행 확인)
- [x] **Stage 2 언어 확장 (완료)** `enum`, `switch` (`case`/`default`, 블록/비블록 본문), `class` (필드 기본값 `init`, 메서드, `self`, 생성자 `ClassName()`), 배열 `[T]` (리터럴, 인덱싱, `.append()`, `.count`), `String +` (`_ow_str_concat`) 및 `print(stringVar)` (`owift test compiler/owiftc` **`12 passed, 0 failed`**, `scripts/verify_bootstrap.sh` `s2 == s3` 통과, 네이티브 `owiftc` E2E 출력 `owift-stage2 / 15 / 3 / 3 / 2` 확인)
- [x] **Stage 2 컬렉션/옵셔널/보간 확장 (완료)** `Dict<K, V>`, `Set<T>` (`[:]`/`Dict<K,V>()`/`Set<T>()`, `d[k]` 읽기·쓰기, `hasKey`/`remove`/`insert`/`contains`), `if let`/`guard let`, 문자열 보간 `${...}` (`NSString stringWithFormat:`) (`owift test compiler/owiftc` **`13 passed, 0 failed`**, `scripts/verify_bootstrap.sh` `s2 == s3` 통과, 네이티브 `owiftc` E2E 출력 `hi owift 42 / unwrapped / 1 / 0 / 0` 확인)
- [x] **Stage 2 `for-in` & 멀티모듈 `import` (완료)** `for x in xs`, `import mod [as alias];`, `compile_units()` 멀티모듈 `.h`/`.m` 동시 컴파일 및 링크, `_collect_units()` 재귀 의존성 수집 (`owift test compiler/owiftc` **`14 passed, 0 failed`**, `scripts/verify_bootstrap.sh` `s2 == s3` 통과, 멀티모듈 네이티브 `owiftc` E2E `10 / 20` 확인)
- [x] **Stage 2 자기 소스 전체 `owiftc check` 100% 통과 (완료)** `as` 캐스트, `??` 병합 연산자, `Dict<K, V>{}`/`Set<T>{}`, 점 구분 타입명(`ast.AstNode` 등), 문자열 리터럴 메서드 체이닝(`"ABC".charCodeAt(0)`), 튜플 타입/리터럴/구조분해(`(bool, String)`, `let (ok, err) = ...`), `break`/`continue`/`_` discard, 명명된 호출 인자(`label: expr`), `owiftc.*`/`std.*` 경로 해석(`OWIFT_HOME/libs/core/std/src/`) 반영 → **`compiler/owiftc/src/*.ow` 17/17 및 `std/{strbuf,fs,path,process}.ow` 4/4 전부 `owiftc check` 0 errors!** `std.process.run` GCD 병렬 파이프 드레인으로 대량 Clang stderr 데드락 수정 완료
- [x] **Stage 2 네이티브 코드젠 4차 통과 — 13/14 모듈 Clang 0 errors! (완료)** 튜플 반환(`NSMutableArray *`) 및 구조분해(`let (ok, errMsg) = ...`), `args()`, `std.fs` 브리지(`fileExists`/`isDirectory`/`isRegularFile`/`readFile`/`writeFile`/`NSFileManager` `error:&err`), `StringBuilder.append()` vs 배열 `addObject:` 분리, `indexExpr`/`ifLetStmt` 객체 타입 전파 반영
- [x] **완전 자기 컴파일 (Stage 2 Full → Stage 3 달성! 완료)** `codegen.ow`가 문자열 보간 `${...}` 내부의 복합 표현식을 자체 파서(`parser.parse`)로 재귀 파싱하고 `_ow_str_eq` 문자열 비교(`==`/`!=`, `nil` 비교 제외)를 생성하도록 완성 → **14/14 모듈(`std_{fs,path,process,strbuf}.m`, `owiftc_{ast,checker,codegen,compiler,diagnostic,lexer,parser,scope,token}.m`, `compiler_owiftc_src_main.m`) 전부 통과!**
  - Stage 1(`owiftc`) → Stage 2(`/tmp/owiftc_s2`) 빌드·실행 성공 (`version`, `check main.ow` 0 errors)
  - Stage 2(`/tmp/owiftc_s2`) → Stage 3(`/tmp/owiftc_s3`) 자기 컴파일·실행 성공 (`version`, `check main.ow` 0 errors)
