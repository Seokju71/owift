# owift (오위프트) Makefile
# Go 1.10.x 및 macOS 10.9 Mavericks 호환 빌드 자동화

# 현재 작업 디렉터리(안티그래비티 IDE 루트 폴더)를 GOPATH로 자동 지정
GOPATH := $(shell pwd)
export GOPATH

# macOS 10.9 Mavericks 타겟 설정
export CGO_ENABLED=1
export MACOSX_DEPLOYMENT_TARGET=10.9

# 경로 및 바이너리 이름 정의
PKG_PATH := owift
BIN_DIR  := $(GOPATH)/bin
BIN_NAME := $(BIN_DIR)/owift
TEST_DIR := $(GOPATH)/src/$(PKG_PATH)/testdata

.PHONY: all build test verify clean

all: build

# 1. 트랜스파일러 바이너리 빌드
build:
	@mkdir -p $(BIN_DIR)
	@echo "[BUILD] Go 1.10.x / macOS 10.9 타겟으로 owift 빌드 중..."
	go build -v -o $(BIN_NAME) $(PKG_PATH)/cmd/owift
	@echo "[DONE] 빌드 완료: $(BIN_NAME)"

# 2. 전체 단위 테스트 및 통합 테스트 실행
test:
	@echo "[TEST] Go 1.10.x 테스트 스위트 실행 중..."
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

# 4. 빌드 결과물 및 임시 파일 정리
clean:
	@echo "[CLEAN] 빌드 산출물 및 임시 파일 삭제 중..."
	rm -rf $(BIN_DIR)
	rm -rf $(GOPATH)/pkg
	rm -f /tmp/owift_verify_bin /tmp/owift_test_bin owift_out.m
	@echo "[DONE] 정리 완료"