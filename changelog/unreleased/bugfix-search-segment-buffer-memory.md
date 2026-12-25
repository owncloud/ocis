Bugfix: Fix out of memory when indexing after a file with a lot of text

The search index reserved memory for a new segment based on the size of the
previous one. After a file with a lot of extracted text, the next small file
could reserve about 100 times that size, and the search service ran out of
memory. The estimate is now turned off and the memory grows with the data that
is written.

https://github.com/owncloud/ocis/pull/13843
https://github.com/owncloud/ocis/issues/13842
