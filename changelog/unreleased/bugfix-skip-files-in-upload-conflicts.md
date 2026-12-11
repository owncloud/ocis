Bugfix: Don't upload files skipped in the upload conflict dialog

When an upload batch had name conflicts and only some of the conflicting
files or folders were skipped, the skipped files stayed in the upload queue
and were uploaded anyway. The upload bar then counted them down below zero,
showed a negative number of items uploading and hid its close button. Skipped
files are now removed from the upload, the upload bar no longer counts below
zero and ignores files of folders it does not track, and "Keep both" for
folders now renames the right top level folder and uploads its files into the
renamed folder.

https://github.com/owncloud/ocis/issues/13059
https://github.com/owncloud/ocis/pull/13704
