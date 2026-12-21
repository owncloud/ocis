Bugfix: Clear the processing marker in move-stuck-upload-blobs

The command `ocis shares move-stuck-upload-blobs` moved the upload file to the
blob path, but it did not remove the processing marker of the node. Reva returns
HTTP 425 for a node with this marker, so the share manager could still not read
the file after the move.

The command now removes the marker through the metadata backend with the cache
settings of the storage-system service. Before the move, the command checks the
size and the checksums of the upload file. It skips a node that another upload
changed, and a node that is younger than `--min-age` (default 1h).

When the command moved the blob, but could not remove the marker, a second run
now removes the marker. The command finds the nodes whose blob exists and that
still have the marker `processing:<blob id>`. It checks the size and the
checksums of the blob, and then removes the marker. The default of
`--dry-run` is now `true` in the flag definition, which was already the
behavior.

The command now exits with the code 2 when at least one node is still stuck
after the run, for example when the upload file does not exist. Before, it
exited with the code 0, so a script could not detect a node that it did not
repair. A dry run now also checks the configuration of the storage-system
service. A wrong root then stops the dry run, as it stops the real run.

https://github.com/owncloud/ocis/pull/13745
