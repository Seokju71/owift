# owift (오위프트) 트랜스파일러 단계별 개발 로드맵

본 문서는 **Go 1.10.x** 및 **macOS 10.9 Mavericks** 환경 제약을 준수하여 `owift` 트랜스파일러를 바닥부터 완성하기 위한 6단계 구현 로드맵 및 마일스톤 정의서입니다. 안티그래비티(Antigravity) 및 개발 에이전트는 각 Phase의 **완료 검증 기준(Definition of Done)**을 충족한 뒤 다음 단계로 진행해야 합니다.

---

## 0. 표준 프로젝트 디렉터리 구조 (`$GOPATH` 레이아웃)

Go 1.10.x는 Go Modules(`go.mod`)를 지원하지 않으므로, `$GOPATH/src/owift` 아래에 역할별로 패키지를 분리하여 구성합니다.

```text
$GOPATH/src/owift/
├── cmd/
│   └── owift/
│       └── main.go              # CLI 진입점, 플래그 파싱, 전체 파이프라인 제어
├── pkg/
│   ├── token/
│   │   └── token.go             # 토큰 타입(TokenType) 및 위치 정보(File, Line, Col)
│   ├── lexer/
│   │   └── lexer.go             # 소스 텍스트를 토큰 스트림으로 분해하는 스캐너
│   ├── ast/
│   │   └── ast.go               # 추상 구문 트리(AST) 인터페이스 및 노드 구조체
│   ├── parser/
│   │   └── parser.go            # 재귀 하강 + 프랫 파서 및 1차 문법 에러 수집기
│   ├── codegen/
│   │   └── objc_gen.go          # 2-Pass Objective-C(.m) 코드 생성 및 #line 삽입
│   ├── compiler/
│   │   └── clang.go             # exec.Command 기반 Clang 호출 및 2차 에러 파서
│   └── bridge/                  # [Phase 6] BridgeSupport XML 파싱 및 gob 캐시
│       └── xml_loader.go
└── testdata/                    # 단계별 통합 테스트용 .ow 샘플 파일
    ├── 01_hello.ow
    ├── 02_control.ow
    ├── 03_classes.ow
    └── 04_cocoa_window.ow
```

---

## 1. 6단계 구현 로드맵 (Implementation Phases)

한 번에 모든 문법을 구현하지 않고, **실행 가능한 최소 파이프라인(MVP)을 먼저 관통시킨 후 문법과 기능을 점진적으로 확장**합니다.

| 단계 | 목표 및 핵심 구현 내용 | 대상 패키지 | 완료 검증 기준 (Definition of Done) |
| :--- | :--- | :--- | :--- |
| **Phase 1**<br>파이프라인 뼈대 | CLI 인자 처리, 더미 Objective-C(`.m`) 템플릿 생성 및 `clang` 컴파일 실행 통로 구축 | `cmd/owift`<br>`pkg/compiler` | `owift 01_hello.ow -o hello` 실행 후 `./hello` 터미널 실행 및 종료 코드 `0` 확인 |
| **Phase 2**<br>렉서 & 기본 식 | 토큰 정의(줄/칸 추적 포함), 숫자/문자열 리터럴, 변수(`var`/`let`), 사칙연산 파싱 및 `NSLog` 변환 | `pkg/token`<br>`pkg/lexer`<br>`pkg/ast`<br>`pkg/parser` | 변수 선언과 수식 계산 결과를 macOS 10.9 터미널에 `NSLog`로 출력 성공 |
| **Phase 3**<br>제어문 & 함수 | `if`/`else`, `while`/`for` 루프, 사용자 정의 `func` 선언 및 호출 변환 구현 | `pkg/parser`<br>`pkg/codegen` | 재귀 함수(예: 피보나치 수열)가 포함된 `.ow` 파일을 변환 및 정상 실행 |
| **Phase 4**<br>클래스 & ARC 연동 | `class` 문법을 `@interface`/`@implementation`으로 분리 생성 (`@class` 전방 선언 포함) | `pkg/parser`<br>`pkg/codegen` | 두 클래스가 서로를 프로퍼티로 참조하는 코드를 Clang 컴파일 에러 없이 빌드 |
| **Phase 5**<br>Cocoa 프레임워크 호출 | `import Cocoa` 처리, Swift 스타일 메서드 체이닝을 Objective-C 셀렉터(`[obj msg:arg]`)로 변환 | `pkg/codegen` | **Cocoa `NSWindow` 및 `NSAlert`를 띄우는 네이티브 GUI 앱 생성 및 실행 성공** |
| **Phase 6**<br>에러 역매핑 & XML 사전 | `#line` 전처리기 지시어 정밀 삽입 및 `BridgeSupport` XML + `gob` 캐싱 도입 (하이브리드 2단계) | `pkg/codegen`<br>`pkg/bridge` | 오타 발생 시 `.m`이 아닌 원본 `.ow` 줄 번호로 에러 출력 및 사전 검증 동작 |

---

## 2. 단계별 핵심 설계 및 구현 상세

### Phase 1: 컴파일 드라이버 및 Clang 백엔드 (`pkg/compiler/clang.go`)
가장 먼저 **Go $\rightarrow$ `.m` 파일 출력 $\rightarrow$ `clang` 빌드**의 자동화 파이프라인을 구축합니다.
* **Go 1.10.x 파일 I/O 규칙:** `os.WriteFile` 대신 반드시 `io/ioutil.WriteFile`을 사용합니다.
* **macOS 10.9 Mavericks 필수 빌드 플래그:**
  ```go
  args := []string{
      "-fobjc-arc",
      "-mmacosx-version-min=10.9",
      "-fdiagnostics-format=clang",
      "-fno-color-diagnostics",
      "-framework", "Cocoa",
      tempMFile,
      "-o", outputPath,
  }
  ```

### Phase 2 ~ 3: 렉서 및 재귀 하강/프랫 파서 (`pkg/lexer`, `pkg/parser`)
외부 파서 생성기(Yacc, ANTLR 등) 의존성을 배제하고 **순수 Go 표준 라이브러리만으로 작성**하여 Go 1.10.x 빌드 호환성을 극대화합니다.
* **소스 위치 메타데이터:** 모든 `token.Token` 구조체는 `File`, `Line`, `Column` 필드를 반드시 포함하여 에러 리포팅에 활용합니다.
* **프랫 파싱(Pratt Parsing):** 연산자 우선순위(`1 + 2 * 3`)와 후위 체이닝(`obj.prop.method()`)을 간결하게 처리하기 위해 프랫 파싱 패턴을 적용합니다.

### Phase 4: 2-Pass 코드 생성기 (`pkg/codegen/objc_gen.go`)
Objective-C는 위에서 아래로 순차 컴파일되므로, 클래스 간 상호 참조(Circular Reference)로 인한 컴파일 에러를 방지하기 위해 AST를 **2번 순회(2-Pass)**하여 `bytes.Buffer`에 코드를 조립합니다.

1. **Pass 1 (선언부 출력):** AST 전체에서 `class` 선언을 수집해 파일 상단에 `@class ClassA, ClassB;` 전방 선언을 출력하고, 이어서 모든 `@interface ... @end` 블록을 배치합니다.
2. **Pass 2 (구현부 출력):** 선언부 아래에 모든 `@implementation ... @end` 블록과 `owift_main()` 진입 함수를 배치합니다.

### Phase 5: Swift-to-Objective-C 셀렉터 매핑 규칙 (`pkg/codegen`)
시스템 헤더를 직접 파싱하지 않는 대신, 일관된 문법 규칙에 따라 호출식을 변환합니다.

* **인스턴스 생성 (대문자로 시작하는 호출):**
  * `NSWindow(contentRect: r, styleMask: m)` $\rightarrow$ `[[NSWindow alloc] initWithContentRect:r styleMask:m]`
  * `NSAlert()` $\rightarrow$ `[[NSAlert alloc] init]`
* **메서드 및 프로퍼티 접근:**
  * 인자 없는 메서드: `win.center()` $\rightarrow$ `[win center]`
  * 프로퍼티 대입: `win.title = "Mavericks"` $\rightarrow$ `[win setTitle:@"Mavericks"]`
  * 레이블 포함 다중 인자: `arr.insert(item, at: 0)` $\rightarrow$ `[arr insert:item at:0]`

### Phase 6: 2중 에러 리포팅 및 BridgeSupport 고도화 (`pkg/bridge`)
* **1차 방어선 (프론트엔드 문법 에러):** 파서가 구문 오류를 만나면 즉시 종료(`panic`)하지 않고 `[]CompileError` 슬라이스에 오류를 수집한 뒤 다음 구문 경계(줄바꿈/세미콜론)까지 건너뛰어(Synchronization) 다수의 에러를 한 번에 출력합니다.
* **2차 방어선 (`#line` 전처리기 역매핑):** `objc_gen.go`가 각 문장(Statement)을 출력하기 직전 `#line <Line> "<Filename>"`을 삽입하여, Clang이 반환하는 타입/심볼 오류의 줄 번호가 원본 `.ow` 파일을 가리키도록 합니다.
* **하이브리드 2단계 확장:** macOS 10.9 내장 `.bridgesupport` XML을 `encoding/xml`로 파싱하고 `encoding/gob` 바이너리 캐시(`cocoa_10_9.gob`)로 저장하여 컴파일 전 단계 API 검증을 수행합니다.

---

## 3. 에이전트 코드 작성 시 필수 체크리스트

새로운 패키지나 함수를 구현할 때마다 아래 5가지 기준을 검증하십시오.

- [ ] **Go 1.10.x 문법 준수:** `ioutil.ReadFile`/`WriteFile` 사용, `fmt.Errorf`에 `%v` 포맷터 사용, `// +build darwin` 빌드 태그 적용
- [ ] **문자열 버퍼링:** 코드 생성기에서 문자열 결합 시 `strings.Builder` 대신 `bytes.Buffer` 사용
- [ ] **ARC 메모리 규칙:** 문자열 리터럴 앞에 `@` 접두사(`@"..."`) 부여, 진입점 `@autoreleasepool { ... }` 래핑
- [ ] **10.9 SDK 호환성:** 생성되는 Objective-C 코드에 경량 제네릭(`NSArray<NSString *> *`) 문법 출력 금지
- [ ] **에러 추적성:** 모든 AST 노드에 `token.Position`을 연결하고, 코드 생성 시 `#line` 지시어 누락 방지