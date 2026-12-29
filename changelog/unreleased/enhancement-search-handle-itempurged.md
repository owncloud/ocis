Enhancement: Remove purged items from the search index

The search service now handles the ItemPurged event. When an item is purged
from the trash it is removed from the index, and a purged folder takes its
trashed descendants with it. Live entries that happen to share the folder's
old path are kept. Until now purged items stayed in the index, marked as
deleted, for good. This needs a reva that puts the purged item's id in
ItemPurged; with an older one the event carries no id and nothing changes.

https://github.com/owncloud/ocis/pull/13855
https://github.com/owncloud/ocis/issues/13236
