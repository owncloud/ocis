Bugfix: Update the quota after saving a file in an editor

After saving a file in an editor, e.g. a new text file, the storage usage in the
user menu, or the quota of the project Space, stayed the same until the page was
reloaded. Web now fetches the Space again after each save, the same way it does
after an upload, so the numbers are updated right away.

https://github.com/owncloud/ocis/pull/13711
