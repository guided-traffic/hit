// Stops a release whose major version is not the approved one in .releaserc.json.
// Only the maintainer approves a new major version.
export async function verifyRelease({ major }, { nextRelease }) {
  if (Number(nextRelease.version.split(".")[0]) !== major) {
    throw new Error(`${nextRelease.version} is not an approved major version (approved: ${major})`);
  }
}
