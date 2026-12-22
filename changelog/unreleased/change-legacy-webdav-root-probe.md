Change: Answer the desktop client connection check without storage access

The ownCloud desktop client sends a PROPFIND with `Depth: 0` and
`Prefer: return=minimal` for only `getlastmodified` to `/remote.php/webdav/`
about once per minute, only to check that its login is still valid. Computing
the properties of the legacy WebDAV root needs a lookup of all spaces and
received shares of the user, so this check caused heavy load on servers with
many desktop clients.

oCIS now answers exactly this request, for authenticated users only, without
accessing storage: a 207 Multi-Status with a 200 OK status and no properties.
All other requests to the legacy WebDAV root, including the same request
without `Prefer: return=minimal`, quota lookups and `Depth: 1` listings, are
not affected. The connection check now only confirms the login. When the
storage of a user is unavailable, the desktop client shows the error on the
next sync request instead.

This is the new default. Set the new `OCDAV_RESOLVE_LEGACY_ROOT_PROPERTIES` to
`true` to restore the previous behaviour. Deployments that answer this request
in front of oCIS, for example with a reverse proxy rule or a stub service, can
remove that workaround.

https://github.com/owncloud/ocis/pull/13823
https://github.com/owncloud/reva/pull/914
