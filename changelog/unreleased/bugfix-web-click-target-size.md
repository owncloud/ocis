Bugfix: Enlarge small click targets in the files and admin views

Several icon buttons were smaller than 24×24 pixels, which made them hard to hit
with a mouse or on a touch screen. Affected were the search icon in the search
field, the rename icon in the files table, the filter chips, and the "Show
members" and context menu buttons on the space tiles.

All of these controls now have a clickable area of at least 24×24 pixels.

https://github.com/owncloud/ocis/pull/13712
