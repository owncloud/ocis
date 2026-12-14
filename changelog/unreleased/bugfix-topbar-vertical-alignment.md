Bugfix: Topbar content vertically misaligned on desktop

The content of the top bar was shifted upwards on desktop screens. The desktop
layout used an invalid `grid-template-rows` value, which made the browser fall
back to the two-row mobile grid inside the fixed-height top bar.

The top bar now uses a single 52px row on desktop, so its content is
vertically centered.

https://github.com/owncloud/ocis/pull/13755
