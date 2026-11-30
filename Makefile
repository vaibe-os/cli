.PHONY: build test

build:
	go build -o bin/vaibe ./cmd

test:
	go test ./...
