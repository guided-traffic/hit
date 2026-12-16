# hit

A highly available and robust Git storage for GitLab. To GitLab, hit looks like one ordinary Gitaly
server. Behind it, every change is written to several unmodified Gitaly servers.

**Status: early development, not usable yet.** See the [project plan](docs/projektplan/FULL.md).

## Development

Needs Go and Docker.

| Command | Purpose |
|---|---|
| `make build` | Build `bin/hit` |
| `make test` | Run the tests |
| `make lint` | Run golangci-lint |
| `make image` | Build the container image |
