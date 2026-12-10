Enhancement: Add a guided installer

A new `ocis-installer` in `deployments/installer` sets up oCIS through a
wizard in the terminal or in the browser (`--ui`). It asks whether the cloud
is reached from the internet (Let's Encrypt certificate), only in a local
network (self-signed certificate) or through an existing web server such as
nginx, for which it writes a ready-to-use configuration. Users choose between
the stable channel (newest tested release, updates stay on the same major
version) and latest (the daily development build, with Docker), and where on
the computer their files are stored. It checks the computer before starting
and prints the address and the admin password, which users can choose or
leave to the installer to generate.

Optional features: office editing with Collabora Online or OnlyOffice,
full-text search, antivirus, the vault with multi-factor login through
Keycloak, email notifications and the account edit link. Traefik can get its
routes from a generated file without access to the Docker socket, or from
container labels with the socket. Without Docker, the installer runs the oCIS
and Traefik release binaries as systemd services on Linux or launchd agents on
macOS, with HTTPS and email notifications. Settings are kept in `.env`;
running the installer again, `apply`, `update`, `check`, `stop`, `start` and
`uninstall` change, update, diagnose and remove an installation. oCIS itself
is not changed.

https://github.com/owncloud/ocis/pull/13693
