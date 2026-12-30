Bugfix: Update Collabora in the OCM example and limit proxied Collabora paths

The `ocis_ocm` deployment example now uses Collabora Online 26.04, the version
the `ocis_full` example uses. In the `ocis_full` and `ocis_ocm` examples and in
the installer, the proxy no longer forwards the Collabora conversion, document
structure and search result rendering endpoints, which oCIS does not use. The
generated Collabora proof key is only readable by the Collabora user. If you copied one of
these examples, apply the same changes to your deployment.

https://github.com/owncloud/ocis/pull/13878
