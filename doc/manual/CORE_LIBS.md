# Owift `libs/core/` 라이브러리 레퍼런스 매뉴얼 (`CORE_LIBS.md`)

> **기준 버전:** Owift **v0.4.0**  
> **관련 문서:** [SPEC.md](../SPEC.md), [MANUAL.md](MANUAL.md), [ROADMAP.md](../ROADMAP.md)

`libs/core/`에는 별도 설정 없이 자동 해석되는 표준 라이브러리(`std.*`)와, `owift.toml`의 `[dependencies]`로 연결해 사용하는 macOS 프레임워크 래퍼 패키지 9종이 포함되어 있으며, `libs/vendor/`에는 `.pkg` 배포 시 함께 설치되는 서드파티 C 래퍼 4종이 기본 내장되어 있습니다.

---

## 1. 패키지 요약 및 의존성 설정

| 패키지 | 경로 | 최소 macOS | 주요 프레임워크 / 링크 | `@objc` 블록 수 | 비고 |
| :--- | :--- | :---: | :--- | :---: | :--- |
| **`std`** | `libs/core/std/` | 10.9+ | `Foundation` | 7 (파일당 ≤ 1) | `fs`/`path`/`json`/`rt`/`log`/`args`는 `0 @objc`, `time`/`encoding` 추가 |
| **`cocoa_ui`** | `libs/core/cocoa_ui/` | 10.9+ | `Foundation`, `AppKit` | 6 (파일당 ≤ 1) | `dialog`/`layout` `0 @objc`; `vector`(CoreGraphics), 클로저 `menu`, `Timer`, `now_sec` 포함 |
| **`owift_db`** | `libs/core/owift_db/` | 10.9+ | `Foundation`, `-lsqlite3` | 1 (단일 shim) | macOS 내장 SQLite3 래퍼 (`open`, `exec`, `query_rows`, `close`) |
| **`owift_math`** | `libs/core/owift_math/` | 10.9+ | `Accelerate` (`vDSP`, `math.h`) | 1 | `@noarc` 순수 C/SIMD |
| **`owift_audio`** | `libs/core/owift_audio/` | 10.9+ | `AudioToolbox`, `AudioUnit`, `CoreAudio`, `CoreMIDI` | 4 (파일당 1) | `out`(HALOutput 디바이스/버퍼), `midi`, `midi_in`(락프리 256슬롯), `devices` |
| **`owift_net`** | `libs/core/owift_net/` | 10.9+ / 10.14+ | `Network` (10.14+), POSIX (10.9+) | 2 (파일당 1) | `tcp`/`posix_tcp` 각 1 shim |
| **`owift_gfx`** | `libs/core/owift_gfx/` | 10.9+ | `CoreGraphics`, `CoreImage`, `ImageIO` | 2 (파일당 1) | `canvas`/`image` 각 1 shim |
| **`owift_sec`** | `libs/core/owift_sec/` | 10.9+ | `Security` | 1 (단일 shim) | 공개 API 4종 순수 Owift (`@cArray` + `makeError`) |
| **`owift_metal`** | `libs/core/owift_metal/` | 10.11+ | `Metal`, `MetalKit`, `QuartzCore` | 2 (파일당 1) | `compute`(GPU 컴퓨트) + `ui_sdf`(인스턴스드 SDF UI 캔버스) |
| **`owift_io`** | `libs/core/owift_io/` | 10.9+ | `IOKit` | 1 (단일 shim) | 공개 API 4종 순수 Owift (`@cArray`+`defer`) |

### `owift.toml` 의존성 예시 (필요한 것만 선택 추가)
```toml
[dependencies]
# [dependencies]에 적은 패키지는 모두 컴파일·링크되므로 실제로 import하는 것만 활성화하세요.
cocoa_ui    = "core/cocoa_ui"
owift_db    = "core/owift_db"
# owift_math  = "core/owift_math"
# owift_audio = "core/owift_audio"
# owift_net   = "core/owift_net"
# owift_gfx   = "core/owift_gfx"
# owift_sec   = "core/owift_sec"
# owift_metal = "core/owift_metal"
# owift_io    = "core/owift_io"
#
# 사전 내장 벤더 패키지 (별도 다운로드 불필요)
# clap      = "vendor/clap"
# miniaudio = "vendor/miniaudio"
# stb       = "vendor/stb"
# cjson     = "vendor/cjson"
```
> `std.*` (`path`, `fs`, `json`, `regex`, `process`, `http`, `cf`, `rt`, `strbuf`, `time`, `encoding`, `log`, `args`)는 `[dependencies]` 선언 없이 단일 파일 및 프로젝트에서 바로 `import std.<mod>`로 사용할 수 있습니다.

---

## 2. `std` — 표준 라이브러리 (`libs/core/std/src/`)

### 2.1 `std.path` (순수 Owift, `@objc` 0)
`import std.path as path`

| 함수 | 설명 |
| :--- | :--- |
| `join*(a: String, b: String) -> String` | 경로 결합 (`a/b`) |
| `base*(p: String) -> String` | 마지막 경로 컴포넌트(파일명) |
| `dir*(p: String) -> String` | 상위 디렉터리 경로 |
| `ext*(p: String) -> String` | 확장자 (`.` 제외) |
| `stem*(p: String) -> String` | 확장자를 제거한 파일명 |
| `clean*(p: String) -> String` | 경로 정규화 (`stringByStandardizingPath`) |
| `isAbs*(p: String) -> bool` | 절대 경로 여부 |

### 2.2 `std.fs` (순수 Owift, `@objc` 0)
`import std.fs as fs`

| 함수 | 설명 |
| :--- | :--- |
| `exists*(p: String) -> bool` | 경로 존재 여부 |
| `isDir*(p: String) -> bool` | 디렉터리 여부 |
| `isFile*(p: String) -> bool` | 일반 파일 여부 |
| `readText*(p: String) -> String?` | UTF-8 파일 전체 읽기 |
| `writeText*(p: String, content: String) -> bool` | UTF-8 파일 원자적 쓰기 |
| `mkdir*(p: String) -> bool` | 중간 디렉터리 포함 생성 |
| `remove*(p: String) -> bool` | 파일/디렉터리 삭제 |
| `move*(src: String, dst: String) -> bool` | 이동/이름 변경 |
| `copy*(src: String, dst: String) -> bool` | 복사 |
| `listDir*(p: String) -> [String]?` | 디렉터리 항목 목록 |
| `cwd*() -> String` | 현재 작업 디렉터리 |
| `env*(name: String) -> String?` | 환경 변수 조회 |

### 2.3 `std.json` (순수 Owift 재귀 하강 파서/직렬화기, `@objc` 0)
`import std.json as json`

- **`enum JsonKind*`**: `null`, `bool`, `int`, `float`, `string`, `array`, `map`
- **`class JsonValue* : NSObject`**:
  - `kind*() -> JsonKind`
  - `isNull*() -> bool`, `isBool*() -> bool`, `isNumber*() -> bool`, `isString*() -> bool`, `isArray*() -> bool`, `isObject*() -> bool`
  - `asBool*() -> bool?`, `asInt*() -> i64?`, `asFloat*() -> f64?`, `asString*() -> String?`
  - `len*() -> i64`, `get*(key: String) -> JsonValue?`, `at*(index: i64) -> JsonValue?`, `keys*() -> [String]`
  - `stringify*(pretty: bool) -> String?`
- **전역 함수**:
  - `parse*(text: String) -> JsonValue?`
  - `stringify*(val: JsonValue, pretty: bool) -> String?`
  - `parseDict*(text: String) -> Dict<String, String>?`
  - `stringifyDict*(dict: Dict<String, String>, pretty: bool) -> String?`
  - `fromString*(s: String) -> JsonValue`, `fromInt*(n: i64) -> JsonValue`, `fromFloat*(n: f64) -> JsonValue`, `fromBool*(b: bool) -> JsonValue`
  - `nullValue*() -> JsonValue`, `emptyObject*() -> JsonValue`, `emptyArray*() -> JsonValue`
  - `set*(obj: JsonValue, key: String, val: JsonValue) -> bool`, `push*(arr: JsonValue, val: JsonValue) -> bool`

### 2.4 `std.regex` (`@objc` 5)
`import std.regex as regex`

- **`class RegexMatch* : NSObject`**: `matched*: String`, `start*: i64`, `length*: i64`, `groups*: [String]`
- **`class Regex* : NSObject`**:
  - `isMatch*(text: String) -> bool`
  - `find*(text: String) -> RegexMatch?`
  - `findAll*(text: String) -> [RegexMatch]`
  - `replaceAll*(text: String, template: String) -> String`
- **전역 함수**:
  - `compile*(pattern: String) -> Regex?`
  - `isMatch*(pattern: String, text: String) -> bool`
  - `find*(pattern: String, text: String) -> String?`
  - `findAll*(pattern: String, text: String) -> [String]`
  - `replaceAll*(pattern: String, text: String, template: String) -> String?`

### 2.5 `std.process` (`@objc` 1)
`import std.process as proc`

- **`class ProcessResult* : NSObject`**: `exitCode*: i64`, `stdout*: String`, `stderr*: String`, `ok*() -> bool`
- **전역 함수**:
  - `run*(executable: String, argv: [String]) -> ProcessResult?`
  - `runShell*(command: String) -> ProcessResult?`
  - `pid*() -> i64`
  - `processArgs*() -> [String]`

### 2.6 `std.http` (`@objc` 1)
`import std.http as http`

- **`class HttpResponse* : NSObject`**: `statusCode*: i64`, `body*: String`, `headers*: Dict<String, String>`, `error*: String?`, `ok*() -> bool`
- **전역 함수**:
  - `request*(method: String, url: String, headers: Dict<String, String>, body: String?) -> HttpResponse`
  - `get*(url: String) -> HttpResponse`
  - `post*(url: String, body: String, contentType: String) -> HttpResponse`

### 2.7 `std.cf` (CoreFoundation 안전 브릿지 & RAII)
`import std.cf as cf`

- **`class CFHandle* : NSObject`** (`deinit`에서 자동 `CFRelease`):
  - `isValid*() -> bool`, `raw*() -> @cPtr?`
  - `take*() -> @cPtr?` (소유권 반환 후 내부 포인터 `nil` 초기화)
  - `dispose*() -> void` (멱등 해제)
- **전역 함수**:
  - `wrapOwned*(ref: @cPtr?) -> CFHandle` (`Create`/`Copy` 규칙 포인터 전용)
  - `release*(ref: @cPtr?) -> void` (`NULL`-safe `CFRelease`)
  - `borrowString*(ref: @cPtr?) -> String?` (`__bridge`, 소유권 유지)
  - `takeString*(ref: @cPtr?) -> String?` (`__bridge_transfer`, 타입 불일치 시에도 `CFRelease`)
  - `takeDict*(ref: @cPtr?) -> Dict<String, NSObject>?` (`__bridge_transfer`)
  - `readI32*(ref: @cPtr?) -> i32?`, `readI64*(ref: @cPtr?) -> i64?`, `readF64*(ref: @cPtr?) -> f64?`, `readBool*(ref: @cPtr?) -> bool?`

---

## 3. `cocoa_ui` — AppKit UI 래퍼 (`libs/core/cocoa_ui/src/`)

### 3.1 `cocoa_ui.app`
- **`class AppWindow* : NSObject`**:
  - `keep*(obj: NSObject) -> void`, `show*() -> void`, `hide*() -> void`, `close*() -> void`
  - `setTitle*(title: String) -> void`, `title*() -> String`
  - `setSize*(w: f64, h: f64) -> void`, `setMinSize*(w: f64, h: f64) -> void`, `width*() -> f64`, `height*() -> f64`, `setResizable*(resizable: bool) -> void`
  - `setDarkAppearance*() -> void`, `setContentObject*(obj: NSObject) -> void`, `setReleasedWhenClosed*(released: bool) -> void`
  - `enableFullScreen*() -> void`, `toggleFullScreen*() -> void`, `isVisible*() -> bool`, `isKeyWindow*() -> bool`
- **`class Timer* : NSObject`**: `stop*() -> void` (`NSRunLoopCommonModes` 등록으로 메뉴/드래그 중에도 끊김 없음)
- **전역 함수**:
  - `window*(title: String, w: f64, h: f64) -> AppWindow`
  - `window_resizable*(title: String, w: f64, h: f64) -> AppWindow`
  - `every*(ms: i64, task: () -> void) -> Timer`, `after*(ms: i64, task: () -> void) -> void`
  - `now_sec*() -> f64`, `on_main*(task: () -> void) -> void`
  - `run*(win: AppWindow) -> void`, `run_with_options*(win: AppWindow, quitOnLastClosed: bool) -> void`

### 3.2 `cocoa_ui.controls`
- **`Label*`**: `text()`, `setText(text)`, `setFontSize(size)`, `setAlignment(align)`, `alignLeft()`, `alignCenter()`, `alignRight()`, `setColor(r, g, b, a)`
- **`Button*`**: `title()`, `setTitle(title)`, `setEnabled(enabled)`
- **`TextField*`**: `text()`, `setText(text)`, `setPlaceholder(placeholder)` (`if @available(macOS 10.10)`), `setEnabled(enabled)`, `onChange(cb)`, `onSubmit(cb)`
- **`Checkbox*`**: `title()`, `setTitle(title)`, `isChecked()`, `setChecked(checked)`, `onToggle(cb)`
- **`Slider*`**: `value()`, `setValue(v)`, `setRange(minVal, maxVal)`, `onChange(cb)`
- **`ImageView*`**: `loadFile(path) -> bool`, `clearImage()`
- **팩토리 함수**:
  - `label*(win, text, x, y, w, h) -> Label`
  - `button*(win, title, x, y, w, h, onClick) -> Button`
  - `text_field*(win, placeholder, x, y, w, h) -> TextField`
  - `checkbox*(win, title, checked, x, y, w, h) -> Checkbox`
  - `slider*(win, minVal, maxVal, value, x, y, w, h) -> Slider`
  - `image_view*(win, x, y, w, h) -> ImageView`

### 3.3 `cocoa_ui.dialog` (순수 Owift 공개 API)
- `open_file*(title: String) -> (String?, NSError?)`
- `open_directory*(title: String) -> (String?, NSError?)`
- `save_file*(title: String, defaultName: String) -> (String?, NSError?)`
- `alert*(title: String, message: String) -> void`
- `confirm*(title: String, message: String, okLabel: String, cancelLabel: String) -> bool`
- `prompt_text*(title: String, message: String, defaultVal: String) -> String?`

### 3.6 `cocoa_ui.menu` (클로저 기반 네이티브 메뉴바 빌더)
- 상수: `MOD_NONE*`, `MOD_CMD*`, `MOD_SHIFT*`, `MOD_OPTION*`, `MOD_CONTROL*`
- `create_menu_bar*() -> MenuBar`
- **`class MenuBar*`**: `add_menu*(title: String) -> Menu`, `install*() -> void`
- **`class Menu*`**: `add_item*(title: String, key: String, mods: ui64, action: () -> void) -> void`, `add_separator*() -> void`, `add_quit*(title: String) -> void`

### 3.7 `cocoa_ui.vector` (CoreGraphics / Quartz 2D 벡터 드로잉)
- 기본 도형: `line*`, `arc*`, `circle_fill*`, `circle_stroke*`, `triangle_fill*`, `round_rect_fill*`, `round_rect_gradient*`, `bezier_curve*`
- 내장 DAW/미디어 벡터 아이콘: `icon_play*`, `icon_stop*`, `icon_record*`, `icon_loop*`

### 3.4 `cocoa_ui.layout` (순수 Owift, `@objc` 0)
- **`class VStack*`**: `nextY*(height: f64) -> f64`, `skip*(delta: f64) -> void`
- **`class HStack*`**: `nextX*(width: f64) -> f64`, `skip*(delta: f64) -> void`
- **팩토리 함수**: `vstack*(x, topY, width, spacing) -> VStack`, `hstack*(startX, y, height, spacing) -> HStack`

### 3.5 `cocoa_ui.compat`
- `window_style*(resizable: bool) -> usize`, `default_window_style*() -> usize`
- `make_safe_window*(title, w, h) -> NSWindow`, `make_safe_window_with_style*(title, w, h, resizable) -> NSWindow`
- `macos_at_least*(major: i64, minor: i64) -> bool`
- `is_dark_mode*() -> bool`, `apply_window_appearance*(win: NSWindow, dark: bool) -> bool`
- `system_symbol_image*(name: String) -> NSImage?` (macOS 11+ / 이전 버전 `nil`)

---

## 4. `owift_math` — 수학 & `vDSP` (`@noarc`)

### 4.1 `owift_math.c_math`
- `@noarc fn pi_f32*() -> f32`, `pi_f64*() -> f64`
- `@noarc fn clamp_f32*(x: f32, lo: f32, hi: f32) -> f32`, `clamp_f64*(x: f64, lo: f64, hi: f64) -> f64`

### 4.2 `owift_math.vdsp`
- `@noarc fn vsmul*(a: @cPtr<f32>, ia: isize, b: @cPtr<f32>, c: @cPtr<f32>, ic: isize, n: usize) -> void`
- `@noarc fn vadd*(a: @cPtr<f32>, ia: isize, b: @cPtr<f32>, ib: isize, c: @cPtr<f32>, ic: isize, n: usize) -> void`
- `@noarc fn maxmgv*(a: @cPtr<f32>, ia: isize, c: @cPtr<f32>, n: usize) -> void`
- `@noarc fn dotpr*(a: @cPtr<f32>, ia: isize, b: @cPtr<f32>, ib: isize, c: @cPtr<f32>, n: usize) -> void`
- `@noarc fn vclr*(c: @cPtr<f32>, ic: isize, n: usize) -> void`
- `@noarc fn conv*(a: @cPtr<f32>, ia: isize, f: @cPtr<f32>, if_: isize, c: @cPtr<f32>, ic: isize, n: usize, p: usize) -> void` (`vDSP_conv`: FIR 컨볼루션/상관 연산)
- `@noarc fn vsma*(a: @cPtr<f32>, ia: isize, b: @cPtr<f32>, c: @cPtr<f32>, ic: isize, d: @cPtr<f32>, id: isize, n: usize) -> void` (`vDSP_vsma`: `d[i] = a[i] * (*b) + c[i]`)

#### 사용 예시 (`owift_math.vdsp` + `[build].cflags`)

```toml
# owift.toml
[dependencies]
owift_math = "core/owift_math"

[build]
frameworks = ["Foundation", "Accelerate"]
cflags = ["-O3", "-ffast-math", "-march=native"]
```

```owift
import owift_math.vdsp as vd

@noarc fn fir_and_mix*(
    inBuf: @cPtr<f32>,
    coeffs: @cPtr<f32>,
    dryBuf: @cPtr<f32>,
    gainPtr: @cPtr<f32>,
    var outBuf: @cPtr<f32>,
    frames: usize,
    taps: usize
) -> void {
    // 1. FIR 컨볼루션: outBuf[0..<frames] = conv(inBuf, coeffs)
    vd.conv(inBuf, 1 as isize, coeffs, 1 as isize, outBuf, 1 as isize, frames, taps);

    // 2. 드라이 믹스: outBuf[i] = dryBuf[i] * (*gainPtr) + outBuf[i]
    vd.vsma(dryBuf, 1 as isize, gainPtr, outBuf, 1 as isize, outBuf, 1 as isize, frames);
}
```

---

## 5. `owift_audio` — 오디오 출력 & CoreMIDI

### 5.1 `owift_audio.out`
- **`class AudioOut*`**: `start*() -> (bool, NSError?)`, `stop*() -> (bool, NSError?)`, `close*() -> void`, `isRunning*() -> bool`, `sampleRate*() -> f64`, `channels*() -> i32`
- `open_output*(sampleRate: f64, channels: i32, callback: @cFn(@cPtr, @cPtr, i32, i32) -> void, userData: @cPtr) -> (AudioOut?, NSError?)`
- `open_output_configured*(deviceId: i32, sampleRate: f64, channels: i32, bufferFrames: i32, callback: @cFn(@cPtr, @cPtr, i32, i32) -> void, userData: @cPtr) -> (AudioOut?, NSError?)` (HALOutput 출력 장치 선택 + 하드웨어 버퍼 프레임 크기 설정)

### 5.2 `owift_audio.devices`
- `list_output_devices*() -> [String]`
- `list_output_device_ids*() -> [i32]`
- `list_input_devices*() -> [String]`

### 5.3 `owift_audio.midi` (`std.cf.takeString` 적용)
- **`class MidiClient*`**: `close*() -> void` (`deinit` 자동 정리)
- `create_client*(name: String) -> (MidiClient?, NSError?)`
- `list_sources*() -> [String]`
- `list_destinations*() -> [String]`

### 5.4 `owift_audio.midi_in` (락프리 256슬롯 CoreMIDI 입력)
- **`class MidiInput*`**: `open_named*(clientName: String, portName: String) -> bool`, `poll*() -> (bool, i32, i32, i32)` `(hasEvent, status, data1, data2)`, `close*() -> void`, `deviceCount*: i32`, `summary*: String`

---

## 6. `owift_net` — TCP 네트워킹 (`Network.framework` & POSIX)

### 6.1 `owift_net.tcp` (macOS 10.14+)
- **`class TcpClient*`**: `start*() -> void`, `on_state*(handler: (i32) -> void) -> void`, `on_receive*(handler: (String) -> void) -> void`, `send*(data: String) -> void`, `close*() -> void`
- **`class TcpListener*`**: `start*() -> void`, `close*() -> void`
- `connect*(host: String, port: i32) -> (TcpClient?, NSError?)`
- `listen*(port: i32, onClient: (TcpClient) -> void) -> (TcpListener?, NSError?)`

### 6.2 `owift_net.posix_tcp` (macOS 10.9+ 폴백, `@cArray` 적용)
- **`class PosixTcpClient*`**: `send*(data: String) -> (bool, NSError?)`, `recv*(maxBytes: i32) -> (String?, NSError?)`, `close*() -> void`
- `connect_posix*(host: String, port: i32) -> (PosixTcpClient?, NSError?)`

---

## 7. `owift_gfx` — CoreGraphics & CoreImage

### 7.1 `owift_gfx.canvas` (`std.cf.CFHandle` 적용)
- **`object Color*`**: `r`, `g`, `b`, `a` (`f64`)
- **`object Rect*`**: `x`, `y`, `w`, `h` (`f64`)
- **`class Bitmap*`**: `width*() -> i32`, `height*() -> i32`, `fill_all*(r, g, b, a)`, `fill_rect*(x, y, w, h, r, g, b, a)`, `stroke_rect*(x, y, w, h, lineWidth, r, g, b, a)`, `save_png*(path: String) -> (bool, NSError?)`, `close*() -> void`
- `bitmap*(width: i32, height: i32) -> Bitmap?`

### 7.2 `owift_gfx.image`
- **`class FilterImage*`**: `gaussian_blur*(radius: f64) -> FilterImage`, `exposure*(ev: f64) -> FilterImage`, `grayscale*() -> FilterImage`, `width*() -> f64`, `height*() -> f64`, `save_png*(path: String) -> (bool, NSError?)`
- `load_image*(path: String) -> FilterImage?`

---

## 8. `owift_sec` — Keychain & CSPRNG (`@cArray` 적용)

### 8.1 `owift_sec.keychain`
- `set*(service: String, account: String, value: String) -> (bool, NSError?)`
- `get*(service: String, account: String) -> (String?, NSError?)`
- `remove*(service: String, account: String) -> (bool, NSError?)`
- `random_hex*(numBytes: i32) -> (String?, NSError?)`

---

## 9. `owift_metal` — Metal GPU 컴퓨트 & SDF UI (macOS 10.11+)

### 9.1 `owift_metal.compute`
- **`class MetalBuffer*`**: `length*() -> i64`, `contents*() -> @cPtr`, `write_bytes*(src: @cPtr, size: i64, offset: i64) -> bool`, `read_bytes*(dst: @cPtr, size: i64, offset: i64) -> bool`
- **`class MetalDevice*`**: `name*() -> String`, `alloc_bytes*(size: i64) -> MetalBuffer?`, `run_compute_buffers*(source, fnName, buffers, gx, gy, gz) -> (bool, NSError?)`, `run_compute_2d*(source, fnName, buf, width, height) -> (bool, NSError?)`, `run_compute_1d*(source, fnName, buf, count) -> (bool, NSError?)`
- `default_device*() -> MetalDevice?`

### 9.2 `owift_metal.ui_sdf` (순수 Owift Metal Instanced Rounded-Rect SDF UI)
- **`class Color*`** / `rgb*(r, g, b)` / `rgba*(r, g, b, a)`
- **`class SdfBatch*`**: `rect*(x, y, w, h, radius, fill, border, borderW)`, `fill*(x, y, w, h, radius, fill)`
- **`class SdfView*`**: 이벤트 기반 `MTKView` + 투명 텍스트/벡터 오버레이 (`on_build_geometry`, `on_draw_labels`, `on_mouse_down/dragged/up`, `on_key_down`, `refresh()`, `refresh_now()`, `draw_metal_now()`, `as_view()`)
- `draw_text*(text, x, y, w, h, size, bold, color, align)` (정적 `NSFont`/`NSParagraphStyle` 캐시 적용)

---

## 10. `owift_io` — IOKit 장치 열거 (`@cArray` + `defer` 적용)

### 10.1 `owift_io.iokit`
- **`class UsbDeviceInfo*`**: `name: String`, `vendorId: i32`, `productId: i32`
- **`class BatteryInfo*`**: `present: bool`, `charging: bool`, `percent: i32`, `maxCapacity: i32`, `currentCapacity: i32`, `cycleCount: i32`
- `list_serial_ports*() -> [String]`
- `list_services*(className: String) -> [String]`
- `list_usb_devices*() -> [UsbDeviceInfo]`
- `battery_info*() -> BatteryInfo`

---

## 11. `owift_db` — SQLite3 (`libs/core/owift_db/`, macOS 10.9+)
- **`class Database*`**: `exec*(sql: String) -> (bool, NSError?)`, `query_rows*(sql: String) -> ([[String]]?, NSError?)`, `close*() -> void` (`deinit` 자동 해제)
- `open*(path: String) -> (Database?, NSError?)` (`":memory:"` 및 파일 경로 지원, `[c_libs] libs = ["sqlite3"]` 자동 병합)

---

## 12. 사전 내장 서드파티 벤더 패키지 (`libs/vendor/`)

`.pkg` 설치 시 `/usr/local/owift/libs/vendor/`에 자동 포함되며, 각 패키지의 `[c_libs] include_dirs`, `lib_dirs`, `libs`는 빌드/테스트 시 패키지 루트 기준 절대 경로로 자동 병합됩니다. **불필요한 컴파일·링크(특히 `miniaudio.h` ~4MB)를 피하려면 실제 사용하는 패키지만 `owift.toml`의 `[dependencies]`에 추가하세요.**

| 패키지 | 경로 | 라이선스 | 주요 API |
| :--- | :--- | :--- | :--- |
| **`clap`** | `libs/vendor/clap/` | MIT | **CLAP 1.2.11 전 기능 래퍼**: `clap.clap`(번들 스캐너 `scan_all_bundles`, `load_bundle`, `PluginInfo`), `clap.host`(`ClapHost` 15개 호스트 확장, `ClapPlugin` 라이프사이클·`@noarc process_stereo_raw`·이벤트/트랜스포트·Params/State/AudioPorts/NotePorts/Latency/Tail/Render/NoteName/VoiceInfo/RemoteControls/PresetLoad/ParamIndication·Cocoa `NSView`/`NSWindow` GUI), `clap.plugin_builder`(`ClapPluginBuilder` 순수 Owift 플러그인 제작) |
| **`miniaudio`** | `libs/vendor/miniaudio/` | MIT-0 / PD | `version_string`, `file_info`, `write_sine_wav` (`CoreAudio`/`AudioToolbox`/`AudioUnit` 자동 링크) |
| **`stb`** | `libs/vendor/stb/` | MIT / PD | `info`, `write_solid_png` (`stb_image` / `stb_image_write`) |
| **`cjson`** | `libs/vendor/cjson/` | MIT | `version`, `is_valid`, `minify`, `pretty`, `get_string` (`cJSON`) |
| **`raylib`** | `libs/vendor/raylib/` | zlib/libpng | raylib 5.5 2D 게임 래퍼: `init_window`, `begin_drawing`/`end_drawing`, `draw_rect`/`draw_circle`/`draw_text`, `is_key_down`, `check_collision_*` (`build_csrc.sh`로 `lib/libraylib.a` 포함, `examples/raylib_demo`) |

---

## 13. 테스트 실행 방법

```bash
owift test libs/core/std
owift test libs/core/owift_db
owift test libs/core/owift_audio
owift test libs/core/owift_gfx
owift test libs/core/owift_io
owift test libs/core/owift_math
owift test libs/core/owift_metal
owift test libs/core/owift_net
owift test libs/core/owift_sec
owift test libs/vendor/clap
owift test libs/vendor/miniaudio
owift test libs/vendor/stb
owift test libs/vendor/cjson

# cocoa_ui 예제 앱 테스트
(cd examples/counter_app && owift test)
```
