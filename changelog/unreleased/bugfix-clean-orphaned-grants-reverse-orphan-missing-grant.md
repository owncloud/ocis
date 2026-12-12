Bugfix: Count reverse orphans as removed when the storage grant is already gone

`ocis shares clean-orphaned-grants --dry-run=false` reported a share without
a storage grant as `REV-REMOVE-FAILED` with "grant not found", because removing
the share also tries to remove the grant that is already missing. The removal
now counts as done when the share is no longer listed afterwards.

https://github.com/owncloud/ocis/issues/13587
