Enhancement: Warn when the vault clipboard is cleared outside the vault

Files copied or cut in the vault can't be pasted into the regular drive, and
the clipboard is emptied when leaving the vault. This happened silently, so
users did not know why their copied files were gone.

Users now get a warning that the clipboard was cleared for data protection
when they switch from the vault to the drive. The warning is also shown when
pasting vault files outside the vault, and the clipboard is cleared on logout.

https://github.com/owncloud/ocis/pull/13660
