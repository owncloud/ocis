Bugfix: Built-in IdP login works with a strict CSP

The login, consent and account selection pages of the built-in identity
provider used inline scripts. When the proxy's Content-Security-Policy did not
allow `'unsafe-inline'` in `script-src`, the browser blocked them and the login
form never showed up.

These scripts are now loaded as separate files, so the pages also work with
`script-src 'self'`.

https://github.com/owncloud/ocis/pull/13792
