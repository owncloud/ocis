Enhancement: Update lico to v0.70.0

We updated github.com/libregraph/lico from v0.68.0 to v0.70.0. lico now uses
github.com/go-jose/go-jose/v4 instead of v3. With it, github.com/crewjam/saml
moves to v0.6.3, github.com/libregraph/oidc-go to v1.2.0 and
golang.org/x/net to v0.64.0.

Deployments that use `IDP_IDENTITY_MANAGER=libregraph` with an external
backend service: lico now sends the client IDs and scopes it did not validate
as `X-Requested-Audience`, `X-Requested-Scope`, `X-Requested-Flow` and
`X-Requested-Prompt`. Only validated values stay in `X-Audience` and
`X-Scope`. The backend service has to read the new headers.

https://github.com/owncloud/ocis/pull/13880
https://github.com/owncloud/ocis/pull/13859
