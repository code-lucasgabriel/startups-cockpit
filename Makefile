.PHONY: all build test race cover vet fmt fmt-check lint ci

all: ci

build:
	go build -o bin/cockpit ./cmd/cockpit

test:
	go test ./...

race:
	go test -race ./...

cover:
	go test -coverprofile=coverage.out ./...
	go tool cover -func=coverage.out | tail -1

vet:
	go vet ./...

fmt:
	gofmt -w .

fmt-check:
	@out=$$(gofmt -l $$(git ls-files '*.go')); if [ -n "$$out" ]; then echo "gofmt needed:"; echo "$$out"; exit 1; fi

lint:
	go run honnef.co/go/tools/cmd/staticcheck@latest ./...

ci: fmt-check vet lint race build
