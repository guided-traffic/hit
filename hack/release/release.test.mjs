// Runs semantic-release with hit's configuration against a throwaway repository.
import assert from "node:assert/strict";
import { execFileSync } from "node:child_process";
import { mkdtemp, readFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { PassThrough } from "node:stream";
import { test } from "node:test";
import { fileURLToPath } from "node:url";
import semanticRelease from "semantic-release";

const root = fileURLToPath(new URL("../../", import.meta.url));
const config = JSON.parse(await readFile(join(root, ".releaserc.json"), "utf8"));
// The GitHub plugin needs a token and plays no part in choosing the version.
const plugins = config.plugins
  .filter(([name]) => name !== "@semantic-release/github")
  .map(([name, options]) => [name.startsWith("./") ? join(root, name) : name, options]);

async function release(tag, message) {
  const dir = await mkdtemp(join(tmpdir(), "hit-release-"));
  const origin = join(dir, "origin.git");
  const cwd = join(dir, "work");
  const env = {
    PATH: process.env.PATH,
    HOME: dir,
    GIT_CONFIG_NOSYSTEM: "1",
    GIT_AUTHOR_NAME: "t",
    GIT_AUTHOR_EMAIL: "t@example.com",
    GIT_COMMITTER_NAME: "t",
    GIT_COMMITTER_EMAIL: "t@example.com",
  };
  const git = (...args) => execFileSync("git", args, { cwd, env, stdio: "pipe" });
  execFileSync("git", ["init", "-q", "--bare", "-b", "main", origin], { env });
  execFileSync("git", ["clone", "-q", origin, cwd], { env, stdio: "pipe" });
  git("commit", "-q", "--allow-empty", "-m", "chore: start");
  if (tag) git("tag", tag);
  git("commit", "-q", "--allow-empty", "-m", message);
  git("push", "-q", "--tags", "origin", "HEAD:main");

  const sink = new PassThrough().resume();
  const result = await semanticRelease(
    { ...config, plugins, repositoryUrl: `file://${origin}`, dryRun: true, ci: false },
    { cwd, env, stdout: sink, stderr: sink },
  );
  return result && result.nextRelease;
}

for (const [tag, message, want] of [
  ["v0.3.1", "fix: a bug", "0.3.2"],
  ["v0.3.1", "feat: a feature", "0.4.0"],
  ["v0.3.1", "feat!: a breaking change", "0.4.0"],
  ["v0.3.1", "fix: a bug\n\nBREAKING CHANGE: different now", "0.4.0"],
]) {
  test(`${tag} + ${JSON.stringify(message)} = ${want}`, async () => {
    const next = await release(tag, message);
    assert.equal(next.version, want);
    assert.match(next.notes, /a bug|a feature|a breaking change/);
  });
}

test("a commit that ships nothing releases nothing", async () => {
  assert.equal(await release("v0.3.1", "ci: a job"), false);
});

// Without any tag, semantic-release starts at 1.0.0.
test("a major version that is not approved is refused", async () => {
  await assert.rejects(release(null, "feat: a feature"), /1\.0\.0 is not an approved major version/);
});
