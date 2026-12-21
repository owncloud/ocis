Change: Disallow inline scripts in the default CSP

The default Content-Security-Policy no longer allows `'unsafe-inline'` in
`script-src`. Web and the built-in identity provider no longer need inline
scripts, so the default now only allows scripts from the oCIS server itself.
The proxy no longer adds its CSP to the built-in IDP's OIDC check-session
iframe, which ships its own nonce-based CSP.

Deployments that use their own CSP file are not affected. If a third-party web
extension or a custom script still relies on inline scripts, add
`'unsafe-inline'` back to `script-src` in a custom CSP file set via
`PROXY_CSP_CONFIG_FILE_LOCATION`.

https://github.com/owncloud/ocis/pull/13793
