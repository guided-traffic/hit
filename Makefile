VERSION ?= $(shell git describe --tags --always --dirty)
IMAGE   ?= hit:$(VERSION)

# renovate: datasource=go depName=github.com/golangci/golangci-lint/v2
GOLANGCI_LINT_VERSION := v2.16.0
# renovate: datasource=go depName=golang.org/x/vuln
GOVULNCHECK_VERSION   := v1.11.0
# renovate: datasource=go depName=github.com/zricethezav/gitleaks/v8
GITLEAKS_VERSION      := v8.30.1
# renovate: datasource=go depName=github.com/rhysd/actionlint
ACTIONLINT_VERSION    := v1.7.12

TRIVY_IMAGE  := ghcr.io/aquasecurity/trivy:0.77.0@sha256:6c905f47039ccead7e05e9c452b9a880e02d5a410d7eb6b70fa71fd9f7f54a36
ZIZMOR_IMAGE := ghcr.io/zizmorcore/zizmor:1.33.1@sha256:ecd3ffe6158de1322e05a044ed43749bee12b1dccb7e1a7859bc6ac4b2a1c516
ALPINE_IMAGE := mirror.gcr.io/library/alpine:3.25@sha256:deacde40308b959536d03736c06b3d40e090189155a25fe244ec5c606cf9dc2e

IN_SOURCE  := docker run --rm -v $(CURDIR):/src:ro -w /src
TRIVY_ARGS := --scanners vuln,secret,misconfig --severity HIGH,CRITICAL --ignore-unfixed --exit-code 1

# Supported GitLab minors whose Gitaly image is published.
GITALY_VERSIONS := v19.5.11 v19.6.4

.PHONY: build test lint licences vuln secrets workflows compat image image-check image-tar scan malware release-check

build:
	CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=$(VERSION)" -o bin/hit ./cmd/hit

test:
	mkdir -p bin
	go test -race -coverprofile=bin/coverage.out ./...
	./hack/coverage-badge.sh bin/coverage.out >bin/coverage.json

lint:
	go run github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(GOLANGCI_LINT_VERSION) run

# Nothing from GitLab's ee/ directory may end up in hit.
licences:
	! go list -deps ./... | grep '^gitlab.com/gitlab-org/gitaly/v[0-9]*/ee'

vuln:
	go run golang.org/x/vuln/cmd/govulncheck@$(GOVULNCHECK_VERSION) ./...

# Searches the whole Git history.
secrets:
	go run github.com/zricethezav/gitleaks/v8@$(GITLEAKS_VERSION) git --no-banner --redact .

workflows:
	go run github.com/rhysd/actionlint/cmd/actionlint@$(ACTIONLINT_VERSION)
	$(IN_SOURCE) $(ZIZMOR_IMAGE) --offline --persona pedantic .github

compat:
	for version in $(GITALY_VERSIONS); do ./hack/compat.sh $$version || exit 1; done

image:
	docker build --build-arg VERSION=$(VERSION) -t $(IMAGE) .

# The image runs as non-root without write access or capabilities, and has no shell.
image-check: image
	docker run --rm --read-only --cap-drop ALL --security-opt no-new-privileges --network none $(IMAGE) -version
	test "$$(docker image inspect -f '{{.Config.User}}' $(IMAGE))" = 65532
	! docker run --rm --network none --entrypoint /bin/sh $(IMAGE) -c true

image-tar: image
	mkdir -p bin
	docker save -o bin/image.tar $(IMAGE)

scan: image-tar
	$(IN_SOURCE) $(TRIVY_IMAGE) filesystem $(TRIVY_ARGS) --skip-dirs bin --skip-dirs node_modules .
	$(IN_SOURCE) $(TRIVY_IMAGE) image $(TRIVY_ARGS) --input bin/image.tar

malware: image-tar
	$(IN_SOURCE) $(ALPINE_IMAGE) sh -euc 'apk add -q --no-cache clamav; freshclam --quiet; clamscan -r -i --exclude-dir=^/src/.git --exclude-dir=^/src/node_modules /src'

release-check:
	npm ci --ignore-scripts
	npm audit signatures
	node --test hack/release/release.test.mjs
