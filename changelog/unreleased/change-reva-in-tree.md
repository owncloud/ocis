Change: Move reva into the oCIS repository

The reva source now lives in `reva/` under the import path
`github.com/owncloud/ocis/v2/reva`. oCIS no longer depends on the `github.com/owncloud/reva/v2` module,
and reva changes no longer need a vendor bump.

https://github.com/owncloud/ocis/pull/13747
