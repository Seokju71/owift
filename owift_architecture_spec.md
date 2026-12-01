# owift (오위프트) 트랜스파일러 설계 및 구현 명세서

본 문서는 Swift 스타일의 고수준 소스 코드를 Objective-C(`.m`/`.h`)로 변환하는 트랜스파일러 **owift**의 설계 원칙, 컴파일 파이프라인, 메모리 관리 전략, Cocoa 프레임워크 연동 로드맵, 에러 처리 체계 및 타겟 환경 호환성 규칙을 정의합니다. AI 에이전트 및 개발자는 코드 생성과 아키텍처 설계 시 본 명세의 제약 조건을 엄격히 준수해야 합니다.

---

## 1. 시스템 환경 및 타겟 제약 사항

* **트랜스파일러 구현 언어:** Go 1.10.x
  * Go Modules(`go.mod`) 대신 표준 `GOPATH` 기반 디렉터리 구조를 사용합니다.
  * `os.ReadFile`/`os.WriteFile` 대신 `io/ioutil` 패키지를 사용합니다.
  * 에러 래핑(`fmt.Errorf`의 `%w`)을 사용하지 않으며, 문자열 조립 시 `bytes.Buffer`를 우선 사용합니다.
  * 플랫폼 종속 파일 상단의 빌드 태그는 `//go:build darwin` 대신 구형 문법인 **`// +build darwin`**(아래 빈 줄 필수)을 사용합니다.
* **타겟 실행 환경:** macOS 10.9 Mavericks (`x86_64`) 기준 + macOS 12 Monterey 등 최신 macOS 호환
  * 트랜스파일러 빌드 시 `GO111MODULE=off`를 적용해 Go 1.10.x와 최신 Go(1.11+) 모두 `go.mod` 없이 `GOPATH` 모드로 빌드되며, Homebrew LLVM과의 SDK 충돌을 피하기 위해 Apple 시스템 `/usr/bin/clang`을 우선 사용합니다 (`OWIFT_CC`, `OWIFT_MACOS_TARGET`으로 재정의 가능).
  * 트랜스파일러 바이너리 빌드 시 기본값으로 `MACOSX_DEPLOYMENT_TARGET=10.9` 및 `-mmacosx-version-min=10.9` 플래그를 적용합니다.
  * 생성된 Objective-C 코드는 구형 Clang(Xcode 5/6 시대) 및 Mavericks SDK에서 경고나 심볼 누락 없이 컴파일되어야 합니다.
  * Xcode 7(macOS 10.11) 이후 도입된 Objective-C 경량 제네릭(`NSArray<NSString *> *`) 문법은 절대 생성하지 않으며 일반 포인터(`NSArray *`)로 출력합니다.

---

## 2. 메모리 관리 아키텍처 (ARC 위임 전략)

owift는 자체 가비지 컬렉터(GC)나 복잡한 수명 분석기를 구현하지 않고, Objective-C의 ARC(Automatic Reference Counting)에 메모리 관리를 완전히 위임합니다.

### 2.1 실행 및 빌드 파이프라인

1. **입력 (`.ow`):** 메모리 해제 코드가 없는 고수준 owift 소스 코드.
2. **변환 (`owift`):** 유효한 Objective-C 소스 코드(`.h` / `.m`)로 트랜스파일.
3. **컴파일 (`clang`):** `-fobjc-arc` 플래그를 활성화하여 macOS 네이티브 바이너리로 컴파일.
4. **메모리 관리:** Clang 컴파일러가 스코프와 소유권 수식어를 분석해 `retain`, `release`, `autorelease`를 자동 삽입.

### 2.2 코드 생성기(CodeGen)의 ARC 필수 준수 규칙

* **진입점 `@autoreleasepool` 래핑:** 생성되는 `main()` 함수 및 백그라운드 스레드 블록 최상단은 반드시 `@autoreleasepool { ... }` 블록으로 감싸야 합니다.
* **참조 소유권 명시:** 클래스 프로퍼티 생성 시 기본값으로 `strong`을 부여하고, 델리게이트(Delegate)나 부모 참조 등 순환 참조 가능성이 있는 프로퍼티는 `weak` 키워드를 출력합니다.
* **순수 C 포인터 캐스팅 금지:** ARC가 객체 수명을 추적할 수 있도록 Objective-C 객체(`NSObject` 하위 타입)를 `void *` 등 일반 C 포인터로 강제 형변환하는 코드를 생성하지 않습니다.

### 2.3 표준 빌드 커맨드 템플릿

트랜스파일러가 내부적으로 `os/exec`를 통해 실행할 기본 컴파일 명령어는 다음과 같습니다.

```bash
clang -fobjc-arc -mmacosx-version-min=10.9 -fno-color-diagnostics -fdiagnostics-format=clang -framework Cocoa <generated_m_files...> -o <output_binary>
```

---

## 3. Cocoa 프레임워크 연동 전략 (하이브리드 로드맵)

방대한 Apple 시스템 헤더(`.h`)를 Go로 직접 파싱하는 비효율을 피하기 위해, **2단계 하이브리드 전략**을 채택합니다.

### [Phase 1 - 현재 목표] Clang 위임 방식 (Fast Prototyping)

* **구현 원칙:** 트랜스파일러는 시스템 헤더를 읽지 않고, 외부 Cocoa 심볼(클래스, 메서드, 상수)을 신뢰(Pass-through)하여 Objective-C 문법 구조로만 변환합니다.
* **처리 방식:**
  * `import Cocoa` 감지 시 출력 파일 상단에 `#import <Cocoa/Cocoa.h>` 삽입.
  * 생성자 호출 `Type(label: val)` $\rightarrow$ `[[Type alloc] initWithLabel:val]` 변환.
  * 프로퍼티 접근 `obj.prop = val` $\rightarrow$ `[obj setProp:val]` 변환.
  * 셀렉터 리터럴 `Selector("onClick:")` $\rightarrow$ `@selector(onClick:)` 변환.
* **검증 주체:** 최종 단계에서 실행되는 `clang` 컴파일러가 시스템 SDK 헤더를 해석하여 심볼 유효성과 타입을 검증합니다.

### [Phase 2 - 추후 고도화] BridgeSupport XML + `gob` 캐싱 방식

* **도입 목적:** Phase 1의 한계를 극복하고 컴파일 전 단계에서 반환값 타입 추론 및 정밀한 API 검증을 수행하기 위해 추후 도입합니다.
* **구현 계획:**
  1. macOS 10.9 시스템 내장 `.bridgesupport` XML 파일(`Foundation.bridgesupport`, `AppKit.bridgesupport`)을 Go 1.10.x의 `encoding/xml`로 파싱합니다.
  2. 파싱된 클래스·메서드·타입 인코딩(`@`, `Q`, `B` 등) 사전을 `encoding/gob` 바이너리 캐시(`cocoa_10_9.gob`)로 저장해 실행 속도를 확보합니다.
  3. 의미 분석(Analyzer) 단계에서 원본 `.ow` 파일의 줄 번호 기준으로 메서드 오타, 인자 타입 불일치, macOS 10.9 미지원 API 사용 여부를 사전 차단합니다.

---

## 4. 2중 에러 처리 및 소스 역매핑 체계 (Diagnostics)

하이브리드 전략(Phase 1) 환경에서도 사용자가 중간 생성물(`.m`)을 직접 열어보지 않고 원본 `.ow` 파일 기준으로 디버깅할 수 있도록 **2단계 에러 보고 체계**를 구축합니다.

### 4.1 1차 방어선: owift 프론트엔드 문법 에러

* **담당 단계:** 렉서(Lexer) 및 파서(Parser)
* **검출 대상:** 괄호 짝 불일치, 잘못된 키워드, 토큰 누락, 선언되지 않은 로컬 변수 등 owift 자체 문법 오류.
* **처리 원칙:** 첫 번째 에러에서 즉시 종료(`panic`)하지 않고 `[]CompileError` 슬라이스에 모든 구문 오류를 수집한 뒤, 원본 `.ow` 파일명과 줄/칸 번호를 출력하고 `clang` 호출 단계를 생략합니다.

### 4.2 2차 방어선: `#line` 지시어를 통한 Clang 구문/타입 에러 역매핑

* **담당 단계:** 코드 생성기(CodeGen) 및 빌드 러너(`os/exec`)
* **검출 대상:** 존재하지 않는 Cocoa 메서드 호출(오타), 잘못된 Objective-C 인자 타입 전달, macOS 10.9 SDK 미지원 심볼 등 C/Objective-C 레벨의 의미적 오류.
* **소스 매핑 규칙 (`#line` 전처리기 삽입):**
  * CodeGen은 AST의 각 문장(Statement)을 Objective-C 코드로 변환하기 직전에 원본 위치 메타데이터를 이용해 `#line <원본줄번호> "<원본파일명>"` 지시어를 삽입합니다.
  * 예시 출력 (`owift_out.m`):
    ```objc
    void showWindow(void) {
    #line 5 "main.ow"
        NSWindow *win = [[NSWindow alloc] init];
    #line 6 "main.ow"
        [win setTitl:@"Hello"];
    }
    ```
* **출력 파싱:** `clang` 실행 시 `-fno-color-diagnostics`와 `-fdiagnostics-format=clang` 옵션을 적용하면, Clang이 `#line` 지시어를 자동 인식하여 `main.ow:6:10: warning: instance method '-setTitl:' not found` 형태로 원본 파일 기준의 에러 로그를 반환합니다. 트랜스파일러는 이를 파싱해 사용자에게 정제된 메시지로 출력합니다.

---

## 5. 트랜스파일러 5단계 파이프라인

문자열 단순 치환을 배제하고, 향후 Phase 2 확장을 수용할 수 있도록 아래 5단계 컴파일러 구조를 따릅니다.

```text
[owift 소스(.ow) 및 임포트 유닛] 
       │
       ▼
1. 렉서 (Lexer) ─────────► 토큰 스트림 (파일명, 줄/칸 위치 메타데이터 포함)
       │
       ▼
2. 파서 (Parser) ────────► 추상 구문 트리 (AST) + 1차 문법 오류 수집([]CompileError)
       │
       ▼
3. 의미 분석기 (Analyzer) ─► [Phase 1] 내부 변수 스코프/기본 타입 추론
       │                   [Phase 2] BridgeSupport 사전 기반 Cocoa API 검증
       ▼
4. 코드 생성기 (CodeGen) ──► 유닛별 헤더(.h) + 구현(.m) 분리 생성 + #line 매핑
       │
       ▼
5. 백엔드 빌드 (Clang) ───► 생성된 모든 .m 일괄 컴파일 + 2차 구문/심볼 에러 출력
```

---

## 6. 언어 간 문법 매핑 및 변환 규칙

owift 문법을 Objective-C로 변환할 때 적용해야 할 핵심 규칙입니다.

| 문법 항목 | owift 입력 예시 | Objective-C 변환 출력 | 설계 및 변환 주의사항 |
| :--- | :--- | :--- | :--- |
| **변수 및 타입 추론** | `var count = 10` | `NSInteger count = 10;` | 우변의 리터럴이나 반환값을 분석해 좌변의 C/Obj-C 타입을 확정함. |
| **문자열 결합 (`nil` 방어 & 자동 변환)** | `"Hi " + name`<br>`"Year=" + 2026` | `owift_str_concat(@"Hi ", name)`<br>`owift_str_concat(@"Year=", [NSString stringWithFormat:@"%ld", (long)(2026)])` | `stringByAppendingString:`은 인자가 `nil`이면 크래시하므로 `owift_str_concat` 헬퍼를 자동 삽입하며, 한쪽이 원시 타입(`Int`/`Double`/`Bool`)이면 자동으로 `NSString *`로 변환해 결합함. |
| **콘솔/로그 출력 (`print` vs `echo`)** | `print("Hi", n)`<br>`echo("Log", n)` | `owift_print([NSString stringWithFormat:...])`<br>`NSLog(@"%@ %ld", ...)` | `print`는 날짜/PID 없이 `stdout`으로 즉시 출력(`fflush(stdout)`)하고, `echo`는 타임스탬프와 시스템 로그(`Console.app`)를 남기는 `NSLog`로 출력함. |
| **문자열 보간 (`${ }`)** | `"Count: ${n}, Hi ${name}"` | `[NSString stringWithFormat:@"Count: %ld, Hi %@", (long)n, (name ?: @"")]` | 문자열 리터럴 내 `${...}` 구간을 파싱하여 표현식 타입에 맞는 포맷 지정자(`NSInteger` $\rightarrow$ `%ld` 및 `(long)` 캐스팅, `Double` $\rightarrow$ `%f`, `Bool` $\rightarrow$ `%d`, 객체 $\rightarrow$ `%@`)로 치환함. |
| **불변 배열 (`let`)** | `let a = [1, 2, 3]` | `NSArray *a = @[@1, @2, @3];` | `NSArray`는 객체만 저장 가능하므로 원시 숫자를 `NSNumber` 리터럴(`@1`)로 박싱함. |
| **가변 배열 (`var`)** | `var a = [1, 2, 3]` | `NSMutableArray *a = [@[@1, @2, @3] mutableCopy];` | `var`로 선언된 배열은 요소 추가/수정이 가능하도록 `NSMutableArray`로 생성함. |
| **배열 요소 언박싱** | `let x = a[0] + 1` | `NSInteger x = ([a[0] integerValue] + 1);` | `NSArray`에서 꺼낸 `NSNumber *`를 원시 타입 연산에 사용할 때는 타입에 맞게 `.integerValue`, `.doubleValue`, `.boolValue` 등으로 언박싱함. |
| **옵셔널 체이닝** | `user?.name` | `[user name]` | Objective-C는 `nil`에 메시지를 보내도 크래시 없이 `nil`을 반환하므로 직접 매핑 가능. |
| **클래스 및 프로토콜** | `class App: NSObject, NSWindowDelegate` | `@interface App : NSObject <NSWindowDelegate>` | 첫 번째 항목은 상위 클래스, 두 번째 이후 쉼표로 구분된 항목은 프로토콜(`<...>`) 목록으로 변환함. |
| **단순 열거형 (`enum`)** | `enum State { case idle, running }` | `typedef NS_ENUM(NSInteger, State) { StateIdle, StateRunning };` | C/Objective-C 표준 정수형 열거형(`NS_ENUM`)으로 직역함. |

---

## 7. 다중 파일 모듈화 (파스칼 유닛 방식 임포트)

별도의 복잡한 빌드 설정 없이 파스칼의 `uses` 절처럼 외부 `.ow` 소스를 메인에서 직접 임포트하여 사용할 수 있도록 지원합니다.

### 7.1 임포트 구분 규칙
* **시스템 프레임워크 임포트:** 따옴표 없이 식별자를 사용합니다.
  * 예: `import Cocoa` $\rightarrow$ `#import <Cocoa/Cocoa.h>`
* **외부 `.ow` 유닛 임포트:** 큰따옴표로 `.ow` 상대 경로를 지정합니다.
  * 예: `import "helper.ow"` $\rightarrow$ 현재 파일 기준 상대 경로에서 `helper.ow`를 탐색하고 `#import "helper.h"`를 출력합니다.
* **시스템 C/Objective-C 헤더 임포트:** 꺾쇠괄호(`<...>`)를 사용합니다.
  * 예: `import <math.h>`, `import <sqlite3.h>` $\rightarrow$ 중복 포함을 자동 방지하는 `#import <math.h>`, `#import <sqlite3.h>`를 파일 최상단에 출력합니다.
* **로컬 C/Objective-C 헤더 임포트:** 큰따옴표로 `.h` 경로를 지정합니다.
  * 예: `import "my_c.h"` $\rightarrow$ 현재 `.ow` 파일 기준 경로를 해석해 최상단에 `#import "..."`를 출력합니다 (`.ow` 유닛으로 파싱하지 않음).
* **외부 C 라이브러리 링크:** 표준 `libSystem` 외의 라이브러리(`sqlite3`, `z` 등)는 CLI의 `-l <lib>` / `--link <lib>` 옵션으로 Clang에 `-l<lib>` 플래그를 전달합니다.

### 7.2 유닛 분할 생성 및 순환 참조 방지
1. **의존성 그래프 수집:** 진입점 파일(`main.ow`)부터 재귀적으로 `import "*.ow"` 선언을 수집하며, 이미 방문한 파일 경로는 `visited` 맵으로 추적하여 순환 임포트 무한 루프를 방지합니다.
2. **헤더(`.h`) / 구현(`.m`) 분리 출력:** 임포트되는 각 `.ow` 유닛은 공개 심볼(`@class`, `@interface`, 함수 프로토타입, `NS_ENUM`)을 담은 `<unit>.h`와 구현 본문을 담은 `<unit>.m`으로 분리 생성됩니다.
3. **일괄 링크:** 최종 단계에서 수집된 모든 `.m` 파일을 단일 `clang` 커맨드로 전달하여 한 번에 컴파일 및 링크합니다.

---

## 8. 문법 안전장치 및 경량화 범위 규칙 (Safety & Scope)

### 8.1 원시 코드 블록 탈출구 (`@objc`, `@objc_top`, `@objc(...)`) 및 브릿지 슈가
* **목적:** 트랜스파일러가 지원하지 않는 저수준 C 매크로, C `struct`/헬퍼 함수, CoreFoundation 포인터 캐스팅, 블록(`^`) 기반 Cocoa 콜백 등을 네이티브 C/Objective-C 코드로 직접 삽입할 수 있도록 지원합니다.
* **3가지 형태 및 렉서(Lexer) 처리 규칙:** (모두 문자열 `"..."`, `@"..."` 및 주석 `//`, `/* */` 내부 구분자는 카운팅에서 제외)
  1. **`@objc { ... }` (`TOKEN_OBJC_BLOCK`):** 중괄호 균형으로 추출해 함수/`main()` 본문 내 해당 위치에 삽입.
  2. **`@objc_top { ... }` (`TOKEN_OBJC_TOP`):** 중괄호 균형으로 추출해 `main()` 바깥 파일 최상단(`#import` 직후)에 배치. C `struct`, 매크로, `static` C 헬퍼 함수 정의용.
  3. **`@objc( ... )` (`TOKEN_OBJC_EXPR`):** 괄호 균형으로 추출해 표현식 위치(`let n: Int = @objc(atoi($s.cstr))`)에 인라인 C/Obj-C 식으로 삽입.
* **심볼 보간 및 브릿지 슈가 (CodeGen 얕은 스캔 규칙):**
  * **`$ident`:** 현재 스코프(변수/함수/클래스)에서 검증 후 `SafeIdent(ident)`로 자동 치환 (미선언 심볼은 Clang 호출 전 에러 차단, 리터럴 `$`는 `$$`).
  * **`$s.cstr`:** `[($s ?: @"") UTF8String]`으로 치환 (`nil` 안전 `const char *`).
  * **`@str(c_ptr)`:** `static inline NSString *owift_from_cstr(const char *s) { return s ? [NSString stringWithUTF8String:s] : @""; }` 헬퍼 호출로 치환 (`NULL` 안전 + 단일 평가 보장).
  * **`$obj.ptr`:** `(__bridge void *)($obj)`로 치환 (ARC 브릿지 포인터).

### 8.2 타겟 언어 예약어 충돌 보호 (`SafeIdent` 규칙)
* **적용 대상:** 사용자가 선언한 지역 변수, 매개변수, 사용자 정의 함수/클래스/프로퍼티 이름에만 `SafeIdent(name string)` 필터를 적용해 앞에 `_` 접두사를 붙입니다. (예: `var id = 10` $\rightarrow$ `NSInteger _id = 10;`)
* **적용 제외:** **외부 Cocoa 객체의 메서드 호출(셀렉터)** 및 표준 프레임워크 심볼에는 **절대 적용하지 않습니다.** (예: `obj.init()`, `arr.copy()`는 `[obj init]`, `[arr copy]`로 원형 유지)
* **보호 심볼 목록:**
  * **C 키워드:** `auto`, `break`, `case`, `char`, `const`, `continue`, `default`, `do`, `double`, `else`, `enum`, `extern`, `float`, `for`, `goto`, `if`, `int`, `long`, `register`, `return`, `short`, `signed`, `sizeof`, `static`, `struct`, `switch`, `typedef`, `union`, `unsigned`, `void`, `volatile`, `while`
  * **Objective-C 키워드/타입:** `id`, `SEL`, `IMP`, `Class`, `Protocol`, `BOOL`, `YES`, `NO`, `nil`, `Nil`, `self`, `super`, `in`, `out`, `inout`, `bycopy`, `byref`, `oneway`
  * **`NSObject` 기본 메서드:** `description`, `hash`, `class`, `zone`, `copy`, `mutableCopy`, `init`, `dealloc`

### 8.3 연산자 우선순위 보호 및 `for` 루프 통합
* **이항 연산식 강제 괄호 래핑:** C/Objective-C와의 연산자 우선순위 차이로 인한 오작동을 막기 위해, 모든 이항 연산식 출력 시 항상 `(좌변 연산자 우변)` 형태로 괄호를 감싸 출력합니다.
* **단일 `for` 키워드 통합:** `while` 키워드 없이 `for` 문맥을 Lookahead로 분기합니다.
  * `for { ... }` $\rightarrow$ `while (YES) { ... }`
  * `for cond { ... }` $\rightarrow$ `while (cond) { ... }`
  * `for item in items { ... }` $\rightarrow$ Objective-C Fast Enumeration(`for (id item in items) { ... }`)

### 8.4 다중 반환값(`-> (T1, T2)`) 변환 및 ARC 수식어 규칙
* 첫 번째 반환 타입은 함수 반환형으로, 두 번째 이후 반환 타입은 포인터 출력 매개변수(`_retN`)로 변환합니다.
* 두 번째 이후 반환 타입이 **원시 타입**이면 일반 포인터(`BOOL *_ret1`), **Objective-C 객체**이면 ARC 컴파일 에러 방지를 위해 반드시 **`__autoreleasing`** 수식어를 포함한 이중 포인터(`NSString * __autoreleasing *_ret1`)로 선언합니다.

### 8.5 비지원 문법 명세 (Intentional Non-Goals)
트랜스파일러의 구현 복잡도를 낮추고 안정성을 유지하기 위해 아래 Swift 기능은 의도적으로 지원하지 않으며, 명시된 대체 수단을 사용합니다.

* **클로저(Closure) 및 캡처 리스트(`[weak self]`):** 미지원. Cocoa 이벤트는 `Selector("method:")` 기반 Target-Action 패턴으로 처리하고, 블록이 필수적인 API는 `@objc { ... }` 블록을 사용합니다.
* **제네릭(`<T>`), 함수 오버로딩, 값 타입 `struct`:** 미지원. 컬렉션은 `id` 기반 동적 타입으로 처리하고, 모든 사용자 정의 복합 데이터는 `class`로 통일합니다.
* **엄격한 옵셔널 바인딩(`if let`, `guard let`):** 미지원. Objective-C의 `nil` 메시지 안전성과 `if obj != nil` 조건문을 사용합니다.
* **`enum` 연관 값(Associated Values) 및 `try / catch`:** 미지원. 단순 정수형 `enum`과 `NSError` 포인터/반환값 확인 패턴을 사용합니다.

### 8.6 CLI 서브커맨드 및 빌드 프로파일 (`debug` vs `release`)

* **서브커맨드:** `owift [build|run] <input.ow> [옵션]` 및 `owift version` (`-v`, `--version` → `owift 0.1.0 (by olancer)`)
* **추가 옵션:**
  * `-o, --output <path>`: 출력 경로 지정
  * `--app`: `Contents/Info.plist` + `Contents/MacOS/<AppName>` 구조의 macOS `.app` 번들 자동 생성 (`-o X.app` 지정 시 자동 활성화, 터미널 없이 GUI 실행 가능)
  * `-l <lib>` / `--link <lib>`: 외부 C 라이브러리 링크 (`-l<lib>` 전달)
  * `--emit-m <file.m>`: 진입점 Objective-C 소스 파일 저장
  * `--bridge-cache <file.gob>`: BridgeSupport `gob` 캐시 기반 사전 Cocoa API 검증

| 프로파일 | CLI 옵션 | Clang 빌드 플래그 (macOS 10.9 타겟) | 용도 |
| :--- | :--- | :--- | :--- |
| **Debug** | `--debug` *(기본값)* | `-fobjc-arc -g -O0 -mmacosx-version-min=10.9 -fdiagnostics-format=clang -fno-color-diagnostics -framework Cocoa` | LLDB 디버깅 및 `#line` 기반 정확한 크래시/에러 위치 추적 |
| **Release** | `--release` | `-fobjc-arc -O2 -mmacosx-version-min=10.9 -framework Cocoa` (빌드 후 `strip` 실행) | 배포용 최적화 및 경량 실행 바이너리 생성 |