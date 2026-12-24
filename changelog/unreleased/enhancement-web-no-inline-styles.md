Enhancement: Remove the inline style block from Web's start page

The Web UI's start page had a `<style>` block with the splash screen styles
(the loading spinner and the "browser not supported" banner). We moved those
rules into a static stylesheet, loaded via a `<link>` tag, so the start page
now works with a Content-Security-Policy that does not allow
`'unsafe-inline'` in `style-src`.

The default Content-Security-Policy configuration is unchanged: it still
allows `'unsafe-inline'` in `style-src`.

https://github.com/owncloud/ocis/pull/13841
