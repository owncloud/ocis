# oCIS threat model for OSS Scanner

## What oCIS is
ownCloud Infinite Scale (oCIS) is a self-hosted file sync and share server written in Go. It runs as one
binary (`ocis`) made of many services that talk to each other over gRPC, HTTP and NATS. Only the proxy is meant
to be reachable from outside; behind it, services trust each other. Most storage and sharing logic lives in the
vendored reva library (`vendor/github.com/owncloud/reva/v2`). The browser UI lives in `web/` (Vue/TypeScript) and
is served by `services/web`.

## Attackers we care about
In order of importance:
1. An unauthenticated attacker on the network who can reach the proxy (default port 9200).
2. Someone holding a public link, with or without its password.
3. An authenticated user with normal rights, attacking other users, spaces or the server.
4. A federated (OCM) peer server, or a WOPI office server, that sends crafted requests or responses.
5. A user who uploads crafted files that the server processes (thumbnails, search content extraction,
   antivirus, archive download) or that other users open in the web UI.

We do not consider instance administrators, people with access to the host, its config files, environment
variables or service ports behind the proxy, or anyone who already controls the identity provider, NATS, or the
storage backend to be attackers.

## Where untrusted input enters
- `services/proxy`: routing, authentication (OIDC bearer tokens, basic auth, app tokens, signed URLs, public
  link credentials), and role assignment.
- WebDAV (`services/webdav`, `ocdav` in reva): file access, uploads (including TUS), PROPFIND/REPORT, locks.
- Graph API (`services/graph`): users, groups, drives/spaces, sharing, permissions, education endpoints.
- OCS API (`services/ocs`, OCS handlers in reva): legacy sharing and capabilities.
- Public links (`services/storage-publiclink`, reva publicshares).
- OCM federation (`services/ocm`), invitations (`services/invitations`).
- WOPI / office integration (`services/collaboration`).
- File processing: `services/thumbnails` (image decoding, libvips), `services/search` (content extraction,
  KQL query parser in `ocis-pkg/kql`), `services/antivirus`, archive download in `services/frontend`.
- LLM proxy (`services/llm`, opt-in): must never leak the upstream API key or allow requests to other hosts.
- Settings, roles and permissions (`services/settings`), policies (`services/policies`).
- Server-sent events and notifications (`services/sse`, `services/userlog`, `services/notifications`),
  including content rendered in emails.
- The web UI in `web/`: anything rendered from file names, share names, user/group names, space descriptions,
  markdown/readme content or server responses.

## What matters most
- Authentication bypass or token forgery at the proxy.
- Authorization flaws: reading, writing, deleting or sharing resources the caller has no permission for,
  including escaping a space, a share or a public link, path traversal, and confused-deputy issues between
  services.
- Privilege escalation between roles (user to space manager to admin).
- Cross-tenant or cross-space data exposure.
- Remote code execution or memory corruption in file processing.
- Stored XSS in the web UI that runs in another user's session.

## Out of scope
- `tests/`, `deployments/`, `docs/`, `scripts/`, `vendor-bin/`, `.github/` and other dev and CI tooling.
- Example and development configuration (for example `ocis init --insecure`, demo users, self-signed certs).
- Services reachable only from the internal network when the deployment documentation says not to expose them.
- Missing hardening headers, rate limiting, or verbose error messages without a concrete impact.
- Denial of service that needs an authenticated user and only degrades the instance gradually (for example
  uploading many large files within quota). Unauthenticated or single-request crashes and unbounded resource
  use are in scope.
- Issues in third-party vendored code other than reva, unless oCIS uses it in a way that makes it exploitable.

## Severity
We rate severity with CVSS 3.1 and adjust it with these rules:
- **Critical**: unauthenticated remote code execution; authentication bypass; an unauthenticated attacker or
  public link holder reading or writing any user's data.
- **High**: an authenticated user reading, changing or deleting other users' data or spaces they have no
  share on; privilege escalation to admin; stored XSS that runs in other users' sessions without unusual
  interaction; RCE that needs an authenticated user.
- **Medium**: authorization flaws limited to metadata (names, sizes, share lists) of others; escaping
  restrictions of a share or link the attacker legitimately holds (for example uploading through a read-only
  link); SSRF limited to the internal network; reflected XSS; single-request unauthenticated DoS.
- **Low**: information disclosure without user data (versions, internal paths), self-XSS, issues that need an
  admin or a non-default insecure configuration.

Memory-safety findings without a working reproducer are capped at Medium. Findings that need a malicious
admin, host access or control over the IdP are out of scope.

## Duplicates
One report per root cause. If the same flaw is reachable through WebDAV, Graph and OCS, report it once and
list the paths.
