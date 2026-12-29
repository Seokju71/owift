.PHONY: build install pkg test spikes selfhost docs clean

build:
	mkdir -p bin
	go build -o bin/owift ./cmd/owift

install: build
	./bin/owift install

pkg:
	./scripts/build_pkg.sh

test:
	go test -v ./...

spikes:
	./testdata/spikes/verify_spikes.sh

selfhost: build
	OWIFT_HOME="$(CURDIR)" ./scripts/verify_bootstrap.sh
	OWIFT_HOME="$(CURDIR)" ./compiler/owiftc/dist/owiftc build compiler/owiftc/src/main.ow .owiftc-build/owiftc_s2
	.owiftc-build/owiftc_s2 version
	OWIFT_HOME="$(CURDIR)" .owiftc-build/owiftc_s2 build compiler/owiftc/src/main.ow .owiftc-build/owiftc_s3
	.owiftc-build/owiftc_s3 version
	OWIFT_HOME="$(CURDIR)" .owiftc-build/owiftc_s3 check compiler/owiftc/src/main.ow
	@echo "=== PASS: Full self-hosting (Stage 0 -> 1 -> 2 -> 3) ==="

docs:
	python3 ./scripts/gen_lib_docs.py

clean:
	rm -rf bin .owift-build .owiftc-build compiler/owiftc/dist
