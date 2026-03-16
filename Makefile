.PHONY: build run test lint clean

build:
	go build -o bin/matrix-api ./cmd/matrix-api

run:
	go run ./cmd/matrix-api

test:
	go test ./...

lint:
	go vet ./...

clean:
	rm -rf bin/
