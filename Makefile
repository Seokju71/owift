# owift (오위프트) Makefile
# Go 1.10.x / macOS 10.9 Mavericks 및 macOS 12 Monterey 호환 빌드 자동화

# 현재 작업 디렉터리(프로젝트 루트)를 GOPATH로 자동 지정
GOPATH := $(shell pwd)
export GOPATH

# Go 1.11+ (Monterey 등 최신 Go)에서도 go.mod 없이 GOPATH 모드로 빌드되도록 설정
# (Go 1.10.x에서는 이 환경 변수를 무시하므로 양쪽 모두 호환됨)
export GO111MODULE=off

# Apple 시스템 Clang 우선 사용 (Homebrew LLVM이 PATH를 덮어쓴 환경에서의 SDK/ARC 오류 방지)
ifneq ($(wildcard /usr/bin/clang),)
export CC=/usr/bin/clang
endif

# macOS 10.9 Mavericks 타겟 설정 (필요 시 make MACOSX_DEPLOYMENT_TARGET=12.0 등으로 재정의 가능)
export CGO_ENABLED=1
MACOSX_DEPLOYMENT_TARGET ?= 10.9
export MACOSX_DEPLOYMENT_TARGET

# 경로 및 바이너리 이름 정의
PKG_PATH := owift
BIN_DIR  := $(GOPATH)/bin
BIN_NAME := $(BIN_DIR)/owift
TEST_DIR := $(GOPATH)/src/$(PKG_PATH)/testdata

.PHONY: all build test verify run clean

all: build

# 1. 트랜스파일러 바이너리 빌드
build:
	@mkdir -p $(BIN_DIR)
	@echo "[BUILD] owift 빌드 중 (GOPATH=$(GOPATH), target=macOS $(MACOSX_DEPLOYMENT_TARGET))..."
	go build -v -o $(BIN_NAME) $(PKG_PATH)/cmd/owift
	@echo "[DONE] 빌드 완료: $(BIN_NAME)"

# 2. 전체 단위 테스트 및 통합 테스트 실행
test:
	@echo "[TEST] owift 테스트 스위트 실행 중..."
	go test -v $(PKG_PATH)/...

# 3. 특정 단계(Phase) 테스트 파일 실행 (예: make verify FILE=01_pipeline.ow)
verify: build
	@if [ -z "$(FILE)" ]; then \
		echo "[ERROR] 실행할 테스트 파일을 지정하세요. 예: make verify FILE=01_pipeline.ow"; \
		exit 1; \
	fi
	@echo "[VERIFY] $(FILE) 트랜스파일 및 네이티브 실행 테스트..."
	$(BIN_NAME) $(TEST_DIR)/$(FILE) -o /tmp/owift_verify_bin
	/tmp/owift_verify_bin

# 3-1. 특정 .ow 파일 즉시 실행 (예: make run FILE=11_short_window_app.ow)
run: build
	@if [ -z "$(FILE)" ]; then \
		echo "[ERROR] 실행할 파일을 지정하세요. 예: make run FILE=11_short_window_app.ow"; \
		exit 1; \
	fi
	$(BIN_NAME) run $(TEST_DIR)/$(FILE)

# 4. 빌드 결과물 및 임시 파일 정리
clean:
	@echo "[CLEAN] 빌드 산출물 및 임시 파일 삭제 중..."
	rm -rf $(BIN_DIR)
	rm -rf $(GOPATH)/pkg
	rm -f /tmp/owift_verify_bin /tmp/owift_test_bin owift_out.m
	@echo "[DONE] 정리 완료"
