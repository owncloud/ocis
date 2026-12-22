Bugfix: Fix race when opening the search index

Concurrent first calls to open the bleve search index could open the index
while another caller was still creating it. This failed with `error parsing
mapping JSON: unexpected end of JSON input` or `cannot open index, metadata
missing` and could leave search returning errors. Opening and creating the
index is now serialized within the search service.

https://github.com/owncloud/ocis/pull/13819
