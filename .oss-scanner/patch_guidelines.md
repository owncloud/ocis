# How we would like patches made

## Size and scope of a fix
- As narrow as possible: fix the root cause, no refactoring or unrelated cleanup.
- If the same check is missing in several handlers, fix it in the shared helper or middleware they use.
- If the bug is in vendored reva (`vendor/github.com/owncloud/reva/v2`), say so clearly and make the patch
  against the reva file paths. We apply it in https://github.com/owncloud/reva and then bump it in oCIS, so do
  not mix reva and oCIS changes in one patch.

## Code style
- Go: formatted with `gofmt -s`. Follow the style of the surrounding code. Comments only where the code is not
  obvious. Return errors rather than panicking; log with the service's existing logger.
- Web UI (`web/`): TypeScript and Vue as in the surrounding code, formatted with the repository's Prettier
  config.

## Tests
- Add a regression test next to the changed code, in the test framework the package already uses (many
  packages use Ginkgo/Gomega, others the standard `testing` package).
- The test must fail without the fix and pass with it.

## Commit message and changelog
- Subject line in Conventional Commits form, for example `fix(proxy): reject unsigned URLs with expired
  signature`.
- Add a changelog entry in `changelog/unreleased/` starting with `Security: ` and written as described in
  `changelog/TEMPLATE`. Do not include exploit details in it.
