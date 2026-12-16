#!/bin/sh
# Checks hit against one Gitaly release: every RPC is classified, and the Git in GitLab's image
# runs the "preparing" phase of the reference-transaction hook (Git 2.54+).
set -eu
version=$1
image=registry.gitlab.com/gitlab-org/build/cng/gitaly:$version

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
cp go.mod go.sum "$tmp"
go get -modfile="$tmp/go.mod" "gitlab.com/gitlab-org/gitaly/v19@$version"
go test -modfile="$tmp/go.mod" -mod=mod -count=1 ./internal/rpc

docker run --rm -i --platform linux/amd64 --entrypoint sh "$image" -eus <<'EOF'
export GIT_AUTHOR_NAME=t GIT_AUTHOR_EMAIL=t GIT_COMMITTER_NAME=t GIT_COMMITTER_EMAIL=t
for git in /usr/local/bin/gitaly-git-prev /usr/local/bin/gitaly-git-master; do
  repo=$(mktemp -d)
  "$git" init -q --bare --template= "$repo"
  mkdir -p "$repo/hooks"
  printf '#!/bin/sh\necho "$1" >>phases\n' >"$repo/hooks/reference-transaction"
  chmod +x "$repo/hooks/reference-transaction"
  commit=$("$git" -C "$repo" commit-tree -m t "$("$git" -C "$repo" mktree </dev/null)")
  "$git" -C "$repo" update-ref refs/heads/main "$commit"
  grep -qx preparing "$repo/phases" || { echo "$("$git" version) has no preparing phase" >&2; exit 1; }
  echo "$("$git" version): ok"
done
EOF
