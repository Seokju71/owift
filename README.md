# owift 
## ( swift lang like Objective-C transpiler )
Objective-C로 트랜스파일 해주는 Swift 와 비슷한 문법의 트랜스파일러.

make clean
make build


## 현재 

단위 테스트: clang_test.go TestBuildArgsDebug가 -mmacosx-version-min=10.9 문자열이 포함되는지 검사하고 있으므로, DefaultMacOSTarget을 변경하면 이 테스트의 기대값도 같이 수정해야 make test가 통과합니다.
Makefile (Go/CGO 빌드용): Makefile MACOSX_DEPLOYMENT_TARGET ?= 10.9는 owift Go 바이너리 자체를 빌드할 때 CGO 등에 적용되는 환경 변수입니다. 필요 시 이 값도 맞출 수 있습니다.

## NOTE

export OWIFT_MACOS_TARGET=XX.0 으로 ~/.zshrc 나 ~/.bashrc 에 저장해도 되고
따로 지정해도 된다.
소스파일의 clang.go 에 const DefaultMacOSTarget = "10.14"을 고쳐도 된다.
원래 10.9가 지원되도록 만들었다. 

코드 자체를 수정하지 않고 실행 시점에만 타겟을 올리고 싶다면, clang.go의 resolveTargetVersion과 main.go가 모두 OWIFT_MACOS_TARGET 환경 변수를 우선 읽도록 구현되어 있으므로 환경 변수로 덮어쓸 수도 있습니다. (단, AGENTS.md 규칙상 기본 타겟 사양은 macOS 10.9입니다.)

1. 터미널에서 일회성 / 현재 세션에만 적용할 때

명령어를 실행할 때 앞에 붙이거나 export로 지정합니다. (예: 10.11 또는 13.0)

bash
### 해당 명령어 1회만 적용
OWIFT_MACOS_TARGET=13.0 ./bin/owift src/owift/testdata/01_pipeline.ow -o /tmp/out
### make와 함께 사용
OWIFT_MACOS_TARGET=13.0 make verify FILE=01_pipeline.ow
### 현재 열려 있는 터미널 세션 전체에 적용
export OWIFT_MACOS_TARGET=13.0
