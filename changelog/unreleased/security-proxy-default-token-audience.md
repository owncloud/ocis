Security: Check the audience of access tokens of the built-in IDP by default

When oCIS uses its built-in IDP, the proxy now only accepts access tokens that
were issued to the clients registered at the built-in IDP by default: the web,
desktop, Android and iOS clients. Before, `PROXY_OIDC_ACCESS_TOKEN_VERIFY_AUD`
was empty by default and tokens issued to any client were accepted.

Deployments that registered other clients at the built-in IDP have to set
`PROXY_OIDC_ACCESS_TOKEN_VERIFY_AUD` to the IDs of all clients in use, or
tokens of the other clients are rejected. Setting it to `*` disables the check.
This includes ownCloud Web when `WEB_OIDC_CLIENT_ID` or `OCIS_OIDC_CLIENT_ID`
sets another client ID than `web`: that client has to be registered at the
built-in IDP and added to the list, or ownCloud Web can't be used. The proxy
logs an error at startup when the client ID of ownCloud Web is not in the list.

With an external IDP nothing changes, but the proxy now logs a warning at
startup when `PROXY_OIDC_ACCESS_TOKEN_VERIFY_AUD` is not set, because tokens
issued to any client of that IDP are accepted then.

https://github.com/owncloud/ocis/issues/2967
https://github.com/owncloud/ocis/pull/13634
