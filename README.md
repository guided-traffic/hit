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
| `make licences` | Check that no code under GitLab's EE licence is used |
| `make compat` | Check against the supported Gitaly releases (pulls GitLab's images) |
| `make image` | Build the container image |
