Bugfix: Return the permanent link of search results

The WebDAV search (REPORT) did not return the `oc:privatelink` property, so
"Copy permanent link" on the search results page copied "undefined" instead of
the link. Search results now contain the permanent link, built the same way as
in a PROPFIND response.

https://github.com/owncloud/ocis/issues/13621
https://github.com/owncloud/ocis/pull/13633
