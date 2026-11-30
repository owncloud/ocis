Bugfix: Add arrow key navigation to inline filter switches

The inline filter switches, e.g. "Shares / Hidden shares" on the "Shared with
me" page and the search scope on the search results page, behaved like a radio
group but every option was a separate tab stop and the arrow keys did nothing.

Now only the selected option is part of the tab order, the arrow keys, Home
and End switch between the options, and the switches have a label.

https://github.com/owncloud/ocis/pull/13615
