# `owift` (오위프트) v0.2.5 최종 통합 아키텍처 및 언어 명세서 (`SPEC.md`)

## 버전 규칙 (Version Policy)

- 현재 버전: **v0.2.5**
- 버전 형식: `MAJOR.MINOR.PATCH`를 따른다.
- **0.x.x = 개발 중.** 스펙이 바뀔 수 있으며, 하위 호환을 보장하지 않는다.
- **1.0.0 = 첫 안정판.** 여기서부터 하위 호환을 지키기 시작한다.
- `1.0`은 “이제 이 스펙은 웬만하면 안 바꾼다”고 선언할 수 있을 때 올린다.
- 스펙 파일명은 버전을 포함한다. 예: `owift_v0_2_5.md`
- 별도 주제 스펙(예: 모듈 별칭 스펙)은 메인 스펙 버전을 따르지 않고, 각 문서의 버전을 따로 표기한다.


## 1. 프로젝트 개요 및 기술 스택

* **프로젝트명:** `owift` (Swift 스타일 고수준 문법 $\rightarrow$ 순수 Objective-C `.h`/`.m` 및 C 하이브리드 트랜스파일러)
* **호스트 개발 환경:** macOS 12 Monterey (`x86_64` / `arm64`) + **Go 1.20+** (`go.mod` 기반 표준 모듈 구조, 외부 의존성 0개)
  * **Go 1.20+ 핵심 활용:** 제네릭(`OrderedMap[K, V]`, `Stack[T]`)을 통한 결정적 코드젠 및 스코프 관리, `//go:embed` 기반 단일 바이너리 템플릿 내장, `errors.Join` 다중 에러 수집, `strings.Cut` 경량 파싱, `os.ReadDir`/`filepath.WalkDir` 모듈 탐색.
* **타겟 런타임 환경:** **macOS 10.9 Mavericks ~ 최신 macOS** (`owift.toml`의 `macos_min` 및 `arch` 연동, 순수 `.m` 출력, `-fobjc-arc`, `-Wunguarded-availability`)
* **언어 철학 및 v0.2.5 최종 목표:**
  1. **안정성과 문법 단순화:** 명시적 세미콜론(`;`), 모호성 제거(후행 클로저·삼항 연산자·`$0`·맨 중괄호 딕셔너리·비교 연쇄 제거), 로컬 룩어헤드 기반 클로저 파싱.
  2. **정밀 원시 타입 및 소프트 별칭:** `i8`/`ui8` ~ `i64`/`ui64`, `isize`/`usize`, `f32`/`f64`, `bool`(`BOOL`/`signed char`), `String`, `Void` 체계 및 소문자 소프트 별칭(`int`, `uint`, `float`, `double`, `Dict`) 유지. `as` 명시적 캐스팅 및 64비트 무절삭 `${...}` 문자열 보간.
  3. **100% 순수 값 타입(`object`) vs 참조 타입(`class`) & `protocol`:**
     * `object`: 필드와 메서드 모두에서 ARC 객체(`String`, `class`, `[T]`, `Dict<K, V>`) 생성·보유·반환·보간을 전면 금지한 **100% 순수 POD 값 타입(C `struct`)** + 외부 C 함수 기반 메서드(`func`, `mutating func`). 클로저 캡처 시 값 복사 수행.
     * `class`: `NSObject` 단일 루트 또는 사용자 정의 클래스 간 단일 상속을 지원하는 ARC 참조 타입(`super.init()`, `override` 명시 규칙 포함).
     * `protocol`: Objective-C `@protocol`과 1:1 매핑되는 명시적 계승 인터페이스 정의 및 Cocoa Delegate(`NSApplicationDelegate` 등) 직접 채택 지원.
  4. **ARC 안전한 옵셔널 및 튜플 C `struct` 반환:** 순수 값 타입 옵셔널(`i64?`, `Point?`)은 스택 할당 태그드 구조체(`_ow_opt_<SanitizedType>`)로, 참조/C 포인터 옵셔널은 `nil`/`NULL`로 매핑. **ARC 객체가 포함된 튜플 반환(`(String?, NSError?)`)도 일반 튜플과 동일하게 네이티브 C `struct` (`_ow_tuple_<SanitizedTypes>`)로 반환**하여 표현식 합성성(`foo(load())`, 중첩 호출, 3개 이상 튜플)을 100% 유지하고 ARC 수명 전파를 Clang에 위임.
  5. **예외 처리 및 현대적 제어 구문:** ARC 누수 없는 튜플 다중 반환 `(T?, NSError?)` 예외 처리, Go/Swift 스타일 **`defer`**(`@noarc` 내부 제외), Objective-C `NS_ENUM` 1:1 매핑 **단순 `enum`**.
  6. **충돌 없는 모듈 시스템 및 비트 연산자 키워드:** 최상위 선언 및 타입 멤버 선언 식별자 직후 `*` 접미사 외부 노출(`func add*`, `protocol AudioRenderable*`), 동일 스코프 내 `*` 유무만 다른 중복 이름 차단, `_ow_<module>_<Symbol>` 안전 맹글링, 모듈명 접두사 강제 호출(`math_util.add(...)`), 키워드 기반 비트 연산자(`bitand`, `bitor`, `xor`, `bitnot`, `shl`, `shr`).
  7. **실시간 DSP (`@noarc`) 및 C/Obj-C FFI 3종 세트:** 외부 의존성 0개의 자체 `owift.toml` 파서, `.owift-build/` SHA-256 증분 빌드(`init`/`build`/`run`/`clean`), `@` 접두사 저수준 네임스페이스(**`@cPtr`**, **`@cStr`**, **`@cFn`**, **`@noarc`**, **`@objc`**), `extern "C"` 선언 및 6상태 Raw 스캐너 기반 `@objc { ... }` 블록 내 `${val}` 심볼 치환.
  8. **엄격한 2단계 에러 진단 (단일 Source Map 체계):** `errors.Join` 기반 프론트엔드 다중 에러 사전 차단(정렬/중복 제거/파서 복구 규칙)과 **인메모리 Source Map** 기반 Clang 에러 줄/열 역매핑(`#line` 미사용 단일 좌표계), 진단기 자체 캐럿(`^~~~`) 복원, Clang 엄격 플래그(`-Werror=...`), 4단계 에러 출처 자동 분류(`[owift:objc-raw]`, `[owift:ffi-mismatch]`, `[owift:internal-bug]`, `[owift:objc-linker]`).
  9. **Cocoa API 정밀 매핑:** `.bridgesupport` XML 기반 `gob` 캐시(`cocoa_sdk<ver>_min<ver>_v025.gob`, XML 우선 + 누락 매크로/구조체 보완용 `builtins.go` 폴백 테이블), macOS 도입 버전 가드, Objective-C 경량 제네릭(`NSArray<T> *`) 출력 엄격 금지(프론트엔드 요소 타입 검사 후 원시 `NSArray *`/`NSDictionary *` 이레이저 출력).

---

## 2. 디렉토리 및 파일 구조 트리

```text
owift/
├── go.mod                           # module owift (go 1.20)
├── Makefile                         # 빌드, 테스트, 스파이크 검증, 캐시 생성, 단계별 검증 자동화
├── SPEC.md                          # 본 통합 설계 명세서 (v0.2.5 최종)
├── bin/
│   └── owift                        # 단일 실행 바이너리 (//go:embed 템플릿 내장)
├── cmd/
│   └── owift/
│       ├── main.go                  # CLI 서브커맨드(init, build, run, clean), import 그래프 빌드 드라이버
│       └── templates/               # //go:embed 내장용 init 템플릿 (owift.toml, main.ow, runtime.h)
├── internal/
│   ├── util/
│   │   └── collections.go           # Go 1.20+ 제네릭 OrderedMap[K, V] 및 Stack[T] (결정적 코드젠/스코프용)
│   ├── config/
│   │   └── toml.go                  # strings.Cut 기반 외부 의존성 없는 자체 경량 owift.toml 파서(인라인 주석/bool/int/중복검증)
│   ├── diagnostic/
│   │   ├── reporter.go              # errors.Join 다중 에러 정렬/중복제거 및 자체 캐럿(^~~~) 진단 출력기
│   │   └── sourcemap.go             # 인메모리 Source Map 단일 좌표계 (생성 .m 줄/열 -> 원본 .ow 줄/열 및 출처 역매핑)
│   ├── token/
│   │   └── token.go                 # 토큰 정의 (하드 키워드, protocol, 소프트 타입명, *, @, 비트 키워드, defer, enum, extern)
│   ├── lexer/
│   │   └── lexer.go                 # 스캐너, STRING/INTERP 상태 머신, 6상태 @objc Raw 모드 스캐너 및 ${val} 추출
│   ├── ast/
│   │   └── ast.go                   # AST 노드 (OwiftType, ObjectDecl, ProtocolDecl, EnumDecl, DeferStmt, ExternFuncDecl, RawObjCStmt 등)
│   ├── parser/
│   │   └── parser.go                 # 재귀 하강 + 10단계 Pratt 파서, 선언부/타입 멤버 한정 * 접미사, 로컬 룩어헤드 클로저, Dict<K,V>{}, 복구 규칙
│   ├── bridge/
│   │   ├── schema.go                # Cocoa 클래스/프로토콜/메서드/상수 사전 및 @encode <-> OwiftType 양방향 매핑
│   │   ├── builtins.go              # .bridgesupport 누락 보완용 핵심 Cocoa 구조체/매크로(NSRect, NSPoint, NSApp 등) 폴백 테이블
│   │   ├── xml_parser.go            # .bridgesupport XML 파서 (XML 우선 적용)
│   │   ├── cache.go                 # ~/.owift/cache/cocoa_sdk<ver>_min<ver>_v025.gob 버전/해시 기반 직렬화/역직렬화 관리
│   │   └── resolver.go              # AST 레이블 기반 셀렉터 매핑, 팩토리/인스턴스/NSError** 튜플 struct 래핑 판별
│   ├── analyzer/
│   │   ├── scope.go                 # Stack[*Scope] 기반 모듈별 심볼 테이블, * 가시성/중복 이름 검증, 모듈명 유도/충돌 방지, 순환 import(DAG)
│   │   └── checker.go               # object 100% POD 검증, 튜플 제약 검증, protocol 명시적 상속/준수 검사, class 상속/override, @noarc, @cFn
│   ├── codegen/
│   │   ├── safe_ident.go            # C/Obj-C 예약어 보호 필터 (외부 Cocoa/extern 심볼 제외)
│   │   └── objc_gen.go              # OrderedMap 기반 결정적 2-Pass(.h/.m) 생성기, _ow_ 맹글링, 튜플 C struct 반환, Source Map 기록
│   ├── compiler/
│   │   ├── clang.go                 # Clang 드라이버 (Apple Clang 우선, SHA-256 증분 .o 빌드, -arch/lipo, 엄격 -Werror, stderr 역매핑)
│   │   ├── bundle.go                # macOS .app 번들 패키저 (Info.plist, .png/.icns 변환, 기본 로우폴리 Owl 아이콘 내장)
│   │   └── assets/default_icon.icns # 내장 디폴트 앱 아이콘 (Lanczos-3 + ic11~ic10 슬롯)
├── assets/
│   └── owl_icon.png                 # 1024x1024 모노크롬 로우폴리 Owl 원본 PNG
├── libs/
│   └── cocoa_ui/                    # 2계층 공유 Cocoa UI 래퍼 패키지 (compat.ow, app.ow, controls.ow)
├── examples/                        # 실전 검증 예제 (dsp_core, algo_stress, gui_app, counter_app)
├── editors/                         # VS Code 확장(owift-0.2.5.vsix) 및 TextMate 번들(Owift.tmbundle)
└── testdata/
    ├── spikes/                      # T-spike 1~3 최소 검증 프로토타입 (튜플 ARC struct 누수/소유권, object POD 복사, @noarc 경계)
    ├── 01_pipeline.ow               # 진입점 @autoreleasepool 및 세미콜론 규칙 검증
    ├── 02_types_interp.ow           # 원시 타입/소프트 별칭, as 캐스팅, 64비트 문자열 보간 무절삭 검증
    ├── 03_bitwise_ops.ow            # bitand/bitor/xor/bitnot/shl/shr 키워드 및 C 괄호 강제 검증 (C 기호 거부 검증)
    ├── 04_func_tuple_err.ow         # 함수 레이블, 튜플 구조 분해/t._0 접근 및 중첩 호출(foo(load())), (T?, NSError?) C struct 반환 검증
    ├── 05_class_protocol.ow         # class 상속/override, ARC strong/weak, protocol 명시적 상속/채택 및 Cocoa Delegate 검증
    ├── 06_object_value.ow           # object 100% 순수 POD 필드/메서드, 값 복사 캡처, let 불변성 검증
    ├── 07_optional_tagged.ow        # i64?/Point? 태그드 구조체(_ow_opt_<T>), if let, ??, ?, ! 검증
    ├── 08_closure_block.ow          # 로컬 룩어헤드 클로저, 단일 표현식 암묵 반환, [weak self]/[unowned self] 및 캡처 규칙 검증
    ├── 09_defer_enum.ow             # defer LIFO 실행, 단순 enum(NS_ENUM) 매핑 및 세미콜론 규칙 검증
    ├── 10_module_export/            # 최상위/타입 멤버 * 외부 노출, _ow_<mod>_ 맹글링, 모듈명 유도 및 접두사 강제 호출 검증
    ├── 11_c_extern_objc/            # owift.toml, extern "C"(@cPtr/@cStr/@cFn 콜백), @noarc 실시간 DSP, 6상태 @objc ${val} 치환 검증
    ├── 12_cocoa_bridge.ow           # Cocoa 팩토리, XML 우선 + builtins 폴백, 셀렉터 매핑, macos_min 버전 가드 검증
    ├── 13_diagnostics.ow            # 제거된 문법 에러, 다중 에러 정렬/중복제거, Source Map 역매핑 및 4단계 분류 검증
    └── 14_negative_error.ow         # 네거티브 테스트 모음 (표현식/로컬 내 foo*, add/add* 중복, object 내 ARC/문자열, @noarc 내 @objc/defer, t.0 에러 등)
```

---

## 3. 프로젝트 설정 (`owift.toml`) 및 CLI 워크플로우

### 3.1 `owift.toml` 스키마 (자체 경량 파서 규격)

외부 패키지 없이 Go 1.20+ 표준 라이브러리(`bufio`, `strings.Cut`, `strconv`)만으로 주석(`#`, 인라인 주석 포함), `[section]`, `key = "string"`, `key = ["a", "b"]` (단일/멀티라인 배열 및 이스케이프 문자열 지원), `key = true|false`, `key = 123`을 파싱합니다.

* **파서 검증 규칙:**
  * 중복 섹션 또는 동일 섹션 내 중복 키 발견 시 즉시 설정 에러를 반환합니다.
  * 지원하지 않는 TOML 구문(테이블 배열 `[[...]]`, 부동소수점/날짜 리터럴 등)은 명시적 문법 에러로 거부합니다.

```toml
# owift.toml
[package]
name = "audio_tool"
entry = "src/main.ow"

[build]
macos_min = "10.9"
arch = "x86_64"              # "x86_64" (10.9+ 기본), "arm64" (11.0+), "universal" (x86_64+arm64 lipo 결합)
frameworks = ["Foundation", "AppKit", "AudioToolbox"]

[c_libs]
include_dirs = ["/usr/local/include"]
lib_dirs = ["/usr/local/lib"]
libs = ["sqlite3", "portaudio"]

[dependencies]
cocoa_ui = "../../libs/cocoa_ui" # 공유 로컬 패키지 경로 (src/*.ow -> <dep>.<submod>)

[bundle]
name = "AudioTool"                 # 생략 시 package.name 사용
identifier = "com.owift.audiotool"
icon = "assets/icon.png"           # 생략 시 내장 로우폴리 Owl 아이콘 자동 적용
```

* **증분 빌드 (SHA-256 캐싱):** `.owift-build/cache.json`에 각 `.ow` 모듈과 의존 헤더의 SHA-256 해시뿐 아니라, 전체 캐시 키(`원본 파일 해시 + import 그래프 해시 + owift.toml 해시 + 브리지 데이터 버전(SDK/최소타겟 포함) + Go/코드젠 버전 + 빌드 플래그`)를 기록합니다. 하나라도 변경되면 영향받는 모듈과 바이너리를 다시 빌드합니다.
* **`macos_min`과 `arch` 정합성:**
  * `arch = "arm64"` 단독 지정 시 `macos_min < "11.0"`이면 설정 검증 단계에서 에러를 발생시킵니다.
  * `arch = "universal"` 지정 시 `x86_64` 슬라이스는 `macos_min`을 사용하고, `arm64` 슬라이스는 `max(macos_min, "11.0")`을 자동 적용하여 각각 `.o`를 컴파일한 뒤 `lipo -create`로 결합합니다.

### 3.2 CLI 서브커맨드 명세

* `owift init`: 현재 디렉토리명으로 `[package].name` 및 `[bundle].name`을 설정한 `owift.toml`, Hello World `src/main.ow`, 그리고 실행 스크립트 `run.sh`(`./run.sh` / `./run.sh --app`) 생성.
* `owift new <name> [--lib]`: 단일 `.ow` 파일 생성 (확장자 생략 시 `.ow` 자동 부착, 비-`.ow` 확장자 차단, 기존 파일 덮어쓰기 금지, `--lib` 시 `export *` 라이브러리 템플릿 생성).
* `owift check [file.ow]`: Clang 컴파일/링크 없이 프론트엔드(렉서+파서+의미 분석)만 초고속 검증.
* `owift build [--debug | --release] [--app] [--verbose] [file.ow]`: `.owift-build/`에 `.h`/`.m`/`.o`/`cache.json`을 격리 생성하고, 최종 실행 바이너리는 프로젝트 루트(`./<name>`)에 출력.
  * `--app`: `./<AppName>.app` macOS 번들 패키징(`Info.plist`, `NSHighResolutionCapable`, 기본 Owl `.icns` 또는 사용자 아이콘 포함)으로 Finder 더블클릭 시 터미널 창 없이 실행.
  * `--debug` (`-O0 -g`) 및 `--release` (`-O2`) 모두 **`#line` 지시자를 출력하지 않고 인메모리 Source Map 단일 좌표계**를 사용하며, Apple Clang(`/usr/bin/clang`, `OWIFT_CLANG` 재정의 가능)을 기본 우선 선택.
  * `--verbose`: Clang 원문 진단 로그를 추가로 출력.
* `owift run [--debug | --release] [--verbose] [file.ow] [-- <args...>]`: `.owift-build/<name>`에 빌드 후 즉시 실행(루트 폴더를 어지럽히지 않음, 단일 `.ow` 파일 모드 및 `--` 이후 프로그램 인자 전달 지원).
* `owift clean`: `.owift-build/`, `./<name>`, `./<AppName>.app` 일괄 삭제.
* `owift version`: `owift` 버전, Apple Clang 경로, macOS SDK 경로 출력.
* `owift --rebuild-cache`: `.bridgesupport` `gob` 캐시 강제 재생성.

---

## 4. 핵심 데이터 구조 / 문법(BNF) / 스키마 설계

### 4.1 키워드, 외부 노출 접미사 `*` 및 6상태 Raw 렉서 규칙 (v0.2.5 확정)

* **하드 키워드 (식별자 사용 불가):**
  `func`, `let`, `var`, `class`, `object`, `protocol`, `enum`, `case`, `mutating`, `override`, `defer`, `extern`, `as`, `in`, `if`, `else`, `for`, `while`, `return`, `break`, `continue`, `nil`, `true`, `false`, `self`, `Self`, `super`, `weak`, `unowned`, `import`, `bitand`, `bitor`, `xor`, `bitnot`, `shl`, `shr`.

* **외부 노출 접미사 `*` 규칙 (Nim 방식 선언부 한정):**
  * **허용 위치:**
    1. **최상위 선언:** `func`, `class`, `object`, `protocol`, `enum`, 전역 `let`/`var` 키워드 바로 뒤에 오는 선언 식별자 직후 (`func add*(a: i32, b: i32) -> i32;`, `class Player* : NSObject`, `object Vec2*`, `protocol Renderable*`, `enum Mode*`). 해당 모듈 `.h` 헤더에 심볼을 노출합니다.
    2. **타입 멤버 선언:** `class`, `protocol`, `object` 본문 직속 멤버(`func`, `var`, `let`) 선언 식별자 직후 (`func render*(frames: i32) -> Void;`). 해당 타입의 `.h` 공개 인터페이스에 멤버를 노출합니다.
  * **금지 위치 및 충돌 차단:**
    * 함수/메서드 내부의 **로컬 선언**(`let y*: i32 = 0;`, `func inner*()`)과 **일반 표현식/호출부**(`let y = foo*;`)에서는 `*` 접미사를 문법 에러로 엄격히 금지합니다. 표현식에서의 `*`는 오직 좌·우 피연산자를 갖는 이항 곱셈 연산자로만 파싱됩니다.
    * 동일 스코프/모듈 내에서 `func add*`와 `func add`처럼 **`*` 유무만 다른 동일 이름의 공존은 중복 선언 에러**로 차단합니다.

* **비트 연산자 및 `@objc` 6상태 Raw 렉서 모드 전환:**
  * 일반 `.ow` 코드 모드에서는 비트 연산자 키워드(`bitand`, `bitor`, `xor`, `bitnot`, `shl`, `shr`)만 허용하며, C 비트 기호(`&`, `|`, `^`, `~`, `<<`, `>>`)는 렉서에서 에러로 거부합니다.
  * `@objc { ... }` 블록 진입 시 렉서는 **Raw 모드**로 전환되어 아래 **6상태 전이 규칙**으로 블록 종료 `}`를 정확히 판별하며 원시 C/Objective-C 기호를 통과시킵니다:

| 상태 (State) | 진입 조건 | 종료 조건 | `{` / `}` 처리 규칙 |
| :--- | :--- | :--- | :--- |
| **1. `Normal`** | `@objc {` 직후 기본 상태 (초기 깊이 `depth = 1`) | `depth == 0`이 되는 `}` 도달 시 Raw 모드 종료 | `{` 발견 시 `depth++`, `}` 발견 시 `depth--` |
| **2. `LineComment`** | `Normal`에서 `//` 발견 | 개행(`\n` 또는 EOF) 도달 시 `Normal` 복귀 | 중괄호 깊이 카운트 무시 |
| **3. `BlockComment`** | `Normal`에서 `/*` 발견 | `*/` 도달 시 `Normal` 복귀 | 중괄호 깊이 카운트 무시 |
| **4. `String`** | `Normal`에서 `"` (또는 `@"`) 발견 | 이스케이프(`\"`)가 아닌 `"` 도달 시 `Normal` 복귀 | 중괄호 깊이 카운트 무시 |
| **5. `Char`** | `Normal`에서 `'` 발견 | 이스케이프(`\'`)가 아닌 `'` 도달 시 `Normal` 복귀 | 중괄호 깊이 카운트 무시 |
| **6. `Interp`** | `Normal`에서 `${` 발견 (`interpDepth = 1`) | `interpDepth == 0`이 되는 `}` 도달 시 `Normal` 복귀 | 보간 내부 `{`는 `interpDepth++`, `}`는 `interpDepth--` (외부 `depth`와 분리) |

* **소프트 타입명 (타입 위치에서만 타입으로 인식):**
  `i8`, `ui8`, `i16`, `ui16`, `i32`, `ui32`, `i64`, `ui64`, `isize`, `usize`, `f32`, `f64`, `bool`, `String`, `Void`, `Dict` 및 소문자 별칭 `int`(=`isize`), `uint`(=`usize`), `float`(=`f32`), `double`(=`f64`).

* **`@` 저수준 FFI 및 실시간 DSP 네임스페이스:**
  * `@objc { ... }`: 원시 Objective-C/C 코드 블록 (`${val}` 심볼 치환 지원).
  * `@noarc`: 함수/메서드 전용 속성.
    * **보장 범위 명시:** `@noarc`는 **`owift` 언어 레벨**에서 해당 함수/메서드 내부의 ARC 객체 생성·보유·호출, 힙 할당(`new`/컬렉션 생성), 캡처 클로저, 비-`@noarc` `owift` 함수 호출, **`@objc { ... }` 블록**, 그리고 **`defer` 구문을 컴파일 에러로 정적 차단**합니다.
    * 순수 C 연산과 `extern "C"` / `@cFn` 호출은 허용되며, `extern "C"` / `@cFn` 경계를 넘어 외부 C 라이브러리 내부에서 발생하는 동적 할당이나 락(`pthread_mutex` 등)은 `owift` 정적 검증 범위 밖(외부 C 경계 책임)임을 명세합니다. 별도의 `@c { ... }` 블록은 두지 않습니다.
  * `@cPtr` (`void *`), `@cStr` (`const char *`), `@cFn(Args) -> R` (`Ret (*)(Args)` 비캡처 C 함수 포인터), **`@sel(selector:)`** (`@selector(selector:)` 셀렉터 리터럴).

* **세미콜론 및 인자 레이블 규칙:**
  * 비블록 문장(`let`, `var`, `return`, `break`, `continue`, 표현식 문장, `extern` 선언 등)은 `;` 필수입니다. (`import` 문 뒤의 `;`는 선택 허용.)
  * 블록 문장(`if { ... }`, `else { ... }`, `for { ... }`, `while { ... }`, `defer { ... }`, `@objc { ... }`, 선언 블록 `{ ... }`)은 `}`로 종결되며 뒤에 `;`를 붙이지 않습니다 (`defer { ... };` 및 `@objc { ... };` 금지). 파서는 `defer` 블록을 파싱할 때 전용 중괄호 깊이 스택(`braceDepth`)으로 시작과 끝을 명시적으로 매칭합니다.
  * 빈 문장(`;;`)은 금지합니다.
  * 함수/생성자 호출 인자 레이블 위치(`label: expr`)에서는 `defer:`, `in:`, `for:` 등 Cocoa 셀렉터 레이블용 키워드도 허용합니다.

### 4.2 `class` 상속 및 `protocol` 규칙

#### `class` 단일 상속 및 수명 규칙

* `class`는 Cocoa 루트인 `NSObject`를 상속하거나, 동일/가져온 모듈의 다른 사용자 정의 `class`를 단일 상속할 수 있습니다 (`class Child : Parent` 또는 `class AppDelegate : NSObject`). 다중 상속은 금지합니다.
* 상위 클래스의 메서드를 재정의할 때는 반드시 `override` 키워드를 명시해야 하며, 상위 클래스에 없는 메서드에 `override`를 쓰면 컴파일 에러를 발생시킵니다.
* `init(...)` 및 `deinit` 메서드를 지원하며, `init`에서 필드 초기화 후 상위 클래스 초기화가 필요한 경우 `super.init(...)`을 호출합니다. `deinit`은 Objective-C의 `- (void)dealloc`으로 변환됩니다.

#### `protocol` 정의 및 채택 규칙

* `protocol`은 Objective-C의 `@protocol`로 1:1 매핑되며, `class`만 프로토콜을 채택할 수 있습니다 (`object`는 POD 구조체이므로 채택 불가).
* **명시적 계승 원칙:** `<NSObject>` 암묵 계승을 폐기하고, 사용자가 선언한 그대로 출력합니다 (`protocol Foo : NSObject` $\rightarrow$ `@protocol _ow_<mod>_Foo <NSObject>`, `protocol Bar` $\rightarrow$ `@protocol _ow_<mod>_Bar`). `protocol ChildProtocol : BaseProtocol` 형태의 프로토콜 상속을 지원합니다.
* 사용자 정의 `protocol`의 메서드는 기본적으로 필수 구현(`required`)이며, `analyzer`가 채택하는 `class`의 구현 누락을 검사합니다. Cocoa 프로토콜의 `optional` 메서드는 `.bridgesupport` 정보를 참조하여 선택 구현을 허용합니다.
* 제네릭 프로토콜 및 `associatedtype`은 v0.2.5에서 지원하지 않습니다.

```swift
protocol AudioRenderable* : NSObject {
    func render*(frames: i32) -> Void;
}

class AppDelegate* : NSObject, NSApplicationDelegate, AudioRenderable {
    override func applicationDidFinishLaunching(notification: NSNotification) -> Void {
        // ...
    }

    func render*(frames: i32) -> Void {
        // ...
    }
}
```

### 4.3 `object` 100% 순수 POD 규칙, 컬렉션/옵셔널 및 튜플 C `struct` 반환

#### 1. `object` 100% 순수 POD(Plain Old Data) 규칙

* `object`는 **필드(`var`/`let`)와 메서드(`func`, `mutating func`) 모두에서 ARC 객체의 생성·보유·반환·보간·호출을 전면 금지**합니다.

| 구분 | 허용 항목 | 금지 항목 (컴파일 에러) |
| :--- | :--- | :--- |
| **필드 (`var`/`let`)** | 원시 타입(`i8`~`f64`, `bool`), 다른 `object`, `enum`, `@cPtr`, `@cStr`, `@cFn` | `String`, `class`, `protocol`, `[T]`, `Dict<K, V>`, 클로저, ARC 포함 튜플 |
| **메서드 본문/반환** | 산술/비트 연산, 순수 C 내장 수학/시간(`min`/`max`/`abs`/`clamp`/`nowMs`/`sleepMs`), 다른 `object` 생성자/메서드 호출, `@noarc` 함수 호출, `extern "C"` / `@cFn` 호출(외부 C 경계는 사용자 책임) | `String` 리터럴(`"..."`), `${...}` 문자열 보간, ARC 기반 `print`/`nslog`/`args`/`readFile`/`writeFile`/`fileExists`, `[T]`/`Dict` 생성, `class` 인스턴스 생성 및 메서드 호출, ARC 타입 반환 |

* 생성자 문법으로 `Vec2()`(0 초기화), `Vec2(x: 1.0, y: 2.0)`(레이블 초기화, 생략 필드는 0), `Vec2(1.0, 2.0)`(위치 초기화) 및 크로스 모듈 생성(`mod.Vec2(...)`)을 `@noarc` 포함 전역에서 지원합니다.
* `mutating func`는 `var` 인스턴스에서만 호출 가능하며(`let` 인스턴스 호출 시 `analyzer`가 정적 차단), 메서드 내부의 `self.field`는 자동으로 `self->field`로 생성됩니다.
* 클로저가 `object` 인스턴스를 캡처할 때는 **값 복사**를 수행합니다. (디버깅 출력이나 문자열 처리가 필요한 객체는 `class`로 선언해야 합니다.)

#### 2. 컬렉션(`[T]`, `Dict<K, V>`) 및 옵셔널(`T?`) 규칙

* 배열 리터럴 `[e1, e2]` (`[T]`)과 딕셔너리 리터럴 `Dict<K, V>{k1: v1, k2: v2}` (빈 딕셔너리는 `Dict<String, i32>{}`처럼 타입 명시 필수, 모호한 `[:]` 금지) 및 범위/nil 안전 첨자 접근 `[i]` / `[k]`를 지원합니다.
* 원시 타입(`i8`~`f64`, `bool`) 요소는 컬렉션 저장 시 `@(...)`로 자동 박싱되고 인덱스/순회 시 자동 언박싱됩니다. 로컬 `var` 컬렉션과 `var` 파라미터(`func sort*(var arr: [i64])`)는 `NSMutableArray *` / `NSMutableDictionary *`로 생성되며, `analyzer`가 불변(`let`/일반 파라미터) 컬렉션의 수정·전달을 정적 차단합니다.
* **내장 컬렉션 안전 메서드:**
  * `[T]`: `count`, `isEmpty()`, `contains(v)`, `first()`, `last()`, `append(v)`, `pop()`, `removeAt(i)`, `insert(i, v)`, `clear()`, `join(sep)`(`[String]`). 인덱스 읽기/쓰기·`removeAt`·`insert`·`pop`은 범위 초과/빈 배열 시 예외 대신 안전한 기본값(`0`/`nil`) 또는 클램핑으로 방어합니다.
  * `Dict<K, V>`: `count`, `isEmpty()`, `has(k)`, `remove(k)`, `keys()`, `values()`, `clear()` (`nil` 키/값 방어 포함).
* 요소 타입 검사는 프론트엔드(`analyzer`)에서 수행하며, Objective-C 경량 제네릭(`NSArray<T> *`)은 출력하지 않고 원시 `NSArray *` / `NSMutableArray *` / `NSDictionary *` / `NSMutableDictionary *`로 이레이저 출력합니다. (`@objc`나 `extern "C"` 경계에서 유입된 컬렉션에 대해서는 런타임 요소 타입 안전을 보장하지 않음을 명세합니다.)
* `??` 연산자는 Clang statement expression(`({ ... })`)으로 생성해 좌변이 부수 효과와 무관하게 **정확히 1회만 평가**되도록 보장합니다.
* 중첩 옵셔널(`i64??`)은 v0.2.5에서 금지합니다.
* 순수 값 타입/구조체의 태그드 옵셔널 구조체 이름은 `_ow_opt_<SanitizedType>`로 결정적으로 맹글링하며(예: `i64?` $\rightarrow$ `_ow_opt_i64`, `Point?` $\rightarrow$ `_ow_opt_mod_Point`), `if let`, `??`, `!` 구문에서 `.has_value`/`.value` 기반 안전 언래핑을 직접 지원합니다.

#### 3. 튜플 C `struct` 통일 반환, 맹글링, 접근 및 제약 규칙

* 원시 값 튜플 `(i64, f64)`뿐 아니라 **ARC 객체가 포함된 튜플(`(String?, NSError?)`)도 동일하게 네이티브 C `struct` (`_ow_tuple_<SanitizedTypes>`)로 반환**합니다.
* **`SanitizedTypes` 재귀 맹글링 규칙 (`_ow_tuple_<E0>_<E1>...`):**
  * 원시/기본 타입: `i64` $\rightarrow$ `i64`, `String` $\rightarrow$ `String`, `Void` $\rightarrow$ `Void`
  * 옵셔널 `T?`: `opt_<Sanitized(T)>` (예: `(String?, NSError?)` $\rightarrow$ `_ow_tuple_opt_String_opt_NSError`)
  * 배열 `[T]`: `arr_<Sanitized(T)>`
  * 딕셔너리 `Dict<K, V>`: `dict_<Sanitized(K)>_<Sanitized(V)>`
  * 중첩 튜플 `(A, B)`: `tup_<Sanitized(A)>_<Sanitized(B)>` (예: `(i64, (f64, bool))` $\rightarrow$ `_ow_tuple_i64_tup_f64_bool`)
  * 사용자/Cocoa 타입 `Mod.Type`: `<mod>_<Type>`
* **필드 생성 및 접근 문법:**
  * 생성되는 C `struct`의 필드 이름은 0부터 시작하는 **`_0`, `_1`, `_2`, ...**로 고정합니다.
  * `owift` 소스에서는 구조 분해 `let (a, b) = load();` 및 멤버 인덱스 접근 `t._0`, `load()._1`만 허용합니다. (`t.0` 형태는 소수점/부동소수점 리터럴 토큰과의 모호성 방지를 위해 금지합니다.)
* **ARC 튜플 `struct` 금지 제약:**
  * ARC `__strong` 필드를 포함한 튜플 `struct`는 `-fobjc-arc`에서 Clang이 자동으로 소유권 전파(`retain`/`release`)를 관리하므로 `let (a, b) = load();`, `foo(load())`, 중첩 호출, 3개 이상 튜플이 모두 자연스럽게 동작합니다.
  * 단, C 언어 ARC 제약에 따라 튜플 타입을 C `union` 멤버로 배치하거나, 가변 인자(`...`)로 전달하거나, `memcpy`/`memset`의 대상 포인터로 사용하는 코드는 `analyzer`에서 컴파일 에러로 차단합니다.
* Cocoa 메서드의 `NSError **` 관례(`resolve` 단계)만 내부 브리지 래퍼에서 로컬 `NSError * __autoreleasing` 변수로 받은 뒤 해당 튜플 `struct`에 담아 반환합니다.

#### 4. 클로저 캡처, 다중 문장 및 수명 규칙

* 클로저는 기본값으로 참조된 외부 변수에 대해 강한 참조(ARC 객체) 또는 값 복사(원시/`object`) 캡처를 수행하며, 명시적 캡처 리스트로 `[weak self]` 및 `[unowned self]`를 지원합니다.
* 클로저 내부에서 수정되는 로컬 `var` 변수에는 코드젠이 자동으로 `__block` 수식자를 부여하며, `class`의 클로저 프로퍼티(`var onTap: (() -> Void)?;`)는 `@property (nonatomic, copy)`로 생성됩니다.
* 단일 표현식 본문은 마지막 표현식이 암묵적 반환값이 되며, 다중 문장 본문은 명시적 `return` 또는 마지막 표현식 반환 규칙을 따릅니다. 순환 참조 위험이 감지되면 `analyzer`가 `[weak self]` 사용을 권장하는 진단을 출력합니다.

#### 5. Cocoa 메시지 전송, 생성자, 프레임워크 헤더 및 C 진입점 규칙

* `owift.toml`의 `build.frameworks`에 명시된 프레임워크는 생성 `.h` 헤더 상단에 `#import <Framework/Framework.h>`로 자동 포함됩니다.
* 사용자 정의 `class`와 `bridge.Registry`에 등록된 Cocoa 클래스/인스턴스 호출은 `[receiver sel:arg]`로, Cocoa 생성자(`NSWindow(...)` 등)는 `[[Class alloc] initWith...:...]`로 직접 변환하며, Cocoa 프로토콜 타입은 `id<Protocol>`로 매핑합니다.
* 튜플 리터럴 반환은 C99 compound literal(`(_ow_tuple_...){ ._0 = ..., ._1 = ... }`)로 출력하며, `func main() -> Void` 내부의 `return;`은 C `int main` 컨텍스트에서 `return 0;`으로 변환합니다.

---

### 4.4 10단계 연산자 우선순위 테이블 (Pratt Parser, 높음 $\rightarrow$ 낮음)

| Level | 연산자 | 결합성 | 생성 C 연산자 / 결합 예시 및 비고 |
| :--- | :--- | :--- | :--- |
| **1** | Postfix: `()`, `[]`, `.`, `?.`, `!` | 좌결합 | `obj.arr[0]!` $\rightarrow$ `(((obj.arr)[0])!)` (`t._0` 포함) |
| **2** | Unary: `-`, `!`, `+`, `bitnot` | 우결합 | `bitnot -x` $\rightarrow$ `(~(-x))` (키워드 `bitnot` $\rightarrow$ C `~`) |
| **3** | `as` | 좌결합 | `a as i32 + b` $\rightarrow$ `((int32_t)a) + b` (단항 직후 최상위 캐스팅) |
| **4** | `*`, `/`, `%`, `shl`, `shr`, `bitand` | 좌결합 | `a shl 2 bitand 0xFF` $\rightarrow$ `((a << 2) & 0xFF)` |
| **5** | `+`, `-`, `bitor`, `xor` | 좌결합 | `a + b xor c` $\rightarrow$ `((a + b) ^ c)` |
| **6** | `..<`, `...` | **비결합** | 범위 생성 (`0 ..< n`, 비교 연산자와 분리) |
| **7** | `<`, `<=`, `>`, `>=`, `==`, `!=` | **비결합** | 비교 연산 (`a < b` 허용, `a < b < c` 연쇄 비교 금지) |
| **8** | `&&` | 좌결합 | `a && b` (논리 AND) |
| **9** | `||` | 좌결합 | `a || b` (논리 OR) |
| **10** | `??` | 우결합 | `a ?? b ?? c` $\rightarrow$ `a ?? (b ?? c)` (`||`와 혼용 시 괄호 권장) |
| **문장** | `=`, `+=`, `-=`, `*=`, `/=`, `%=` | 우결합 | **문장 전용** (`a = b = c` 및 `if (a = b)` 금지, 표현식 레벨 제외) |

---

### 4.5 정밀 타입 시스템 및 문자열 보간 매핑

| `owift` 타입 (별칭) | C / Obj-C 타입 | `@encode` | `${...}` 포맷 | `${...}` 생성 캐스팅 |
| :--- | :--- | :--- | :--- | :--- |
| `i8` / `ui8` | `int8_t` / `uint8_t` | `c` / `C` | `%d` / `%u` | `(int)(expr)` / `(unsigned int)(expr)` |
| `i16` / `ui16` | `int16_t` / `uint16_t` | `s` / `S` | `%d` / `%u` | `(int)(expr)` / `(unsigned int)(expr)` |
| `i32` / `ui32` | `int32_t` / `uint32_t` | `i` / `I` | `%d` / `%u` | `(int32_t)(expr)` / `(uint32_t)(expr)` |
| `i64` / `ui64` | `int64_t` / `uint64_t` | `q` / `Q` | `%lld` / `%llu` | `(long long)(expr)` / `(unsigned long long)(expr)` |
| `isize` (`int`) | `NSInteger` | `q` | `%ld` | `(long)(expr)` |
| `usize` (`uint`) | `NSUInteger` | `Q` | `%lu` | `(unsigned long)(expr)` |
| `f32` (`float`) / `f64` (`double`) | `float` / `double` | `f` / `d` | `%f` / `%f` | `(double)(expr)` |
| `@cPtr` / `@cStr` | `void *` / `const char *` | `^v` / `*` | `%p` / `%s` | `(void *)(expr)` / `(const char *)(expr)` |
| `@cFn(...) -> R` | `R (*)(...)` | `^?` | `%p` | `(void *)(expr)` |
| `bool` | `BOOL` (`signed char`) | `c` | `%@` | `((expr) ? @"YES" : @"NO")` |
| `String` / `class` / `protocol` | `NSString *` / `T *` / `id<P>` | `@` | `%@` | `(expr)` |

* **출력 함수 (`print` vs `nslog`):**
  * `print(expr)`은 타임스탬프 없는 `stdout` 출력(`printf`)으로 매핑하고, 시스템 로그(`NSLog`)가 필요할 때는 `nslog(expr)`을 사용합니다. (`@noarc` 및 순수 POD `object` 메서드 내부에서는 둘 다 금지.)

* **내장 `String` 연산자 및 메서드 (빌트인 코드젠, `nil`/범위 초과 안전 방어):**
  * `+` (`_ow_str_concat`), `==` / `!=` (`_ow_str_eq`, 단 `nil` 비교 제외).
  * 메서드: `length()`, `isEmpty()`, `contains(sub)` (`rangeOfString: != NSNotFound`, 10.9+ 호환), `startsWith(p)`, `endsWith(s)`, `indexOf(sub)` (`-1` 반환), `slice(start, len)`, `substringFrom(i)`, `substringTo(i)`, `replace(old, new)`, `remove(target)`, `split(sep)` (`[String]`), `trim()`, `upper()`, `lower()`.
  * 숫자 파싱: `toInt() -> i64?` (`strtoll` 기반 `_ow_opt_i64`), `toFloat() -> f64?` (`strtod` 기반 `_ow_opt_f64`). 앞뒤 공백 트림 후 전체 문자열이 유효한 10진 정수/실수일 때만 성공하며, 후행 쓰레기 문자(`"12abc"`), 오버플로우(`ERANGE`), `NaN`/`Inf`, 빈 문자열/`nil`은 실패(`has_value = NO`)를 반환합니다.

* **내장 CLI 인자 & 기본 파일 I/O (ARC/Foundation 기반, `@noarc`/`object` 내부 금지):**
  * `args() -> [String]`: `[[NSProcessInfo processInfo] arguments]` (`args()[0]`은 실행 파일 경로, 사용자 인자는 `args()[1]`부터).
  * `readFile(path: String) -> (String?, NSError?)`: UTF-8 텍스트 읽기(`nil`/빈 경로/미존재 파일 시 `(nil, err)` 반환).
  * `writeFile(path: String, text: String) -> (bool, NSError?)`: UTF-8 원자적 쓰기(`nil`/빈 경로 시 `(false, err)`, `nil` 텍스트는 `""`로 안전 저장).
  * `fileExists(path: String) -> bool`: 경로 존재 여부 확인(`nil`/빈 경로 시 `false`).

* **내장 수학 유틸 & 시간 (순수 C 무ARC, `@noarc` 및 POD `object` 포함 전역 지원):**
  * `min(a, b)`, `max(a, b)`, `clamp(x, lo, hi)`: Clang 블록 표현식과 공통 산술 승격 타입(`__typeof__`)으로 각 인자를 **정확히 1회만 평가**하며, `clamp`는 `lo > hi` 역전 경계를 자동 보정합니다.
  * `abs(x)`: `f32`(`fabsf`), `f64`(`fabs`), 부호 없는 정수(그대로 반환), 부호 있는 32/64비트 정수(`_ow_abs_i32`/`_ow_abs_i64`, `INT64_MIN`/`INT32_MIN` 포화 처리로 UB 방어)로 자동 분기합니다.
  * `nowMs() -> i64` (`mach_absolute_time` + `mach_timebase_info` 단조 증가 ms, macOS 10.9+ 호환), `sleepMs(ms: i64) -> Void` (`nanosleep` + `EINTR` 재개, `ms <= 0` 즉시 반환).
  * 동일 이름의 사용자 함수가 선언된 모듈에서는 사용자 함수가 우선하며 내장 함수와 충돌하지 않습니다.

* **커스텀 보간 포맷 지정자(`${expr:spec}`):**
  * 보간 내부 최상위 `:` 뒤에 Objective-C(`NSString stringWithFormat:`) 포맷 지정자(`.2f`, `8.2f`, `-8.2f`, `e`, `g`, `04d`, `+d`, `u`, `04X`, `x`, `o`, `c`, `p`, `s`, `@`)를 직접 지정할 수 있습니다.
  * `i64`/`ui64`에는 `ll`, `isize`/`usize`에는 `l` 길이 수식자와 64비트 캐스팅을 코드젠이 자동 보정합니다(예: `${n:04d}` $\rightarrow$ `%04lld`, `(long long)(n)`). `String`에 `:s` 지정 시 `[expr UTF8String]`으로 자동 변환합니다.

---

### 4.6 모듈 가시성, 모듈명 유도 및 안전 맹글링 규칙 (`_ow_` 접두사)

* **모듈명 유도:** 프로젝트 루트 또는 소스 루트(`src/`) 기준 상대 경로에서 `.ow` 확장자를 제거한 뒤, 경로 구분자(`/`, `\`)와 하이픈(`-`)을 `_`로 치환하고 선행 숫자가 오면 `m_` 접두사를 붙여 식별자화합니다(예: `src/audio/dsp-core.ow` $\rightarrow$ `audio_dsp_core`). 동일 정규화 모듈명이 충돌하면 컴파일 에러를 발생시킵니다.
* **맹글링 및 가시성:** 모든 로컬 `owift` 심볼은 `_ow_<module>_<Symbol>`로 맹글링합니다. 최상위 선언 및 타입 멤버 선언 식별자 직후에 `*`가 붙은 심볼만 `.h`에 노출하고 나머지는 `.m`에 `static`으로 은닉하며, 외부 모듈 심볼은 반드시 `<모듈명>.<심볼>` 형태로 호출합니다.

---

## 5. 엄격한 2단계 에러 진단 및 Clang 역매핑 아키텍처

### 5.1 1단계: 프론트엔드 다중 에러 사전 차단 (`internal/analyzer`, `internal/diagnostic`)

* **다중 에러 수집 (`errors.Join`), 정렬 및 중복 제거:** `parser`와 `analyzer`는 에러를 수집한 뒤 `파일명 -> 줄 -> 열` 순으로 정렬하고 동일 위치/메시지의 중복 진단을 제거하여 보고합니다.
* **파서 복구 경계:** 문법 에러 연쇄(cascade)를 최소화하기 위해 복구 경계를 **다음 최상위 선언 키워드**(`func`, `class`, `object`, `protocol`, `enum`, `import`, `extern`, `@objc`) 또는 블록 종결 `}`로 제한합니다.
* **진단기 자체 캐럿(`^~~~`) 복원:** Clang의 `-fno-caret-diagnostics`와 무관하게, `reporter.go`가 원본 `.ow` 파일의 해당 줄 텍스트와 토큰 범위(`열` 및 `길이`)를 읽어 `^~~~` 밑줄과 `hint:`를 직접 출력합니다.

### 5.2 2단계: 인메모리 Source Map 단일 좌표계 및 Clang 엄격 제어 (`internal/compiler/clang.go`)

1. **Clang 엄격 플래그 강제 주입:**
   * `-Werror=implicit-function-declaration`, `-Werror=incompatible-pointer-types`, `-Werror=return-type`, `-fno-caret-diagnostics -ferror-limit=5`.
2. **인메모리 Source Map 단일 역매핑:**
   * 디버그/릴리즈 전 모드에서 `#line` 지시자를 출력하지 않으며, `objc_gen.go`가 생성 코드를 출력할 때마다 `SourceMapping`을 기록합니다.
   * Clang `stderr`의 `.m` 줄/열을 `strings.Cut`으로 파싱하고 `sort.Search`로 원본 `.ow`의 줄/열과 `ErrorOrigin`을 복원한 뒤, `reporter.go`가 원본 `.ow` 기준으로 `^~~~`를 렌더링합니다.
3. **4단계 에러 출처 자동 분류:**
   * **`[owift:objc-raw]`:** `@objc { ... }` 블록 내부의 사용자 C/Obj-C 문법/타입 오류.
   * **`[owift:ffi-mismatch]`:** `extern "C"` 시그니처와 실제 C 헤더/심볼 불일치.
   * **`[owift:internal-bug]`:** 프론트엔드를 통과한 일반 `owift` 코드에서 발생한 Clang 에러 (`.owift-build/`의 `.m` 파일/줄 번호 함께 안내).
   * **`[owift:objc-linker]`:** 링커 단계의 `Undefined symbols` 감지 시 `owift.toml`의 `libs` 또는 `frameworks` 누락 힌트 제공.

---

## 6. 단계별 구현 순서 및 태스크 정의 (`T-spike 1~3` $\rightarrow$ `T01~T12`)

가장 위험한 메모리/컴파일러 가정을 먼저 검증하는 스파이크(T-spike 1~3)를 선행한 뒤 본 구현(`T01` ~ `T12`)을 진행합니다. 각 단계 완료 후 반드시 `go test ./...`와 해당 `testdata` 검증을 통과해야 합니다.

| 태스크 ID | 대상 모듈 / 위치 | 입력 / 산출물 | 검증 기준 (`go test` / `testdata` 합격 조건) |
| :--- | :--- | :--- | :--- |
| **T-spike 1** | `testdata/spikes/tuple_arc.m` | ARC `__strong` 필드를 포함한 튜플 C `struct` 반환, 중첩 호출(`foo(load())`) 및 구조 분해 프로토타입 | Clang `-fobjc-arc` 컴파일 통과 + 원본 변수 스코프 종료 시 retain count 0 복귀 및 `leaks` / ASan 누수 0건 확인 |
| **T-spike 2** | `testdata/spikes/object_pod.m` | 100% 순수 POD `object` `struct` + 외부 C 함수 메서드 + 값 복사 클로저 프로토타입 | Clang `-fobjc-arc` 컴파일 통과 + 클로저 캡처 후 원본 변경 시 독립성(값 복사) 및 `memcpy` POD 안전성 확인 |
| **T-spike 3** | `testdata/spikes/noarc_dsp.m` | `@noarc` 순수 C DSP 함수 + `extern "C"` 연동 프로토타입 | Clang `-O2` 컴파일 통과 + 생성 목적 파일(`nm`) 내 `objc_retain`/`objc_release`/`objc_msgSend`/`objc_autoreleasePool*` 심볼 0건 확인 |
| **T01** | `go.mod`, `util/collections.go`, `token/token.go`, `ast/ast.go` | Go 1.20 모듈, 제네릭 자료구조, 토큰/AST 확장 (`*` 접미사, `override`, `super`, 비트 키워드, `@` 네임스페이스) | `T01` 단위 테스트 통과 |
| **T02** | `lexer/lexer.go` | 문자열 보간 상태 머신, 6상태 `@objc` Raw 모드 블록 스캔, 일반 모드 C 비트 기호 거부 | `02_types_interp.ow`, `03_bitwise_ops.ow` 렉서 테스트 통과 |
| **T03** | `parser/parser.go` | 10단계 Pratt 파서, 최상위/타입 멤버 한정 `*` 접미사, `defer` 깊이 추적 및 세미콜론 규칙, `Dict<K, V>{}`/튜플 구조 분해/`t._0`, 파서 복구 | `01`, `04`, `08`, `14_negative_error.ow` 파서 테스트 통과 |
| **T04** | `parser/parser.go`, `ast/ast.go` | `class` 상속/채택, `protocol` 정의/명시적 상속, `object`, `defer`, `enum`, `extern`, `@objc` 파싱 | `05_class_protocol.ow`, `06_object_value.ow`, `09_defer_enum.ow` 파서 테스트 통과 |
| **T05** | `config/toml.go`, `diagnostic/` | 경량 `owift.toml` 파서(인라인 주석/bool/int/중복검증), `errors.Join` 정렬/중복제거, Source Map, 자체 캐럿 출력기 | `13_diagnostics.ow` 및 TOML/SourceMap 단위 테스트 통과 |
| **T06** | `bridge/` | `.bridgesupport` XML 파서(우선 적용), `builtins.go` 폴백 테이블, SDK/최소타겟 포함 `.gob` 캐시, 셀렉터 해석 | `12_cocoa_bridge.ow` 브리지 테스트 통과 |
| **T07** | `analyzer/` | 모듈명 유도/충돌 검증, `import` DAG, `*` 가시성/중복 이름 차단, `object` 100% POD 규칙, 튜플 제약, `protocol`/`class` 검사, `@noarc` 내 `@objc`/`defer` 금지 | `10_module_export/`, `11_c_extern_objc/`, `14_negative_error.ow` 의미 분석 통과 |
| **T08** | `codegen/safe_ident.go`, `codegen/objc_gen.go` | `_ow_` 맹글링, 64비트 무절삭 보간, `as`, 비트 연산 괄호 강제, `SourceMap` 기록 | `02`, `03` 코드젠 스냅샷 테스트 통과 |
| **T09** | `codegen/objc_gen.go` | `object` POD 값 타입, `protocol` (`@protocol`), 태그드 옵셔널(`_ow_opt_<T>`), 튜플 C `struct` (`_ow_tuple_<SanitizedTypes>`, `_0`, `_1`) 반환 코드젠 | `04`, `05`, `06`, `07` 코드젠 테스트 통과 |
| **T10** | `codegen/objc_gen.go` | 클로저(`[weak self]`/`[unowned self]`), `@cFn`, `defer`, `enum`, `extern "C"`, `@objc` `${val}` 치환 코드젠 | `08`, `09`, `11` 코드젠 테스트 통과 |
| **T11** | `compiler/clang.go` | 전체 캐시 키 기반 SHA-256 증분 `.o` 빌드, `-arch`/`lipo` + 슬라이스별 min 버전, Source Map 역매핑, 4단계 분류 | Clang 드라이버 및 역매핑 통합 테스트 통과 |
| **T12** | `cmd/owift/main.go`, `templates/` | `//go:embed` 템플릿, CLI(`init`/`build`/`run`/`clean`/`--rebuild-cache`) 완성 | `testdata/01` ~ `14` 전체 및 `make test` 통과 |
