# AGENTS.md

Guidance for AI coding agents, and the humans driving them, working on ownCloud Infinite Scale (oCIS).
Follow it and your pull request can be reviewed on its content, not on process.

## Project overview

oCIS is a file sync and share platform. It is a Go monorepo with about 40 microservices that compile
into one binary (`ocis server`). The same binary scales from a single machine to a Kubernetes cluster,
where each service runs as its own deployment with several replicas.

- Services talk to each other over gRPC (go-micro) and NATS JetStream events.
- Storage, sharing and the CS3 APIs live in [reva](https://github.com/owncloud/reva) (`github.com/owncloud/reva/v2`), which is vendored under `vendor/`.
- Clients (web, desktop, Android, iOS) use WebDAV, OCS and the Libre Graph API.

```
services/<service>/   one Go service each: cmd/, pkg/{command,config,server,...}, Makefile, README.md
ocis/                 main binary and service runtime
ocis-pkg/             shared libraries
protogen/             protobuf definitions and generated code
tests/acceptance/     API acceptance tests (Behat/PHP)
changelog/            changelog entries (calens)
```

## Build, test, lint

```bash
make generate                              # generate assets; needed before the first build
make -C ocis build                         # binary at ./ocis/bin/ocis
./ocis/bin/ocis init --insecure true      # local development only: disables TLS certificate checks
IDM_CREATE_DEMO_USERS=true ./ocis/bin/ocis server

make -C services/<service> test            # unit tests for one service
make -C services/<service> golangci-lint   # lint one service
make -C services/<service> generate        # regenerate mocks and assets for one service
make -C services/<service> l10n-read       # update the translation template after changing l10n strings
make check-env-var-annotations             # validate env var struct tags
make changelog-lint                        # validate changelog titles
```

`ocis init` without `--insecure` waits for an answer on stdin, which hangs a non-interactive shell.
`--insecure true` disables certificate checks, so use it only on a local development machine, never
for an instance reachable from outside.

Before you open a pull request, run the tests and the linter for every service you touched.
If you changed acceptance tests, also run `make test-gherkin-lint` and `make test-php-style`.

## Rules for pull requests

CI or the maintainers check each of these. A pull request that misses one gets a change request.

### Target branch

- Open pull requests against `master` only. **Never open a pull request against a `stable-*` branch.**
  Maintainers do all backports.
- Rebase only to resolve conflicts. Pull requests are squash-merged, so the branch does not have to be
  up to date with `master`. Every push dismisses existing approvals and restarts the acceptance tests.

### PR title and commits

Pull requests are **squash-merged**. The PR title becomes the commit title on `master` and the entry in
the generated release notes; the individual commits on your branch do not land on `master`.

- **PR title** (checked by CI): follow [COMMIT_CONVENTION.md](COMMIT_CONVENTION.md). Write the description
  so that an administrator understands what changed without opening the pull request.
- **Commits** (checked by CI): Conventional Commits as well, see [COMMIT_CONVENTION.md](COMMIT_CONVENTION.md).
- **DCO sign-off** (checked by the DCO app): every commit needs a `Signed-off-by:` trailer that matches
  the commit author. Use `git commit -s`. To add it to existing commits without moving the branch
  or touching commits that are not yours:

  ```bash
  git fetch https://github.com/owncloud/ocis.git master
  git rebase --signoff "$(git merge-base HEAD FETCH_HEAD)"
  ```

  Do not use `git rebase --signoff master`: if your local `master` is behind, it also rewrites
  upstream commits, and they end up in your pull request.
- **Signed commits:** please sign your commits with GPG or SSH (`git commit -S`).

### Changelog entry

Every change to production code needs a file in `changelog/unreleased/`. Changes that only touch
tests, CI or docs need none. Name the file after the change, e.g. `bugfix-graph-empty-group-name.md`.

You need both the changelog entry and a good PR title. They feed different documents: the changelog
entry goes into the detailed changelog for administrators (generated with calens), and the PR title
becomes a one-line entry in the release notes (generated with git-cliff, see
[COMMIT_CONVENTION.md](COMMIT_CONVENTION.md)).

```markdown
Bugfix: Handle empty group names in the graph service

Creating a group with an empty name returned a 500. The graph service now
rejects it with a 400 and a descriptive error message.

https://github.com/owncloud/ocis/pull/12345
```

- Line 1: `Bugfix:`, `Enhancement:` or `Change:`, then a title.
  - At most 80 characters.
  - **No trailing `.`, `!` or `?`.** The release tooling rejects these, and `make changelog-lint` does not catch it.
- Line 2: blank.
- Body: what changed and why, written for administrators. Mention new or changed env vars.
- Last line(s): a URL to the pull request and/or the issue. You can add the PR URL right after you
  open the pull request.
- Use `Change:` for anything that changes behaviour for existing installations: a new default, a removed
  option, a different API response. Say what an administrator has to do.
- `Security:` is reserved for maintainers. Do not use it, and do not change existing `Security:` entries.

### Configuration and environment variables

Every config struct field with an `env:` tag needs a `desc:` and an `introductionVersion:`:

```go
MaxItems int `yaml:"max_items" env:"GRAPH_MAX_ITEMS" desc:"Maximum number of items returned by a list request." introductionVersion:"%%NEXT%%"`
```

- `desc:` is a full sentence of at least 10 characters. The admin documentation is generated from it.
- `introductionVersion:` **Use `%%NEXT%%` unless you are sure what the next version is.** The
  placeholder is replaced with the actual version when the release is prepared. Never guess a version
  number from the latest tag or the target branch.
- Never change the `introductionVersion` of an existing variable. If you add a variable name to an
  existing field (`env:"OCIS_X;GRAPH_X"`), keep the existing value.
- To deprecate a variable, add `deprecationVersion`, `removalVersion`, `deprecationInfo` and, if there
  is one, `deprecationReplacement` instead of removing it.
- Run `make check-env-var-annotations`. It checks the format, not whether the version is correct.
- Pick defaults that work for a small single-binary installation and do not change behaviour for
  existing installations.

### Dependencies and vendoring

- **Never edit files under `vendor/` by hand.** `go mod vendor` overwrites them.
- To change reva or another dependency, fix it upstream first. Once the upstream change is merged,
  bump the version in `go.mod` and run `go mod tidy && go mod vendor`.
- A reva bump must point to a commit that is merged on the `owncloud/reva` default branch, not to a
  fork or an open pull request.
- Do not change the `go` directive in `go.mod` as part of an unrelated change.

### Tests

- A bugfix comes with a regression test that fails without the fix.
- New behaviour comes with unit tests. If the change is visible through WebDAV, OCS or Graph, add or
  extend an acceptance test in `tests/acceptance/features`.
- If your fix makes a scenario listed in `tests/acceptance/expected-failures-*.md` pass, remove it from
  that list.
- Do not loosen existing assertions, or change an expectation to match new behaviour, without
  explaining why in the pull request.
- Mocks are generated with mockery (`make -C services/<service> generate`). Do not edit them by hand.

### Pull request description

Fill in the template in `.github/pull_request_template.md`:

- Link the issue the pull request fixes. For a new feature, discuss it in an issue first.
- Explain the motivation, and how you tested the change.
- State whether the change is breaking.
- If you change behaviour or configuration, update `services/<service>/README.md`.

## Design expectations

oCIS runs as a single binary and as a scaled deployment. Code that works in one can fail in the other.

- **Several replicas.** Don't rely on in-process state or caches being the same across instances.
- **Rolling updates.** Old and new versions run side by side. Keep on-disk data, KV entries and event
  payloads readable by both.
- **Failures.** Give every outgoing call a deadline. Never take a destructive action, or grant access,
  because a dependency returned an error. Avoid unbounded fan-out and I/O while holding a lock.
- **Client contract.** Renaming, removing or changing the meaning of a WebDAV, OCS or Graph field
  breaks clients. Call it out in the pull request and in a `Change:` entry.
- **Logs and errors.** Never log or return secrets, tokens or personal data.

## Public repository

This repository and everything in it are public: code, comments, commit messages, changelog entries,
pull requests and issues.

- **Security vulnerabilities:** do not open an issue or pull request. Report them as described in
  [SECURITY.md](SECURITY.md).
- Do not include details about specific installations or organisations: hostnames, tenant or customer
  names, user names, logs from production systems. Describe the problem in technical terms, with a
  generic reproduction.
- A ticket key after the colon in the PR title is fine (see [COMMIT_CONVENTION.md](COMMIT_CONVENTION.md)).
  Do not put ticket keys in code, comments, the PR description or log messages.
- Never commit credentials, tokens, private keys or `.env` files.

## Getting help

- Developer documentation: https://owncloud.dev/ocis/
- Admin documentation: https://doc.owncloud.com/ocis/
- Matrix: https://matrix.to/#/#ocis:matrix.org
- Issues: https://github.com/owncloud/ocis/issues
