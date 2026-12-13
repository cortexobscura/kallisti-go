.PHONY: check fmt fmt-check test race vet lint build audit contract
check: fmt-check vet lint test race build
fmt:
	gofmt -w *.go testdata/*.go
fmt-check:
	@test -z "$$(gofmt -l *.go testdata/*.go)" || (gofmt -l *.go testdata/*.go && exit 1)
test:
	go test -cover ./...
race:
	go test -race ./...
vet:
	go vet ./...
lint:
	golangci-lint run ./...
build:
	go build ./...
audit:
	govulncheck ./...
contract:
	sh testdata/check.sh "$(SERVER)"
