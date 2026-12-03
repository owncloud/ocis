Enhancement: Warn when pasting vault files outside the vault

Files copied or cut in the vault can't be pasted into the regular drive, and
the clipboard is emptied when leaving the vault. Trying to paste afterwards
silently did nothing, or showed an error if the vault files were still in the
clipboard.

Users now get a warning that the clipboard was cleared for data protection
when switching context, and the clipboard is emptied. This also works when the
vault and the drive are open in different browser tabs. The clipboard is
cleared on logout as well.

https://github.com/owncloud/ocis/pull/13660
