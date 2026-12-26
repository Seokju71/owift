# Owift 프레임워크 / C 라이브러리 래핑 완벽 가이드 (초보자용)

> **기준 버전:** Owift **v0.3.0**  
> **관련 문서:** [MANUAL.md](MANUAL.md) · [CORE_LIBS.md](CORE_LIBS.md) · [owift-SPEC.md](../spec/owift-SPEC.md)

이 문서는 macOS 시스템 프레임워크(`AppKit`, `CoreAudio`, `Metal` 등), 기본 동적 라이브러리(`libsqlite3`, `CommonCrypto`), 또는 서드파티 C 라이브러리(`CLAP`, `miniaudio`, `stb`, `cJSON`)를 **Owift로 안전하고 깔끔하게 래핑하는 방법**을 처음부터 끝까지 쉽게 설명합니다.

---

## 1. 래핑의 핵심 아이디어: "단일 `@objc` shim 패턴"

Owift는 최종적으로 Objective-C(`.h`/`.m`)와 C로 변환됩니다. 그래서 C/macOS API를 쓸 때도 복잡한 바인딩 생성기 없이 바로 `@objc { ... }` 블록을 쓸 수 있습니다.

다만 **앱 코드나 공개 함수 여기저기에 `@objc`를 흩뿌리지 않는 것**이 핵심 원칙입니다.

```text
┌─────────────────────────────────────────────┐
│  사용자 앱 코드 (main.ow)                    │  ← 순수 Owift (0 @objc)
├─────────────────────────────────────────────┤
│  래퍼 공개 API (예: open, query_rows, close) │  ← 순수 Owift, (T?, NSError?) 반환
├─────────────────────────────────────────────┤
│  extern "C" fn _ow_xx_...(...) -> ...;      │  ← 타입이 명확한 C 인터페이스 선언
├─────────────────────────────────────────────┤
│  파일당 딱 1개의 @objc { ... } shim 블록      │  ← #include, CF/POSIX/ObjC 호출 격리
└─────────────────────────────────────────────┘
```

**이 구조의 장점:**
1. 앱 개발자는 C 포인터·`CFRelease`·`__bridge`를 전혀 몰라도 됩니다.
2. SDK 버전 분기(`#if defined(__MAC_10_xx)`)나 C 타입 변환 오류가 **한 파일의 상단 한 곳**에만 모입니다.
3. 나중에 컴파일러에 새 내장 기능이 생기면 shim만 지워도 공개 API는 그대로 유지됩니다.

---

## 2. 래퍼를 어디에 둘까? (`libs/` 3계층 구조)

Owift는 `/usr/local/owift/libs/` 아래 3계층으로 라이브러리를 관리합니다.

| 폴더 | 용도 | 예시 |
| :--- | :--- | :--- |
| **`libs/core/`** | 공식 표준·시스템 프레임워크 래퍼 | `std`, `cocoa_ui`, `owift_db`, `owift_audio` |
| **`libs/vendor/`** | 외부 오픈소스 C/C99 라이브러리 래퍼 (헤더·라이선스 포함) | `clap`, `miniaudio`, `stb`, `cjson` |
| **`libs/user/`** | 내가 직접 만들어 여러 앱에서 재사용할 개인 라이브러리 | `my_logger`, `my_dsp` |

### 기본 폴더 구조 만들기
예를 들어 `my_lib`를 만든다면 아래처럼 구성합니다.

```text
libs/user/my_lib/
├── owift.toml          # 빌드 설정 (프레임워크, 헤더 경로, 링크 라이브러리)
├── include/            # (선택) 외부 C 헤더 파일 (.h)
├── LICENSE             # (선택) 외부 라이브러리인 경우 원본 라이선스
└── src/
    ├── my_lib.ow       # 래퍼 본체
    └── my_lib_test.ow  # 단위 테스트 (파일명이 _test.ow로 끝나야 함)
```

> **참고:** `owift test`는 `*_test.ow` 파일만 테스트로 인식하고, 다른 프로젝트에서 `import`할 때는 `*_test.ow`를 자동으로 제외합니다.

---

## 3. `owift.toml` 작성법

### 3.1 macOS 시스템 프레임워크 / 기본 dylib을 래핑할 때
```toml
[package]
name = "my_audio"
entry = "src/my_audio.ow"

[build]
macos_min = "10.9"
arch = "x86_64"
# Apple 프레임워크 목록 (.framework)
frameworks = ["Foundation", "CoreAudio", "AudioToolbox"]

[c_libs]
# macOS 기본 내장 C 동적 라이브러리 (예: libsqlite3.dylib -> "sqlite3")
libs = ["sqlite3"]
```

### 3.2 외부 C 헤더(`.h`)가 있는 서드파티 라이브러리를 래핑할 때
```toml
[package]
name = "clap"
entry = "src/clap.ow"

[build]
macos_min = "10.9"
arch = "x86_64"
frameworks = ["Foundation"]

[c_libs]
# 패키지 루트 기준 상대 경로로 적으면, 다른 프로젝트에서 import할 때도
# 컴파일러가 절대 경로로 자동 변환해 병합합니다.
include_dirs = ["include"]
lib_dirs = []
libs = []
```

### 3.3 다른 프로젝트에서 가져다 쓰기
```toml
[dependencies]
# 필요한 패키지만 명시하세요! ([dependencies]에 적힌 패키지는 모두 컴파일·링크됨)
my_lib = "user/my_lib"
clap   = "vendor/clap"
```
> **팁:** `miniaudio.h`처럼 큰 헤더(~4MB)가 포함된 벤더 패키지는 **실제로 `import`하는 프로젝트에만** `[dependencies]`에 추가하세요.

---

## 4. 단계별 따라하기 (실전 예제 3종)

### 예제 A. macOS 내장 C 라이브러리 래핑 (`sqlite3` 스타일)

```owift
// src/mini_db.ow — macOS 내장 libsqlite3 래핑 예제

@link("sqlite3")

@objc {
#include <sqlite3.h>

    // 주의 1: extern "C"로 부를 함수는 반드시 static을 빼야 합니다!
    // 주의 2: 함수 이름에 _ow_mini_db_open 같은 모듈명+공개함수명 조합을 피하고
    //         _ow_mdb_ 같은 짧은 고유 접두어를 쓰세요.
    void *_ow_mdb_open(const char *path, int32_t *outCode) {
        sqlite3 *db = NULL;
        int rc = sqlite3_open(path ? path : ":memory:", &db);
        if (outCode) *outCode = (int32_t)rc;
        if (rc != SQLITE_OK) {
            if (db) sqlite3_close(db);
            return NULL;
        }
        return (void *)db;
    }

    void _ow_mdb_close(void *rawDb) {
        if (rawDb) sqlite3_close((sqlite3 *)rawDb);
    }

    // @cPtr는 C에서 void *로 매핑되므로 errBuf는 void *로 받습니다.
    int32_t _ow_mdb_exec(void *rawDb, const char *sql, void *errBuf, int32_t errCap) {
        if (!rawDb || !sql) return -1;
        char *errMsg = NULL;
        int rc = sqlite3_exec((sqlite3 *)rawDb, sql, NULL, NULL, &errMsg);
        if (rc != SQLITE_OK) {
            if (errBuf && errCap > 0 && errMsg) {
                strlcpy((char *)errBuf, errMsg, (size_t)errCap);
            }
            if (errMsg) sqlite3_free(errMsg);
        }
        return (int32_t)rc;
    }
}

// 1. C 함수 시그니처를 Owift에 선언
extern "C" fn _ow_mdb_open(path: @cStr, outCode: @cPtr<i32>) -> @cPtr;
extern "C" fn _ow_mdb_close(rawDb: @cPtr) -> void;
extern "C" fn _ow_mdb_exec(rawDb: @cPtr, sql: @cStr, errBuf: @cPtr, errCap: i32) -> i32;

// 2. 리소스 수명을 관리하는 Owift 클래스 (deinit에서 자동 정리!)
class Database* : NSObject {
    var _raw: @cPtr;
    var _closed: bool;

    deinit {
        self.close();
    }

    fn exec*(sql: String) -> (bool, NSError?) {
        if self._closed || self._raw == nil {
            return (false, makeError("my.db", -1, "Database is closed"));
        }
        // 스택 버퍼(@cArray)로 힙 할당 없이 에러 문자열 수신
        var errBuf: @cArray<i8, 1024>;
        let rc = _ow_mdb_exec(self._raw, sql.UTF8String(), errBuf.ptr, errBuf.count as i32);
        if rc == 0 {
            return (true, nil);
        }
        if let s = NSString.stringWithUTF8String(errBuf.asCStr()) {
            return (false, makeError("my.db", rc as i64, s));
        }
        return (false, makeError("my.db", rc as i64, "SQLite exec failed"));
    }

    fn close*() -> void {
        if self._closed {
            return;
        }
        self._closed = true;
        if self._raw != nil {
            _ow_mdb_close(self._raw);
            self._raw = nil;
        }
    }
}

// 3. 외부에 공개할 함수에는 식별자 뒤에 *를 붙임
fn open*(path: String) -> (Database?, NSError?) {
    var code: i32 = 0;
    let raw = _ow_mdb_open(path.UTF8String(), &code);
    if raw == nil || code != 0 {
        return (nil, makeError("my.db", code as i64, "sqlite3_open failed"));
    }
    let db = Database();
    db._raw = raw;
    db._closed = false;
    return (db, nil);
}
```

> **참고:** 에러 객체는 직접 `@objc`로 `NSError`를 만들지 말고, 내장 함수 **`makeError(domain, code, msg)`** 를 쓰면 코드가 훨씬 깔끔해집니다.

---

### 예제 B. 단일 헤더 C 라이브러리 래핑 (`stb_image` 스타일)

외부 단일 헤더(`.h`)는 보통 `#define XXX_IMPLEMENTATION`을 **딱 한 곳**에만 정의해서 컴파일합니다.

```owift
// src/image.ow
@objc {
#define STB_IMAGE_IMPLEMENTATION
#define STB_IMAGE_WRITE_IMPLEMENTATION
#include <stb_image.h>
#include <stb_image_write.h>

    int32_t _ow_stb_info(const char *path, int32_t *outW, int32_t *outH, int32_t *outCh) {
        if (!path || path[0] == '\0') return -1;
        int w = 0, h = 0, ch = 0;
        if (!stbi_info(path, &w, &h, &ch)) return -2;
        if (outW) *outW = (int32_t)w;
        if (outH) *outH = (int32_t)h;
        if (outCh) *outCh = (int32_t)ch;
        return 0;
    }
}

extern "C" fn _ow_stb_info(path: @cStr, outW: @cPtr<i32>, outH: @cPtr<i32>, outCh: @cPtr<i32>) -> i32;

class ImageInfo* : NSObject {
    var width*: i32 = 0;
    var height*: i32 = 0;
    var channels*: i32 = 0;
}

fn info*(path: String) -> (ImageInfo?, NSError?) {
    var w: i32 = 0;
    var h: i32 = 0;
    var ch: i32 = 0;
    let rc = _ow_stb_info(path.UTF8String(), &w, &h, &ch);
    if rc != 0 {
        return (nil, makeError("stb.image", rc as i64, "Failed to inspect image"));
    }
    let out = ImageInfo();
    out.width = w;
    out.height = h;
    out.channels = ch;
    return (out, nil);
}
```

---

### 예제 C. 자체 테스트(`std` 등)에서 중복 심볼을 피하는 패턴

패키지 자체 테스트에서 같은 `.ow` 파일이 `foo.m`과 `pkg_foo.m`으로 동시에 컴파일될 수 있다면, 최상위 `@objc` C 함수 대신 **비공개 Owift 함수 안에 `@objc`를 1개** 넣으면 됩니다(Owift가 모듈명별로 함수 이름을 맹글링하므로 충돌하지 않습니다).

```owift
fn _enc_op(op: i64, input: String) -> (String?, bool) {
    var outStr: String? = nil;
    var ok: bool = false;
    @objc {
        // 여기 안의 코드는 _ow_<module>__enc_op 내부에만 생성됨
        if (op == 0) {
            outStr = input;
            ok = YES;
        }
    }
    return (outStr, ok);
}
```

---

## 5. Owift ↔ C 타입 매핑 치트시트

| Owift 타입 | C / Objective-C 타입 | 비고 |
| :--- | :--- | :--- |
| `i8`, `i16`, `i32`, `i64` | `int8_t`, `int16_t`, `int32_t`, `int64_t` | 고정 크기 정수 |
| `ui8`, `ui16`, `ui32`, `ui64` | `uint8_t`, `uint16_t`, `uint32_t`, `uint64_t` | 부호 없는 정수 |
| `f32`, `f64` | `float`, `double` | 실수 |
| `bool` | `BOOL` | Objective-C `YES`/`NO` |
| `String` / `String?` | `NSString *` | C 문자열이 필요하면 `s.UTF8String()` |
| `NSObject?` | `NSObject *` / `id` | 배열/객체 전달 시 `arr as NSObject?` 캐스트 권장 |
| `@cStr` | `const char *` | `s.UTF8String()` 또는 `buf.asCStr()` |
| `@cPtr` | `void *` | 불투명 핸들 (`sqlite3 *`, `CFTypeRef` 등) |
| `@cPtr<i32>` | `int32_t *` | `&변수`로 out-parameter 전달 가능 |
| `@cArray<i8, 1024>` | 스택 배열 | `.ptr` (`void *`), `.asCStr()`, `.count` 제공 |

---

## 6. macOS 구버전(10.9 / 10.13 / 10.14) 호환성 가드

최신 macOS SDK(13+)에서 추가된 상수나 메서드는 구형 SDK(예: High Sierra 10.13)에서 컴파일 에러가 날 수 있습니다. **`#if defined(__MAC_10_xx)`(컴파일 타임) + `@available`(런타임)**을 함께 감싸세요.

```objc
#if defined(__MAC_10_14) && __MAC_OS_X_VERSION_MAX_ALLOWED >= __MAC_10_14
if (@available(macOS 10.14, *)) {
    [pi setStyle:NSProgressIndicatorBarStyle];
} else
#endif
{
    [pi setStyle:(NSProgressIndicatorStyle)0]; // 10.13 이하 호환
}
```

- **자주 걸리는 상수 예시:**
  - `NSWindowStyleMaskResizable` (10.12+) → 구형 값 `8`
  - `NSPasteboardTypeString` (10.13+) → 구형 `NSStringPboardType`
  - `NSProgressIndicatorBarStyle` (10.14+) → 구형 `0` (`NSProgressIndicatorStyleBar`)

---

## 7. 단위 테스트 작성 & 실행

`src/my_lib_test.ow` 파일에 `fn test_...() -> void` 함수를 작성합니다.

```owift
import my_lib.mini_db as db

fn test_basic_crud() -> void {
    let (handleOpt, openErr) = db.open(":memory:");
    assert(openErr == nil, "open memory db");
    guard let handle = handleOpt else {
        assert(false, "db handle should not be nil");
        return;
    }
    let (ok, err) = handle.exec("CREATE TABLE t (id INTEGER PRIMARY KEY);");
    assert(ok && err == nil, "create table");
    handle.close();
}
```

실행은 **어느 폴더에서나** 아래 한 줄로 됩니다:
```bash
owift test libs/user/my_lib
```

---

## 8. 초보자가 가장 자주 만나는 에러 TOP 7

| 에러 메시지 | 원인 | 해결 방법 |
| :--- | :--- | :--- |
| `static declaration follows non-static declaration` | `extern "C"`로 선언한 C 함수에 `static`을 붙임 | `@objc` 안의 해당 함수에서 `static` 제거 |
| `redefinition of '_ow_foo_bar'` | C shim 함수 이름이 Owift 공개 함수(`bar*`)의 맹글링 이름과 충돌 | shim 접두어를 짧게 변경 (예: `_ow_foo_bar` → `_ow_f_bar`) |
| `property 'id' not found` / `description` warning | ObjC 예약어(`id`) 또는 `NSObject` 기본 readonly 속성(`description`)을 `class` 필드로 사용 | `pluginId`, `summary` 등 다른 이름으로 변경 |
| `Undefined symbols for architecture x86_64` | 프레임워크 또는 C 라이브러리 링크 누락 | `owift.toml`의 `frameworks` 또는 `[c_libs] libs`에 추가 |
| `'foo.h' file not found` | 헤더 경로 누락 | `owift.toml`에 `[c_libs] include_dirs = ["include"]` 추가 |
| `expected 'NSObject?', got '[NSObject]?'` | 배열 옵셔널을 `extern "C"` `NSObject?` 파라미터에 바로 전달 | 호출 시 `items as NSObject?`로 명시 캐스트 |
| `ARC forbids Objective-C objects in struct` | 구형 Apple Clang(High Sierra 등) 호환 이슈 | Owift 최신 버전 사용 (`_OW_ARC_FIELD` 자동 처리) |

---

## 9. `owift wrap` 자동 래퍼 초안 생성기

직접 `extern "C"` 선언과 상수를 하나씩 타이핑하는 대신, Apple Clang의 JSON AST를 활용하는 내장 생성기를 쓸 수 있습니다 (`libclang`/CGo 의존성 없음).

```bash
owift wrap libs/vendor/raylib/include/raylib.h \
  --name raylib \
  --out libs/vendor/raylib \
  --include include \
  --lib raylib \
  --framework Foundation,Cocoa,OpenGL,IOKit,CoreVideo,CoreAudio,AudioToolbox
```

- **자동 생성되는 것 (`src/<name>_raw.ow`)**:
  - `enum` 정수 상수 (`let NAME*: i32 = ...;`)
  - 안전한 C 함수 시그니처 (`extern "C" fn ...;`)
  - `owift.toml` 스캐폴딩 (이미 파일이 있으면 덮어쓰지 않음)
- **수동 보정으로 자동 분류되는 것 (`// TODO: manual wrapper`)**:
  - 값으로 주고받는 C `struct` (`Color`, `Vector2`, `Rectangle` 등)
  - C99 `bool`(`_Bool`) — x86_64 ObjC `BOOL`과의 ABI 충돌을 피하기 위해 얇은 `BOOL` shim으로 감쌈
  - 함수 포인터 콜백, 가변 인자(`...`)
- **참고**: `*_raw.ow`에는 `#include`를 넣지 않아 `void *`/typed pointer 재선언 충돌을 방지합니다. 고수준 `src/<name>.ow`에서만 1개의 `@objc { #include <...> }` shim을 두고 값 구조체 어댑터를 작성하세요.
- **실전 예시**: [libs/vendor/raylib/](../../libs/vendor/raylib) (`build_csrc.sh`로 `lib/libraylib.a` 빌드, [examples/raylib_demo](../../examples/raylib_demo) 2D 게임 예제)

---

## 10. 배포 전 최종 체크리스트

- [ ] `owift.toml`에 `macos_min = "10.9"`(또는 필요한 최소 버전) 명시
- [ ] 외부 헤더를 포함했다면 `LICENSE` 파일도 함께 복사
- [ ] 파일당 `@objc { ... }` 블록이 **1개 이하**인지 확인
- [ ] 공개 API 함수는 `*`를 붙이고, 실패 가능한 작업은 `(T?, NSError?)` + `makeError(...)` 반환
- [ ] C 핸들(`sqlite3 *`, `CFTypeRef`, `dlopen` 핸들 등)을 `class`에 담고 `deinit`에서 자동 해제
- [ ] `owift test <패키지경로>` 통과 확인
