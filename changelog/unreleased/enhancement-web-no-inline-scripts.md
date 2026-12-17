Enhancement: Run Web without inline scripts

The Web UI used inline scripts for the splash screen, the browser support check,
the list of built-in apps and the redirects after login and silent token renewal.
Because of that, the Content-Security-Policy had to allow inline scripts.

These scripts are now loaded as separate files, so administrators can remove
`'unsafe-inline'` from `script-src` in their CSP configuration. The login
redirect URLs stay the same, so identity provider clients do not need to change.

https://github.com/owncloud/ocis/pull/13791
