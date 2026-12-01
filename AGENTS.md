# Antigravity Agent Development Protocol for `owift`

이 프로젝트는 Swift 스타일의 고수준 문법을 Objective-C(`.m`)로 변환하는 트랜스파일러 owift(오위프트)입니다.
AI 에이전트는 모든 작업 시 `owift_architecture_spec.md`와 `owift_development_roadmap.md`를 참조하며, 아래의 **기술 제약 조건**, **디렉터리 구조**, **단계별 검증 프로토콜**을 엄격히 준수해야 합니다.

## 1. 작업 공간 및 디렉터리 레이아웃 (Workspace Layout)

본 프로젝트는 현재 루트 디렉터리를 독립적인 `GOPATH`로 사용하며, 모든 빌드와 테스트는 루트의 `Makefile`을 통해 수행합니다.

```text
<프로젝트_루트>/                     <-- GOPATH 기준점 (make 실행 위치)
├── AGENTS.md                        <-- 에이전트 행동 지침서
├── Makefile                         <-- GOPATH 자동 설정 및 빌드/검증 스크립트
├── owift_architecture_spec.md       <-- 아키텍처 및 기술 제약 명세
├── owift_development_roadmap.md     <-- 6단계 개발 로드맵
├── bin/                             <-- 빌드된 owift 바이너리 출력 위치
└── src/
    └── owift/                       <-- Go 1.10.x 소스 코드 루트
        ├── cmd/
        │   └── owift/
        │       └── main.go          <-- CLI 진입점
        ├── pkg/
        │   ├── token/
        │   ├── lexer/
        │   ├── ast/
        │   ├── parser/
        │   ├── codegen/
        │   ├── compiler/
        │   └── bridge/
        └── testdata/                <-- 단계별 검증용 .ow 샘플 파일
            ├── 01_pipeline.ow
            ├── 02_vars.ow
            ├── 03_func.ow
            ├── 04_class.ow
            ├── 05_cocoa.ow
            └── 06_error.ow
```

## 2. 절대 기술 제약 조건 (Hard Constraints)

### 2.1 Go 1.10.x 호환성 규칙

* **패키지 경로 및 모듈:** Go Modules(`go.mod`)를 절대 생성하지 않으며, 모든 내부 패키지는 `import "owift/pkg/..."` 형태로 참조합니다.
* **표준 라이브러리 제한:** Go 1.11+ 이후 도입된 API 사용을 금지합니다.
  * 파일 입출력: `os.ReadFile`, `os.WriteFile` 대신 **`io/ioutil.ReadFile`**, `io/ioutil.WriteFile`을 사용합니다.
  * 문자열 조립: `strings.Builder` 대신 `bytes.Buffer`를 사용합니다.
  * 에러 처리: `fmt.Errorf`의 `%w` 래핑 대신 `%v`를 사용하며, 파서 에러는 `panic` 대신 `[]CompileError` 슬라이스로 수집합니다.
* **빌드 태그:** 플랫폼 종속 코드 상단에는 `//go:build darwin` 대신 구형 구문인 **`// +build darwin`**(아래 빈 줄 필수)을 사용합니다.

### 2.2 macOS 10.9 Mavericks (`x86_64`) 타겟 규칙

* **트랜스파일러 빌드:** `MACOSX_DEPLOYMENT_TARGET=10.9` 환경 변수를 적용합니다 (`Makefile`에 내장됨).
* **Objective-C 출력 및 컴파일:**
  * Clang 호출 시 반드시 `-fobjc-arc -mmacosx-version-min=10.9 -framework Cocoa` 플래그를 포함합니다.
  * 생성되는 `.m` 코드에 Xcode 7(macOS 10.11) 이후 도입된 **경량 제네릭(`NSArray<NSString *> *`) 문법을 절대 출력하지 않으며**, 일반 포인터(`NSArray *`)로 생성합니다.
  * 진입점(`main`) 및 스레드 루트는 반드시 `@autoreleasepool { ... }`로 감싸 ARC 메모리 관리를 보장합니다.
  * 문장(Statement) 생성 직전 `#line <줄번호> "<원본파일명>"` 지시어를 삽입하여 Clang 에러가 원본 `.ow` 위치를 가리키도록 합니다.

## 3. 단계별 검증 프로토콜 (Strict Step-by-Step Protocol)

에이전트는 한 번에 전체 기능을 구현하지 않고, 반드시 **1개 Phase씩 구현** $\rightarrow$ **Makefile 기반 검증** $\rightarrow$ **사용자 승인 대기**의 사이클을 거쳐야 합니다.

### Step 1: 단일 단계 집중 (Single-Phase Focus)

* 사용자가 명시적으로 지시한 **단 하나의 Phase**(예: Phase 1)만 구현합니다.
* 현재 Phase의 검증이 완료되기 전까지 다음 Phase의 코드를 미리 작성하거나 선행 구현하지 마세요.

### Step 2: 마일스톤 테스트 프로그램 우선 작성 (Test-First)

* 각 Phase 구현 시 `src/owift/testdata/` 디렉터리에 해당 단계의 기능을 검증하는 최소 실행 단위 `.ow` 테스트 파일을 반드시 함께 작성합니다.
  * **Phase 1:** `src/owift/testdata/01_pipeline.ow` (빈 파일/주석 처리 및 더미 `.m` 컴파일 통과)
  * **Phase 2:** `src/owift/testdata/02_vars.ow` (`let`/`var` 선언, 사칙연산, 터미널 출력 검증)
  * **Phase 3:** `src/owift/testdata/03_func.ow` (`if/else`, 반복문, `func` 정의 및 재귀 호출 검증)
  * **Phase 4:** `src/owift/testdata/04_class.ow` (`class` 정의, `@class` 전방 선언, 프로퍼티/메서드 호출 검증)
  * **Phase 5:** `src/owift/testdata/05_cocoa.ow` (`import Cocoa`, `NSString`/`NSAlert` 또는 `NSWindow` 호출 검증)
  * **Phase 6:** `src/owift/testdata/06_error.ow` (의도적 오타 포함 시 `#line` 매핑을 통한 원본 `.ow` 줄 번호 에러 출력 검증)

### Step 3: Makefile 기반 자동 빌드 및 실행 검증 (Mandatory Verification)

코드 작성을 마친 후, 에이전트는 터미널 도구를 사용해 직접 `go build`를 호출하지 말고 반드시 `Makefile` 명령어를 순서대로 실행하여 검증해야 합니다.

```bash
# 1. Go 1.10.x 단위 테스트 통과 확인
make test

# 2. 현재 Phase의 테스트 샘플 빌드, 트랜스파일 및 네이티브 바이너리 실행
make verify FILE=<현재_phase_테스트파일.ow>
```

### Step 4: 결과 보고 및 사용자 승인 대기 (Checkpoint)

* 터미널 실행 로그(`make test` 및 `make verify`의 컴파일 성공 여부와 실제 바이너리 표준 출력 결과)를 사용자에게 명확히 보고합니다.
* 만약 컴파일 에러나 기대값 불일치가 발생하면 즉시 수정하고 Step 3을 재실행합니다.
* 모든 검증이 통과하면 다음 Phase로 넘어갈지 **사용자의 확인을 기다린 후 대기**합니다.