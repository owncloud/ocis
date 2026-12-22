Enhancement: Raise the default of SHARING_USER_JSONCS3_MAX_CONCURRENCY to 10

The default of `SHARING_USER_JSONCS3_MAX_CONCURRENCY` was 1. With this value,
the jsoncs3 share manager read the share documents one after the other. A
listing of the received shares, for example for `me/drives`, then waited one
storage round trip for each space with shares. A user in many groups also
waited one round trip for each group.

The default is now 10. The share manager reads up to 10 documents at the same
time. The total number of storage calls does not change. Set a lower value if
the system storage cannot handle the parallel requests.

https://github.com/owncloud/ocis/pull/13817
