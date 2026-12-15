Bugfix: Update previews after restoring a file version

After restoring a version of a file, the file list and the sidebar kept
showing the preview of the replaced version until the page was reloaded. The
etag of the resource is now updated along with its size and modification date,
so the preview of the restored content is shown.

https://github.com/owncloud/ocis/pull/13758
