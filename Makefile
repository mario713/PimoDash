GO ?= go
TRACE_SCENARIOS := internal/inky/inkytest/testdata/scenarios.json
TRACE_DIR := internal/inky/inkytest/testdata/traces

GO_LICENSES := github.com/google/go-licenses/v2@v2.0.1

.PHONY: build test vet fmt check generate proto-lint cross run-mock traces traces-check licenses snapshot

build:
	$(GO) build -trimpath -o bin/pimodashd ./cmd/pimodashd

test:
	$(GO) test -race ./...

vet:
	$(GO) vet ./...

fmt:
	gofmt -w cmd internal

check: vet test proto-lint traces-check
	test -z "$$(gofmt -l cmd internal)"

generate:
	buf generate

proto-lint:
	buf lint
	buf format --diff --exit-code

cross:
	CGO_ENABLED=0 GOOS=linux GOARCH=arm64 $(GO) build -trimpath -o bin/pimodashd-linux-arm64 ./cmd/pimodashd
	CGO_ENABLED=0 GOOS=linux GOARCH=arm GOARM=6 $(GO) build -trimpath -o bin/pimodashd-linux-armhf ./cmd/pimodashd

run-mock:
	$(GO) run ./cmd/pimodashd serve --config deploy/config.dev.yaml

traces:
	python3 tools/reftrace/reftrace.py --scenarios $(TRACE_SCENARIOS) --traces $(TRACE_DIR) --write

traces-check:
	python3 tools/reftrace/reftrace.py --scenarios $(TRACE_SCENARIOS) --traces $(TRACE_DIR)

licenses:
	GOBIN=$(CURDIR)/bin $(GO) install $(GO_LICENSES)
	GOOS=linux GOARCH=arm64 bin/go-licenses save ./cmd/pimodashd --save_path=licenses --force --ignore github.com/mario713/pimodash --ignore github.com/golang/freetype
	mkdir -p licenses/github.com/golang/freetype
	cp "$$($(GO) list -m -f '{{.Dir}}' github.com/golang/freetype)/licenses/ftl.txt" licenses/github.com/golang/freetype/LICENSE

snapshot:
	goreleaser release --snapshot --clean --config deploy/.goreleaser.yaml
