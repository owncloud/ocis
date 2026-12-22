Enhancement: Remove the remaining inline scripts from Web

The Web UI still had two inline scripts in its start page: an optional fallback
for loading `require.js` from a CDN and the setup of the `Buffer` global. We
removed both, so the start page now works with a Content-Security-Policy that
does not allow `'unsafe-inline'` in `script-src`.

We removed the `CDN` build option; `require.js` is always loaded from the
bundled file. The `Buffer` global is still available and is now set up by the
bundled runtime.

https://github.com/owncloud/ocis/pull/TODO-add-this-tickets-pr-number
