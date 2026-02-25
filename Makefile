.PHONY: build run test lint clean

BINARY_VIGIE=vigil
BINARY_SENTINEL=vigil-sentinel

build:
	go build -o bin/$(BINARY_VIGIE) ./cmd/vigil/
	go build -o bin/$(BINARY_SENTINEL) ./cmd/vigil-sentinel/

run: build
	./bin/$(BINARY_VIGIE) -config config.example.yaml

test:
	go test ./... -v -count=1

lint:
	golangci-lint run ./...

clean:
	rm -rf bin/
