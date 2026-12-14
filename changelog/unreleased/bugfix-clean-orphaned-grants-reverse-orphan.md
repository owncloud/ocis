Bugfix: Remove reverse orphan shares whose storage grant is already missing

The reverse orphan pass of `ocis shares clean-orphaned-grants` reported
an error when removing a share whose storage grant was already gone,
because the removal failed with "grant not found". The stale share is
now counted as removed in that case, and the jsoncs3 share-manager
entry is pruned, so the cleanup finishes with the share gone instead
of leaving it behind.

https://github.com/owncloud/ocis/issues/13587
