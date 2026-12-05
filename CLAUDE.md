# novelkit

## Commits and tags

Every commit that changes code (`*.go`, `go.mod`, `go.sum`) gets its own version
tag right away, in the same step as the commit, and the tag is pushed together
with the commit:

```sh
git tag -a vX.Y.Z -m "novelkit vX.Y.Z: <what changed, lower case, short>"
git push origin main vX.Y.Z
```

- Take the latest tag from `git tag --sort=-v:refname | head -1` and bump it:
  - **minor** (`v0.6.0` → `v0.7.0`): a new feature, a new source, or a change
    to the library's API that can break callers (removing or renaming anything
    exported);
  - **patch** (`v0.6.0` → `v0.6.1`): fixes and small improvements that leave
    the API as it was.
  - The major version stays `0` until the user says otherwise.
- Several commits pushed together: each one gets its own tag, in order.
- Tags are annotated (`-a`), never lightweight. The message follows the
  existing ones, e.g. `novelkit v0.5.2: accept the stored token object, explain expiry`.
- Commits that touch only docs (`README.md`, `CLAUDE.md`, comments in no code
  file) get no tag: a new module version with the same code is noise.
- Never move or delete a tag that was already pushed: Go's module proxy caches
  versions forever. A mistake is fixed with the next version.
