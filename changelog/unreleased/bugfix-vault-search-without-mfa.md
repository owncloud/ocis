Bugfix: Refuse vault searches without multi-factor authentication

A search that asked for vault results without a multi-factor authenticated
session silently fell back to a regular search, so it returned the user's
drive results instead.

Such a search is now refused with "403 Forbidden".

https://github.com/owncloud/ocis/pull/13723
