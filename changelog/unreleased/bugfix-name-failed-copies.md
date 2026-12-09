Bugfix: Name the resources that could not be copied or duplicated

When several files or folders could not be copied or duplicated, e.g. because
the target Space ran out of storage, the error message only said how many
failed ("Failed to duplicate 7 resources") and its details only listed request
IDs. The details now list the original names of the resources that were not
copied, followed by the request IDs, the same way they already list what is
missing from an incomplete folder copy.

https://github.com/owncloud/ocis/issues/13610
https://github.com/owncloud/ocis/pull/13626
