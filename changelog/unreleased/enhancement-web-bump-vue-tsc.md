Enhancement: Bump vue-tsc to 3.4.5

We bumped vue-tsc from 3.1.4 to 3.4.5 in the web workspace and fixed the type
errors that the newer version reports. Tables and item filters are now typed
by the items they show, so their slots and events are checked against the
actual item type.

https://github.com/owncloud/ocis/pull/13874
