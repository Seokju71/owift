# Owift 모듈 별칭(Import Alias) 스펙

- 문서 버전: v1.0
- 적용 범위: Owift v1
- 관련 스펙: `owift_v2_5.md` 모듈 시스템
- 상태: 확정안

---

## 1. 기본 원칙

### 1.1 모듈 = 파일

- 파일 1개 = 모듈 1개이다.
- 파일명 = 모듈명이다.
- 디렉토리는 모듈 경로이다.

```text
src/
  main.ow
  math_util.ow
  audio/
    dsp.ow
    mixer.ow
```

```owift
import math_util
import audio.dsp
import audio.mixer
```

### 1.2 네임스페이스 미도입

Owift v1에서는 `namespace` 키워드를 도입하지 않는다.

- 모듈이 곧 네임스페이스이다.
- 논리 그룹은 디렉토리와 파일명으로 표현한다.
- `namespace`는 v1에서 고의로 제외한다.
- 디렉토리로 해결되지 않는 사례가 3개 이상 모이기 전에는 v2에서 재논의하지 않는다.

### 1.3 별칭의 범위

별칭은 **모듈에만** 적용한다.

- 허용: 모듈 별칭
- 금지: 함수 별칭, 타입 별칭, 변수 별칭

함수에 별칭을 허용하면 출처가 코드에서 사라진다. 모듈 별칭은 `import` 줄만 보면 출처를 확인할 수 있으므로 허용한다.

---

## 2. 별칭 선언 문법

### 2.1 기본 형태

```owift
import <모듈 경로> as <별칭>
```

예시:

```owift
import audio.dsp as dsp
import audio.processing.dsp_filter as dsp_filter
import math_util as math
```

### 2.2 별칭 없이 import

별칭이 필요 없으면 `as`를 쓰지 않는다.

```owift
import math_util
import audio.dsp
```

### 2.3 금지 문법

아래 문법은 제공하지 않는다.

```owift
import math_util.add as plus        // 금지: 함수 별칭
import audio.dsp as dsp, video.dsp  // 금지: 한 줄에 여러 import
using audio.dsp                     // 금지: using 계열 문법 없음
using namespace audio.dsp           // 금지: using 계열 문법 없음
import *                            // 금지: 와일드카드 import 없음
import math_util.add                 // 금지: 심볼 단위 import 없음
```

---

## 3. 별칭 이름 규칙

### 3.1 종류별 이름 규칙

| 종류 | 규칙 | 예시 |
|---|---|---|
| 모듈명 / 모듈 별칭 | `snake_case` | `math_util`, `audio_dsp`, `dsp` |
| 타입명 | `UpperCamelCase` | `Player`, `AudioEngine`, `Vec2` |
| 변수 / 인스턴스 | `lowerCamelCase` | `player`, `audioEngine`, `mainPlayer` |

이 규칙은 컴파일러의 필수 검사 항목은 아니지만, `.` 문법의 가독성을 위해 스펙상 권장 규칙으로 둔다.

### 3.2 별칭 길이 규칙

- 별칭은 최소 2자 이상이어야 한다.
- 1자 별칭은 금지한다.

```owift
import audio.dsp as d      // 금지: 너무 짧아서 문맥을 잃는다
import audio.dsp as dsp    // 허용
```

### 3.3 별칭은 마지막 경로를 기본으로 한다

별칭을 만들 때는 원칙적으로 모듈 경로의 마지막 이름을 사용한다.

```owift
import audio.dsp as dsp              // 권장: 마지막 이름 사용
import audio.dsp_filter as dsp      // 허용: 충돌 회피 목적일 때만
import audio.dsp as audio_engine    // 비권장: 마지막 이름과 무관한 별칭
```

마지막 이름과 무관한 별칭은 금지하지 않지만, 스펙상 비권장으로 둔다.

---

## 4. 별칭 유효 범위와 충돌 규칙

### 4.1 파일 스코프

- 별칭은 선언된 파일 안에서만 유효하다.
- 다른 파일에는 영향을 주지 않는다.
- 별칭은 재할당할 수 없다.
- 별칭은 재선언할 수 없다.

```owift
// a.ow
import audio.dsp as dsp

// b.ow
import audio.dsp as dsp2
// a.ow의 dsp와 b.ow의 dsp2는 서로 영향을 주지 않는다.
```

### 4.2 별칭 중복 금지

한 파일 안에서 같은 별칭을 두 번 선언할 수 없다.

```owift
import audio.dsp as dsp
import video.dsp as dsp  // 에러: 별칭 dsp 중복
```

### 4.3 별칭과 변수 / 함수 / 타입 이름 충돌 금지

모듈 별칭과 같은 이름으로는 변수, 함수, 타입을 선언할 수 없다.

```owift
import audio.dsp as dsp

func test() {
    let dsp = Player()  // 에러: 모듈 별칭 dsp와 충돌
    dsp.play()          // 모듈인지 객체인지 구분할 수 없게 된다
}
```

이 규칙이 `.` 문법 혼동을 막는 핵심이다. 별칭은 해당 파일 안에서 예약어처럼 취급한다.

### 4.4 별칭과 모듈명 충돌

별칭이 다른 모듈명과 같아도, 한 파일 안에서 겹치지 않으면 허용한다.

```owift
import audio.dsp as mixer
import audio.mixer
// 허용: mixer라는 별칭과 mixer라는 모듈명이 공존하지만,
// 컴파일러는 import 선언을 기준으로 구분한다.
```

다만 가독성을 위해 이런 사용은 비권장으로 둔다.

---

## 5. `.` 문법 해석 규칙

### 5.1 해석 순서

컴파일러는 `X.Y`를 만났을 때 아래 순서로 `X`를 판단한다.

1. `X`가 현재 파일의 모듈 별칭인가? -> 모듈 경로로 해석
2. `X`가 타입명인가? -> 타입의 정적 멤버로 해석
3. `X`가 변수인가? -> 객체의 멤버로 해석
4. 셋 다 아니면 -> 컴파일 에러

별칭을 가장 먼저 확인한다. 별칭은 변수 이름을 가릴 수 없으므로, 1번과 3번이 동시에 참이 되는 경우는 생기지 않는다.

### 5.2 예시

```owift
import audio.dsp as dsp
import math_util

func test() {
    let player = Player()

    dsp.render()        // 1번: 모듈 별칭 -> audio.dsp.render()
    math_util.add(1, 2) // 1번: 모듈명 -> math_util.add()
    Player.create()     // 2번: 타입 -> Player.create()
    player.play()       // 3번: 변수 -> player.play()
}
```

네 줄이 전부 `.`을 쓰지만, 해석은 겹치지 않는다.

### 5.3 메서드 체이닝

첫 식별자 하나가 전체 체인의 의미를 결정한다.

```owift
player.mixer.render()
// player가 변수이므로, 객체 멤버 체인으로 해석한다.

audio.mixer.render()
// audio가 모듈 별칭이면, audio.mixer 모듈의 render()로 해석한다.
```

---

## 6. 별칭 사용 가이드라인

별칭은 편의 기능이지 기본값이 아니다. 아래 가이드라인을 따른다.

### 6.1 원칙: 기본은 별칭 없이 쓴다

모듈명이 이미 짧고 분명하면 별칭을 만들지 않는다.

```owift
import math_util
import audio.dsp

math_util.add(1, 2)
audio.dsp.render()
```

이 경우가 가장 읽기 쉽다.

### 6.2 별칭을 쓰는 경우

다음 중 하나라도 해당하면 별칭 사용을 권장한다.

1. 모듈 경로가 3단계 이상으로 길 때
2. 같은 파일에서 같은 모듈을 5회 이상 호출할 때
3. 모듈명이 길어서 코드 줄이 계속 길어질 때

```owift
// 별칭 권장 사례: 경로가 길다
import audio.processing.dsp_filter as dsp_filter

dsp_filter.lowpass(0.5)
dsp_filter.highpass(0.5)
```

```owift
// 별칭 비권장 사례: 이미 짧다
import audio.dsp as dsp
// audio.dsp.render()가 이미 충분히 짧고 분명하다.
```

### 6.3 별칭을 쓰지 않는 경우

다음 경우에는 별칭을 만들지 않는다.

1. 모듈명이 이미 2단계 이하로 짧을 때
2. 해당 모듈을 파일에서 1~2회만 호출할 때
3. 진입점 `main.ow`처럼 처음 읽는 사람이 많은 파일에서, 출처를 명시하는 것이 더 중요할 때

```owift
// main.ow에서는 별칭보다 전체 경로를 권장한다.
import audio.dsp
import audio.mixer

audio.dsp.render()
audio.mixer.render()
```

### 6.4 별칭 남용 금지

다음 패턴은 스펙상 지양한다.

- 모든 import에 습관적으로 `as`를 붙이는 것
- 별칭을 만든 뒤 원래 모듈명을 같은 파일에서 섞어 쓰는 것
- 별칭이 원래 모듈명보다 길어지는 것

```owift
import audio.dsp as dsp
import audio.mixer as mixer

dsp.render()
audio.mixer.render()  // 비권장: 별칭과 원래 이름을 섞어 썼다
```

한 파일에서는 한 모듈에 대해 별칭 또는 원래 이름 중 하나만 사용한다.

### 6.5 코드 리뷰 기준

별칭이 적절한지 판단하는 기준은 한 문장이다.

> **별칭을 지웠을 때 코드가 더 분명해지면, 그 별칭은 쓰지 않는다.**

별칭은 코드를 짧게 만드는 것이 목적이 아니라, **긴 경로 때문에 가독성이 떨어지는 경우에만** 가독성을 회복시키는 것이 목적이다.

---

## 7. 코드젠 매핑

별칭은 컴파일 타임에만 존재한다. 생성 코드에는 별칭이 남지 않는다.

| Owift | 해석 결과 | C 코드젠 |
|---|---|---|
| `dsp.render()` (별칭) | `audio.dsp.render()` | `_ow_audio_dsp_render(...)` |
| `math_util.add()` | `math_util.add()` | `_ow_math_util_add(...)` |
| `Player.create()` | 타입 정적 멤버 | `_ow_<module>_Player_create(...)` |
| `player.play()` | 객체 멤버 | 객체 메서드 호출 |

별칭 자체는 심볼, 헤더, 바이너리에 남지 않는다.

### 7.1 외부 공유 패키지(`[dependencies]`)와 크로스 모듈 타입

- `owift.toml`의 `[dependencies]`에 지정된 공유 패키지(예: `cocoa_ui = "../../libs/cocoa_ui"`)의 `src/` 하위 파일들은 `<패키지명>.<모듈경로>`로 정규화된다 (예: `cocoa_ui/src/controls.ow` → 모듈 `cocoa_ui_controls`, `import cocoa_ui.controls as ui`).
- 외부 모듈 함수가 반환하는 `class` 타입(`ui.label(...) -> Label`)은 코드젠 시 반환 타입의 소속 모듈을 추적하여 `_ow_<target_mod>_<Class> *` 포인터 및 `[receiver sel:...]` 메서드 호출로 정확히 매핑한다.
- `import` 문 뒤의 세미콜론(`;`)은 선택 사항으로 허용한다.

---

## 8. 에러 메시지 규칙

별칭 관련 에러는 아래 형태를 따른다.

| 상황 | 에러 메시지 예시 |
|---|---|
| 별칭 중복 | `alias 'dsp' is already declared in this file` |
| 별칭과 변수 충돌 | `name 'dsp' conflicts with module alias 'dsp'` |
| 1자 별칭 | `module alias must be at least 2 characters` |
| 존재하지 않는 모듈 | `module 'audio.dsp' not found` |
| 금지 문법 | `function alias is not supported; alias is only allowed for modules` |

에러 위치는 `import` 줄 또는 충돌하는 선언 줄을 가리킨다.

---

## 9. 결정 사항 요약

1. 별칭은 모듈에만 적용한다.
2. 별칭은 `import ... as ...` 형태로만 선언한다.
3. 별칭은 선언된 파일 안에서만 유효하다.
4. 별칭과 같은 이름으로 변수, 함수, 타입을 선언할 수 없다.
5. 모듈명은 `snake_case`, 타입명은 `UpperCamelCase`, 변수명은 `lowerCamelCase`를 사용한다.
6. `X.Y` 해석은 모듈 별칭 -> 타입명 -> 변수 순으로 판단한다.
7. 기본은 별칭 없이 쓰고, 경로가 길거나 호출이 잦을 때만 별칭을 쓴다.
8. `using`, 와일드카드 import, 심볼 단위 import, 함수 별칭은 제공하지 않는다.
