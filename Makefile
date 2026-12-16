VERSION ?= $(shell git describe --tags --always --dirty)
IMAGE   ?= hit:$(VERSION)

GOLANGCI_LINT_VERSION := v2.16.0

# Supported GitLab minors whose Gitaly image is published.
GITALY_VERSIONS := v19.5.11 v19.6.4

.PHONY: build test lint licences compat image

build:
	CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=$(VERSION)" -o bin/hit ./cmd/hit

test:
	go test -race ./...

lint:
	go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(GOLANGCI_LINT_VERSION) run

# Nothing from GitLab's ee/ directory may end up in hit.
licences:
	! go list -deps ./... | grep '^gitlab.com/gitlab-org/gitaly/v[0-9]*/ee'

compat:
	for version in $(GITALY_VERSIONS); do ./hack/compat.sh $$version || exit 1; done

image:
	docker build --build-arg VERSION=$(VERSION) -t $(IMAGE) .
