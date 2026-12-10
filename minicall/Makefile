.PHONY: fmt build test race cover run clean

fmt:
	go fmt ./...

build:
	mkdir -p bin
	go build -o bin/minicall ./cmd

test:
	go test -v ./...

race:
	go test -race -count=1 ./...

cover:
	go test -coverprofile=coverage.out ./...
	go tool cover -html=coverage.out -o coverage.html

run:
	go run ./cmd "$(Q)"

clean:
	rm -rf bin coverage.out coverage.html