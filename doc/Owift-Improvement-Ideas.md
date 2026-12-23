# Owift 개선 아이디어 정리 (`TOPAZ`, `Dmin`, `Pawift` 참고)

> **작성일:** 2026-12-23  
> **참고 문서:** `TOPAZ_AI_SPEC.md` (Topaz v0.1.9), `Dmin-AI-SPEC.md` (Dmin v0.0.42), `Pawift-AI-SPEC.md` (Pawift v0.1.0)  
> **목적:** Owift의 현재 아키텍처(Go 1.20+ 단일 바이너리 트랜스파일러, Objective-C ARC + `@noarc` 실시간 DSP 경계, macOS 10.9+ 타겟)에 맞춰 도입 가치가 높은 개선 아이디어를 우선순위별로 정리합니다.

---

## 1. 우선 도입 가치가 높은 아이디어 (High Priority)

### 1.1 `f32` 리터럴 접미사 & 문맥 기반 타입 추론 *(Topaz, Dmin)*
- **배경:** 현재 Owift에서 부동소수점 리터럴(`0.1`)은 기본 `f64`이므로, `@noarc` DSP 코드에서 매번 `0.1 as f32`로 명시 캐스팅해야 합니다.
- **제안:**
  1. 명시적 접미사 지원: `0.5f32`, `1.0f64`, 정수 `10u32`, 숫자 밑줄 구분자(`1_000_000`, `0xFF_00`)
  2. 문맥 기반 추론: `var x: f32 = 0.5;`, `f32` 파라미터 전달, `f32` 반환, `f32_expr + 2.0` 같은 이항 연산에서 접미사 없는 리터럴을 자동으로 `f32`로 추론
- **기대 효과:** 오디오/DSP 코드 가독성 대폭 향상, 불필요한 캐스팅 제거.

### 1.2 튜플 에러 `(T?, NSError?)` 사용 전 검사 & `else err` 축약 *(Topaz, Dmin)*
- **배경:** Owift는 `readFile(path) -> (String?, NSError?)`처럼 튜플 반환으로 에러를 처리합니다.
- **제안:**
  1. **Error Taint Analysis:** `let (val, err) = call();`에서 `err`를 확인(`if err == nil`, `if err != nil { return; }`)하기 전에 `val`을 언래핑(`!`)하거나 사용하는 경우 컴파일 경고 또는 에러 발생
  2. **에러 이탈 블록 (`else err { ... }`):**
     ```owift
     let text = readFile(path) else err {
         print("읽기 실패: ${err}");
         return;
     };
     ```
  3. **조기 반환 전파 (`?`) / 기본값 폴백 (`orelse`):** `(T?, NSError?)` 반환 함수 내부에서의 축약 검토
- **기대 효과:** 런타임 `nil` 크래시와 에러 누락 방지, 에러 처리 코드 간결화.

### 1.3 구조화된 진단 코드 체계 & 실용 경고 규칙 *(Dmin)*
- **제안:**
  - 자유 문자열 에러 대신 카테고리별 코드 부여:
    - `E1xxx`: 렉서 / 파서
    - `E2xxx`: 타입 / `nil`
    - `E3xxx`: 가변성(`let`) / 스코프 / 섀도잉
    - `E4xxx`: 에러 미검사(taint)
    - `E5xxx`: `@noarc` / POD 위반
    - `E6xxx`: `import` / 모듈 / 가시성
  - 유용한 경고 규칙 추가:
    - `W2001`: 반환값(특히 `(T?, NSError?)`) 미사용 경고
    - `W2002`: 모든 `enum` 변형을 이미 다뤘는데 남아있는 도달 불가 와일드카드 경고
    - `W2003`: 큰 POD `object`의 암묵 값 복사 경고 (`> 64B` 기준선, *Dmin, Pawift*)
- **기대 효과:** AI, 테스트, 향후 LSP Quick Fix가 에러를 정확히 식별·분류 가능.

### 1.4 AI용 단일 스펙 & 문서 구조 고도화 *(Topaz, Dmin, Pawift)*
- **제안:** [MANUAL.md](../MANUAL.md) 또는 별도 `doc/OWIFT_AI_SPEC.md`에 다음 구조 도입:
  1. **Non-Guarantees 표:** Release 정수 오버플로우/0 나누기/시프트, `Dict` 순회 순서 미보장, `extern "C"`/`@objc` 경계 수명 미보장, `nil` 강제 언래핑 크래시 가능성
  2. **3단 대조표:** `Owift 소스 → AST → 생성 Obj-C/C`
  3. **`Swift vs Owift` 안티-환각 대조표** *(Pawift)*: AI가 Swift 습관으로 틀린 코드를 생성하지 않도록 차이점을 표로 명시
  4. **진단 코드표 & 자주 하는 실수 TOP 5**
- **기대 효과:** AI 코딩 시 잘못된 가정으로 인한 버그 대폭 감소.

### 1.5 내장 표준 `.ow` 모듈 바이너리 임베드 (`//go:embed`) *(Topaz)*
- **배경:** Owift는 이미 Go 1.20+의 `//go:embed`를 사용 중이지만, 현재는 템플릿(`cmd/owift/templates/`)만 임베드합니다.
- **제안:** `core.dsp`, `core.math`, `core.path`, `core.json` 등 순수 `.ow` 표준 모듈(및 필요 시 `libs/cocoa_ui`)을 컴파일러 바이너리에 내장
- **기대 효과:** 단일 `.ow` 파일 실행(`owift run app.ow`)에서도 별도 `owift.toml` 경로 설정 없이 바로 `import core.dsp` 사용 가능.

### 1.6 실시간 `@noarc` 유틸리티 & 디버그 런타임 가드 *(Topaz, Dmin, Pawift)*
- **`extern "C"`의 `@effect(none | alloc | io)` 명시** *(Pawift)*: `malloc`/`printf` 같은 위험한 C 함수가 `@noarc`에 섞여 들어오는 실수를 정적으로 차단
- **바이트 문자열 리터럴 `b"gain"`** *(Pawift)*: `@noarc`/POD `object` 메서드에서도 힙 할당·ARC 0으로 안전하게 쓰는 정적 ROM 리터럴(`@cStr` / `const char *`)
- **`Arena` 스크래치 할당기 & `@align(16|32)`** *(Topaz, Pawift)*: 힙 `malloc` 없이 고정 버퍼 위에서 16바이트 정렬 bump 할당 후 `reset()`
- **`FixedString[N]`**: 스택 할당 고정 크기 UTF-8 버퍼 (`@noarc` 내부에서 힙 할당 없이 문자열/라벨 처리)
- **`RingBufferF32`**: 락프리 SPSC 링 버퍼 (메인 스레드 ↔ 오디오 콜백 통신)
- **DSP/비트/난수 헬퍼**: FTZ(denormal flush-to-zero) 진입/복원, `popcnt`/`clz`/`ctz`/`bswap`, `xorshift64*` PRNG
- **디버그 런타임 가드 (`RealtimeGuard`)**: `--debug` 빌드에서만 스레드 로컬 `_ow_noarc_depth`로 `@noarc` 진입/탈출을 추적해 `extern "C"` 등을 넘어 우발적으로 발생하는 금지 호출을 런타임에 탐지(`--release`에서는 오버헤드 0)

### 1.7 개발자 생산성 CLI (`owift test`, `owift fmt`, `owift watch`, `owift lsp`) *(Topaz, Dmin)*
- **`owift test [file.ow]`**: `@test fn ...` 함수(또는 `unittest { ... }`)를 자동 수집·실행하는 내장 테스트 러너
- **`owift fmt [--check] [path]`**: 일관된 세미콜론·들여쓰기 규칙을 적용하는 기본 코드 포맷터
- **`owift watch [file.ow]`**: `.ow` 파일 변경 시 자동으로 `owift check` 재실행
- **`owift lsp`**: stdio JSON-RPC 2.0 기반 언어 서버 (VS Code 확장 연동)

---

## 2. 중기 검토 아이디어 (Medium Priority)

### 2.1 타입 안전 `flags` 선언 *(Dmin)*
- Cocoa/AppKit은 `NSWindowStyleMask`, `NSEventMask` 등 비트 플래그가 많습니다. `flags WindowFlag* : usize { ... }`를 도입하면 `enum`과 구분되는 타입 안전 비트 조합(`a bitor b`)이 가능해집니다.

### 2.2 `@objc` 블록의 명시적 경계 계약 (Boundary Hatch) *(Topaz, Dmin)*
- Topaz의 `@pas(brw: a, mut: b, out: c) ... @end` 및 Dmin의 `@raw(buf, mut state) { ... }`처럼, `@objc { ... }` 블록에서 외부 변수를 읽기(`brw`) / 수정(`mut`) / 출력 초기화(`out`)로 명시하는 선택 문법 검토. `analyzer`가 `let` 불변 변수 침범이나 미초기화 변수 사용을 정적으로 잡아낼 수 있습니다.

### 2.3 원시 문자열 (`r"..."` / `` `...` ``) *(Topaz, Dmin)*
- 정규식, 경로, C/Obj-C 스니펫 작성 시 이스케이프 없이 사용할 수 있는 원시 문자열 리터럴.

### 2.4 `match` 문과 단축 enum 표기 (`.Case`) *(Topaz, Dmin)*
- `if mode == .running` 또는 `match mode { .idle => ..., .running => ... }` 같은 단축 표기 지원으로 분기 코드 간소화.

### 2.5 C ABI 연동 편의 (`@link`, `@export("c_name")`, 한 줄 `defer`) *(Dmin)*
- 파일 단위 `@link("sqlite3")` 지정, `@export("c_name")`으로 노출 C 심볼명 제어, `defer free(p);` 단일 문장 축약 검토.

### 2.6 지연 초기화 `let` + 확정 초기화 검사 *(Pawift)*
- 삼항 연산자(`?:`)가 없는 Owift에서 `let gain: f64; if muted { gain = 0.0; } else { gain = 1.0; }` 패턴 지원. 모든 분기에서 초기화되지 않으면 컴파일 에러, 초기화 후 재대입 금지.

### 2.7 `bitcast<T>(x)` & 명시적 `unsafe { ... }` 블록 *(Pawift)*
- **`bitcast<T>(x)`**: `@objc`/`memcpy` 없이 `f32 ↔ ui32` 같은 동일 크기 스칼라 비트 재해석 지원.
- **`unsafe { ... }`**: 원시 `@cPtr` 역참조/포인터 산술 같은 위험 연산을 격리해 코드 리뷰 범위 축소.

---

## 3. Owift에 도입하지 않을 항목 (Non-Goals)

| 기능 | 출처 | 미도입 이유 |
| :--- | :--- | :--- |
| 수동 소유권 (`own`/`mov`/`brw`) & `@retire` | Topaz, Dmin | GC/ARC가 없는 환경과 달리 Owift는 Objective-C ARC가 일반 메모리를 관리하므로 불필요하게 복잡해짐 |
| `dyn T` fat pointer | Dmin | Objective-C 런타임과 `id<Protocol>`이 이미 동적 디스패치를 네이티브로 제공함 |
| 단어형 논리 연산자 (`and`/`or`/`not`) | Topaz, Dmin | Owift는 Swift/C 스타일 `&&`/`||`/`!`를 유지하고 비트 연산자만 키워드(`bitand`/`bitor` 등)로 분리한 현재 규칙이 더 직관적임 |
| 공개 표시 `^` | Dmin | Owift는 이미 식별자 뒤 `*` 접미사로 확정되어 있음 |
| 전역 non-null 강제 (`?*T` vs `*T`) | Dmin | Cocoa/AppKit API 전반이 `nil` 관례에 기대고 있어 기존 브리지와의 마찰이 큼 |
| 형제 블록 변수 강제 맹글링 (`x`, `x__1`) | Topaz | Pascal의 함수 단위 `var` 선언 제약 때문에 필요한 기법이며, C/Obj-C는 블록 스코프를 네이티브로 지원함 |
| `self.` 금지 / `/` 정수 나눗셈 금지(`idiv`) | Pawift | Owift는 `self.x`와 일반 `/`가 더 익숙하고 명확함 |
| 튜플·`?.`·기본 인자 제거 | Pawift | Owift의 핵심 강점(ARC 안전 C `struct` 튜플 반환 등)과 반대 방향임 |
| 대소문자 충돌 금지 (`E0415`) | Pawift | Pascal의 대소문자 비구분 한계 때문이며, 대소문자를 구분하는 C/Obj-C에는 불필요함 |

---

## 4. 우선순위별 단계별 구현 로드맵

각 단계 완료 시 `make build && go test -count=1 ./...` 및 `examples/` 실행으로 회귀 여부를 검증하고 다음 단계로 넘어갑니다.

### Phase 1 — 즉시 체감 & 저위험 (문서 · 리터럴)
| 단계 | 항목 | 주요 영향 영역 | 완료 기준 |
| :--- | :--- | :--- | :--- |
| **1-1** | **문서 보강**: `Non-Guarantees` 표 + `Swift vs Owift` 대조표 + 자주 하는 실수 TOP 5 | [MANUAL.md](../MANUAL.md) | AI 코딩 시 오동작/환각 경계가 명확히 문서화됨 |
| **1-2** | **리터럴 편의 & `f32` 문맥 추론**: `0.5f32`, `1.0f64`, `10u32`, `1_000_000`, `0xFF_00` + 대입/인자/반환/이항 연산 문맥 `f32` 추론 | `lexer`, `parser`, `analyzer`, `codegen` | `@noarc` DSP 코드에서 `0.1 as f32` 없이 컴파일·실행 통과 |

### Phase 2 — 정적 안전성 강화 (진단 코드 · 에러 처리)
| 단계 | 항목 | 주요 영향 영역 | 완료 기준 |
| :--- | :--- | :--- | :--- |
| **2-1** | **진단 코드 체계**: `E1xxx`~`E6xxx` 오류 코드 및 `W2001`(미사용 반환값) · `W2002`(도달 불가 팔) · `W2003`(`> 64B` POD 복사) 경고 | `diagnostic`, `parser`, `analyzer` | 모든 핵심 진단에 코드가 출력되며 기존 테스트 갱신 통과 |
| **2-2** | **Error Taint Analysis**: `(T?, NSError?)` 구조분해 시 `err` 검사 전 `val` 사용/언래핑 차단(또는 경고) | `analyzer` | 미검사 `val!` 네거티브 테스트 통과 |
| **2-3** | **`else err { ... }` 이탈 블록**: `let text = readFile(p) else err { return; };` (추후 `?` / `orelse` 확장 검토) | `parser`, `analyzer`, `codegen` | 파일 I/O E2E 테스트 통과 |

### Phase 3 — 실시간 `@noarc` & 내장 표준 라이브러리
| 단계 | 항목 | 주요 영향 영역 | 완료 기준 |
| :--- | :--- | :--- | :--- |
| **3-1** | **`extern "C"` `@effect(none \| alloc \| io)`** 계약 명시 | `token`, `parser`, `analyzer` | `@noarc` 내 `@effect(alloc)`/`@effect(io)` 호출 정적 차단 |
| **3-2** | **바이트 문자열 `b"..."` & `bitcast<T>(x)`** | `lexer`, `parser`, `analyzer`, `codegen` | `@noarc`에서 ARC 0 심볼 유지 + E2E 통과 |
| **3-3** | **디버그 `@noarc` 런타임 가드 (`RealtimeGuard`)** | `codegen`, `compiler` | `--debug` 탐지, `--release` 0 오버헤드 확인 |
| **3-4** | **`//go:embed` 표준 `.ow` 모듈**: `core.math`, `core.dsp`(FTZ), `core.bit`, `core.rand`, `FixedString[N]`, `RingBufferF32`, `Arena` | `internal/stdlib` (신규), `cmd/owift` | 단일 `.ow` 파일 모드에서 경로 설정 없이 `import` 동작 |

### Phase 4 — 문법 표현력 & 개발 툴링
| 단계 | 항목 | 주요 영향 영역 | 완료 기준 |
| :--- | :--- | :--- | :--- |
| **4-1** | 타입 안전 **`flags`**, 원시 문자열 **`r"..."`**, **지연 초기화 `let`**(확정 초기화 검사) | `lexer`, `parser`, `analyzer`, `codegen` | 단위/E2E 테스트 통과 |
| **4-2** | `match` & `.Case` 단축 표기, `@objc` 경계 계약(`brw`/`mut`/`out`), `@link` / `@export("c_name")` / 한 줄 `defer` / `unsafe { ... }` | `parser`, `analyzer`, `codegen` | 필요 시 세부 스펙 확정 후 순차 적용 |
| **4-3** | **CLI 도구**: `owift test` → `owift fmt` → `owift watch` → `owift lsp` | `cmd/owift`, `editors/vscode-owift` | 각 서브커맨드 CLI 테스트 통과 |
