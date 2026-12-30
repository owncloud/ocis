Enhancement: Enable App Store extensions in the installer

The installer can now let admins install web extensions from the App Store,
in the terminal and browser wizard or with `--extensions`. With the stable
version, the installer checks whether the release it runs supports
extensions and tells the user if not; the setting is kept and takes effect
once oCIS runs a version that has them.

https://github.com/owncloud/ocis/pull/13786
