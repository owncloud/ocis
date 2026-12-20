Enhancement: Rename open files while editing in ownCloud Web

Users with rename permission can now choose "Rename" from the editor menu
without closing the file or losing unsaved changes. The editor updates the
file name and browser URL, and subsequent saves use the new name.

When an office editor locks a document, only the editing session that
acquired the lock can rename it while the lock is active.

https://github.com/owncloud/ocis/pull/13804
