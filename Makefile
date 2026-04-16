.PHONY: build test lint vet install clean

build:
	go build -o greenkeeper ./cmd/greenkeeper

install:
	go install ./cmd/greenkeeper

test:
	go test -race -count=1 ./...

vet:
	go vet ./...

lint:
	golangci-lint run ./...

check: vet lint test

clean:
	rm -f greenkeeper
	go clean -cache -testcache
