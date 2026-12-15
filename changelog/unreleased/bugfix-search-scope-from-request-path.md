Bugfix: Limit WebDAV search to the space in the request path

A `REPORT` with `oc:search-files` on a space or a folder in a space, e.g.
`/dav/spaces/{spaceId}/folder`, searched all spaces of the user because the
request path was ignored. The search is now limited to the addressed space or
folder for both `/dav/spaces/` and `/remote.php/dav/spaces/`. A search on the
Shares space is limited to the received shares. A search on the spaces root
stays global, and a `scope:` in the search pattern still takes precedence over
the request path.

Searching a path or a `scope:` that does not exist or is not accessible now
returns an error (e.g. `404 Not Found`) instead of an empty result.

https://github.com/owncloud/ocis/pull/13771
https://github.com/owncloud/ocis/issues/13689
