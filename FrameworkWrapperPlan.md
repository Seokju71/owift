# Owift 비-Cocoa macOS 프레임워크 래퍼 설계 계획서 (`FrameworkWrapperPlan.md`)

- **목적:** Cocoa(`Foundation`/`AppKit`) 외에 래핑 효율이 높은 macOS 시스템 프레임워크들을 정리하여, 추후 `libs/<package>/` 공유 패키지(`owift.toml` `[dependencies]`)로 즉시 구현할 수 있도록 설계 기준을 정의합니다.
- **관련 문서:** [CocoaSpec.md](file:///Users/sjhome/Downloads/OwiftProject/CocoaSpec.md), [MANUAL.md](file:///Users/sjhome/Downloads/OwiftProject/MANUAL.md)

---

## 0. 공통 설계 원칙 (모든 비-Cocoa 래퍼 공통)

1. **배포 구조:** 모든 래퍼는 `libs/<pkg_name>/` 독립 패키지로 두고, 앱 프로젝트의 `owift.toml` `[dependencies]` 경로로 참조합니다.
2. **수명 및 누수 방지:**
   - CoreFoundation(`CF...`, `CG...`, `Sec...`, `io_...`) 타입은 ARC가 자동 해제하지 않으므로, 래퍼 `class`의 `deinit` 또는 `defer` 내부에서 반드시 `CFRelease` / 전용 Release 함수를 호출합니다.
3. **에러 모델 통일:**
   - C의 `OSStatus` / `kern_return_t` / `errno` 반환값은 래퍼 경계에서 `(T?, NSError?)` 튜플 또는 `bool`로 변환합니다.
4. **실시간 경계 분리 (`@noarc`):**
   - 오디오/신호 처리처럼 실시간 스레드가 개입하는 프레임워크는 **설정·해제(비실시간)**만 래퍼 `class`에 두고, **데이터 처리 콜백**은 `@noarc` 함수 + POD `object` + `@cFn`으로 연결합니다.

---

## 1. 우선순위별 래퍼 구현 계획

### 1순위: `owift_audio` (`AudioToolbox` / `CoreAudio` / `CoreMIDI`)
> **가장 높은 ROI** — `owift`의 `@noarc` + POD `object` 철학과 가장 잘 맞물리는 영역

- **패키지 위치:** `libs/owift_audio/`
- **`owift.toml`:** `macos_min = "10.9"`, `frameworks = ["Foundation", "AudioToolbox", "CoreAudio"]`
- **래핑이 필요한 이유:**
  - `AudioStreamBasicDescription`, `AudioComponentDescription` 등 C 구조체 필드 세팅이 길고 실수하기 쉬움.
  - 모든 C API 호출마다 `OSStatus != noErr` 검사 반복.
  - `AURenderCallback` 등록 시 `void *inRefCon` 캐스팅과 버퍼 언패킹 보일러플레이트 제거.
- **내부 구현 전략:**
  - 초기화(`AudioComponentFindNext`, `AudioUnitInitialize`, `AudioOutputUnitStart`)는 `@objc` 블록에서 수행하고, `AudioUnit` 핸들을 `AudioOut` 래퍼 `class`에 보관 (`deinit`에서 `AudioOutputUnitStop` + `AudioComponentInstanceDispose`).
  - 오디오 콜백은 `@cFn(userData: @cPtr, outBuf: @cPtr, frames: i32, channels: i32) -> Void` 형태로 받아 실시간 스레드에서 `@noarc` 함수가 직접 실행되게 함.
- **목표 API 스케치:**
  ```owift
  import owift_audio.out as audio

  @noarc func render(userData: @cPtr, buf: @cPtr, frames: i32, ch: i32) -> Void {
      // 0-ARC 실시간 DSP 처리
  }

  let dev = audio.open_output(48000.0, 2, render, statePtr);
  dev.start();
  ```

---

### 2순위: `owift_net` (`Network.framework`)
> **최신 macOS 표준 네트워킹** — GCD 큐·`dispatch_data_t` 보일러플레이트 제거

- **패키지 위치:** `libs/owift_net/`
- **`owift.toml`:** `macos_min = "10.14"`, `frameworks = ["Foundation", "Network"]`
  *(참고: `10.9` 호환이 필수인 앱은 POSIX `sys/socket.h` 폴백 모듈 분리 가능)*
- **래핑이 필요한 이유:**
  - `nw_parameters_create_secure_tcp`, `nw_connection_create`, `dispatch_queue_create`, `dispatch_data_create` 등 C 함수·GCD 큐·C 블록 조합이 장황함.
- **내부 구현 전략:**
  - `TcpClient` / `TcpListener` `class`가 `nw_connection_t`와 전용 `dispatch_queue_t`를 보유하고, `deinit`에서 `nw_connection_cancel` 호출.
  - 수신 데이터(`dispatch_data_t`)는 `NSData` / `String`으로 변환해 콜백 클로저에 전달.
- **목표 API 스케치:**
  ```owift
  import owift_net.tcp as net

  let conn = net.connect("127.0.0.1", 8080);
  conn.on_receive((data: String) -> Void {
      print("recv: ${data}");
  });
  conn.send("PING\n");
  ```

---

### 3순위: `owift_gfx` (`CoreGraphics` / `CoreImage`)
> **CF 수명 안전화** — `CGContextRelease` / `CGColorSpaceRelease` 누수 원천 차단

- **패키지 위치:** `libs/owift_gfx/`
- **`owift.toml`:** `macos_min = "10.9"`, `frameworks = ["Foundation", "CoreGraphics", "CoreImage"]`
- **래핑이 필요한 이유:**
  - `CGContextRef`, `CGColorSpaceRef`, `CGImageRef`는 ARC 관리 대상이 아니어서 수동 `Release` 누락 시 누수 발생.
  - `NSGraphicsContext.currentContext.CGContext`(10.10+) vs `graphicsPort`(10.9) 같은 버전 분기 격리 필요.
- **내부 구현 전략:**
  - `Canvas` / `Bitmap` `class`가 내부 `CGContextRef`를 소유하고 `deinit`에서 `CGContextRelease` 자동 호출.
  - 좌표/색상 인자는 POD `object`(`Color`, `Rect`) 또는 원시 `f64`로 받아 간결하게 래핑.
- **목표 API 스케치:**
  ```owift
  import owift_gfx.canvas as gfx

  let bmp = gfx.bitmap(256, 256);
  bmp.fill_rect(10.0, 10.0, 100.0, 100.0, 1.0, 0.5, 0.2, 1.0);
  bmp.save_png("out.png");
  ```

---

### 4순위: `owift_sec` (`Security.framework`)
> **악명 높은 `CFDictionary` 키/캐스팅 지옥 해소**

- **패키지 위치:** `libs/owift_sec/`
- **`owift.toml`:** `macos_min = "10.9"`, `frameworks = ["Foundation", "Security"]`
- **래핑이 필요한 이유:**
  - `SecItemAdd`, `SecItemCopyMatching`, `SecItemDelete`는 `kSecClass`, `kSecAttrService`, `kSecReturnData` 등 수십 개의 `CFStringRef` 키와 `__bridge` 캐스팅이 필요함.
- **내부 구현 전략:**
  - 키체인 CRUD 및 난수 생성(`SecRandomCopyBytes`)만 `@objc` 내부에서 처리하고, 외부에는 `String`과 `(String?, NSError?)` 튜플만 노출.
- **목표 API 스케치:**
  ```owift
  import owift_sec.keychain as kc

  kc.set("my_app", "api_token", "secret_123");
  let (token, err) = kc.get("my_app", "api_token");
  ```

---

### 5순위: `owift_metal` (`Metal.framework`) & `owift_io` (`IOKit`)
- **`owift_metal`** (`macos_min = "10.11"`, `frameworks = ["Foundation", "Metal"]`):
  - `MTLCreateSystemDefaultDevice()`, `CommandQueue`, `ComputePipelineState`, `MTLBuffer` 할당/디스패치를 래핑하여 GPU 컴퓨트 셰이더 실행을 5~10줄로 단축.
- **`owift_io`** (`macos_min = "10.9"`, `frameworks = ["Foundation", "IOKit"]`):
  - USB/시리얼 포트/배터리 정보 탐색 시 `IOServiceGetMatchingServices`, `io_iterator_t`, `IOObjectRelease` 보일러플레이트를 감추어 문자열 배열/구조체 리스트만 반환.

---

## 2. 래핑 불필요 (`extern "C"` 선언 모듈만으로 충분한 영역)

### `owift_math` (`math.h` / `Accelerate` `vDSP`)
- **패키지 위치:** `libs/owift_math/`
- **`owift.toml`:** `macos_min = "10.9"`, `frameworks = ["Foundation", "Accelerate"]`
- **방식:** 상태나 수명 관리가 없는 순수 함수들이므로 래퍼 클래스 없이 `extern "C" func ...;` 선언만 모아둔 모듈로 제공 (`@noarc` 함수에서 직접 호출 가능).
  ```owift
  // libs/owift_math/src/c_math.ow
  extern "C" func sinf(x: f32) -> f32;
  extern "C" func cosf(x: f32) -> f32;
  extern "C" func expf(x: f32) -> f32;
  extern "C" func logf(x: f32) -> f32;
  extern "C" func tanhf(x: f32) -> f32;
  extern "C" func sqrtf(x: f32) -> f32;
  ```

---

## 3. 권장 구현 순서

1. **`libs/owift_math`** — `extern "C"` 선언 모음 작성 (가장 빠르고 `dsp_core`에 즉시 활용 가능)
2. **`libs/owift_audio`** — `AudioToolbox` 실시간 출력 래퍼 + `@noarc` 사인파/필터 데모 앱 제작
3. **`libs/owift_sec` & `libs/owift_net`** — 유틸리티/네트워크 앱 제작 시 순차 추가
4. **`libs/owift_gfx` & `libs/owift_metal`** — 커스텀 2D 캔버스/GPU 연산 필요 시 추가
