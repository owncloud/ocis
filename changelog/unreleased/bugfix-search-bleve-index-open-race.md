Bugfix: Fix race when opening the search index and recover from a broken one

Concurrent first calls to open the bleve search index could open the index
while another caller was still creating it. This failed with `error parsing
mapping JSON: unexpected end of JSON input` or `cannot open index, metadata
missing` and could leave search returning errors. Opening and creating the
index is now serialized within the search service.

An index directory that already exists but has no usable mapping could never be
opened again, so every search failed until the directory was removed by hand.
The search service now moves such a directory aside (`bleve.broken-<timestamp>`
next to it) and creates a new, empty index. Re-index to restore the search
content, for example with `ocis search index --all`.

https://github.com/owncloud/ocis/pull/13819
