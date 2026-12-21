Bugfix: Don't replace existing files when restoring into an unlistable folder

When restoring from the trash bin, the web UI looks up the content of each
target folder to detect name conflicts. If that lookup failed for any reason,
for example a server error or a timeout, the folder was handled as missing and
the restore replaced an existing file with the same name without asking.

Only a folder that doesn't exist is now handled as missing. If a folder can't
be looked up for another reason, the affected items are not restored and an
error is shown.

https://github.com/owncloud/ocis/pull/13759
