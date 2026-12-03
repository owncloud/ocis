Bugfix: Use a distinct icon for "Can edit with versions"

"Can edit with versions" now gets its own icon (a pencil with a small plus
sign) in the share role defaults served by oCIS and in the web default
theme, instead of sharing the plain pencil used by "Can edit". In Spaces,
"Can edit" now uses the pencil icon instead of falling back to a generic
user icon, and role icons now also show in the closed role dropdown and
next to each member's role in the Space members and share lists. Themes
that define their own `shareRoles` keep their own icons.

https://github.com/owncloud/ocis/pull/13657
