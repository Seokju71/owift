.PHONY: build install test spikes clean

build:
	mkdir -p bin
	go build -o bin/owift ./cmd/owift

install: build
	./bin/owift install

test:
	go test -v ./...

spikes:
	./testdata/spikes/verify_spikes.sh

clean:
	rm -rf bin .owift-build
