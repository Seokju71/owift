# owift (오위프트) 언어 가이드 & 바이브코딩 레퍼런스

이 문서는 다른 시스템에서 `owift` 프로젝트를 빌드하고, 사람 또는 AI 에이전트가 **바이브코딩(Vibe Coding)** 으로 `.ow` 프로그램을 바로 작성할 수 있도록 언어의 **설계 철학, 실제 구현된 문법, 비지원 기능 및 대체 패턴, 주의사항, CLI 사용법**을 한 곳에 정리한 레퍼런스입니다.

---

## 1. 언어의 설계 철학 (Design Philosophy)

1. **Swift의 간결함 + Objective-C ARC의 실용성**
   - 복잡한 자체 런타임이나 가비지 컬렉터(GC)를 두지 않고, Swift 스타일의 깔끔한 문법을 **예측 가능한 1:1 Objective-C(`.h`/`.m`)** 로 변환한 뒤 Clang의 ARC(`-fobjc-arc`)에 메모리 관리를 완전히 위임합니다.
2. **레거시와 현대를 잇는 네이티브 호환성 (macOS 10.9 Mavericks ~ Monterey+)**
   - 컴파일러 자체는 Go 1.10.x 표준 라이브러리만 사용해 오래된 macOS 10.9 환경에서도 빌드되며, 생성되는 Objective-C 코드는 경량 제네릭 등 10.11+ 문법을 배제해 **macOS 10.9부터 최신 macOS까지** 네이티브 Cocoa 앱을 생성할 수 있습니다.
3. **작고 명확한 핵심 문법 + 탈출구(`@objc { ... }`)**
   - Swift의 모든 복잡한 기능(클로저, 제네릭, 프로토콜 확장 등)을 무리하게 구현하지 않는 대신, Cocoa 프레임워크 호출 규칙을 단순화하고 저수준 API나 블록(`^`)이 필요할 때는 `@objc { ... }` 블록으로 네이티브 Objective-C를 직접 섞어 쓸 수 있게 합니다.
4. **원본 `.ow` 중심의 디버깅 경험**
   - 1차로 프론트엔드 파서가 `panic` 없이 모든 구문 에러를 수집하고, 2차로 모든 문장 앞에 `#line` 전처리기를 삽입해 Clang의 타입/셀렉터 에러도 중간 `.m` 파일이 아닌 **원본 `.ow` 파일과 줄 번호**로 역매핑합니다.

---

## 2. 지원 문법 완전 레퍼런스 (Implemented Syntax)

> 아래 문법은 현재 `owift` 컴파일러에 **실제로 구현되어 테스트를 통과한 문법**입니다.

### 2.1 주석 및 문장 구분
- 한 줄 주석: `// ...`
- 블록 주석: `/* ... */`
- 문장은 줄바꿈 또는 세미콜론(`;`)으로 구분합니다.

### 2.2 임포트 (프레임워크, 다중 `.ow` 유닛, C/Objective-C 헤더)
여러 줄에 걸쳐 `import` 키워드를 자유롭게 반복할 수 있으며, 중복 임포트와 순환 임포트(`a.ow ↔ b.ow`)는 자동으로 처리됩니다.
```swift
import Cocoa              // 시스템 프레임워크 -> #import <Cocoa/Cocoa.h>
import Foundation         // 시스템 프레임워크 -> #import <Foundation/Foundation.h>
import <math.h>           // 시스템 C 헤더     -> #import <math.h> (중복 포함 자동 방지)
import <sqlite3.h>        // 외부 C 라이브러리 헤더 (빌드 시 -l sqlite3 옵션 함께 사용)
import "local_c.h"        // 로컬 C/Obj-C 헤더 -> 현재 .ow 기준 경로 해석 후 #import "..."
import "math_helper.ow"   // 외부 .ow 유닛     -> .h/.m 자동 분할 생성 및 단일 Clang 일괄 링크
```

### 2.3 변수 선언 (`let` / `var`) 및 타입
```swift
let count = 10               // 불변 (NSInteger), 재대입 시 컴파일 에러
var score = 20               // 가변 (NSInteger)
score = score + 5

let pi: Double = 3.14        // 명시적 타입 표기 가능
var flag: Bool = true        // true -> YES, false -> NO
let msg: String = "Hello"    // NSString *
var ptr: Book? = nil         // 옵셔널 표기(?)는 Obj-C 포인터(Book *)로 매핑
```
- **지원 기본 타입:** `Int` (`NSInteger`), `Double`/`Float` (`double`), `Bool` (`BOOL`), `String` (`NSString *`), `Void` (`void`), `id`, `SEL`, `NSRect`, `NSPoint`, `NSSize`, `NSRange`, 사용자 정의 `class` 및 Cocoa 클래스명.

### 2.4 연산자 및 문자열
- **산술/비교/논리/비트:** `+`, `-`, `*`, `/`, `%`, `==`, `!=`, `<`, `>`, `<=`, `>=`, `&&`, `||`, `!`, `|`, `&`
  - 모든 이항 연산식은 C 연산자 우선순위 오작동을 막기 위해 자동으로 괄호 `(a op b)`로 감싸져 출력됩니다.
- **문자열 결합 (`nil` 안전 & 원시 타입 자동 변환):**
  ```swift
  let greeting = "Hello, " + name        // owift_str_concat() 헬퍼로 nil 크래시 방지
  let banner = "Year=" + 2026 + ", ok=" + true  // String + Int/Double/Bool 자동 문자열 변환
  ```
- **문자열 보간 (`${...}`):**
  ```swift
  let summary = "count=${count}, pi=${pi}, greeting=${greeting}"
  // -> [NSString stringWithFormat:@"count=%ld, pi=%f, greeting=%@", ...]
  ```
- **터미널 출력:**
  - `print(expr, ...)` → 날짜/PID 없이 순수 텍스트만 `stdout`에 즉시 출력 (`owift_print` + `fflush(stdout)`)
  - `echo(expr, ...)` → 타임스탬프·프로세스 ID·`Console.app` 시스템 로그가 포함된 `NSLog(...)` 출력 (GUI `.app` 디버깅용)

### 2.5 배열 (`NSArray *` / `NSMutableArray *`)
```swift
let nums = [10, 20, 30]           // NSArray * (원시 숫자는 @(10) 자동 박싱)
let x = nums[0] + 5               // [nums[0] integerValue] 자동 언박싱

var items = ["Mavericks", "Monterey"]  // NSMutableArray * (mutableCopy)
items.addObject("owift")
```
- macOS 10.9 SDK 호환을 위해 경량 제네릭(`NSArray<NSString *> *`)은 절대 생성하지 않습니다.

### 2.6 제어문 (`if`/`else`, 통합 `for`)
`owift`에는 `while` 키워드가 없으며, 모든 반복문은 `for` 하나로 통합됩니다.
```swift
if v < 0 {
    print("negative")
} else if v == 0 {
    print("zero")
} else {
    print("positive")
}

// 1. 조건 반복 (while (i < 10))
var i = 0
for i < 10 {
    i = i + 1
}

// 2. 무한 반복 (while (YES)) + break / continue
for {
    if i <= 0 {
        break
    }
    i = i - 1
    if i % 2 == 0 {
        continue
    }
}

// 3. 컬렉션 순회 (Objective-C Fast Enumeration: for (id item in items))
for item in items {
    print(item)
}
```

### 2.7 함수 (`func`)
모든 함수는 프로토타입이 먼저 생성되므로 선언 순서와 무관하게 상호 호출 및 재귀 호출이 가능합니다.
```swift
func fib(n: Int) -> Int {
    if n <= 1 {
        return n
    }
    return fib(n - 1) + fib(n - 2)
}

func logHeader(title: String) {
    print("=== ${title} ===")
}
```

### 2.8 클래스 (`class`), 프로퍼티 및 ARC (`strong`/`weak`)
2-Pass 코드 생성을 통해 `@class` 전방 선언이 자동 삽입되므로 클래스 간 상호 참조가 가능합니다.
```swift
class Author: NSObject {
    var name: String = "Unknown"     // @property (nonatomic, strong)
    var latestBook: Book? = nil      // 기본값이 있으면 -init 자동 생성

    func summary() -> String {
        return "${self.name} - ${self.latestBook?.title}"
    }
}

class Book: NSObject, NSCoding {     // 첫 항목은 상위 클래스, 이후는 프로토콜 <NSCoding>
    var title: String = "Untitled"
    var pages: Int = 0               // 원시 타입은 (nonatomic, assign)
    weak var author: Author? = nil   // 순환 참조 방지: @property (nonatomic, weak)

    func describe(prefix: String) -> String {
        return "${prefix}: ${self.title} (${self.pages}p)"
    }
}

let a = Author()
a.name = "Ada"
let b = Book()
b.author = a
print(b.describe("Book"))
print(b.author?.name)                // 옵셔널 체이닝 -> [[b author] name]
```

### 2.9 열거형 (`enum`)
```swift
enum State {
    case idle, running, stopped
}
// -> typedef NS_ENUM(NSInteger, State) { StateIdle, StateRunning, StateStopped };
```

### 2.10 Cocoa 프레임워크 호출 및 `Selector`
- **인스턴스 생성 (대문자로 시작하는 호출):**
  - `NSAlert()` → `[[NSAlert alloc] init]`
  - `NSWindow(contentRect: rect, styleMask: mask, backing: NSBackingStoreBuffered, defer: false)` → `[[NSWindow alloc] initWithContentRect:rect styleMask:mask backing:NSBackingStoreBuffered defer:NO]`
- **알려진 Cocoa C 함수 (자동 통과 및 반환 타입 추론):**
  - `NSMakeRect`, `CGRectMake`, `NSMakePoint`, `CGPointMake`, `NSMakeSize`, `CGSizeMake`, `NSMakeRange`, `NSStringFromRect`, `NSStringFromPoint`, `NSStringFromSize`, `NSStringFromClass`, `NSLog`, `NSApplicationMain`
- **셀렉터 리터럴:**
  - `Selector("onClick:")` → `@selector(onClick:)` (타입: `SEL`)

### 2.11 원시 C/Objective-C 탈출구 (`@objc`, `@objc_top`, `@objc(...)`) 및 브릿지 슈가
트랜스파일러가 지원하지 않는 C `struct`, 매크로, C 표준/외부 라이브러리, CoreFoundation 포인터 캐스팅, 블록(`^`) 콜백 등은 3가지 탈출구 문법으로 자연스럽게 섞어 쓸 수 있습니다.

#### ① 전역 정의 블록 (`@objc_top { ... }`)
`main()` 바깥 파일 최상단에 배치되므로 C `struct`, `#define` 매크로, `static` C 헬퍼 함수를 안전하게 선언할 수 있습니다.
```swift
import <math.h>

@objc_top {
    typedef struct {
        int x;
        int y;
    } Point2D;

    static const char *c_label(int empty) {
        return empty ? NULL : "Hello from C";
    }
}
```

#### ② 인라인 표현식 슈가 (`@objc( ... )`)
중괄호 블록 없이 단일 C/Objective-C 표현식 결과를 변수에 바로 대입합니다. (좌변에 명시적 타입 표기 권장)
```swift
let numStr = "2026"
let parsed: Int = @objc(atoi($numStr.cstr))
let root: Double = @objc(sqrt(81.0))
let fromC: String = @objc(@str(c_label(0)))
let fromNull: String = @objc(@str(c_label(1))) // NULL이어도 크래시 없이 "" 반환
```

#### ③ 문장 블록 (`@objc { ... }`) 및 브릿지 슈가 정리
`@objc { ... }`와 `@objc( ... )` 내부에서는 아래 4가지 슈가가 자동으로 동작합니다:

| 슈가 문법 | 변환 결과 | 용도 및 안전성 |
| :--- | :--- | :--- |
| **`$ident`** | `SafeIdent(ident)` (예: `$id` → `_id`) | 현재 스코프 변수/함수/클래스 참조 (미선언 시 컴파일 전 에러) |
| **`$s.cstr`** | `[($s ?: @"") UTF8String]` | `owift` `String` → `nil` 안전한 C `const char *` |
| **`@str(c_ptr)`** | `owift_from_cstr(c_ptr)` | C `const char *` → `NULL` 안전 + 단일 평가 `NSString *` |
| **`$obj.ptr`** | `(__bridge void *)($obj)` | `owift` 객체 → ARC 브릿지 C `void *` 포인터 |

```swift
var id = 77
var dist = 0
let tag = Tag()

@objc {
    Point2D pt = { 3, 4 };
    $dist = (NSInteger)sqrt((double)(pt.x * pt.x + pt.y * pt.y));

    void *raw = $tag.ptr;
    printf("id=%ld, str=%s\n", (long)$id, $numStr.cstr);
}
```
- 주석(`//`, `/* */`)과 문자열(`"..."`, `@"..."`, `'...'`) 내부의 `$`는 치환되지 않으며, 리터럴 `$`가 필요하면 `$$`로 이스케이프합니다.
- 외부 C 라이브러리(예: `sqlite3`, `z`)를 링크할 때는 `import <sqlite3.h>`와 함께 CLI에 `-l sqlite3` 옵션을 전달합니다.

---

## 3. 의도적 비지원 문법 및 대체 패턴 (바이브코딩 필독)

AI 에이전트나 개발자가 일반 Swift 습관대로 아래 문법을 쓰면 파싱 에러가 나므로, 반드시 오른쪽 대체 패턴을 사용하세요.

| 비지원 Swift 문법 | owift 대체 패턴 |
| :--- | :--- |
| `while cond { ... }` | `for cond { ... }` |
| `for i in 0..<10 { ... }` | `var i = 0; for i < 10 { ...; i = i + 1 }` |
| 클로저 `{ (x) in ... }`, `[weak self]` | `Selector("method:")` Target-Action 또는 `@objc { ... }` 블록 |
| `struct`, 제네릭 `<T>`, 함수 오버로딩 | `class` + 동적 `id` 컬렉션 + 고유한 함수명 |
| `if let x = opt`, `guard let` | `if opt != nil { ... }` + 옵셔널 체이닝 `opt?.prop` |
| `try` / `catch` / `throws` | 반환값 확인 또는 `@objc { NSError *err = nil; ... }` |
| `enum` 연관 값 (`case err(String)`) | 단순 정수형 `enum` 또는 `class` |
| `"\(x)"` (Swift 역슬래시 보간) | `"${x}"` (owift 달러 중괄호 보간) |

---

## 4. 실전 주의사항 (Gotchas)

1. **`SafeIdent` 예약어 충돌:**
   - `.ow`에서 `id`, `description`, `class`, `copy`, `init` 같은 이름으로 로컬 변수/프로퍼티를 선언하면 `.m`에서는 `_id`, `_description` 등으로 접두사가 붙습니다.
   - `@objc { ... }` 안에서 해당 변수를 참조할 때는 반드시 **`$id`** 형태로 써야 자동 매핑됩니다.
   - 외부 Cocoa 메서드 호출(`obj.init()`, `arr.copy()`)에는 `SafeIdent`가 적용되지 않으므로 원형 그대로 호출합니다.
2. **`@objc { ... }`와 스코프:**
   - `@objc` 내부에서 새로 선언한 Obj-C 변수는 바깥 `.ow` 스코프에서 보이지 않습니다. 값을 바깥으로 넘길 때는 바깥에 `var result: String = ""`처럼 출력 변수를 먼저 선언해 두고 `@objc` 안에서 `$result = ...;`로 대입하거나, `.ow` 함수(`func`)로 감싸서 `return`하세요.
3. **다중 유닛 임포트 시 `main()` 위치:**
   - 진입점 파일(예: `main.ow`)의 최상위 문장만 `main()`의 `@autoreleasepool` 안에 들어갑니다.
   - 임포트되는 라이브러리 유닛(`.ow`)에는 `func`, `class`, `enum`, `import` 선언만 두세요. (라이브러리 유닛의 최상위 실행문은 실행되지 않습니다.)
4. **생성된 `.m` 코드 직접 확인하기:**
   - 예상치 못한 Clang 에러가 나면 `--emit-m debug.m` 플래그로 변환 결과를 눈으로 확인할 수 있습니다.

---

## 5. 다른 시스템에서의 빌드 및 CLI 사용법

### 5.1 프로젝트 빌드 (별도 `GOPATH`/`go.mod` 설정 불필요)
```bash
# Intel macOS 10.9 Mavericks (Go 1.10.x) ~ macOS 12 Monterey (최신 Go)
make build
make test
make verify FILE=05_cocoa.ow

# Apple Silicon (M1~M4, arm64) 또는 macOS 13+ / Xcode 15+
make build MACOSX_DEPLOYMENT_TARGET=11.0
OWIFT_MACOS_TARGET=11.0 ./bin/owift src/owift/testdata/05_cocoa.ow -o /tmp/app
```

> **참고:** Mavericks(10.9)에서 `owift` 트랜스파일러 자체를 실행하려면, Monterey 등 최신 Go로 빌드한 바이너리를 복사하지 말고 **소스를 Mavericks로 옮겨 Go 1.10.x로 `make build`** 하세요.

### 5.2 `owift` CLI 옵션
```bash
./bin/owift [build|run] <input.ow> [옵션]
./bin/owift version   # 또는 -v, --version -> owift 0.1.0 (by olancer)

# 서브커맨드:
#   build (기본값)             네이티브 실행 파일 또는 .app 번들로 빌드
#   run                        임시 빌드 후 즉시 실행 (--app 함께 지정 가능)
#   version                    버전 및 제작자 정보 출력

# 주요 옵션:
#   -o, --output <path>        출력 경로 (기본값: 입력 파일명, --app 시 <이름>.app)
#   --app                      macOS .app 번들 생성 (터미널 없이 실행 가능, -o X.app 시 자동 활성화)
#   --debug                    디버그 빌드 (-g -O0, 기본값)
#   --release                  릴리스 빌드 (-O2 + strip)
#   -l <lib>, --link <lib>     외부 C 라이브러리 링크 (예: -l sqlite3, -lz)
#   --emit-m <file.m>          진입점의 생성된 Objective-C(.m) 소스 저장
#   --bridge-cache <file.gob>  BridgeSupport gob 캐시 기반 사전 Cocoa API 검증 활성화

# 환경 변수:
#   OWIFT_CC=/usr/bin/clang    사용할 Clang 바이너리 지정 (기본값: /usr/bin/clang 우선)
#   OWIFT_MACOS_TARGET=10.9    -mmacosx-version-min 값 재정의
```

### 5.3 에디터 플러그인 (문법 강조 & 스니펫)
- **VS Code / Antigravity IDE:** `editors/vscode-owift` 폴더를 에디터 확장 폴더(`~/.vscode/extensions/owift-language` 또는 `~/.antigravity/extensions/owift-language`)에 링크 후 Reload Window
- **TextMate (macOS):** `editors/owift.tmbundle`을 Finder에서 더블클릭하여 설치
### 6.1 --app (macOS .app 번들 자동 생성)
--app 옵션을 주거나 출력 경로(-o)가 .app으로 끝나면 Contents/Info.plist와 Contents/MacOS/<앱이름> 구조를 자동으로 생성합니다.
예:
bash
./bin/owift build src/owift/testdata/09_cocoa_window_app.ow --app -o bin/OwiftWindow.app
# 또는 -o 생략 시 현재 폴더에 09_cocoa_window_app.app 생성
./bin/owift src/owift/testdata/09_cocoa_window_app.ow --app
### 6.2 --debug / --release 플래그
--debug (기본값): -fobjc-arc -g -O0 플래그로 빌드해 디버깅 및 정확한 #line 위치 추적에 최적화됩니다. (기존에는 기본값으로만 동작했는데 이번에 --debug 플래그로 명시적 지정도 가능하게 추가했습니다.)
--release: -fobjc-arc -O2 최적화 후 strip을 실행해 경량 배포 바이너리를 생성합니다.
### 6.3 build / run 서브커맨드
기존에는 서브커맨드 없이 빌드만 수행했으나, 이번에 build와 run을 모두 지원하도록 확장했습니다.
owift build <file.ow> [옵션] (또는 서브커맨드 생략 owift <file.ow>): 실행 파일 또는 .app 번들을 생성합니다.
owift run <file.ow> [옵션]: 임시 빌드 후 즉시 실행합니다. (--app과 함께 쓰면 open -W로 .app 번들을 실행하고 종료까지 대기합니다.)