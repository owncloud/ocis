Bugfix: Add the share ID to the group index in rebuild-jsoncs3-indexes

The command `ocis migrate rebuild-jsoncs3-indexes` added the space ID instead of
the share ID to the received shares index of a group. The command did not
restore the group shares, and each run wrote a wrong entry into the index of
every group. The command now adds the share ID.

The command also removes the wrong entries of earlier runs. After the rebuild,
it reads the index of each group and removes each ID without a share part.

https://github.com/owncloud/ocis/pull/13745
