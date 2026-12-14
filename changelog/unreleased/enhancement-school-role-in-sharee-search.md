Enhancement: Show school role and home school in sharee search results

We've added the sharee's school role and home school to the Graph user
search used by the share dialog, so sharers could tell apart people with
the same name. Administrators can list the two new attribute names
`schoolRole` and `homeSchool` in `OCIS_USER_SEARCH_DISPLAYED_ATTRIBUTES`,
for example `onPremisesSamAccountName,schoolRole,homeSchool`.

We read the school role from an LDAP attribute, set with the new
`GRAPH_LDAP_USER_SCHOOL_ROLE_ATTRIBUTE` setting (default `userClass`), and
added the `GRAPH_USER_SEARCH_SCHOOL_ROLE_MAPPING` setting to map its values
to `teacher` or `student`. We translated the label into the caller's
language. For the home school we used the school number of the user's
member instance in a multi-instance setup. Values that weren't known were
left out. We showed the two new attributes to every user allowed to
search users, the same as the other displayed attributes.

https://github.com/owncloud/ocis/pull/13618
