# `owiftc` 완성도 확장 로드맵 (`OwiftcParityRoadmap.md`)

- **작성 기준:** `owiftc 0.3.0-selfhosted` (Stage 0 → 1 → 2 → 3 달성, **300 KB 네이티브 바이너리**)
- **목적:** Go Stage 0(`bin/owift`)에 의존하지 않고 `owiftc` 단독으로 **프로젝트·외부 라이브러리·핵심 언어 기능**을 단계적으로 지원하기 위한 후속 작업 계획서
- **관련 문서:** [SelfHostingPlan.md](SelfHostingPlan.md), [SELF_HOSTING_GUIDE.md](../manual/SELF_HOSTING_GUIDE.md), [owift-SPEC.md](../spec/owift-SPEC.md)

---

## 현재 상태 요약

| 구분 | 현재 `owiftc` 지원 여부 | 비고 |
| :--- | :---: | :--- |
| 핵심 문법 (`fn`, `enum`, `switch`, `class`, `deinit`, `if`/`else`/`while`/`for-in`, `if let`/`guard let`, `[T]`/`Dict`/`Set`, 튜플, `${...}`, `as`, `??`) | 지원 | 14/14 자기 모듈 & Stage 3 자기 컴파일 완료 |
| 로컬 멀티모듈 `import` 및 `std.{fs,path,process,strbuf}` | 지원 | `OWIFT_HOME` 기준 자동 해석 |
| `@objc { ... }` / `@c { ... }` / `extern "C" fn` / `@cPtr?` / `@cStr?` | 지원 | Foundation.framework 기본 링크 |
| `owift.toml` 프로젝트 빌드 & `[dependencies]` / `frameworks` / `[c_libs]` | **지원 (1단계 완료)** | `config.ow` `[c_libs]` 파싱, 3계층 의존성 해석, `compile_units_ex()` 병합 |
| `std.*` 전체 (`libs/core/std/src/*.ow`) | **14/14 `owiftc check` 0 errors** | `fs`/`path`/`process`/`strbuf` 빌드 검증 + 나머지 `check` 100% 통과 |
| `object` (C `struct`), `@noarc` 검사, 제네릭 단형화, 연관값 `enum`, `protocol`/`override`, `defer`, `try` | **미지원 (2단계)** | Go Stage 0에서 처리 중 |
| `.bridgesupport` XML 파서, `owiftfmt`, `owift lsp` | **미지원 (3단계)** | Go Stage 0에서 처리 중 |

---

## 1단계 — 실사용 프로젝트 & 라이브러리 빌드 지원 (최우선 · 작업량: 작음)

> **목표:** `owiftc` 단독으로 `owift.toml` 프로젝트와 `libs/{core,vendor,user}` 라이브러리를 빌드할 수 있게 함.

- [x] **1-1. `owift.toml` 기반 프로젝트 빌드 (`owiftc build <dir>`)**
  - `compiler/owiftc/src/config.ow`를 `main.ow`에 연결
  - 입력 경로가 디렉터리(또는 `owift.toml`)이면 `[package].entry`, `[package].name`, `[build].macos_min`, `[build].arch`, `[build].frameworks` 읽기
- [x] **1-2. `[dependencies]` 3계층 경로 해석**
  - `core/*` → `$OWIFT_HOME/libs/core/<name>`
  - `vendor/*` → `$OWIFT_HOME/libs/vendor/<name>`
  - `user/*` → `$OWIFT_HOME/libs/user/<name>`
  - 로컬 상대 경로 및 프로젝트 `entry` 재귀 수집
- [x] **1-3. `[build].frameworks` & `[c_libs]` 자동 병합**
  - 의존성 `owift.toml`의 `frameworks`, `include_dirs` (`-I`), `sources` (`.c`), `flags` / `libs` (`-l`) 중복 제거 후 Clang 인자로 전달
  - `compiler.ow`의 `compile_units_ex()`에 `frameworks`, `extraArgs` 옵션 추가
- [x] **1-4. 나머지 `std.*` 모듈 호환성 검증**
  - `lexer.ow` (`0x...` 16진수, `&` 주소 취하기), `parser.ow` (`.case` 단축 표기, `f32`/`f64` 접미사, `bitand`/`bitor`/`xor`/`shl`/`shr`, 함수 본문 내 `@objc`/`@c` `rawBlock`, `object` 선언), `codegen.ow` (`rawBlock` 문장 출력) 반영
  - **`libs/core/std/src/*.ow` 14/14 파일 전부 `owiftc check` 0 errors 통과!**
- [x] **1-5. 완료 기준**
  - Go 없이 `owiftc` Stage 1 & Stage 3 모두 샘플 프로젝트(`owift.toml` + `vendor/cjson` + `std.fs`) 빌드·실행 통과 (`proj-ok / 1`)
  - `make selfhost` 유지 통과

---

## 2단계 — 핵심 언어 기능 동등화 (작업량: 중간)

> **목표:** `owiftc`의 코드젠·검사를 Go `internal/analyzer` + `internal/codegen` 수준으로 끌어올림.

- [ ] **2-1. 실제 타입 테이블 도입 (`codegen.ow` 휴리스틱 교체)**
  - 현재 `objVars` / `strVars` / `dictVars` / `fieldTypes` 기반 추정을 `Type` 객체 및 함수 시그니처 테이블로 교체
  - 크로스 모듈 함수 반환 타입 및 클래스 필드 타입 정확한 조회
- [ ] **2-2. 값 타입 `object` 및 `@noarc` 실시간 경계 검사**
  - `object` → 순수 C `struct` 생성 및 `mutating fn`
  - `@noarc` 내부 ARC 객체·`String`·컬렉션·`@objc` 금지 검사
- [ ] **2-3. 현대적 제어 흐름 & 객체지향 완성**
  - 연관값 `enum` (Tagged Union), `protocol` / `override` / `super.init()`
  - `defer`, `try` / `return try` 조기 에러 전파
  - `switch` 망라성(Exhaustiveness) 검사
- [ ] **2-4. 사용자 정의 제네릭 단형화**
  - `object<T>`, `fn<T>`, `@noarc fn<T>`
- [ ] **2-5. 개발 도구 명령어 추가**
  - `owiftc test` (단위 테스트 러너)
  - `owiftc build --app` (macOS `.app` 번들러)
  - `owiftc install` (네이티브 `owiftc` 단독 설치)

---

## 3단계 — 100% Go 대체 (작업량: 큼 · 장기)

> **목표:** Go `bin/owift` 없이도 모든 생태계 도구를 `owiftc`로 제공.

- [ ] **3-1. `.bridgesupport` XML 파서 포팅**
  - Cocoa / AppKit / Foundation 전체 메서드 시그니처 및 `IntroducedIn` 버전 가드 자동 조회
- [ ] **3-2. `owiftfmt` 포매터 포팅**
- [ ] **3-3. `owift lsp` (LSP 3.17 서버) 포팅**

---

## 4단계 — 범용/서버용 표준 라이브러리 강화 & 경량 패키지 매니저 (장기)

> **목표:** macOS 네이티브의 강점(초경량·시스템 프레임워크 직결)을 유지하면서 범용 CLI·서버·라이브러리 배포 생태계를 확장.

- [ ] **4-1. 범용/서버용 `std.*` 강화**
  - `std.http` 확장: 경량 HTTP 서버(GCD / POSIX 소켓 기반, 라우팅·정적 파일·JSON 응답) 및 TLS/HTTPS 클라이언트 보강
  - `std.crypto`: macOS `CommonCrypto` / `Security.framework` 래핑 (SHA-256, HMAC, AES-GCM, 난수 생성)
  - `std.compress` / `std.archive`: macOS 기본 `zlib` / `libcompression` 기반 gzip/zlib 압축·해제 및 tar/zip 아카이브
  - `std.async` / 동시성 헬퍼: GCD(`dispatch_async`, `dispatch_group`, `dispatch_semaphore`, 직렬/병렬 큐)를 안전한 Owift API로 래핑
  - `std.sql` / `std.db`: `owift_db`(SQLite)와의 표준 인터페이스 통일
  - `std.cli`: `std.args` 확장 (플래그/서브커맨드/자동 도움말 파서)
- [ ] **4-2. 경량 Git 기반 패키지 매니저 (`owift pkg` / `owift add`)**
  - `owift.toml`의 `[dependencies]`에 Git URL + 태그/커밋 지원 (예: `my_lib = { git = "https://...", tag = "v1.0.0" }`)
  - `owift add <git_url>[@tag]` → `$OWIFT_HOME/libs/user/` 또는 `.owift-packages/`로 `git clone --depth 1`
  - `owift.lock`으로 정확한 커밋 해시 고정(재현 가능한 빌드)
  - `owift update` / `owift remove` / `owift list`
  - 기존 `[dependencies]` 3계층(`core`/`vendor`/`user`) 및 `frameworks`/`[c_libs]` 자동 병합 로직을 그대로 재사용
- [ ] **4-3. 외부 C 라이브러리 자동 래핑 도구 (`owift wrap <header.h>`)**
  - Apple Clang `clang -Xclang -ast-dump=json -fsyntax-only <header.h>` 기반 AST 추출 (`ffigen`/`bindgen` 스타일)
  - C 함수 선언(`extern "C" fn`), `enum`, 단순 `#define` 상수, 불투명 포인터(`@cPtr?`), `object` 후보를 `src/<name>.ow` 초안으로 자동 생성
  - `include_dirs`, `sources`, `frameworks`가 포함된 `owift.toml` 스캐폴딩 자동 생성
  - 함수 포인터 콜백/가변 인자(`...`)/함수형 매크로는 `// TODO: manual wrapper` 주석으로 표시하고, RAII(`deinit`/`dispose()`)는 수동 보정

---

## 작업 시 지켜야 할 원칙

1. **항상 `make selfhost` 통과 유지:** 기능 하나를 붙일 때마다 Stage 0 → 1 → 2 → 3 자기 컴파일이 깨지지 않는지 확인.
2. **Stage 0 호환성 유지:** `compiler/owiftc/src/*.ow`는 계속 Go `owift`와 네이티브 `owiftc` 양쪽에서 빌드·테스트되어야 함.
3. **Go `owift`와 분리 유지:** `owiftc`는 `compiler/owiftc/dist/owiftc` 및 `.owiftc-build/`에만 산출물을 두고 `bin/owift`를 덮어쓰지 않음.
4. **단계별 커밋:** 1단계의 각 소항목(1-1 ~ 1-4) 단위로 검증 후 커밋·푸시.
