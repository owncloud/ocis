Enhancement: Install web extensions from the App Store

Admins can now install and uninstall web extensions directly from the App
Store, and optionally upload their own extension zip files. Changes take
effect after a browser refresh, a restart of Infinite Scale is not needed.

The feature is disabled by default. WEB_EXTENSIONS_INSTALL_ENABLED enables
installing from the marketplace, WEB_EXTENSIONS_LOCAL_INSTALL_ENABLED
additionally allows uploading local zip files. Only users with the new
"Manage web extensions" permission can manage extensions, by default this is
the Admin role.

https://github.com/owncloud/ocis/pull/13769
