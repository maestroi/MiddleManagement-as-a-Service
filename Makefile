.PHONY: build run test vet fmt check
build:
	go build -o bin/manager ./cmd/manager
run:
	go run ./cmd/manager --interactive
test:
	go test ./...
vet:
	go vet ./...
fmt:
	gofmt -w cmd internal migrations prompts examples
check: vet test
	go build ./...
