# Owift v0.4.0 언어 문법 매뉴얼 & AI 코딩 가이드 (`MANUAL.md`)

> **대상 독자:** Owift 개발자 및 AI 코딩 에이전트(Vibe Coding 컨텍스트 참조용)  
> **기준 버전:** Owift v0.4.0 (Stage 0 ~ Stage 4, P0~P4 완료: `try`/`return try`, `Set<T>`, `[T].map`/`filter`/`reduce`, `Dict.mapValues`/`filter`, 흐름 기반 옵셔널 좁히기, `@cPtr<T>?`, 순수 Owift `std.json`, `if @available(macOS X.Y)` 반영본)  
> **출력 타겟:** 순수 Objective-C (`.h`/`.m`) 및 C 하이브리드 (`-fobjc-arc`, `macos_min = "10.9"`+)

---

## 0. AI 코딩 에이전트 필수 체크리스트 (자주 하는 실수 방지)

Swift/C/Objective-C 습관으로 코드를 작성하면 컴파일 에러가 발생하는 **Owift 전용 절대 규칙**입니다.

| ❌ 금지 (에러 발생) | ✅ 올바른 Owift 문법 | 이유 |
| :--- | :--- | :--- |
| `let x = 1` (세미콜론 생략) | `let x = 1;` | 비블록 문장은 `;` 필수 (`import` 문만 `;` 생략 허용) |
| `defer { ... };` / `@objc { ... };` / `if a { ... };` | `defer { ... }` / `@objc { ... }` | 블록 문장 뒤에 `;` 금지, 빈 문장 `;;` 금지 |
| `a & b`, `a \| b`, `a ^ b`, `~a`, `a << 2`, `a >> 1` | `a bitand b`, `a bitor b`, `a xor b`, `bitnot a`, `a shl 2`, `a shr 1` | 일반 `.ow` 모드에서 C 비트 기호 금지 (단항 `&var`는 `inout` 전달 전용) |
| `let z = foo*;` / `let y*: i32 = 0;` | `fn foo*() -> i32 { ... }` | `*`는 최상위/타입 멤버 선언 직후(공백 없이)에만 허용 |
| `t.0`, `load().1` | `t._0`, `load()._1` 또는 `let (a, b) = load();` | 숫자 점 접근(`.0`) 금지, `_0` 인덱스만 허용 |
| `cond ? a : b` | `if cond { ... } else { ... }` | 삼항 연산자 제거됨 |
| `a < b < c` / `a = b = c` / `if a = b` | `a < b && b < c` / 문장 분리 | 연쇄 비교·표현식 대입 금지 |
| `[:]` (빈 딕셔너리) | `Dict<String, i32>{}` | 모호한 `[:]` 금지, 타입 명시 필수 |
| `$0 + 1` (축약 클로저) | `(x: i32) -> i32 { x + 1 }` | `$0` 및 후행 클로저 제거됨 |
| `i64??` (중첩 옵셔널) | `i64?` | v0.2.5에서 중첩 옵셔널 금지 |
| `import *` / `using audio.dsp` / `import audio.dsp as d` | `import audio.dsp` 또는 `import audio.dsp as dsp` | 와일드카드/`using`/1자 별칭 금지 |
| `object` 내부에 `String`, `class`, `[T]`, `print(...)` | 원시 타입/다른 `object`/`enum`/`@cPtr`/`@cSlice<T>`/`@cStr`/`@cFn`만 사용 | `object`는 **100% 순수 POD 값 타입** |
| `@noarc` 내부에 `String`, `defer`, `@objc { ... }` | 순수 C 연산, `inout`, `@cSlice<T>`, `extern "C"`, `@cFn`, `@noarc` 함수만 호출 | 실시간 DSP 무할당/무ARC 경계 |
| `takeInout(&letVal)` / `inout`·`@cSlice` 클로저 캡처 | `var` 변수에만 `&` 전달, 동기 스코프에서만 사용 | `inout`과 `@cSlice<T>`는 비탈출(non-escaping) 뷰 |
| `protocol Foo`가 자동으로 `NSObject`를 상속할 것이라 가정 | `protocol Foo* : NSObject`처럼 명시 | 암묵 `<NSObject>` 계승 없음 |

---

## 1. CLI 및 프로젝트 구조

### 1.1 CLI 명령어
```bash
owift init                                # owift.toml + src/main.ow + run.sh 생성
owift new   <name> [--lib]                # 단일 .ow 파일 생성 (확장자 생략 시 .ow 자동 추가)
owift check [file.ow]                     # Clang 없이 문법/타입/의미 분석만 초고속 검사
owift build [--debug | --release] [--app] [--verbose] [file.ow]
owift run   [--debug | --release] [--verbose] [file.ow] [-- <args...>]
owift test  [--verbose] [path]            # *_test.ow 테스트 자동 수집 및 실행 (assert / assertEq)
owift fmt   [--check | --stdout] [paths...] # .ow 소스 코드 표준 포매팅 (4칸 들여쓰기)
owift watch [file.ow]                     # 파일 변경 감지 시 owift check 자동 재실행
owift lsp                                 # stdio 기반 LSP 3.17 언어 서버 실행 (VS Code / Neovim)
owift clean                               # .owift-build/, ./<name>, ./<App>.app 삭제
owift install [--dir <path>]              # owift 바이너리와 libs/를 /usr/local/owift (또는 OWIFT_HOME)에 설치
owift version                             # owift 버전, Apple Clang, macOS SDK 출력
owift --rebuild-cache                     # Cocoa .bridgesupport gob 캐시 재생성
```
- **`owift init` 실행 스크립트(`run.sh`):** 생성 시 현재 디렉토리 이름으로 `[package].name`과 `[bundle].name`을 자동 설정하고, `./run.sh`로 바로 실행하거나 `./run.sh --app`으로 `<디렉토리명>.app`을 빌드·실행할 수 있는 `run.sh`를 함께 생성합니다.
- 기본 컴파일러는 macOS **Apple Clang (`/usr/bin/clang`)**을 우선 사용합니다(`OWIFT_CLANG` 환경 변수로 재정의 가능).
- **`owift test` 내장 테스트 러너:** 프로젝트 내 `*_test.ow` 파일(또는 지정한 단일 `.ow` 파일)에서 파라미터 없는 `fn test...() -> void` 함수를 자동 수집해 실행합니다. 일반 `build`/`run`/`check`에서는 `*_test.ow`가 자동 제외됩니다.
- **`owift fmt` 코드 포매터:** `owift fmt`(재귀 포매팅), `owift fmt --check`(CI 포맷 검사), `owift fmt --stdout file.ow`(표준 출력 미리보기)를 지원합니다. 주석과 `@objc { ... }` 블록을 보존하며 멱등성을 보장합니다.
- **`owift lsp` 언어 서버:** 표준 LSP 3.17 JSON-RPC 2.0(stdio) 서버로 실시간 진단, Quick Fix, 호버, 정의 이동, 자동완성, 문서 포매팅을 제공합니다. `editors/vscode-owift/` 확장이 `owift.enableLSP`(기본값 `true`) 설정으로 자동 연동합니다.
- **출력 위치 분리:**
  - `owift run`: 중간 파일과 실행 바이너리를 모두 `.owift-build/`에 격리 빌드해 실행합니다.
  - `owift build`: 중간 파일(`.h`/`.m`/`.o`/`cache.json`)은 `.owift-build/`에 숨기고 최종 실행 바이너리만 프로젝트 루트(`./<name>`)에 생성합니다.
  - `owift build --app`: macOS `.app` 번들(`./<AppName>.app`)을 생성하여 Finder 더블클릭 시 터미널 창 없이 실행되게 패키징합니다(`[bundle]`의 `icon`이 없으면 기본 **Owl 아이콘**이 자동 적용되며, `.png` 지정 시 `.icns`로 자동 변환).

### 1.2 `owift.toml` 설정 규격
외부 의존성 없는 자체 경량 파서를 사용합니다.
- 지원: `#` 줄/인라인 주석, `[section]`, 문자열(`"..."`), 단일/멀티라인 문자열 배열(`[...]`), `true`/`false`, 정수.
- 금지: 중복 섹션, 동일 섹션 내 중복 키, 테이블 배열(`[[...]]`), 부동소수점/날짜 리터럴.
- `build.frameworks`에 나열한 프레임워크(`"AppKit"`, `"AudioToolbox"` 등)는 생성되는 `.h` 헤더에 자동으로 `#import <Framework/Framework.h>`가 추가됩니다.

```toml
[package]
name = "my_app"
entry = "src/main.ow"

[build]
macos_min = "10.9"
# "x86_64" (10.9+), "arm64" (11.0+ 필수), "universal" (x86_64 + arm64 lipo 자동 결합)
arch = "x86_64"
frameworks = ["Foundation", "AppKit"]
# 선택: Clang 컴파일 시 기본 플래그(-O2 / -O0 -g -DOWIFT_RT_GUARD) 뒤에 추가되는 커스텀 플래그
# 예: DSP 커널에서 자동 벡터화 및 고속 부동소수점 최적화 활성화
cflags = ["-O3", "-ffast-math", "-march=native"]

[c_libs]
include_dirs = []
lib_dirs = []
libs = []

[dependencies]
cocoa_ui = "core/cocoa_ui"
```
- **정합성 규칙:** `arch = "arm64"` 단독 지정 시 `macos_min < "11.0"`이면 에러가 발생합니다. `arch = "universal"`은 `arm64` 슬라이스에 `max(macos_min, "11.0")`을 자동 적용합니다. Apple Silicon Mac(`darwin/arm64`)에서 `owift.toml` 없이 실행하거나 `owift init`으로 새 프로젝트를 생성하면 기본값으로 `arch = "arm64"`, `macos_min = "11.0"`이 사용됩니다.
- **커스텀 컴파일 플래그 (`[build].cflags`):** `cflags = ["-O3", "-ffast-math", "-march=native"]`처럼 지정하면 Clang 호출 시 기본 플래그(`--release`: `-O2`, 기본: `-O0 -g -DOWIFT_RT_GUARD`) **뒤에** 그대로 추가됩니다. 마지막 `-O*` 옵션이 우선 적용되므로 `owift.toml`에서 최적화 수준을 자유롭게 오버라이드할 수 있으며, `cflags` 변경 시 SHA-256 빌드 캐시도 자동으로 무효화됩니다.
- **환경변수 오버라이드 (`OWIFT_MACOS_MIN`, `OWIFT_ARCH`):** `OWIFT_MACOS_MIN=10.14 owift build` 또는 `OWIFT_ARCH=arm64 owift build`처럼 설정하면 `owift.toml`을 수정하지 않고도 앱 프로젝트, 단일 파일, **라이브러리 단독 테스트/빌드**, `clang -mmacosx-version-min`, `-arch`/`lipo`, `bridge` 버전 가드, `Info.plist`, `owift lsp` 모두에 동일하게 적용됩니다. (`OWIFT_ARCH=arm64` 지정 시 `OWIFT_MACOS_MIN`이 없으면 `macos_min`이 `"11.0"` 미만일 때 자동 상향됩니다.)
- **`[dependencies]` 3계층 탐색 및 재귀 로딩:** 명시적 상대/절대 경로 외에도 프로젝트 로컬 `./vendor/<name>` → 전역 `/usr/local/owift/libs/user/<name>` → `/usr/local/owift/libs/vendor/<name>` (`clap`, `miniaudio`, `stb`, `cjson`, `raylib` 등 사전 내장 C 래퍼) → `/usr/local/owift/libs/core/<name>` (`cocoa_ui`, `owift_db` 등 공식 라이브러리) 순서로 자동 탐색합니다. `core/cocoa_ui`, `vendor/clap`처럼 계층을 직접 지정할 수도 있으며, 의존 패키지가 또 다른 `[dependencies]`를 갖는 경우에도 BFS로 재귀 탐색해 `.ow` 소스와 `[build].frameworks` 및 `[c_libs] include_dirs`, `lib_dirs`, `libs`를 중복·순환 없이 자동 병합합니다(경로는 해당 패키지 루트 기준 절대 경로로 변환).
- **소스에서 macOS 프레임워크 직접 `import`:** 단일 파일이나 프로젝트에서 `import Cocoa`, `import Accelerate`, `import OpenGL`처럼 macOS 시스템 프레임워크를 바로 `import`하면, `owift.toml`의 `[build].frameworks`에 따로 적지 않아도 SDK `.framework`를 자동 감지해 헤더(`#import <Fw/Fw.h>`) 및 링크(`-framework Fw`)에 반영합니다. (별칭 없는 단일 식별자가 로컬 Owift 모듈이 아닐 때만 프레임워크로 해석됩니다.)
- **소스에서 `user`/`vendor`/`core` 패키지 자동 탐색:** `import raylib.raylib as rl`처럼 2세그먼트 이상을 `import`하면 `[dependencies]`에 적지 않아도 3계층 탐색(`프로젝트 ./vendor/<pkg>` → `libs/user/` → `libs/vendor/` → `libs/core/`)으로 자동 로딩하며, 해당 패키지의 `frameworks`·`[c_libs]`·하위 `[dependencies]`까지 재귀적으로 병합합니다. (실제로 `import`한 패키지만 로딩되며, 명시적 경로가 필요할 때만 `[dependencies]`를 적으면 됩니다.)
- **벤더 의존성은 필요한 것만 명시:** `[dependencies]`에 등록된 모든 패키지는 실제 `import` 여부와 무관하게 함께 컴파일·링크됩니다. 특히 `miniaudio.h`(~4MB)는 첫 빌드 시간을 늘릴 수 있으므로 기본 템플릿에는 주석 예시로만 두고, 실제 사용하는 패키지만 주석을 해제해 추가하세요.

---

## 2. 모듈 시스템, 가시성(`*`), 모듈 별칭(`as`)

### 2.1 파일 = 모듈 & 맹글링
- `src/` 기준 상대 경로가 모듈명이 됩니다. 경로 구분자(`/`)와 하이픈(`-`)은 `_`로 치환되며, 숫자로 시작하면 `m_`이 붙습니다.
  - `src/math_util.ow` → `math_util`
  - `src/audio/dsp-core.ow` → `audio_dsp_core`
- 생성 C/Obj-C 심볼은 `_ow_<module>_<Symbol>`로 맹글링됩니다.
- 순환 `import`는 DAG 검사에서 컴파일 에러로 차단됩니다.

### 2.2 외부 노출 접미사 `*`
- **허용 위치:**
  1. 최상위 선언 식별자 직후(공백 없이): `fn add*`, `class Player*`, `object Vec2*`, `protocol Renderable*`, `enum Mode*`, 전역 `let`/`var`
  2. 타입 본문 직속 멤버 선언 식별자 직후: `fn render*`, `var rate*`
- **규칙:**
  - `*`가 붙은 심볼만 `.h`에 공개되며, 나머지는 `.m` 내부 `static`으로 은닉됩니다.
  - 같은 스코프에서 `fn add*`와 `fn add`처럼 `*` 유무만 다른 중복 선언은 에러입니다.
  - 로컬 선언(`let x*`)이나 표현식/호출부(`foo*`)의 `*`는 문법 에러입니다.

### 2.3 모듈 `import` 및 별칭 (`as`)
```owift
import math_util
import audio.processing.dsp_filter as dsp_filter
import std.json as json
```
- `import` 문 뒤의 세미콜론(`;`)은 생략 가능합니다(`import a.b`와 `import a.b;` 모두 허용, 세미콜론 생략을 권장 스타일로 공식화).
- 별칭은 **모듈에만** 허용됩니다(함수/타입/변수 별칭 금지).
- 별칭은 **최소 2자 이상**이어야 하며(`as d` 에러), 선언된 파일 안에서만 유효합니다.
- 한 파일에서 별칭 중복 선언 금지, 별칭과 같은 이름의 변수/함수/타입 선언 금지(예약어처럼 보호).
- `X.Y` 해석 순서: `1. 현재 파일 모듈 별칭/모듈명` → `2. 타입명` → `3. 변수`.
- 별칭은 컴파일 타임에만 존재하며 생성 코드에는 `_ow_audio_processing_dsp_filter_...`로 치환됩니다.

### 2.4 표준 라이브러리 (`std.*` 자동 해석)
`owift.toml`에 `[dependencies]`를 적지 않아도 단일 파일 및 프로젝트 어디서나 `import std.<모듈>`로 바로 사용할 수 있습니다(`libs/core/std/src/` 자동 탐색):

| 모듈 | 주요 제공 API |
| :--- | :--- |
| `std.path` | `join`, `base`, `dir`, `ext`, `stem`, `clean`, `isAbs` |
| `std.fs` | `exists`, `isDir`, `isFile`, `readText`, `writeText`, `mkdir`, `remove`, `move`, `copy`, `listDir`, `cwd`, `env` |
| `std.json` | `JsonValue`, `parse`, `stringify`, `parseDict`, `stringifyDict`, `fromString`/`fromInt`/`fromFloat`/`fromBool`, `emptyObject`/`emptyArray`, `set`, `push` |
| `std.regex` | `Regex`, `RegexMatch`, `compile`, `isMatch`, `find`, `findAll`, `replaceAll` |
| `std.process` | `ProcessResult`, `run`, `runShell`, `pid`, `processArgs` |
| `std.http` | `HttpResponse`, `request`, `get`, `post` (`NSURLSession` 동기 HTTP) |
| `std.time` | `now_ms`, `now_sec`, `sleep_ms`, `format_epoch_sec`, `format_epoch_utc`, `iso8601_now` |
| `std.encoding` | `base64_encode`, `base64_decode`, `sha256_hex` (`CC_SHA256`) |
| `std.log` | `debug`, `info`, `warn`, `error` (순수 Owift, `0 @objc`) |
| `std.args` | `all`, `has_flag`, `has_flag_in`, `get_option`, `get_option_in` (순수 Owift, `0 @objc`) |

---

## 3. 타입 시스템, 캐스팅(`as`), 문자열 보간(`${...}`)

### 3.1 원시 타입 및 소프트 별칭
| Owift 타입 | 소프트 별칭 | C / Obj-C 매핑 | `${...}` 포맷 |
| :--- | :--- | :--- | :--- |
| `i8` / `ui8` | - | `int8_t` / `uint8_t` | `%d` / `%u` |
| `i16` / `ui16` | - | `int16_t` / `uint16_t` | `%d` / `%u` |
| `i32` / `ui32` | - | `int32_t` / `uint32_t` | `%d` / `%u` |
| `i64` / `ui64` | - | `int64_t` / `uint64_t` | `%lld` / `%llu` (64비트 무절삭) |
| `isize` / `usize` | `int` / `uint` | `NSInteger` / `NSUInteger` | `%ld` / `%lu` |
| `f32` / `f64` | `float` / `double` | `float` / `double` | `%f` |
| `bool` | - | `BOOL` (`YES`/`NO`) | `%@` (`@"YES"`/`@"NO"`) |
| `String` | - | `NSString *` | `%@` |
| `void` | `Void` | `void` | - |
| `@cPtr` / `@cPtr<T>` / `@cStr` | - | `void *` / `T *` / `const char *` | `%p` / `%p` / `%s` |
| `@cSlice<T>` | - | `_ow_cslice_<T>` (`{ T *ptr; int64_t len; }`) | - |
| `@cFn(Args) -> R` | - | `R (*)(Args)` | `%p` |

### 3.2 캐스팅, `f32` 문맥 추론, 문자열 연산 및 보간
```owift
let n: i32 = 10 as i32;
let f: f32 = 0.5;                 // 기대 타입이 f32이면 리터럴이 자동으로 0.5f로 추론됨
let pi: f64 = 3.1315;
let msg = "n=${n}, pi=${pi:.2f}, pad=${n:04d}, hex=${n:02X}";

// 순수 Owift 문자열 연산 및 내장 메서드 (@objc 불필요)
let s = ("  Hello, " + "Owift!  ").trim();
let sub = s.slice(7, 5);                   // "Owift"
let removed = s.remove("!");               // "Hello, Owift"
let replaced = s.replace("Owift", "macOS");// "Hello, macOS!"
let parts = "a,b,c".split(",");            // [String]
let ok = (sub == "Owift") && s.contains("Owift");
```
- `let x = someFunc();`처럼 타입을 생략해도 호출 함수의 반환 타입을 추론해 `${x}` 보간 포맷을 안전하게 선택합니다.
- **내장 `String` 연산자 및 메서드:**
  - 연산자: `+` (이어붙이기, `nil`은 빈 문자열 `""`로 안전 처리), `==` / `!=` (내용 비교, `nil == nil` → `true`)
  - 메서드: `length()`, `isEmpty()`, `contains(sub)`, `startsWith(p)`, `endsWith(s)`, `indexOf(sub)`(`-1` 미발견), `slice(start, len)`(범위 초과/음수 자동 클램핑), `substringFrom(i)`, `substringTo(i)`, `replace(old, new)`, `remove(target)`, `split(sep)`, `trim()`, `upper()`, `lower()`, `toInt() -> i64?`, `toFloat() -> f64?` (부분 매칭·오버플로·`NaN`/`inf`·`nil` 안전 차단, `if let`/`??` 지원)
- **출력 함수 (`print` vs `nslog`):**
  - `print(expr)`: 날짜/시간/PID 접두사 없이 **표준 출력(`stdout`)**으로 깔끔하게 한 줄을 출력합니다 (`printf` 기반).
  - `nslog(expr)`: 타임스탬프와 프로세스 정보가 포함된 macOS 시스템 로그(`NSLog` → `stderr`)를 출력합니다.
- **포맷 지정자(`${expr:spec}`):** `:.2f`(소수점 2자리), `:04d`(4자리 0채움), `:02X`(대문자 16진수), `:e`(지수 표기), `:g`(간결 표기) 등 Objective-C(`NSString stringWithFormat:`) 포맷 지정자를 순수 Owift 보간 문법으로 직접 사용할 수 있으며, `i64`/`ui64` 64비트 길이 수식자(`ll`)와 캐스팅은 컴파일러가 자동 보정합니다.

| 지정자 | 의미 | 예시 (`Owift`) | 출력 예 |
| :--- | :--- | :--- | :--- |
| `.2f` | 소수점 2자리 실수 | `${3.1315:.2f}` | `3.13` |
| `8.2f` / `-8.2f` | 8칸 너비 오른쪽 / 왼쪽 정렬 | `${3.1315:8.2f}` | `    3.13` |
| `e` / `E` | 지수(과학적) 표기 | `${313.15:e}` | `3.131500e+02` |
| `g` / `G` | 뒤쪽 0 생략 실수 표기 | `${3.1000:g}` | `3.1` |
| `d` / `04d` / `+d` | 10진 정수 / 0 채움 / `+` 부호 | `${42:04d}` | `0042` |
| `u` | 부호 없는 10진 정수 | `${u:u}` | `42` |
| `x` / `X` / `o` | 16진수(소/대문자) / 8진수 | `${255:04X}` | `00FF` |
| `c` / `p` | ASCII 문자 / 포인터 주소 | `${65:c}` | `A` |
| `s` / `@` | C 문자열(`String` UTF-8) / 객체 | `${s:10s}` | `     hello` |

### 3.3 컬렉션 & 옵셔널
```owift
let nums: [i32] = [1, 2, 3];               // 불변 NSArray * (원시 타입 자동 박싱/언박싱)
var list: [i64] = [42, 7, 19];             // 가변 NSMutableArray *
list.append(28);
list[0] = list[1] + 1;                     // 인덱스 대입/복합 대입 지원
let n: usize = list.count;

var freq = Dict<String, i64>{};            // 가변 NSMutableDictionary * (빈 딕셔너리는 타입 명시 필수)
let prev: i64 = freq["owift"] ?? 0;        // 미존재 키 조회 + ?? 안전 언박싱
freq["owift"] = prev + 1;

let opt: String? = nil;
let val = opt ?? "default";
if let s = opt {
    print(s);
}
```
- `[T]` / `Dict<K, V>`는 프론트엔드에서 검사 후 원시 `NSArray *` / `NSMutableArray *` / `NSDictionary *` / `NSMutableDictionary *`로 이레이저 출력합니다(Obj-C 경량 제네릭 미출력).
- 원시 타입(`i8`~`f64`, `bool`) 요소는 컬렉션 저장 시 `@(...)`(`NSNumber *`)로 자동 박싱되고, 인덱스 조회·`for v in arr` 순회 시 자동 언박싱됩니다.
- **내장 배열 메서드 (`[T]`):** `count`, `isEmpty()`, `contains(v)`, `first()`, `last()`, `append(v)`, `pop()`, `removeAt(i)`, `insert(i, v)`, `clear()`, `join(sep)`(`[String]`). 인덱스 읽기/쓰기·`removeAt`·`insert`·`pop`은 범위 초과/빈 배열 시 크래시 없이 안전하게 기본값(`0`/`nil`) 또는 클램핑으로 처리됩니다.
- **내장 딕셔너리 메서드 (`Dict<K, V>`):** `count`, `isEmpty()`, `has(k)`, `remove(k)`, `keys()`, `values()`, `clear()` (`nil` 키/값 방어 포함).
- 함수 파라미터에 `var`를 붙이면(`fn sort*(var arr: [i64]) -> void`) 가변 컬렉션(`NSMutableArray *` / `NSMutableDictionary *`)으로 전달받아 인플레이스 수정이 가능합니다. 불변(`let`/일반 파라미터) 컬렉션에 대입·`append`/`pop`/`removeAt`/`insert`/`remove`/`clear`를 호출하거나 `var` 파라미터에 `let` 컬렉션을 넘기면 `analyzer`가 컴파일 에러로 차단합니다.
- `??` 연산자는 Clang 블록 표현식(`({ ... })`)으로 생성되므로 좌변 표현식(`dict[nextKey()] ?? 0` 등)이 부수 효과와 무관하게 **정확히 1회만 평가**됩니다.
- 값 타입 옵셔널(`i64?`, `Point?`)은 태그드 구조체 `_ow_opt_<Type>`로, 참조 타입 옵셔널은 `nil`로 매핑됩니다.

### 3.4 CLI 인자 & 기본 파일 I/O (`@objc` 불필요)
```owift
let argv = args(); // [String], argv[0]은 실행 파일 경로, 사용자 인자는 argv[1]부터
if argv.count > 1 {
    let path = argv[1];
    let (ok, wErr) = writeFile(path, "hello owift\n");
    if ok && fileExists(path) {
        let (text, rErr) = readFile(path);
        print(text ?? "");
    }
}
```
- `args() -> [String]`: 프로세스 CLI 인자를 `NSProcessInfo.processInfo.arguments`로 반환합니다. `owift run [file.ow] -- arg1 arg2` 형태로 프로그램 인자를 전달할 수 있습니다.
- `readFile(path: String) -> (String?, NSError?)`: UTF-8 텍스트 파일을 읽어 `(내용, 에러)` 튜플로 반환합니다(`nil`/빈 경로/미존재 파일 시 크래시 없이 `(nil, err)` 반환).
- `writeFile(path: String, text: String) -> (bool, NSError?)`: UTF-8 텍스트를 원자적으로 저장합니다(`nil`/빈 경로 시 `(false, err)`, `nil` 텍스트는 빈 문자열 `""`로 안전 저장).
- `fileExists(path: String) -> bool`: 경로 존재 여부를 반환합니다(`nil`/빈 경로 시 `false`, 디렉터리도 `true`).
- `isDirectory(path: String) -> bool`: 디렉터리 존재 여부를 반환합니다(`nil`/빈 경로 시 `false`).
- `isRegularFile(path: String) -> bool`: 일반 파일 존재 여부를 반환합니다(`nil`/빈 경로 시 `false`).
- `makeError(domain: String, code: i64, msg: String) -> NSError`: `NSLocalizedDescriptionKey`가 설정된 `NSError`를 `@objc` 없이 생성합니다.
- 위 내장 함수는 ARC/Foundation 기반이므로 `@noarc` 함수 및 `object` 메서드 내부에서는 컴파일 에러로 차단됩니다.

### 3.5 기본 수학 유틸 & 시간 (`@noarc` 포함 전역 지원)
```owift
let lo = min(10, 3);                      // 3 (각 인자 1회만 평가)
let hi = max(-5.0, 2.5);                  // 2.5
let mag = abs(-5000000000);               // 5000000000 (64비트 안전, f32/f64/부호 없는 정수 자동 분기)
let clipped = clamp(val, 0.0, 1.0);       // lo > hi 역전 경계 자동 보정

let t0 = nowMs();                         // 단조 증가(monotonic) 밀리초 타임스탬프 (i64)
sleepMs(50);                              // 50ms 대기 (ms <= 0 이면 즉시 반환)
let elapsed = nowMs() - t0;
```
- `min(a, b)`, `max(a, b)`, `abs(x)`, `clamp(x, lo, hi)`, `nowMs()`, `sleepMs(ms)`는 100% 순수 C(무ARC)로 생성되므로 `@noarc` 실시간 DSP 함수 및 POD `object` 메서드 내부에서도 사용할 수 있습니다.
- 같은 이름의 사용자 함수를 선언한 모듈에서는 사용자 함수가 우선하며 내장 함수와 충돌하지 않습니다.

### 3.6 단언문 & 내장 테스트 (`owift test`)
```owift
// src/math_test.ow
import math

fn test_add() -> void {
    assert(math.add(2, 3) == 5);
    assertEq(math.add(-1, 1), 0, "합이 0이어야 함");
}
```
- `assert(cond: bool [, msg: String])` 및 `assertEq(actual, expected [, msg: String])`를 내장 지원합니다(`String` 비교 포함).
- `owift test` 실행 시 실패한 테스트의 파일·줄 번호·메시지를 출력하고, 나머지 테스트를 계속 실행한 뒤 실패가 있으면 종료 코드 `1`을 반환합니다. 일반 `owift run`에서는 실패 시 `stderr` 출력 후 `abort()`합니다.

---

## 4. 연산자 우선순위 (10단계 Pratt 파서)

높은 우선순위(1) → 낮은 우선순위(10):

| 단계 | 연산자 | 결합성 | 비고 |
| :--- | :--- | :--- | :--- |
| **1** | `()`, `[]`, `.`, `?.`, `!` | 좌결합 | `t._0` 허용, `t.0` 금지 |
| **2** | `-`, `!`, `+`, `bitnot`, `&` | 우결합 | `bitnot -x` → `(~(-x))`, `&var`는 `inout` 전용 |
| **3** | `as` | 좌결합 | 단항 직후 (`a as i32 + b`) |
| **4** | `*`, `/`, `%`, `shl`, `shr`, `bitand` | 좌결합 | 비트 연산은 생성 C에서 괄호 강제 |
| **5** | `+`, `-`, `bitor`, `xor` | 좌결합 | |
| **6** | `..<`, `...` | **비결합** | 범위 (`0..<n`, `0...n`) |
| **7** | `<`, `<=`, `>`, `>=`, `==`, `!=` | **비결합** | 연쇄 비교 `a < b < c` 금지 |
| **8** | `&&` | 좌결합 | |
| **9** | `||` | 좌결합 | |
| **10** | `??` | 우결합 | `a ?? (b ?? c)` |
| **문장** | `=`, `+=`, `-=`, `*=`, `/=`, `%=` | 문장 전용 | 표현식 위치 금지 |

---

## 5. 함수, 튜플 반환, 클로저, 제어 흐름

### 5.1 함수 & 튜플 반환 (ARC 안전 C `struct`)
```owift
fn load_pair*(id: i64) -> (String?, NSError?) {
    return ("ok", nil);
}

fn use_pair*() -> void {
    let (text, err) = load_pair(1);   // 구조 분해
    let onlyText = load_pair(2)._0;   // ._0 인덱스 접근
}
```
- ARC 객체가 포함된 튜플도 네이티브 C `struct` (`_ow_tuple_<SanitizedTypes>`, 필드 `_0`, `_1`, ...)로 반환됩니다.
- ARC 포함 튜플을 `memcpy`/`memset`, `union`, 가변 인자(`...`)에 전달하는 것은 정적 에러로 차단됩니다.

### 5.2 클로저
```owift
let add = (x: i32, y: i32) -> i32 { x + y };       // 단일 표현식 암묵 반환
let cb = ([weak self] v: i32) -> void {
    print("v=${v}");
};
```
- 캡처 리스트 `[weak self]`, `[unowned self]`를 지원합니다.
- POD `object`를 캡처할 때는 값 복사가 수행됩니다.

### 5.3 제어 흐름 (`if @available`, `guard`, `switch`, `if let`, `for`, `while`, `defer`, 연관값 `enum`)
```owift
if @available(macOS 10.14) {
    // macOS 10.14+ 전용 API를 macos_min = "10.9"에서도 안전하게 호출
} else {
    // 구버전 macOS 폴백
}

enum Mode* : i32 {
    case idle = 0;
    case running = 1;
    case paused = 2;
}

enum Result* {
    case ok(i64);
    case err(String);
}

fn unwrapPositive*(x: i64?) -> i64 {
    guard let v = x else {
        return -1;
    }
    guard v > 0 else {
        return 0;
    }
    return v;
}

fn describe*(r: Result) -> String {
    switch r {
    case .ok(let v):
        return "ok:${v}";
    case .err(let msg):
        return "err:${msg}";
    }
}

fn run*() -> void {
    defer {
        print("cleanup in LIFO order");
    }
    for i in 0..<4 {
        if i == 2 {
            continue;
        }
    }
}
```
- **`guard` 조기 탈출 (`guard let` / `guard cond`):**
  - `else { ... }` 블록은 반드시 `return`, `break`, `continue` 중 하나로 스코프를 탈출해야 합니다(누락 시 컴파일 에러).
  - `guard let v = opt else { ... }`로 언래핑한 변수 `v`는 `else` 이후의 현재 스코프 전체에서 비옵셔널로 사용 가능합니다.
- **`switch` 문 & 연관값 `enum` (Tagged Union):**
  - 정수, `enum`(`.case` 축약형, `Mode.case`, 연관값 바인딩 `case .ok(let v):` / `case .err(_):`), `bool`, `String` 분기를 지원합니다.
  - **암묵적 fallthrough 금지:** 각 `case`는 독립 스코프로 격리되며 자동으로 종료됩니다(복수 조건은 `case .a, .b:`처럼 쉼표로 나열).
  - **`enum` 완전성(Exhaustiveness) 검사:** `default:` 없이 `enum`을 `switch`할 때 누락된 케이스가 있으면 `owift check` 단계에서 컴파일 에러를 발생시킵니다.
  - 순수 POD 페이로드만 가진 연관값 `enum`(예: `enum Shape { case point; case circle(f64); case rect(f64, f64); }`)은 0-overhead 태그드 C `struct`+`union`으로 생성되어 `@noarc` 함수 및 POD `object` 내부에서도 사용할 수 있습니다. ARC 페이로드(`String` 등)가 포함된 경우 ARC 안전 태그드 `struct`로 생성됩니다.
- `defer { ... }`는 스코프 종료 시 LIFO 순서로 실행되며 뒤에 `;`를 붙이지 않습니다.
- 일반 `enum`은 Objective-C `NS_ENUM`과 1:1 매핑됩니다.

---

## 6. 타입 선언: `object` vs `class` vs `protocol`

### 6.1 `object` (100% 순수 POD 값 타입)
```owift
object Vec2* {
    var x: f64;
    var y: f64;

    fn lengthSq*() -> f64 {
        return self.x * self.x + self.y * self.y;
    }

    mutating fn translate*(dx: f64, dy: f64) -> void {
        self.x += dx;
        self.y += dy;
    }
}
```
- C `struct` + 외부 C 함수 메서드로 생성됩니다.
- 생성자 문법: `Vec2()`(0 초기화), `Vec2(x: 3.0, y: 4.0)`(레이블 초기화, 생략 필드는 0), `Vec2(3.0, 4.0)`(위치 초기화) 모두 `@noarc` 내부 포함 순수 Owift에서 직접 지원됩니다.
- `mutating fn`는 `var` 인스턴스에서만 호출 가능하며(`let` 인스턴스 호출 시 `analyzer`가 차단), 메서드 내부의 `self.x`는 자동으로 `self->x`로 생성됩니다.
- 필드와 메서드 모두 ARC 객체(`String`, `class`, `[T]`, `Dict`, `print`, `@objc`) 사용이 전면 금지됩니다.
- 상속 및 프로토콜 채택 불가.

### 6.1.1 사용자 정의 제네릭 (`object<T>`, `fn<T>` C 단형화)
```owift
object Pair*<T, U> {
    var first*: T;
    var second*: U;

    fn getFirst*() -> T {
        return self.first;
    }
}

@noarc fn swap*<T>(a: inout T, b: inout T) -> void {
    let tmp: T = a;
    a = b;
    b = tmp;
}

var a: i64 = 10;
var b: i64 = 20;
swap<i64>(&a, &b);     // 명시적 타입 인자
swap(&a, &b);          // 인자 타입으로부터 자동 추론
let p = Pair<i64, f32>(first: a, second: 1.5);
```
- 인스턴스화 시점에 구체 타입별 C 구조체와 `static inline` 함수(`_ow_<mod>_Pair_i64_f32`, `_ow_<mod>_swap_i64`)로 단형화(Monomorphization)되어 런타임 오버헤드가 0입니다.
- **제약:** `class<T>` 제네릭은 지원하지 않습니다. POD `object<T>`와 `@noarc fn<T>`에는 비-ARC POD 타입 인자만 허용되며(`Box<String>` 컴파일 에러), 일반 `fn<T>`는 `String` 등 ARC 타입도 허용합니다. 외부 노출 `*`는 타입 파라미터 앞에 붙입니다(`object Box*<T>`, `fn swap*<T>`).

### 6.2 `protocol` & `class` (ARC 참조 타입)
```owift
protocol AudioRenderable* : NSObject {
    fn render*(frames: i32) -> void;
}

class AppDelegate* : NSObject, NSApplicationDelegate, AudioRenderable {
    weak var owner: NSObject?;

    override fn applicationDidFinishLaunching(notification: NSNotification) -> void {
        // ...
    }

    fn render*(frames: i32) -> void {
        // ...
    }

    deinit {
        return;
    }
}
```
- `class`는 단일 클래스 상속 + 다중 프로토콜 채택을 지원합니다.
- 상위 클래스 메서드 재정의 시 `override` 키워드가 필수이며, 없는 메서드에 `override`를 쓰면 에러입니다.
- 사용자 정의 `protocol`의 메서드는 필수 구현이며 누락 시 컴파일 에러가 발생합니다(Cocoa 프로토콜의 `optional` 메서드는 선택 구현 가능).

---

## 7. 저수준 FFI 및 실시간 DSP (`@noarc`, `inout`, `@cSlice<T>`, `extern "C"`, `@objc`)

### 7.1 `@noarc` 실시간 DSP 함수
```owift
extern "C" fn tanhf(x: f32) -> f32;

@noarc fn soft_clip*(x: f32) -> f32 {
    return tanhf(x);
}
```
- `@noarc` 내부 금지: ARC 타입/리터럴/보간, `print`, 배열/딕셔너리, 클로저, 비-`@noarc` Owift 함수 호출, `@objc { ... }`, `defer`.
- 허용: 순수 C 연산, POD `object`, `inout`, `@cSlice<T>`, 다른 `@noarc` 함수, `extern "C"`, `@cFn`.
- `-O2` 빌드 목적 파일(`.o`)에 `objc_retain`/`objc_release`/`objc_msgSend`/`objc_autoreleasePool*` 심볼이 0건임을 보장합니다.

### 7.2 `inout` 파라미터와 `&` 주소 전달
```owift
@noarc fn step*(state: inout FilterState, x: f32) -> f32 {
    state.z1 = state.a0 * x + state.z1 * state.b1;
    return state.z1;
}

@noarc fn process*(state: inout FilterState, x: f32) -> f32 {
    state.reset();              // mutating 메서드는 state 포인터 직접 전달
    return step(&state, x);     // inout -> inout 포워딩 (&& 중복 없음)
}

var st = FilterState(a0: 0.5, b1: 0.5, z1: 0.0);
let out = process(&st, 1.0);
```
- C 포인터(`T * name`)로 생성되며, 함수 내부에서 필드 접근은 `->`, 스칼라 읽기/쓰기는 `(*name)`으로 자동 변환됩니다.
- 불변(`let`) 변수 전달, `&` 누락, 비-`inout` 파라미터에 `&` 사용, 클로저 내부의 `inout` 캡처는 모두 정적 컴파일 에러로 차단됩니다.

### 7.3 `@cSlice<T>` 비소유 C 버퍼 뷰
```owift
@noarc fn process_block*(state: inout FilterState, var buf: @cSlice<f32>) -> void {
    for i in 0..<buf.count {
        let x: f32 = buf[i];
        buf[i] = x * state.a0 + 0.25;
        state.z1 = buf[i];
    }
}

@noarc fn wrap*(raw: @cPtr, n: i64) -> @cSlice<f32> {
    return @cSlice<f32>(ptr: raw, count: n);
}
```
- 스택 값 타입 구조체(`typedef struct { T *ptr; int64_t len; } _ow_cslice_<T>;`)로 생성되어 ARC/박싱 없이 C `float *` 루프와 동일한 성능을 냅니다.
- `buf.count`(`i64`), `buf.ptr`(`@cPtr<T>`), `buf[i]` 직접 인덱싱을 지원합니다. 원소 쓰기(`buf[i] = ...`)에는 `var buf: @cSlice<T>`가 필요합니다.
- 타입 지정 C 포인터 `@cPtr<T>`(`T *`)도 지원하며, `extern "C"` 시그니처와 직접 연동하고 `p[i]` 인덱싱(`var p: @cPtr<T>`로 쓰기 가능), `&state` → `@cPtr`/`@cPtr<T>` 주소 취하기 추론, `(*ptr).field` 포인터 역참조 및 `@cSlice<T>(ptr: p, count: n)` 래핑이 가능합니다(비제네릭 `@cPtr`는 `void *`로 유지).
- ARC 원소 타입(`@cSlice<String>` 등) 및 클로저 캡처는 컴파일 에러로 금지됩니다.

### 7.4 `@objc { ... }` 원시 블록
```owift
fn log_value(x: i64) -> void {
    @objc {
        // 6상태 스캐너가 주석/문자열/문자 리터럴 내 중괄호를 안전하게 무시함
        NSLog(@"value = %lld", (long long)${x});
    }
}
```
- 블록 내부에서 `${varName}`으로 현재 스코프 변수를 치환할 수 있으며, 원시 C/Obj-C 비트 기호(`&`, `|`, `<<` 등)와 Cocoa 메시지 전송(`[win makeKeyAndOrderFront:nil]`)을 자유롭게 사용할 수 있습니다.
- Cocoa 브릿지 메서드 중 `IntroducedIn` 버전이 `owift.toml`의 `macos_min`보다 높은 API를 가드 없이 호출하면 컴파일 타임 에러가 발생하므로, `if @available(macOS X.Y) { ... }` (또는 `(macOS X.Y, *)`) 블록으로 감싸거나 `macos_min`을 올려야 합니다.
- `libs/core/`에 `std`, `cocoa_ui` 외에도 `owift_math`(`Accelerate`/`vDSP`), `owift_audio`(`AudioToolbox`/`CoreAudio`/`CoreMIDI`), `owift_net`(`Network` + POSIX 폴백), `owift_gfx`(`CoreGraphics`/`CoreImage`), `owift_sec`(`Security`), `owift_metal`(`Metal`), `owift_io`(`IOKit`) 코어 래퍼 패키지가 제공되며 `owift.toml` `[dependencies]`로 참조합니다.

---

## 8. 현재 버전(v0.4.0) 실전 주의사항 & 워크어라운드

실제 프로젝트(`examples/dsp_core`, `examples/gui_app`) 작성 시 참고할 현재 구현 경계입니다(상세 스펙은 [SPEC.md](../SPEC.md), 로드맵은 [ROADMAP.md](../ROADMAP.md) 참고):

1. **POD `object` 생성자, `inout`, `@cSlice<T>`:** `Vec2()`, `Vec2(x: 1.0, y: 2.0)` 생성자와 `mutating` 메서드, `inout`/`&` 포인터 전달, `@cSlice<T>` 버퍼 뷰를 `@noarc` 포함 순수 Owift에서 직접 사용할 수 있습니다. (GCD/CoreAudio 콜백 등록 등 원시 C 런타임 경계만 `@objc`를 사용합니다.)
2. **Cocoa API & `@sel(...)`:** `NSWindow(...)`, `NSTextField(...)`, `NSButton(...)` 생성자와 메서드 호출(`win.setTitle(...)`, `NSApplication.sharedApplication()`), 셀렉터 리터럴(`@sel(onIncrement:)`)을 순수 Owift 문법으로 직접 사용할 수 있습니다(`bridge/builtins.go`에 없는 Cocoa 심볼만 `@objc { ... }` 블록으로 작성).
3. **부동소수점 리터럴 문맥 추론 (`f32` 및 Swift 방식 정수 리터럴 승격):** 부동소수점 리터럴(`0.1`)은 기대 타입이 `f32`이면 자동으로 `0.1f`로 추론됩니다. 또한 Swift처럼 `let b: f64 = 4 / 3;` → `(4.0 / 3.0)`, `let c: f32 = 4 / 3;` → `(4.0f / 3.0f)`처럼 부동소수점 문맥의 10진 정수 리터럴도 실수 리터럴로 자동 추론됩니다(타입을 생략한 `let i = 4 / 3;`은 정수 나눗셈 `1` 유지). 변수 간 형 변환(`i64Var as f32`)에만 `as` 캐스팅을 사용하면 됩니다.
4. **프론트엔드 정적 타입 체커 (`owift check`):** 선언/대입 타입 일치, `return` 타입 및 모든 분기 `return` 누락 검사, `if`/`while` `bool` 조건식, 함수·메서드 인자 개수 및 타입, 비옵셔널 `nil`·미언래핑 `T?`, 단항/이항 연산자 피연산자 타입, 미선언 심볼, `enum` `switch` 완전성을 Clang 호출 전 `owift check` 단계에서 즉시 차단합니다. (단, 미등록 Cocoa API는 점진적 타이핑으로 오탐 없이 통과합니다.)
- **`extern "C"` `@effect(none | alloc | io)`:** `@effect(alloc)` / `@effect(io)`로 표시된 C 함수는 `@noarc` 내부에서 정적으로 차단됩니다.
- **바이트 문자열 `b"..."` & `bitcast<T>(x)`:** `b"gain"`은 `@noarc`/POD `object`에서 안전한 `@cStr` ROM 리터럴이며, `bitcast<ui32>(x)`는 동일 크기 스칼라 비트 재해석(`_Static_assert` + `memcpy`)을 제공합니다.
- **에러 처리 (`try` 하위 표현식 · `else err` · `E4001`):**
  - `(T?, NSError?)` 반환 함수 안에서는 문장 위치뿐 아니라 `add(try a(), try b())`, `(try a()) + (try b())` 같은 임의의 하위 표현식에서도 `try`를 사용할 수 있습니다.
  - 일반 함수에서는 `let text = readFile(path) else err { return ""; };` 이탈 블록을 사용할 수 있으며, `err` 검사 전 `val!` 언래핑 시 진단 코드 `E4001`이 출력됩니다.
- **값 옵셔널 흐름 좁히기:** `if x != nil { ... }` 및 `guard x != nil else { return; }` 이후 스코프에서 참조 옵셔널뿐 아니라 **태그드 값 옵셔널(`i64?`, `bool?`, POD `object?`)**도 자동으로 `T`로 좁혀집니다.
- **제네릭 프로토콜 제약:** `fn render<T: Drawable>(item: T)` / `object Box<T: Proto1 + Proto2>` 형태로 프로토콜 제약을 선언할 수 있으며, 미준수 타입 전달 시 `E2001` 에러를 발생시킵니다.
- **`fromCodePoint(cp: i64) -> String`:** 유효한 유니코드 스칼라 값을 UTF-8 `String`으로 변환하는 내장 함수입니다(`std.json`의 `\uXXXX`/서로게이트 페어 디코딩에 사용).
- **동시성 & 콜백 안전 원칙 (v1.0):** macOS 10.9+ 호환을 위해 GCD 기반 명시적 경계를 사용합니다. `inout`/`@cSlice<T>`는 클로저 캡처가 금지되며, 비동기 콜백에는 `[weak self]`/`[unowned self]`를, 백그라운드 → UI 갱신에는 `cocoa_ui.app.on_main(...)`을 사용합니다(상세 규칙은 [SPEC.md](../SPEC.md) §12 참조).
- **숫자 리터럴 접미사 · 원시 문자열 · 한 줄 `defer` · `unsafe` · `flags`:**
  - 접미사: `0.5f32`, `1.25f64`, `10u32`, `10i32`, `1_000_000i64`, `5u64` (`ui32`/`ui64` 포함).
  - 원시 문자열 `r"a\nb${no_interp}"` (이스케이프/보간 미적용).
  - 한 줄 `defer print("done");` 및 문맥 키워드 `unsafe { ... }` 블록 지원.
  - 타입 안전 비트 플래그 `flags WindowFlag* : usize { case titled = 1; case closable = 2; }` (`NS_OPTIONS` 생성).
- **지연 초기화 `let` & 확정 초기화 검사:** `let x: i64;` (명시 타입 필수)는 `if`/`else` 모든 분기에서 1회 초기화된 뒤 읽을 수 있으며, 미초기화 읽기·재대입은 `E3002`로 차단됩니다.
- **FFI 지시자 & `@objc` 경계 계약:** `@link("libname")`(파일 단위 `-l` 링크 추가), `@export("c_name")`(커스텀 C 심볼명), `@objc(brw: a, mut: b, out: c) { ... }`(`mut`/`out` 불변 `let` 차단 `E3002`).
- **경고 코드 & 추가 표준 API:** `W2001`(미사용 에러 튜플 반환), `W2002`(도달 불가 `default:`), `W2003`(`> 64B` POD 값 복사) 경고가 활성화되어 있으며, `String.charCodeAt(i)`, `std.rt`(`Arena4K`, `RingBufferF32`, `FixedString64`), `std.strbuf`(`StringBuilder`) 및 `//go:embed` 내장 폴백을 제공합니다.
- **에러 출처 태그 & 진단 코드:** Clang 빌드 에러는 `#line` 없이 인메모리 Source Map으로 `.ow` 파일 위치에 역매핑되며 아래 4종 태그로 분류됩니다(`E1xxx`~`E6xxx` 구조화 코드 병기):
   - `[owift:objc-raw]`: `@objc { ... }` 블록 내부 사용자 C/Obj-C 오류
   - `[owift:ffi-mismatch]`: `extern "C"` 선언과 C 헤더/심볼 불일치
   - `[owift:internal-bug]`: 일반 Owift 코드 생성물에서 발생한 Clang 오류(`.owift-build/*.m` 줄 번호 병기)
   - `[owift:objc-linker]`: 링크 단계 `Undefined symbols` (`owift.toml`의 `frameworks` 또는 `c_libs.libs` 누락 확인)
