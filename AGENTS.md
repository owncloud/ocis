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
IDM_CREATE_DEMO_USERS=true ./ocis/bin/ocis init && ./ocis/bin/ocis server

make -C services/<service> test            # unit tests for one service
make -C services/<service> golangci-lint   # lint one service
make -C services/<service> generate        # regenerate mocks, assets, l10n for one service
make check-env-var-annotations             # validate env var struct tags
make changelog-lint                        # validate changelog titles
```

Before you open a pull request, run the tests and the linter for every service you touched.
If you changed acceptance tests, also run `make test-gherkin-lint` and `make test-php-style`.

## Rules for pull requests

CI or the maintainers check each of these. A pull request that misses one gets a change request.

### Target branch

- Open pull requests against `master` only. **Never open a pull request against a `stable-*` branch.**
  Maintainers do all backports.
- Rebase onto the latest `master` before you ask for review. The repository requires linear history,
  so no merge commits.

### Commits

- **Conventional Commits** (checked by CI): `type(scope): short description`
  - Types: `feat`, `fix`, `chore`, `docs`, `refactor`, `test`, `ci`, `build`, `perf`
  - Scope: the service or package affected, e.g. `fix(graph): handle empty group name`
  - At most 72 characters in the first line, imperative mood ("add", not "added").
  - Do not add the PR number; GitHub appends it on merge.
- **Signed commits** (required by branch protection): sign with GPG or SSH (`git commit -S`).
- **DCO sign-off** (checked by the DCO app): every commit needs a `Signed-off-by:` trailer that matches
  the commit author. Use `git commit -s`. To fix existing commits, run `git rebase --signoff master`.

### Changelog entry

Every change to production code needs a file in `changelog/unreleased/`. Changes that only touch
tests, CI or docs need none. Name the file after the change, e.g. `bugfix-graph-empty-group-name.md`.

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

### Configuration and environment variables

Every config struct field with an `env:` tag needs a `desc:` and an `introductionVersion:`:

```go
MaxItems int `yaml:"max_items" env:"GRAPH_MAX_ITEMS" desc:"Maximum number of items returned by a list request." introductionVersion:"9.1.0"`
```

- `desc:` is a full sentence of at least 10 characters. The admin documentation is generated from it.
- `introductionVersion:` is the **next unreleased version** of oCIS, i.e. the next release that will be
  cut from `master`. If you are unsure which version that is, ask in the pull request. Do not guess it
  from the latest tag.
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

## Design expectations

Reviewers look at these. Address them in the code, or explain in the pull request why they don't apply.

- **Several replicas.** Every service can run with several replicas behind a load balancer. Don't rely
  on in-process state or caches being the same across instances, and don't assume a read sees a write
  that another replica just made.
- **Rolling updates.** Old and new versions run side by side during an upgrade. Keep on-disk data,
  stored metadata, KV entries and event payloads readable by both, or document the migration.
- **Failure handling.** Dependencies (gateway, storage, NATS, LDAP, the identity provider) can be slow
  or fail.
  - Every outgoing call needs a deadline. Retries need backoff.
  - A transient error must never trigger a destructive or irreversible action, such as deleting data
    or removing permissions.
  - Authorization decisions fail closed.
- **Scale.** Avoid unbounded fan-out (one call per user, share or file in a loop), I/O while holding a
  lock, and listing everything when you need only one item.
- **Non-default configurations.** The code has to work with the built-in IdP, IDM and NATS as well as
  with external identity providers and LDAP. Check the config switches that gate your code path, e.g.
  role assignment, claim mapping, autoprovisioning and disabled personal spaces.
- **Client contract.** WebDAV properties, permission strings, OCS responses and Graph fields are used
  by the web, desktop and mobile clients. Adding fields is fine. Renaming, removing or changing the
  meaning of a field is a breaking change: call it out in the pull request and in a `Change:` entry.
- **Logging and errors.** Use structured logging (zerolog) with appropriate levels. Never log or return
  secrets, tokens or personal data. Wrap errors with context, and map them to correct status codes
  (not found is not a 500).
- **Documentation.** User-facing service docs live in `services/<service>/README.md`. Update them when
  you change behaviour or configuration. The admin documentation is maintained in
  [owncloud/docs.owncloud.com](https://github.com/owncloud/docs.owncloud.com).

## Public repository

This repository and everything in it are public: code, comments, commit messages, changelog entries,
pull requests and issues.

- **Security vulnerabilities:** do not open an issue or pull request. Report them as described in
  [SECURITY.md](SECURITY.md).
- Do not include details about specific installations or organisations: hostnames, tenant or customer
  names, user names, internal ticket references, logs from production systems. Describe the problem
  in technical terms, with a generic reproduction.
- Never commit credentials, tokens, private keys or `.env` files.

## Getting help

- Developer documentation: https://owncloud.dev/ocis/
- Admin documentation: https://doc.owncloud.com/ocis/
- Matrix: https://matrix.to/#/#ocis:matrix.org
- Issues: https://github.com/owncloud/ocis/issues
