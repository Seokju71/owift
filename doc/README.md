# Owift 문서 인덱스 (`doc/README.md`)

> **기준 버전:** Owift **v0.3.0**  
> 이 문서는 `doc/` 내부 문서를 역할별로 분류하고, 코드베이스 기준 **구현 완료(`[x]`) / 미구현(`[ ]`)** 현황을 한눈에 파악하기 위한 마스터 인덱스입니다.

---

## 디렉터리 구조 및 분류 기준

```text
doc/
├── README.md                          # 문서 분류 안내 & 구현/미구현 체크리스트 (현재 파일)
├── manual/                            # 1. 사용자 매뉴얼 & 라이브러리 API 레퍼런스
│   ├── MANUAL.md
│   ├── CORE_LIBS.md
│   ├── SELF_HOSTING_GUIDE.md
│   └── WRAPPING_GUIDE.md
├── spec/                              # 2. AI용 SPEC & 확정 명세서
│   ├── owift-SPEC.md
│   ├── Owift-Module-Alias-Spec.md
│   └── CocoaSpec.md
├── roadmap/                           # 3. 개발 로드맵 & 구현 계획서
│   ├── IMPROVEMENTS.md
│   ├── LanguageCompletenessPlan.md
│   ├── SelfHostingPlan.md
│   ├── OwiftcParityRoadmap.md
│   └── FrameworkWrapperPlan.md
├── improvements/                      # 4. 개선사항 아이디어 & 실전 검증 노트
│   ├── Owift-Improvement-Ideas.md
│   └── SPEC_NOTES.md
└── archive/                           # 5. 이전 버전 기록 (v0.2.5 / 초기 Stage 완료본)
    ├── Owift-Roadmap.md
    └── Owift-V0-2-5.md
```

### 분류 기준 요약
| 폴더 | 대상 독자 / 목적 | 포함 원칙 |
| :--- | :--- | :--- |
| **`manual/`** | 사용자 · 앱 개발자 | 문법 사용법, CLI, 표준/코어 라이브러리 API 레퍼런스 |
| **`spec/`** | AI 에이전트 · 컴파일러 개발자 | 구현 검증 완료된 확정 규칙, 금지 패턴, 아키텍처 제약 |
| **`roadmap/`** | 프로젝트 관리 · 기여자 | 단계별 마일스톤, 진행 상태, 중·장기 개발 계획 |
| **`improvements/`** | 언어 설계 · 리서치 | 외부 언어 아이디어, 실전 검증에서 나온 개선 후보 |
| **`archive/`** | 참고용 히스토리 | 현행 v0.3.0 문서로 대체되었거나 완료된 과거 설계/작업지시문 |

---

## 전체 문서 상태 요약

### 1. 사용자 매뉴얼 (`manual/`)
- [x] [MANUAL.md](manual/MANUAL.md) — Owift v0.3.0 문법 매뉴얼, CLI, AI 코딩 체크리스트 *(구현 완료 반영)*
- [x] [CORE_LIBS.md](manual/CORE_LIBS.md) — `libs/core/` 표준 라이브러리(`std.*`) 및 프레임워크 래퍼 API 레퍼런스 *(구현 완료 반영)*
- [x] [SELF_HOSTING_GUIDE.md](manual/SELF_HOSTING_GUIDE.md) — `owiftc 0.3.0-selfhosted` 부트스트랩(Stage 0 → 1 → 2 → 3) 및 CLI 사용 가이드 *(신규 작성)*
- [x] [WRAPPING_GUIDE.md](manual/WRAPPING_GUIDE.md) — 프레임워크 / C 라이브러리 래핑 완벽 가이드 (초보자용) *(신규 작성)*

### 2. AI용 SPEC & 확정 명세서 (`spec/`)
- [x] [owift-SPEC.md](spec/owift-SPEC.md) — v0.3.0 통합 언어 명세서 & AI 참조 스펙 *(구현 검증 완료)*
- [x] [Owift-Module-Alias-Spec.md](spec/Owift-Module-Alias-Spec.md) — 모듈 별칭(`import ... as ...`) 확정 스펙 v1.0 *(구현 완료)*
- [x] [CocoaSpec.md](spec/CocoaSpec.md) — `cocoa_ui` 래퍼 아키텍처 및 macOS 10.9+ 호환성 스펙 *(Phase 1~3, P0~P3 구현 완료)*

### 3. 개발 로드맵 (`roadmap/`)
- [x] [FrameworkWrapperPlan.md](roadmap/FrameworkWrapperPlan.md) — 비-Cocoa macOS 프레임워크 래퍼 7종 계획 *(1~5순위, `owift_math`, 예제 6종, 확장 항목 모두 완료)*
- [x] [IMPROVEMENTS.md](roadmap/IMPROVEMENTS.md) — 통합 개선 로드맵 *(P0~P5 완료)*
- [x] [LanguageCompletenessPlan.md](roadmap/LanguageCompletenessPlan.md) — 언어 완성도 개선 계획 *(Phase 1~6(P5) 완료)*
- [x] [SelfHostingPlan.md](roadmap/SelfHostingPlan.md) — Go → Owift 셀프 호스팅 컴파일러 계획 *(**Stage 0 → 1 → 2 → 3 완전 자기 컴파일 달성!** — 상세 절차는 `manual/SELF_HOSTING_GUIDE.md` 참조)*
- [ ] [OwiftcParityRoadmap.md](roadmap/OwiftcParityRoadmap.md) — `owiftc` 완성도 확장 로드맵 *(1단계 `owift.toml`/의존성, 2단계 핵심 언어 동등화, 3단계 도구 포팅)*

### 4. 개선사항 & 설계 노트 (`improvements/`)
- [x] [Owift-Improvement-Ideas.md](improvements/Owift-Improvement-Ideas.md) — Topaz/Dmin/Pawift 참고 개선 아이디어 *(전체 구현 완료)*
- [ ] [SPEC_NOTES.md](improvements/SPEC_NOTES.md) — v0.2.5 실전 검증 노트 및 v0.2.6+ 개선 후보 *(대부분 반영 완료, 일부 후속 검토)*

### 5. 아카이브 (`archive/`)
- [x] [Owift-Roadmap.md](archive/Owift-Roadmap.md) — 초기 Stage 0~4 구현 작업지시문 *(전 단계 완료, 현행 로드맵은 `roadmap/` 참조)*
- [x] [Owift-V0-2-5.md](archive/Owift-V0-2-5.md) — v0.2.5 구버전 아키텍처 및 언어 명세서 *(현행 스펙은 `spec/owift-SPEC.md` 참조)*

---

## 세부 구현 / 미구현 체크리스트

### ✅ 구현 완료 (`[x]`)

#### 언어 · 컴파일러 코어 (`spec/owift-SPEC.md`, `roadmap/IMPROVEMENTS.md` P0~P4)
- [x] Stage 0~4 기반 파이프라인 (`token`, `lexer`, `parser`, `bridge`, `analyzer`, `codegen`, `compiler`, CLI)
- [x] 프론트엔드 정적 타입 체커 강화 (Phase 1 & 2)
- [x] `switch` 문 & `enum` 완전성(Exhaustiveness) 검사, 연관값 `enum`(Tagged Union)
- [x] `guard let` / `guard cond` 조기 탈출 및 흐름 기반 옵셔널 좁히기(`if x != nil`, `guard x != nil`)
- [x] 사용자 정의 제네릭 (`object<T>`, `fn<T>`, `@noarc fn<T>`) C 단형화
- [x] `try` / `return try` 조기 에러 전파 (`(T?, NSError?)`)
- [x] `let _ = expr;` 다중 discard, `override` 상속 프로토콜 체인 탐색, 패키지 self-import
- [x] `if @available(macOS X.Y)` 문법 및 `bridge` `IntroducedIn` 컴파일 타임 버전 가드
- [x] `f32` 문맥 기반 리터럴 추론 & Swift 방식 정수 리터럴 실수 승격
- [x] `inout` / `&`, `@cSlice<T>`, `@cPtr<T>?`, `@cArray<T, N>`, `&state` 주소 취하기, `(*ptr).field` 역참조
- [x] `Set<T>`, `[T].map`/`filter`/`reduce`, `Dict.mapValues`/`filter`
- [x] `internal/codegen/objc_gen.go` 6개 파일 모듈 분할
- [x] `import` 세미콜론 선택 허용 규칙 확정 (생략 권장)

#### 도구 · 표준 라이브러리 · 프레임워크 래퍼 (`manual/CORE_LIBS.md`, `roadmap/FrameworkWrapperPlan.md`)
- [x] 내장 테스트 러너 (`owift test`, `assert`/`assertEq`)
- [x] 코드 포매터 (`owift fmt [--check | --stdout]`)
- [x] 언어 서버 (`owift lsp`) 및 VS Code 확장 연동
- [x] `std.*` 자동 해석 (`path`, `fs`, `json`, `rt`, `log`, `args` 순수 Owift 0 `@objc`, `regex`, `process`, `http`, `cf`, `strbuf`, `time`, `encoding`)
- [x] `cocoa_ui` P0~P4 (`app.on_main`/`Timer`, `AppWindow`, `ProgressBar`/`PopupButton`/`TextView`, `clipboard`, `menu`, `dialog` 0 `@objc`, `layout` 0 `@objc`, `compat`, `-Werror=unguarded-availability`)
- [x] 비-Cocoa 코어 래퍼 8종 (`owift_db`, `owift_math`, `owift_audio`, `owift_net`, `owift_gfx`, `owift_sec`, `owift_metal`, `owift_io`) 및 데모 예제 (`profile_window` 포함)
- [x] 사전 내장 서드파티 벤더 패키지 4종 (`libs/vendor/`: `clap`, `miniaudio`, `stb`, `cjson` — `[c_libs]` 자동 병합, opt-in 사용)
- [x] 내장 헬퍼 추가 (`makeError`, `isDirectory`, `isRegularFile`) 및 `libs/core/` 전체 `@objc` 단일 shim 통일 (파일당 ≤ 1)

#### `improvements/Owift-Improvement-Ideas.md` 중 실제 코드에 이미 반영된 항목
- [x] 구조화된 진단 코드 상수 정의 (`internal/diagnostic/codes.go`: `E1xxx`~`E6xxx`, `W2001`~`W2003`)
- [x] Error Taint Analysis (`E4001` / `CodeUncheckedError` 검사)
- [x] `else err { ... }` 이탈 블록 (`let text = readFile(path) else err { ... }`)
- [x] `extern "C"` `@effect(none | alloc | io)` 속성 파싱/검증
- [x] 바이트 문자열 리터럴 `b"..."` (`@cStr`, `@noarc` 안전)
- [x] `bitcast<T>(x)` 비트 재해석 내장 표현식
- [x] `owift test`, `owift fmt`, `owift lsp` CLI 도구

#### `improvements/SPEC_NOTES.md` 반영 항목
- [x] Apple Clang(`/usr/bin/clang`) 기본 우선 선택 & `OWIFT_CLANG` 오버라이드
- [x] `owift.toml` `build.frameworks` 헤더 자동 임포트
- [x] 로컬 변수 타입 추론 및 `${...}` 64비트 무절삭 보간
- [x] 튜플 반환 C99 compound literal 캐스트 및 중첩 옵셔널(`??`) 감지
- [x] POD `object` 생성자 리터럴 문법 (`FilterState(a0: ..., b1: ...)`)
- [x] 부동소수점 리터럴 문맥 추론 (`f32` vs `f64`)
- [x] Cocoa 메시지 전송 1급 문법 코드젠 확대 (`builtins.go` + `bridge` 직결)
- [x] `import` 세미콜론 규칙 정리 (생략 권장, `;` 선택 허용)

---

### ⬜ 미구현 / 예정 (`[ ]`)

#### P5 — v1.0 마감 로드맵 (`roadmap/IMPROVEMENTS.md`, `roadmap/LanguageCompletenessPlan.md`)
- [x] **P5-1** 문법·타입 정교화: `try` 임의 하위 표현식(`foo(try bar())`), 값 옵셔널(`i64?` 등) 흐름 기반 좁히기, 제네릭 프로토콜 제약(`T: Proto`)
- [x] **P5-2** `std` 세부 마감: `std.json` `\uXXXX` 유니코드 이스케이프 디코딩, `std.regex` 단일 shim 축소(`@objc` 5 → 1, `std` 9 → 5), `owift test libs/core/std` 자체 회귀 테스트 추가 (`5 passed, 0 failed`)
- [x] **P5-3** 비-Cocoa 코어 래퍼 경계 개선: `owift_net`(`tcp.ow` 11→1), `owift_audio`(`out.ow` 7→1) 등 단일 shim 통합(전체 `@objc` 61→26) 및 6개 패키지 `owift test` PASS
- [x] **P5-4** 동시성 모델(GCD 기반 콜백 캡처 안전성 명세 `spec/owift-SPEC.md` §12 확정) 및 실전 앱 도그푸딩 검증(`counter_app` `8/8 PASS`, `gui_app`/`dsp_core`/`algo_stress` `0 errors`)

#### 셀프 호스팅 컴파일러 (`roadmap/SelfHostingPlan.md`)
- [x] **Phase 0** 사전 stdlib 보강 (`std.strbuf` `StringBuilder`, `String.charCodeAt(i)`)
- [x] **Phase 1** `token.ow`, `diagnostic.ow`, `lexer.ow`, `ast.ow` (+ `owift test compiler/owiftc` `3 passed, 0 failed`)
- [x] **Phase 2** `config.ow`, `parser.ow` (+ `owift test compiler/owiftc` `5 passed, 0 failed`)
- [x] **Phase 3** `bridge.ow` (`builtins` 포팅, `owift test compiler/owiftc` `7 passed, 0 failed`)
- [x] **Phase 4** `scope.ow`, `checker.ow` (+ `owift test compiler/owiftc` `9 passed, 0 failed`)
- [x] **Phase 5** `codegen.ow` (`StringBuilder` 기반 `.h`/`.m` 생성, `owift test compiler/owiftc` `10 passed, 0 failed`)
- [x] **Phase 6** `compiler.ow`, `main.ow` (Stage 1 네이티브 `owiftc` 빌드 및 `minos 10.9` 확인 완료)
- [x] **Phase 7** 부트스트랩 검증 스크립트(`scripts/verify_bootstrap.sh`, `owiftc emit` 결정론 `s2 == s3` 및 `minos 10.9` 확인 완료)

#### 개선 아이디어 백로그 (`improvements/Owift-Improvement-Ideas.md`, `improvements/SPEC_NOTES.md`)
- [x] 경고 규칙 `W2001`(미사용 반환값), `W2002`(도달 불가 와일드카드 팔), `W2003`(`> 64B` POD 복사) analyzer 연동 (`TestImprovementWarningsW2001W2002W2003` PASS)
- [x] 숫자 리터럴 명시 접미사 (`0.5f32`, `1.0f64`, `10u32`, `10i32`, `1_000_000i64`, `5u64`) 및 밑줄 구분자 (`TestNumericLiteralSuffixesEndToEnd` PASS)
- [x] `//go:embed` 기반 표준 `.ow` 모듈 바이너리 내장 (`internal/stdlib`, `resolveStdImports` 폴백)
- [x] 디버그 `@noarc` 런타임 가드 (`RealtimeGuard`, `objc_gen.go`) 및 `std.rt` 유틸리티 (`Arena4K`, `RingBufferF32`, `FixedString64`)
- [x] `owift watch` CLI 서브커맨드 (`cmd/owift/watch_cmd.go`)
- [x] 지연 초기화 `let` + 확정 초기화 검사 (`TestDelayedInitLetDefiniteAssignment` PASS)
- [x] 타입 안전 `flags` 선언 (`NS_OPTIONS`, `TestFlagsDeclarationEndToEnd` PASS)
- [x] 원시 문자열(`r"..."`) 리터럴 (`TestRawStringSingleLineDeferAndUnsafeEndToEnd` PASS)
- [x] 한 줄 `defer stmt;` & `unsafe { ... }` 블록 (`TestRawStringSingleLineDeferAndUnsafeEndToEnd` PASS)
- [x] `@objc` 경계 계약(`brw`/`mut`/`out`), `@link("...")` / `@export("c_name")` (`TestLinkExportAndObjCContractEndToEnd` PASS)
