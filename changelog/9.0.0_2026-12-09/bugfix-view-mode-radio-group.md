Bugfix: Expose the view mode switcher as a radio group

The view mode buttons above the file list were exposed as toggle buttons,
although only one view can be active at a time and a selected view cannot be
switched off again.

They are now exposed as a radio group: the selected view is marked as checked,
only the selected view is part of the tab order, and the arrow keys, Home and
End switch between the views.

https://github.com/owncloud/ocis/pull/13614
