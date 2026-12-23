Security: Require authentication for the embedded NATS server

The embedded nats service now requires authentication. We added a username
and a password for the nats service. All NATS clients of oCIS use the same
credentials: the events, the caches, the persistent stores, and the service
registry.

The `ocis init` command now writes a `nats_auth` section with the username
`ocis` and a random password into the `ocis.yaml` file. So a new deployment
has NATS authentication without more configuration. An `ocis.yaml` file from
an older version has no `nats_auth` section. Run `ocis init --diff` to add the
section.

You can also set `OCIS_NATS_AUTH_USERNAME` and `OCIS_NATS_AUTH_PASSWORD`.
These variables take precedence over the `nats_auth` section. A client uses
them only when it has no other NATS credentials.

The NATS clients do not use the `nats_auth` section when oCIS does not start
the nats service. This is the case when `OCIS_EXCLUDE_RUN_SERVICES` has
`nats`, or when `OCIS_RUN_SERVICES` does not have `nats`. So an external NATS
server continues to work. A process that starts only one service, for example
`ocis proxy server`, still uses the `nats_auth` section. For an external NATS
server, remove the `nats_auth` section from the `ocis.yaml` file of this
process, or set the NATS credentials of the external server.

The nats service now refuses to start in these cases:

- Only the username or only the password has a value.
- The nats service listens on an address that is not a loopback address, and
  it has no credentials. Set `NATS_ALLOW_NO_AUTH=true` to start without
  authentication. Use this only for tests. `OCIS_INSECURE` has no effect on
  this rule.

This is a breaking change for deployments that set `NATS_NATS_HOST` to an
address like `0.0.0.0` and have no NATS credentials. Add the `nats_auth`
section to the `ocis.yaml` file, or set the two variables for the nats service
and for each process or container that connects to it. The example
deployments and the installer now set the credentials.

https://github.com/owncloud/ocis/pull/13820
https://github.com/owncloud/ocis/pull/12317
