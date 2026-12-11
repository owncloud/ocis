Bugfix: Sidebar showing a previously selected file in share locations

In "Shared with me" and the other share locations, the sidebar could show the
details of a file that was selected earlier. This happened when the file info
request of the earlier selection finished after the one of the current selection.

The sidebar now ignores outdated file info responses and always shows the
currently selected file.

https://github.com/owncloud/ocis/pull/13748
