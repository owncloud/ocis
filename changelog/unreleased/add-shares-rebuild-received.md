Enhancement: Add the command ocis shares rebuild-received

The new command `ocis shares rebuild-received` repairs the `received.json` of one
user in the jsoncs3 share manager. Use it when the file is stuck in processing,
and the upload file for `ocis shares move-stuck-upload-blobs` does not exist.
Also use it when the file is not processing, but the file is broken: the blob
is missing, or the file is empty or is not valid JSON. Another read error, for
example a timeout, stops the command, because the file can be healthy.

Run `ocis shares move-stuck-upload-blobs` first. It repairs a stuck node whose
blob or upload file exists, and it keeps the content. Through CS3, the download
of a processing node fails also when its blob exists. Thus, for a processing
node in `reset` mode, the command checks on the disk that the blob and the
upload file are missing. It checks again just before the reset. Run the command
in a storagesystem pod with `--basepath`. When the blob or the upload file
exists, the command stops with exit code 2 and changes nothing.

In `reset` mode, the command overwrites the stuck file with an empty document.
The upload has the etag of the stuck node as a condition. For a node that is not
processing, the command reads the node again before the reset. If this read
succeeds, the command stops. Then the command reads
the user shares of the user from the space share files, and writes each share
again through the gateway. In `missing` mode, the command writes only the user
shares that are not in the file. The default is a dry run.

The auto-accept setting of the user selects the state of the shares. The
setting is the user value of `auto-accept-shares`, or `--auto-accept-default`
when the user has no value. Set `--auto-accept-default` to the value of
`FRONTEND_AUTO_ACCEPT_SHARES`. When the auto-accept is on, the command accepts
each share. The server computes the mount point with the same rule as the share
auto-accept. When the auto-accept is off, the command writes each share as
pending, as the share manager does for a new share. An accept fails with "not
found" when the resource is in the trash or in a disabled space. The command
then writes the share as pending. Thus the user sees the share again after a
restore. The command skips a share only when the pending write also fails with
"not found", for example when the share is gone. Before it writes the share as
pending, the command checks that the space of the share exists. When the check
fails, for example during a restart of a storage service, the command counts
the share as failed and does not write it. Then `--mode missing` tries the
share again. The result lists the shares that the command wrote as pending
because of "not found" in `pending_not_found`.

The command `ocis shares move-stuck-upload-blobs` and the command
`ocis shares rebuild-received` read the root and the cache settings of the
storage-system service. They do not validate the secrets of this service. The
command `rebuild-received` still needs `OCIS_SYSTEM_USER_API_KEY`, because the
share manager uses it to reach the share metadata.

The plan counts the group shares of the current groups of the user. Without
`--accept-group-shares`, these shares are pending for the user after the
repair. With the option, the command accepts them too. When the auto-accept is
off for the user, the command refuses the option. The command never
changes the group or the other members.

The command never creates the share manager metadata space, also not in a dry
run. A failed reset has the exit code 5: run the command again in `reset` mode.
A failed write after the reset has the exit code 4: run the command again in
`missing` mode. A share that the server refuses does not stop the run. The
command writes the other shares and names the failed shares.

The command prints the progress of the scan of the space share files: one line
for each storage and a counter line. With `--verbose`, it prints a line for each
space share file before the read.

The frontend auto-accept and the new command now use the same code for the
accept request and for the user setting `auto-accept-shares`.

https://github.com/owncloud/ocis/pull/13745
