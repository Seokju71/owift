# Owift v0.2.5 실전 검증 결과 및 스펙 개정 제안 (`SPEC_NOTES.md`)

Stage 0(`T-spike 1~3`) ~ Stage 4(`examples/dsp_core`, `examples/gui_app`) 구현 및 실전 빌드/실행 과정에서 확인된 엣지 케이스와 차기 버전(v0.2.6+) 개선 항목을 정리합니다.

---

## 1. 구현 중 즉시 반영한 정합성 보완
1. **Apple Clang 기본 선택:** macOS 환경에서 `PATH`에 Homebrew LLVM이 먼저 잡히는 경우 Objective-C ARC/Foundation SDK 헤더와 충돌할 수 있으므로, `compiler/clang.go`에서 `/usr/bin/clang`(Apple Clang)을 기본 우선 선택하고 `OWIFT_CLANG`으로 오버라이드할 수 있게 구성함.
2. **`owift.toml` 프레임워크 헤더 자동 임포트:** `AppKit` 프로토콜(`NSApplicationDelegate`)을 `class`가 채택할 때 생성 `.h` 파일의 `@interface` 이전에 `#import <AppKit/AppKit.h>`가 필요함. `owift.toml`의 `build.frameworks`를 코드젠 헤더 임포트에 자동 반영하도록 보완함.
3. **로컬 변수 타입 추론 및 `${...}` 보간 포맷:** `let sum = add(20, 22);`처럼 타입 어노테이션을 생략한 로컬 변수가 문자열 보간(`${sum}`)에 쓰일 때, 호출 함수의 반환 타입(`i64` 등)을 추론해 64비트 무절삭 포맷(`%lld`, `(long long)`)을 선택하도록 보완함.
4. **튜플 반환 C99 Compound Literal:** C/Objective-C에서 `return { ._0 = ... };`는 문법 오류이므로, 함수 반환 시그니처 타입을 붙여 `return (_ow_tuple_...){ ._0 = ... };` 형태로 출력하도록 확정함.
5. **중첩 옵셔널(`i64??`) 토큰화:** 렉서가 `??`를 `COALESCE` 토큰으로 단일화하므로, 파서의 타입 위치(`parseType`)에서 `COALESCE` 토큰도 중첩 옵셔널 에러로 감지하도록 처리함.

---

## 2. 실전 예제(`dsp_core`, `gui_app`)에서 드러난 문법·기능 개선 후보 (v0.2.6+)
1. **POD `object` 생성자 리터럴 문법:**
   - 현재 `object FilterState` 인스턴스를 초기화하려면 `@objc { ... }` 블록으로 내려가야 함.
   - `FilterState(a0: a0, b1: b1, z1: z1, gain: gain)` 형태의 멤버와이즈 초기화 문법을 언어 레벨에서 지원하면 DSP 코드의 `@objc` 의존도를 크게 줄일 수 있음.
2. **부동소수점 리터럴 문맥 추론 (`f32` vs `f64`):**
   - DSP 코드에서 `f32` 파라미터에 `0.1 as f32`처럼 매번 명시 캐스팅이 필요함.
   - 리터럴에 한해 기대 타입이 `f32`이면 암묵적으로 `float` 리터럴(`0.1f`)로 내리는 규칙 검토 필요.
3. **Cocoa 메시지 전송의 1급 문법 코드젠 확대:**
   - 현재 `gui_app`에서 `NSWindow`/`NSButton` 생성·설정을 `@objc { ... }`로 작성함.
   - `bridge.Registry.ResolveMethod` 결과를 `objc_gen.go`의 `CallExpr` 코드젠에 직접 연결해 `[Receiver sel:arg ...]` 및 `NSError **` 튜플 래핑을 자동 출력하도록 확장하면 GUI 코드를 순수 Owift 문법으로 작성 가능.
4. **비동기/멀티스레드 C 포인터 전달(`@cPtr` / `inout`):**
   - `@noarc` 함수에서 `mutating` POD `object`를 포인터로 넘기거나 오디오 콜백 버퍼(`float *`)를 인덱싱할 수 있는 타입 안전한 버퍼 뷰(`@cSlice<f32>` 등) 검토 필요.
5. **`import` 세미콜론 일관성:**
   - `Owift-Module-Alias-Spec.md`는 세미콜론 없는 `import audio.dsp as dsp`를 예시로 두고, 메인 스펙은 명시적 세미콜론을 강조함. 현재 파서는 `import` 뒤 `;`를 선택 허용하여 양쪽 호환성을 확보했으나, v0.3.0에서 공식 스타일을 하나로 확정하는 것이 바람직함.
