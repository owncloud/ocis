# How we would like reports written

## Layout and length
- At most one page, with these sections in this order: Summary, Affected component, Attacker and
  preconditions, Reproduction, Impact, Suggested fix.
- One root cause per report.

## What every report should state
- The oCIS commit you tested and whether the code is in oCIS itself or in vendored reva
  (`vendor/github.com/owncloud/reva/v2`), with file paths and function names.
- The attacker's starting position (unauthenticated, public link holder, normal user, federated peer) and the
  configuration needed, especially anything that differs from the default.
- The externally reachable entry point through the proxy (HTTP method and path, such as
  `PROPFIND /remote.php/dav/spaces/...` or `POST /graph/v1beta1/...`), not only the internal function.
- Reproduction as a short sequence of curl commands or a Go test, with the expected and the actual result.
- The severity you assign according to `threat_model.md`, with a CVSS 3.1 vector.

## Style
- Plain, factual English. No marketing language, no speculation beyond what you reproduced.
- Title in the form `<service>: <what is wrong>`, for example `graph: users can list members of foreign spaces`.
