.PHONY: test lint build

test:
	go test ./...

lint:
	gofmt -l .
	go vet ./...

build:
	go build -o gkport.exe .
