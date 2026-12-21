Bugfix: Find search results in shares of nested folders

Searching returned no results from a received share when the shared folder was
not a top-level folder of the sharer's space, e.g. when `/A/B` was shared. The
search service resolved the path of the share with the token of the searching
user instead of the service account, which only resolved the path up to the
share. The path of a `scope:` is now also resolved with the service account,
after the access of the searching user has been checked. Searching a `scope:`
that does not exist or is not accessible now returns an error instead of an
empty result.

https://github.com/owncloud/ocis/pull/13773
https://github.com/owncloud/ocis/issues/13772
