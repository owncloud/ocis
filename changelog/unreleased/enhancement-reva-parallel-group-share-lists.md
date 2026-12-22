Enhancement: Read the group share lists of a user in parallel

Listing the shares a user received read the share list of each group of the
user one after the other. These reads now run at the same time, limited like
the other reads of the share manager, so users in many groups get their
received shares faster.

https://github.com/owncloud/ocis/pull/13825
https://github.com/owncloud/reva/pull/915
