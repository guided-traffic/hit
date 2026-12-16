# hit

[![Build Status](https://github.com/guided-traffic/hit/actions/workflows/release.yml/badge.svg)](https://github.com/guided-traffic/hit/actions)
[![Coverage](https://img.shields.io/endpoint?url=https://raw.githubusercontent.com/guided-traffic/hit/main/.github/badges/coverage.json)](https://github.com/guided-traffic/hit)
[![Go Report Card](https://goreportcard.com/badge/github.com/guided-traffic/hit)](https://goreportcard.com/report/github.com/guided-traffic/hit)
[![License](https://img.shields.io/badge/License-Apache%202.0-blue.svg)](LICENSE)

A highly available and robust Git storage for GitLab. To GitLab, hit looks like one ordinary Gitaly
server. Behind it, every change is written to several unmodified Gitaly servers.

**Status: early development, not usable yet.** Every 0.x release may break compatibility. See the [project plan](docs/projektplan/FULL.md).

## Development

Needs Go and Docker, `make release-check` also Node. CI runs the same commands.

| Command | Purpose |
|---|---|
| `make build` | Build `bin/hit` |
| `make test` | Run the tests and measure coverage |
| `make lint` | Run golangci-lint |
| `make licences` | Check that no code under GitLab's EE licence is used |
| `make vuln` | Look for known vulnerabilities in the Go code that hit calls |
| `make secrets` | Look for secrets in the Git history |
| `make workflows` | Check the GitHub workflows for errors and security problems |
| `make malware` | Scan the source and the image with ClamAV |
| `make compat` | Check against the supported Gitaly releases (pulls GitLab's images) |
| `make image` | Build the container image |
| `make image-check` | Check that the image runs without root, write access and shell |
| `make scan` | Scan the repository and the image with Trivy |
| `make release-check` | Check the release rules: 0.x only, no unapproved major version |
