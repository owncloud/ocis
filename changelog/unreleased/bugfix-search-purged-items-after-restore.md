Bugfix: Do not bring purged items back into search when a folder is restored

Restoring a folder from the trash marked every index entry under its path as
not deleted, including entries of resources that had been purged meanwhile
(for instance by a purge that failed part-way), so search showed files that
no longer exist. After a restore the search service now checks the entries it
restored and removes those whose resources the storage reports as not found;
on any other answer an entry is kept.

https://github.com/owncloud/ocis/issues/13236
https://github.com/owncloud/ocis/pull/13834
