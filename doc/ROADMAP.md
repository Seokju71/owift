# Owift 통합 로드맵 & 개선 내역 (`doc/ROADMAP.md`)

> **기준 버전:** Owift **v0.3.0** (`owiftc 0.3.0-selfhosted`, Stage 0 → 1 → 2 → 3 자기 컴파일 달성)  
> **이 문서는 기존 7개 문서**(`roadmap/IMPROVEMENTS.md`, `roadmap/LanguageCompletenessPlan.md`, `roadmap/FrameworkWrapperPlan.md`, `roadmap/SelfHostingPlan.md`, `roadmap/OwiftcParityRoadmap.md`, `improvements/Owift-Improvement-Ideas.md`, `improvements/SPEC_NOTES.md`)의 **중복 내용을 정리하고 하나로 통합한 마스터 로드맵**입니다.  
> **관련 문서:** [SPEC.md](SPEC.md) · [MANUAL.md](manual/MANUAL.md) · [CORE_LIBS.md](manual/CORE_LIBS.md) · [SELF_HOSTING_GUIDE.md](manual/SELF_HOSTING_GUIDE.md)

---

## 1. 남은 로드맵 (미구현 / 예정)

현재 Go Stage 0(`bin/owift`)의 언어·표준 라이브러리·프레임워크 래퍼(P0~P5)와 `owiftc` 1단계 프로젝트 빌드는 **모두 완료**되었습니다. 남아 있는 주요 과제는 **`owiftc`의 Go Stage 0 동등화 및 생태계 확장**입니다.

### 1.1 `owiftc` 2단계 — 핵심 언어 기능 동등화 *(중간 규모)*
> **목표:** `owiftc`의 코드젠·검사를 Go `internal/analyzer` + `internal/codegen` 수준으로 끌어올림.

- [ ] **2-1. 실제 타입 테이블 도입 (`codegen.ow` 휴리스틱 교체)**
  - `objVars` / `strVars` / `dictVars` / `fieldTypes` 기반 추정을 `Type` 객체 및 함수 시그니처 테이블로 교체
  - 크로스 모듈 함수 반환 타입 및 클래스 필드 타입 정확한 조회
- [ ] **2-2. 값 타입 `object` 및 `@noarc` 실시간 경계 검사**
  - `object` → 순수 C `struct` 생성 및 `mutating fn`
  - `@noarc` 내부 ARC 객체·`String`·컬렉션·`@objc` 금지 검사
- [ ] **2-3. 현대적 제어 흐름 & 객체지향 완성**
  - 연관값 `enum` (Tagged Union), `protocol` / `override` / `super.init()`
  - `defer`, `try` / `return try` 조기 에러 전파
  - `switch` 망라성(Exhaustiveness) 검사
- [ ] **2-4. 사용자 정의 제네릭 단형화** (`object<T>`, `fn<T>`, `@noarc fn<T>`)
- [ ] **2-5. 개발 도구 명령어 추가** (`owiftc test`, `owiftc build --app`, `owiftc install`)

### 1.2 `owiftc` 3단계 — 100% Go 대체 *(장기)*
- [ ] **3-1. `.bridgesupport` XML 파서 포팅** (Cocoa / AppKit / Foundation 전체 시그니처 & `IntroducedIn` 가드)
- [ ] **3-2. `owiftfmt` 포매터 포팅**
- [ ] **3-3. `owift lsp` (LSP 3.17 서버) 포팅**

### 1.3 `owiftc` 4단계 — 범용/서버용 `std.*` 강화 & 패키지 매니저 *(장기)*
- [ ] **4-1. 범용/서버용 `std.*` 확장**
  - `std.http`: 경량 HTTP 서버(GCD / POSIX 소켓) 및 TLS/HTTPS 클라이언트 보강
  - `std.crypto`: `CommonCrypto` / `Security.framework` 래핑 (SHA-256, HMAC, AES-GCM, 난수)
  - `std.compress` / `std.archive`: `zlib` / `libcompression` 기반 gzip/zlib 및 tar/zip
  - `std.async`: GCD(`dispatch_async`, `dispatch_group`, `dispatch_semaphore`) 안전 래핑
  - `std.sql` / `std.db`: `owift_db`(SQLite) 인터페이스 통일
  - `std.cli`: `std.args` 확장 (플래그/서브커맨드/자동 도움말)
- [ ] **4-2. 경량 Git 기반 패키지 매니저 (`owift pkg` / `owift add`)**
  - `owift.toml` `[dependencies]`에 `{ git = "...", tag = "..." }` 지원
  - `owift add` / `update` / `remove` / `list` 및 `owift.lock` 커밋 해시 고정
- [ ] **4-3. 외부 C 라이브러리 자동 래핑 (`owift wrap <header.h>`)** *(Go Stage 0 기본 구현 존재: `cmd/owift/wrap_cmd.go`)*
  - Apple Clang `ast-dump=json` 기반 `extern "C" fn`, `enum`, `#define`, 불투명 포인터, `owift.toml` 스캐폴딩 고도화

### 작업 원칙
1. 항상 `go test ./...`와 `make selfhost`(Stage 0 → 1 → 2 → 3) 통과를 유지한다.
2. `compiler/owiftc/src/*.ow`는 Go `owift`와 네이티브 `owiftc` 양쪽에서 빌드·테스트 가능해야 한다.
3. `owiftc` 산출물은 `compiler/owiftc/dist/owiftc` 및 `.owiftc-build/`에만 두고 `bin/owift`를 덮어쓰지 않는다.

---

## 2. 완료된 마일스톤 요약

### 2.1 언어 · 컴파일러 코어 (P0 ~ P5 & 개선 아이디어)

| 구분 | 주요 완료 항목 |
| :--- | :--- |
| **타입 체커 & 안전성 (P0)** | Phase 1/2 정적 타입 검사, 비-`void` 분기 `return` 누락 검사, 미선언 식별자 검사, 진단 코드 체계(`internal/diagnostic/codes.go`: `E1xxx`~`E6xxx`, `W2001`~`W2003`) |
| **제어 흐름 & 에러 처리** | `switch` & `enum` 망라성 검사, 연관값 `enum`(Tagged Union), `guard let` / `guard cond`, 흐름 기반 옵셔널 좁히기(참조 + 값 옵셔널), `try` / `return try` / 임의 하위 표현식 `try`, `else err { ... }`, Error Taint Analysis(`E4001`), 지연 초기화 `let`(확정 초기화 검사), 한 줄 `defer` |
| **제네릭 & 컬렉션** | 사용자 정의 POD `object<T>` / `fn<T>` / `@noarc fn<T>` 단형화 + 프로토콜 제약(`T: Proto`), `Set<T>`, `[T].map`/`filter`/`reduce`, `Dict.mapValues`/`filter`, 타입 기반 컬렉션 변경 메서드 검사 중앙화(`internal/analyzer/builtins.go`) |
| **리터럴 & 저수준 / `@noarc`** | `f32` 문맥 추론 & 정수 리터럴 실수 승격, 명시 접미사(`0.5f32`, `1_000_000i64`, `10u32`), 원시 문자열 `r"..."`, 바이트 문자열 `b"..."`, `bitcast<T>(x)`, `unsafe { ... }`, `flags`(`NS_OPTIONS`), `inout`/`&`, `@cSlice<T>`, `@cPtr<T>?`, `@cArray<T, N>`, `&state` 주소 취하기 / `(*ptr).field`, `@effect(none\|alloc\|io)`, `@link` / `@export`, `@objc(brw/mut/out)` 경계 계약, 디버그 `RealtimeGuard`, `std.rt`(`Arena4K`, `RingBufferF32`, `FixedString64`) |
| **Cocoa 호환성 & 아키텍처** | `if @available(macOS X.Y)` & `bridge` `IntroducedIn` 버전 가드, `override` 상속 프로토콜 체인 탐색, `let _ = expr;` 다중 discard, 패키지 self-import, `objc_gen.go` 6개 파일 분할, `import` 세미콜론 선택 허용 규칙 확정, Apple Clang 우선 선택 + `OWIFT_CLANG`, `OWIFT_MACOS_MIN`, **Apple Silicon(`arm64` 기본값 `minos 11.0`, `OWIFT_ARCH`, `universal` `lipo` 결합)**, GCD 기반 동시성 모델 확정(`SPEC.md` §12) |
| **CLI & 개발 도구** | `owift test`(`assert`/`assertEq`), `owift fmt [--check \| --stdout]`, `owift watch`, `owift lsp`(LSP 3.17 + VS Code 확장), `//go:embed` 기반 `std.*` 바이너리 내장 |

### 2.2 표준 라이브러리 (`std.*`) & 프레임워크 래퍼 (`libs/core/`, `libs/vendor/`)

- **`std.*` (자동 해석, `owift test libs/core/std` 5/5 PASS):** `path`, `fs`, `json`(순수 Owift, `\uXXXX` 서로게이트 디코딩), `rt`, `log`, `args`, `regex`(단일 shim), `process`(GCD 병렬 stderr 드레인), `http`, `cf`(`CFHandle` RAII), `strbuf`(`StringBuilder`), `time`, `encoding`.
- **`cocoa_ui` (P0~P4):** `app.on_main`/Timer, `AppWindow`, `ProgressBar`/`PopupButton`/`TextView`, `clipboard`, `menu`, `dialog`, `layout`, `compat`, `-Werror=unguarded-availability` (`10.9`).
- **비-Cocoa 코어 래퍼 7종 + 데모 예제 6종 (`owift test` 모두 PASS):**

| 패키지 | 프레임워크 | 데모 / 비고 |
| :--- | :--- | :--- |
| `owift_math` | `Accelerate` (`math.h`, `vDSP`) | `examples/audio_demo/` |
| `owift_audio` | `AudioToolbox`, `CoreAudio`, `CoreMIDI` | `examples/audio_demo/` (단일 shim, `AudioUnit` 링크) |
| `owift_net` | `Network` (10.14+) + POSIX 폴백 (10.9+) | `examples/net_demo/` (`tcp.ow` 11→1, `@cArray<i8, 4096>`) |
| `owift_gfx` | `CoreGraphics`, `CoreImage`, `ImageIO` | `examples/gfx_demo/` (`std.cf.CFHandle`) |
| `owift_sec` | `Security` | `examples/sec_demo/` (단일 shim) |
| `owift_metal` | `Metal` (10.11+, `MTLCopyAllDevices()` 폴백) | `examples/metal_demo/` (다중 버퍼, 2D/3D) |
| `owift_io` | `IOKit` (USB, 시리얼, 배터리) | `examples/io_demo/` (단일 shim) |

- **사전 내장 벤더 패키지 (`libs/vendor/`):** `clap`, `miniaudio`, `stb`, `cjson`, `raylib` (`[c_libs]` 자동 병합, opt-in 사용).

#### `libs/core/` `@objc` 블록 축소 성과
| 패키지 | 기준선 | 리팩터링 후 | 비고 |
| :--- | :---: | :---: | :--- |
| `std` | 55 | **5** | `json` 27→0, `path` 7→0, `fs` 12→2, `process` 3→1, `regex` 5→1, `http` 1 |
| `cocoa_ui` | 37 | **17** | `controls` 20→4, `dialog` 5→1, `layout` 0 |
| 비-Cocoa 6종 합계 | 61 | **26** | `tcp.ow` 11→1, `out.ow` 7→1, `posix_tcp.ow` 8→2, `canvas.ow` 7→2, `iokit.ow` 4→1 등 |

### 2.3 셀프 호스팅 컴파일러 (`owiftc 0.3.0-selfhosted`)
상세 절차 및 CLI 사용법은 [SELF_HOSTING_GUIDE.md](manual/SELF_HOSTING_GUIDE.md)를 참조하세요.

- [x] **Phase 0~7 & Stage 2 → Stage 3 달성:** `std.strbuf`/`charCodeAt` 보강, `token`/`diagnostic`/`lexer`/`ast`/`config`/`parser`/`bridge`/`scope`/`checker`/`codegen`/`compiler`/`main` 구현, `scripts/verify_bootstrap.sh`(`s2 == s3` 바이트 동일성) 및 `make selfhost` 통과.
- [x] **`owiftc` 1단계 (프로젝트 빌드):** `owift.toml` 파싱, `[dependencies]` 3계층(`core`/`vendor`/`user`) 해석, `[build].frameworks`·`[c_libs]` 자동 병합, `std.*` 14/14 `owiftc check` 0 errors.
- [x] **Apple Silicon 지원:** `compiler.ow`/`main.ow`에서 `-arch`, `OWIFT_ARCH`, `OWIFT_CLANG`, `arm64`(`minos >= 11.0`), `universal`(`lipo -create`) 지원 및 `make selfhost` 재검증 완료.

---

## 3. 도입하지 않을 항목 (Non-Goals)

| 기능 | 출처 | 미도입 이유 |
| :--- | :--- | :--- |
| 수동 소유권 (`own`/`mov`/`brw`) & `@retire` | Topaz, Dmin | Objective-C ARC가 일반 메모리를 관리하므로 불필요한 복잡도 증가 |
| `dyn T` fat pointer | Dmin | Objective-C 런타임과 `id<Protocol>`이 동적 디스패치를 네이티브로 제공 |
| 단어형 논리 연산자 (`and`/`or`/`not`) | Topaz, Dmin | `&&`/`||`/`!`를 유지하고 비트 연산자만 키워드(`bitand`/`bitor` 등)로 분리 |
| 공개 표시 `^` | Dmin | 식별자 뒤 `*` 접미사로 확정 |
| 전역 non-null 강제 (`?*T` vs `*T`) | Dmin | Cocoa/AppKit API 전반의 `nil` 관례와 마찰 |
| 형제 블록 변수 강제 맹글링 (`x__1`) | Topaz | C/Obj-C는 블록 스코프를 네이티브로 지원 |
| `self.` 금지 / `/` 정수 나눗셈 금지(`idiv`) | Pawift | `self.x`와 일반 `/`가 더 익숙하고 명확함 |
| 튜플·`?.`·기본 인자 제거 | Pawift | ARC 안전 C `struct` 튜플 반환 등 Owift 핵심 강점과 반대 방향 |
| 대소문자 충돌 금지 (`E0415`) | Pawift | 대소문자를 구분하는 C/Obj-C에서는 불필요 |
