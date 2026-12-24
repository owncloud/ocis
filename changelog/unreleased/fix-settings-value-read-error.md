Bugfix: Do not report a failed settings read as "not found"

The settings service answered HTTP 404 for each error of the call
`GetValueByUniqueIdentifiers`, also when the store read failed. A caller uses
its default value for 404. Thus a short storage failure could make the share
auto-accept and the command `ocis shares rebuild-received` use the instance
default instead of the value of the user.

The service now answers 404 only when the value or the values folder does not
exist. For another store error, it answers 500.

The lookup of a value by account and setting skips a value file that it cannot
read or decode, and writes the value ID to the log. It returns the value when
it finds one. It returns the error only when nothing matched. Thus one broken
file does not fail the lookup for each user without a value.

The service `userlog` keeps a user in the list of receivers when the read of
the setting fails with an error other than 404. Thus a short storage failure
does not drop the in-app notifications.

https://github.com/owncloud/ocis/pull/13745
