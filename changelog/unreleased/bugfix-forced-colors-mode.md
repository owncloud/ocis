Bugfix: Keep controls visible with custom browser colors

When custom colors were set in the browser or operating system (forced colors
mode), many icons, checkbox ticks, switches, progress bars and the active
navigation item became invisible or impossible to tell apart, because they
kept the theme colors instead of following the user's colors.

Icons and controls now use the user's chosen colors in forced colors mode,
checkboxes and radio buttons are drawn natively, active, selected and
hovered entries are highlighted, dropdowns, notifications and filled buttons
get a visible border, and logos keep the background they are designed for.

https://github.com/owncloud/ocis/pull/13613
