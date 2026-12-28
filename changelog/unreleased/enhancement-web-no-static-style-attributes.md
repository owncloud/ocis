Enhancement: Remove static style attributes from Web package components

A few Web package components had a static `style="..."` attribute baked
into their template. We moved those declarations into each component's own
stylesheet instead, and added a lint rule (`vue/no-static-inline-styles`)
that fails CI if a static `style` attribute is reintroduced anywhere in the
Web packages. Bound `:style` attributes and styles set from JavaScript are
unaffected and still allowed.

Four file type icons (Jupyter, draw.io, IFC and Pinboard) had inline styles
in their SVG markup. They now use SVG presentation attributes instead, and a
unit test fails if an icon with a `style` attribute or a `<style>` element is
added.

The default Content-Security-Policy configuration is unchanged: it still
allows `'unsafe-inline'` in `style-src`.

https://github.com/owncloud/ocis/pull/13861
