Bugfix: Escape only closes tooltips and dropdowns

Pressing Escape while a tooltip or dropdown was shown closed it, but the same
key press also cleared the file selection (so the details panel switched to
the general view) or closed an open editor.

Escape now only closes the visible tooltip or dropdown. Pressing it again
triggers the usual behaviour.

https://github.com/owncloud/ocis/pull/13616
