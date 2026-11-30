Enhancement: Add settings for the jsoncs3 user share manager

We have added three settings for the jsoncs3 user share manager. We have
deprecated the setting SHARING_USER_JSONCS3_CACHE_TTL.

SHARING_USER_JSONCS3_LIST_TIMEOUT sets the time budget in seconds for the
listing of the received shares. When the budget ends, the listing returns an
error. It never returns a partial list. The value 0 selects the default of 10
seconds. A negative value switches the time budget off.

SHARING_USER_JSONCS3_CLEANUP_INTERVAL sets the interval in seconds between two
runs of the background loop. The loop removes expired shares and stale group
entries. The value 0 selects the default of 60 seconds. A negative value
switches the loop off.

SHARING_USER_JSONCS3_GROUP_CACHE_TTL sets the time in seconds for which a
sharing pod trusts its cached document of a group. In this time, the pod makes
no download of the document. The default is 0, which switches this cache off.
When you set a value, a new group share can show on other pods up to this time
later. The pod never caches the documents of users this way.

The setting SHARING_USER_JSONCS3_CACHE_TTL has no effect. Use
SHARING_USER_JSONCS3_GROUP_CACHE_TTL for the cache of the group documents.

The new settings take effect only with a reva version that contains the pull
request https://github.com/owncloud/reva/pull/855.

https://github.com/owncloud/ocis/pull/13606
