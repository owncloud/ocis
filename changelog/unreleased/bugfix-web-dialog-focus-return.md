Bugfix: Return focus after closing a dialog opened from a menu

When a dialog was opened from a dropdown menu item, for example "New" > "Folder",
closing it with Escape or Cancel moved the keyboard focus to the top of the page,
because the menu item it came from no longer existed.

Focus now goes back to the button that opened the menu.

https://github.com/owncloud/ocis/pull/13713
