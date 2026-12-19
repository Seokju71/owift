# Owift Cocoa 래퍼 설계 계획서 (`CocoaSpec.md`)

- **상태:** 확정안 (Phase 1~3 구현 완료)
- **대상 버전:** Owift v0.2.5+
- **타겟 OS 범위:** macOS 10.9 Mavericks ~ 최신 macOS (`owift.toml`의 `macos_min` 연동)

---

## 1. 핵심 문제의식: macOS 버전별 Cocoa 파편화

Cocoa(AppKit / Foundation)는 macOS 버전마다 다음과 같은 차이가 존재합니다.

1. **API 도입 버전 차이:** 예) `NSButton.buttonWithTitle:target:action:`(10.12+), `NSAppearanceNameDarkAqua`(10.14+), `NSImage.imageWithSystemSymbolName:`(11.0+).
2. **상수/열거형 이름 변경:** 예) `NSTitledWindowMask`(10.9) → `NSWindowStyleMaskTitled`(10.12+).
3. **지원 중단(Deprecated) 및 동작 변경:** 구버전 API가 최신 SDK에서 경고를 내거나, `NSWindow.releasedWhenClosed` 기본값(`YES`)처럼 ARC와 충돌하는 레거시 동작.
4. **컴파일러 SDK vs 타겟 `macos_min`:** 최신 Xcode SDK로 빌드하더라도 `-mmacosx-version-min=10.9`로 실행 시 구버전 macOS에서 심볼 미존재 크래시가 발생할 수 있음.

---

## 2. macOS 버전 호환성 4대 전략

### 전략 1. Baseline-First (10.9+ 공통 분모 우선 구현)
래퍼 내부 구현은 가능한 한 **`macos_min = "10.9"`에서도 동작하는 안정 API**를 기본 경로로 사용합니다.
- `NSButton.buttonWithTitle:target:action:`(10.12+) 대신 `[[NSButton alloc] initWithFrame:]` + `setTitle:` + `setTarget:` + `setAction:`(10.0+) 사용.
- `NSWindowStyleMaskTitled` 같은 최신 별칭은 래퍼가 상수/비트마스크로 추상화(`WindowStyle.titled` 등)하여 하위 SDK에서도 동일하게 컴파일되도록 유지.

### 전략 2. `bridge` 기반 컴파일 타임 버전 가드 (`IntroducedIn`)
- 이미 `internal/bridge/resolver.go`에 구현된 `MethodInfo.IntroducedIn` 및 `CompareVersions`를 활용합니다.
- `owift.toml`의 `macos_min`보다 높은 버전에서 도입된 Cocoa API를 직접 호출할 경우:
  1. `analyzer`가 컴파일 타임에 경고/에러로 알림 (`"buttonWithTitle:target:action: requires macOS 10.12, but macos_min is 10.9"`).
  2. Clang의 `-Wunguarded-availability`와 연동해 무가드 호출이 바이너리에 들어가는 것을 차단.

### 전략 3. 런타임 `@available` 분기 + 폴백 캡슐화
최신 macOS 전용 기능(다크 모드 대응, SF Symbols, 최신 레이아웃 등)은 **래퍼 내부에서만** 런타임 분기(`@available`)를 수행하고, 구버전 macOS에서는 안전한 폴백(no-op 또는 대체 구현)을 제공합니다.
- 앱 개발자는 버전을 직접 체크하지 않고 공통 API만 호출합니다.
- 향후 Owift 언어 문법에 `if @available(macOS 11.0)` 가드를 추가해 `@objc` 없이도 조건부 분기를 작성할 수 있게 확장합니다.

### 전략 4. 패키지 분리 배포 (`owift.toml` 의존성 vs 최소 코어)
- 컴파일러 바이너리(`bin/owift`, 현재 4.6MB)와 결합도를 낮추기 위해, 자주 변하는 UI 래퍼는 **외부 공유 패키지**로 분리하고 `owift.toml`의 `[dependencies]`로 참조하는 구조를 지향합니다.
- 컴파일러 내장(`//go:embed`)은 버전 변화가 거의 없는 최소 코어(예: `Window` ARC 안전 초기화, `App` 수명 관리)로만 제한합니다.

---

## 3. ARC 안전성 및 스레드 규칙 (래퍼 필수 보장)

1. **`NSWindow` 이중 해제 원천 차단:**
   - 모든 `Window` 래퍼 생성자에서 `setReleasedWhenClosed(false)`를 자동 호출합니다.
2. **강한 참조 수명 보장:**
   - `App` 객체가 `delegate`와 생성된 `windows` 목록을 강한 참조로 유지해, 지역 스코프 종료 후에도 창과 델리게이트가 예기치 않게 해제되지 않게 합니다.
3. **창 닫기 종료 정책:**
   - 단일 창 앱 기본값으로 `applicationShouldTerminateAfterLastWindowClosed`를 `true`로 제공하되, 옵션으로 끌 수 있게 합니다.
4. **메인 스레드 UI 가드:**
   - 워커 스레드(`@noarc` DSP 콜백 등)에서 UI를 갱신할 때 사용할 `ui.on_main(() -> Void { ... })` 헬퍼를 제공합니다.

---

## 4. 목표 모듈 구조 및 API 스케치

```text
cocoa_ui/
├── owift.toml
└── src/
    ├── app.ow        # App, run_app, on_main
    ├── window.ow     # Window (releasedWhenClosed=false 기본, 스타일 추상화)
    ├── controls.ow   # Label, Button (클로저 onClick 지원), TextField
    └── dialog.ow     # open_file / save_file -> (String?, NSError?) 튜플 반환
```

### 목표 사용 예 (카운터 앱 기준)
```owift
import cocoa_ui.app as app
import cocoa_ui.window as window
import cocoa_ui.controls as ui

func main() -> Void {
    let win = window.create("Owift Counter", 320.0, 180.0);
    let label = ui.label(win, "Count: 0", 20.0, 105.0, 280.0, 40.0);
    var count: i32 = 0;

    ui.button(win, "Click +1", 45.0, 35.0, 110.0, 34.0, () -> Void {
        count += 1;
        label.setText("Count: ${count}");
    });

    win.show();
    app.run(win);
}
```

---

## 5. 단계별 구현 로드맵

| 단계 | 작업 내용 | 선행 조건 |
| :--- | :--- | :--- |
| **Phase 1** | `owift.toml`에 `[dependencies]` 로컬 경로 지원 추가 (`cmd/owift/main.go`, `config/toml.go`) | 완료 후 패키지 분리 가능 |
| **Phase 2** | `Button` 등 컨트롤에서 클로저 콜백(`() -> Void`)을 받을 수 있도록 `objc_gen.go` 블록 프로퍼티/캡처 보완 | 다중 문장 클로저 내 `self`/외부 변수 캡처 검증 |
| **Phase 3** | `cocoa_ui` 패키지 구현 (`app`, `window`, `controls`, `dialog`) + `macos_min = "10.9"` 기준 `-Wunguarded-availability` 통과 검증 | Phase 1, 2 |
| **Phase 4** | Owift 언어 레벨 `if @available(macOS X.Y)` 및 `bridge` 버전 가드 진단 연동 | Phase 3 실사용 피드백 반영 |

---

## 6. `cocoa_ui` 확장 우선순위 (P0~P3)

| 우선순위 | 상태 | 범위 | 주요 항목 |
| :--- | :--- | :--- | :--- |
| **P0** | ✅ 완료 | 실사용 앱 & 타 패키지 연동 필수 | `app.on_main`, `Label`/`Button` 커스터마이징, `TextField`, `Checkbox`, `Slider`, `dialog.ow`(`open_file`, `open_directory`, `save_file`, `alert`, `confirm`) |
| **P1** | ✅ 완료 | 창·앱 수명주기 & 레이아웃 완성도 | `AppWindow` 스타일 옵션(`resizable`, `setTitle`, `setSize`, `width`/`height`, `close`), 다중 창 강한 참조, `run_with_options`(`quitOnLastClosed`), `ImageView`, `layout.ow`(`VStack`/`HStack`) |
| **P2** | ✅ 완료 | macOS 버전 호환성 가드 & 폴백 | `compat.ow` 런타임 `@available` 헬퍼(`macos_at_least`, `is_dark_mode`, `apply_window_appearance`, `system_symbol_image`), `setPlaceholderString:` 10.9 폴백(`NSTextFieldCell`) 수정, `-Werror=unguarded-availability` 통과 |
| **P3** | ✅ 완료 | 컴파일러/언어 레벨 통합 | `if @available(macOS X.Y)` 문법(`token.AT_AVAILABLE`, `ast.IfStmt.AvailableVersion`, `parser`, `objc_gen`), `bridge` `IntroducedIn` 기반 컴파일 타임 버전 가드 진단(`checker.go`) |

### P0 ~ P3 검증 결과
- `examples/counter_app`: `owift build` 통과, `OWIFT_GUI_SMOKE=1` 통과 (`Smoke label text: Count: 2`)
- `examples/counter_app/src/cocoa_p0_test.ow`: `on_main`, `Label`/`Button`, `TextField`/`Checkbox`/`Slider`, `dialog` 링크 검증 통과
- `examples/counter_app/src/cocoa_p1_test.ow`: `AppWindow` 수명주기/리사이즈, `ImageView`, `VStack`/`HStack` 통과
- `examples/counter_app/src/cocoa_p2_test.ow`: `macos_at_least`, 다크 모드/외관 적용, SF Symbols 폴백 통과
- `examples/counter_app/src/cocoa_p3_test.ow`: `if @available(macOS X.Y)` / `(macOS X.Y, *)` 통과 (`Tests: 8 passed, 0 failed`)
- `clang -fsyntax-only -fobjc-arc -mmacosx-version-min=10.9 -Werror=unguarded-availability -Werror=unguarded-availability-new`: `cocoa_ui_*.m` 5개 모듈 경고·에러 0건
- `go test -v -run TestVersionGuard ./internal/analyzer`: 무가드 호출 에러 및 `if @available(macOS 10.12)` 가드 통과 확인
