Bugfix: Update the total size and the quota after duplicating or pasting

After duplicating files, or copying and pasting them, the footer below the file
list ("N items with X in total") counted the new files but kept the old total
size, and the storage usage in the user menu stayed the same until the page was
reloaded. Web now fetches the Space and the current folder again once the files
have been copied, the same way it does after an upload, so both numbers are
updated right away.

https://github.com/owncloud/ocis/issues/13601
https://github.com/owncloud/ocis/pull/13612
