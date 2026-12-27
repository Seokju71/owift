# Owift 셀프 호스팅 가이드 (`SELF_HOSTING_GUIDE.md`)

- **기준 버전:** `owiftc 0.3.0-selfhosted` (Stage 0 → 1 → 2 → 3 달성, **Go 런타임 의존성 없음**)
- **소스 위치:** [`compiler/owiftc/src/`](../../compiler/owiftc/src/) (총 17개 `.ow` 파일)
- **검증 스크립트:** [`scripts/verify_bootstrap.sh`](../../scripts/verify_bootstrap.sh)
- **관련 문서:** [ROADMAP.md](../ROADMAP.md), [MANUAL.md](MANUAL.md), [CORE_LIBS.md](CORE_LIBS.md)

---

## 1. 개요 및 부트스트랩 구조

`owiftc`는 Owift 자체로 작성된 네이티브 컴파일러입니다. Apple Clang과 macOS Foundation/GCD만 사용해 실행되며, 빌드된 `owiftc` 바이너리에는 Go 런타임이 전혀 포함되지 않습니다.

```mermaid
flowchart LR
    S0["Stage 0: Go owift (bin/owift)"] -->|"./bin/owift build compiler/owiftc"| S1["Stage 1: compiler/owiftc/dist/owiftc"]
    S1 -->|"owiftc build src/main.ow owiftc_s2"| S2["Stage 2: owiftc_s2 (Go 없음)"]
    S2 -->|"owiftc_s2 build src/main.ow owiftc_s3"| S3["Stage 3: owiftc_s3 (자기 컴파일 완료)"]
```

| 단계 | 빌드 도구 | 결과 바이너리 | Go 런타임 필요 여부 |
| :--- | :--- | :--- | :---: |
| **Stage 0** | Go (`make build`) | `bin/owift` | 필요 |
| **Stage 1** | Stage 0 (`./bin/owift build compiler/owiftc`) | `compiler/owiftc/dist/owiftc` | 불필요 |
| **Stage 2** | Stage 1 (`./compiler/owiftc/dist/owiftc build ...`) | `/tmp/owiftc_s2` | 불필요 |
| **Stage 3** | Stage 2 (`/tmp/owiftc_s2 build ...`) | `/tmp/owiftc_s3` | 불필요 |

---

## 2. 자기 컴파일(부트스트랩) 절차

모든 명령은 레포지토리 루트에서 실행합니다.

### 1단계: Stage 0 (Go) → Stage 1 (`owiftc`) 빌드

```bash
export OWIFT_HOME="$(pwd)"

# (필요 시) Go Stage 0 컴파일러 빌드
make build

# Stage 1 네이티브 owiftc 빌드 -> compiler/owiftc/dist/owiftc
./bin/owift build compiler/owiftc
```

- 최소 macOS 버전을 직접 지정하려면 `OWIFT_MACOS_MIN` 환경변수를 함께 지정합니다:
  ```bash
  OWIFT_MACOS_MIN=10.14 ./bin/owift build compiler/owiftc
  ```
- `OWIFT_MACOS_MIN`을 지정하지 않으면 `libarclite_macosx.a` 존재 여부를 확인해 `10.9` 또는 `10.11`로 자동 폴백됩니다.

### 2단계: Stage 1 → Stage 2 (`owiftc`가 자기 자신을 컴파일)

이제부터는 **Go 없이** 네이티브 `owiftc`만 사용합니다.

```bash
./compiler/owiftc/dist/owiftc build compiler/owiftc/src/main.ow /tmp/owiftc_s2
/tmp/owiftc_s2 version
# 출력: owiftc 0.3.0-selfhosted (native, no Go runtime)
```

이 과정에서 `owiftc`는 `main.ow`를 시작으로 총 **14개 모듈**을 자동으로 재귀 수집·검사·코드 생성하고 Apple Clang으로 일괄 링크합니다:

- **컴파일러 모듈 (10개):** `compiler_owiftc_src_main`, `owiftc_{ast,checker,codegen,compiler,diagnostic,lexer,parser,scope,token}`
- **표준 라이브러리 모듈 (4개):** `std_{fs,path,process,strbuf}`

### 3단계: Stage 2 → Stage 3 (완전 자기 컴파일 확인)

방금 만든 Stage 2(`/tmp/owiftc_s2`)로 다시 자기 자신을 컴파일해 Stage 3(`/tmp/owiftc_s3`)를 생성합니다.

```bash
/tmp/owiftc_s2 build compiler/owiftc/src/main.ow /tmp/owiftc_s3
/tmp/owiftc_s3 version
# 출력: owiftc 0.3.0-selfhosted (native, no Go runtime)

/tmp/owiftc_s3 check compiler/owiftc/src/main.ow
# 출력: OK: compiler/owiftc/src/main.ow (0 errors)
```

---

## 3. 자동 검증 및 단위 테스트

### 한 번에 실행하기 (`make selfhost`)

레포 루트에서 아래 한 줄로 Stage 0 → 1 → 2 → 3 전체 빌드, `verify_bootstrap.sh` 고정점 검증, `version`/`check` 확인을 한 번에 실행할 수 있습니다.

```bash
make selfhost
```

> 결과 바이너리는 `compiler/owiftc/dist/owiftc` (Stage 1), `.owiftc-build/owiftc_s2` (Stage 2), `.owiftc-build/owiftc_s3` (Stage 3)에 생성됩니다. `make clean`으로 정리할 수 있습니다.

### 한 번에 부트스트랩 검증 (`verify_bootstrap.sh`)

Stage 1 빌드, 버전 및 `otool -l` 최소 macOS 버전(`LC_VERSION_MIN_MACOSX` / `LC_BUILD_VERSION`) 확인, `bootstrap_kernel.ow`의 `s2 == s3` 바이트 동일성 비교, Clang 컴파일 및 실행 확인을 한 번에 수행합니다.

```bash
./scripts/verify_bootstrap.sh
```

### 컴파일러 단위 테스트 (14개)

```bash
OWIFT_HOME="$(pwd)" ./bin/owift test compiler/owiftc
```

포함된 테스트 스위트:
- `lexer_test.ow`: 문자 코드(`charCodeAt`), `StringBuilder`, 골든 토큰, 숫자/문자열/`@` 지시자
- `phase2_test.ow`: `owift.toml` 경량 파싱, `importDecl` + `fnDecl` 파싱
- `phase3_test.ow`: 버전 비교, `bridge` 메서드 해석 및 버전 가드
- `phase4_test.ow`: 모듈 이름 정규화(`derive_module_name`, `@`/공백 치환), 정의/미정의 식별자 검사
- `phase5_test.ow`: 헤더/소스 생성, 매개변수/`if`/`while`/우선순위, `enum`/`switch`/`class`/`[T]`, `Dict`/`Set`/`if let`/`guard let`/`${...}`, `for-in`/`import`

### 자기 소스 전체 정적 검사 (17/17)

```bash
for f in compiler/owiftc/src/*.ow; do
    ./compiler/owiftc/dist/owiftc check "$f"
done
```

---

## 4. `owiftc` CLI 사용법

```text
owiftc version                  # 버전 출력 (0.3.0-selfhosted)
owiftc check <file.ow>          # 파싱 + 의미 검사 (Clang 호출 없음)
owiftc emit  <file.ow> <dir>    # 생성된 <module>.{h,m}를 지정 디렉터리에 저장
owiftc build <file.ow> [output] # 단일/멀티모듈 네이티브 바이너리 빌드 (기본: a.out)
owiftc run   <file.ow>          # .owiftc-build/run_bin 빌드 후 즉시 실행
```

예시:

```bash
./compiler/owiftc/dist/owiftc check my_app.ow
./compiler/owiftc/dist/owiftc build my_app.ow ./my_app
./compiler/owiftc/dist/owiftc run my_app.ow
```

---

## 5. 환경변수 및 중간 산출물

| 항목 | 설명 |
| :--- | :--- |
| `OWIFT_HOME` | `import std.*` 해석 시 `libs/core/std/src/<name>.ow`를 찾는 기준 루트 경로 (미지정 시 `.`) |
| `OWIFT_MACOS_MIN` | 생성되는 바이너리의 `-mmacosx-version-min` 값 덮어쓰기 (미지정 시 `libarclite` 유무에 따라 `10.9` / `10.11`, `arm64`는 `11.0` 자동 적용) |
| `OWIFT_ARCH` | 생성되는 바이너리의 `-arch` 값 덮어쓰기 (`x86_64`, `arm64`, `universal` 지원; `universal`은 `lipo -create`로 결합) |
| `OWIFT_CLANG` | 사용할 Clang 경로 지정 (미지정 시 `/usr/bin/clang`) |
| `.owiftc-build/` | `owiftc build` / `owiftc run` 실행 시 생성되는 중간 `.h`/`.m` 및 `run_bin` 저장 경로 |
| `compiler/owiftc/dist/owiftc` | Stage 0(`./bin/owift build compiler/owiftc`)으로 빌드된 Stage 1 바이너리 (Git 추적 제외) |

---

## 6. `compiler/owiftc/src/` 모듈 구성

| 파일 | 역할 |
| :--- | :--- |
| `token.ow` | `TokenKind`, 키워드 테이블, `Pos`, `Token` |
| `diagnostic.ow` | `Diag`, `Bag` 진단 수집 및 `file:line:col` 포매팅 |
| `lexer.ow` | 문자 스캐너, `@objc { ... }` / `@c { ... }` `rawBlock` 토큰화 |
| `ast.ow` | `NodeKind`(35종) 및 `AstNode` 정의 |
| `parser.ow` | 재귀 하강 + 우선순위 파서 (`fn`, `enum`, `class`, `deinit`, `extern "C"`, `switch`, `if let`, `guard let`, `for-in`, `Dict`/`Set`/`[T]`, 튜플, `as`, `??`, 명명된 호출 인자, `import`) |
| `config.ow` | 경량 `owift.toml` 파서 |
| `bridge.ow` | 경량 `builtins` 테이블 및 버전 가드 |
| `scope.ow` | 스코프 스택 및 `derive_module_name` (`@`/공백 → `_`) |
| `checker.ow` | 선언·스코프·중복·`break`/`continue`/`_` discard 검사 |
| `codegen.ow` | `StringBuilder` 기반 `.h`/`.m` 생성, `${...}` 재귀 파싱(`parser.parse`), `_ow_str_eq`, `fieldTypes`/`objVars` 추론, `std.fs`/`args()` 브리지, `@objc`/`extern "C"`/`deinit` 출력 |
| `compiler.ow` | `compile_units()` 멀티모듈 `.h`/`.m` 저장 및 Clang(`-fobjc-arc -ferror-limit=20`) 호출 |
| `main.ow` | `owiftc` CLI, `owiftc.*`/`std.*` 경로 해석, 재귀 의존성 수집(`BuildState`) |
| `*_test.ow` | `lexer_test`, `phase2_test`, `phase3_test`, `phase4_test`, `phase5_test` (총 14개 테스트) |

---

## 7. 주의 사항 및 Go Stage 0과의 역할 분담

- **대량 `stderr` 데드락 해결:** `libs/core/std/src/process.ow`의 `std.process.run()`은 `dispatch_async` + `dispatch_semaphore`로 `stderr`를 병렬 드레인하도록 수정되어 있어, Clang이 64KB 이상의 경고를 출력해도 멈추지 않습니다.
- **병행 운영:** `owiftfmt`, `owift lsp`, `.app` 번들러, `.bridgesupport` XML 파서, 전체 제네릭 단형화는 Go Stage 0(`bin/owift`)이 계속 담당합니다. `owiftc`는 핵심 컴파일 파이프라인(`lex → parse → check → codegen → clang`)과 **Go 런타임 없는 네이티브 실행**을 목표로 합니다.
