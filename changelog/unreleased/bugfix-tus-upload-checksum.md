Bugfix: Validate the Upload-Checksum header of TUS uploads

TUS uploads silently ignored the `Upload-Checksum` header, so a wrong
checksum was accepted with `204 No Content` instead of being rejected with
`460 Checksum Mismatch`. The header is now stored with the upload session,
also when it is sent with the creation request, and verified when the
upload finishes. Base64 encoded checksums as required by the TUS
specification are accepted, as are hex encoded ones. The checksum is only
verified for uploads sent in a single request, because the header of a
chunk does not describe the whole file.

https://github.com/owncloud/ocis/pull/13666
