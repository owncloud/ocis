Bugfix: Retry the WOPI GetFile download while the file is processing

Right after a document was saved through WOPI, the file is in postprocessing
for a short time and the download endpoint answers `425 Too Early`. GetFile
turned this into a `500` at once, so office apps that reloaded the document
immediately after saving got an error.

GetFile now retries the download with the same backoff the other WOPI
operations use while a file is processing. If the file is still processing
after all retries, it returns `425` instead of `500`.

https://github.com/owncloud/ocis/pull/13725
