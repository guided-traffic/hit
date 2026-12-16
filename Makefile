VERSION ?= $(shell git describe --tags --always --dirty)
IMAGE   ?= hit:$(VERSION)

# renovate: datasource=go depName=github.com/golangci/golangci-lint/v2
GOLANGCI_LINT_VERSION := v2.16.0

.PHONY: build test lint image

build:
	CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=$(VERSION)" -o bin/hit ./cmd/hit

test:
	go test -race ./...

lint:
	go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(GOLANGCI_LINT_VERSION) run

image:
	docker build --build-arg VERSION=$(VERSION) -t $(IMAGE) .
