Bugfix: Make the file list display options reachable with the keyboard

The panel behind "Display customization options of the files list" closed as
soon as Tab was pressed, so "Items per page" and "Tile size" could not be
reached with the keyboard. The focus state of select fields was also only
shown by a slight border color change.

The panel now lets Tab move through all of its controls, leaves the arrow keys
to the focused control and closes on Escape. Select fields show a clear focus
outline.

https://github.com/owncloud/ocis/pull/13617
