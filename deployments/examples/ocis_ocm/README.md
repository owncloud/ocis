# Infinite Scale OCM Deployment Example

This docker-compose file spins up 3 ocis instances connected via ocm.
- `ocis.owncloud.test` has a onlyoffice instance as weboffice
- `ocis.ocm.owncloud.test` has a collabora instance as weboffice
- `ocis.ocm.next.owncloud.test` has no weboffice

All instances create demo users by default.

## Collabora

The Collabora instance uses the following recommended configuration:

- `COLLABORA_ADMIN_USER` and `COLLABORA_ADMIN_PASSWORD` must be set. There are no defaults.
- Collabora runs on its own internal network (`collabora-ocm-net`) that is only shared with the proxy.
- `config/coolwsd/coolwsd.xml` is mounted into the Collabora container. It restricts the hosts Collabora may
  talk to and pins the accepted WOPI host to `wopiserver.ocm.owncloud.test`. If you change
  `WOPISERVER_OCM_DOMAIN`, adjust the hosts in this file accordingly.

## Running locally

1. The `.env` file selects the three instances, accepts the self-signed certificates (the `*.owncloud.test`
   domains cannot get Let's Encrypt certificates, Traefik falls back to a self-signed one and logs ACME errors,
   which is expected) and creates the demo users. To also start a web office, uncomment `COLLABORA=:collabora-ocm.yml`
   and/or `ONLYOFFICE=:onlyoffice.yml`. Collabora also needs `COLLABORA_ADMIN_USER` and `COLLABORA_ADMIN_PASSWORD`.
   Variables left empty use the defaults described in the comments. On Windows, also uncomment
   `COMPOSE_PATH_SEPARATOR=:`.

2. Add the domains to `/etc/hosts`:

   ```text
   127.0.0.1 ocis.owncloud.test ocis.ocm.owncloud.test ocis.ocm.next.owncloud.test
   ```

   For the web offices also add `onlyoffice.owncloud.test`, `wopiserver-oo.owncloud.test`,
   `collabora.ocm.owncloud.test` and `wopiserver.ocm.owncloud.test`.

3. Run `docker compose up -d` and open the instances in the browser.
