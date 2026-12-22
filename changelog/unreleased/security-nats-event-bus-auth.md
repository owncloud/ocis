Security: Require authentication for the embedded NATS server

The embedded nats service did not check the credentials of its clients. We
added a username and a password for the nats service. Set
`OCIS_NATS_AUTH_USERNAME` and `OCIS_NATS_AUTH_PASSWORD` to enable
authentication. All NATS clients of oCIS also read these two variables. The
events, the caches, the persistent stores, and the service registry use them
when they have no other NATS credentials.

The nats service now refuses to start in these cases:

- Only one of the two variables has a value.
- The nats service listens on an address that is not a loopback address, and
  it has no credentials. Set `OCIS_INSECURE=true` to start without
  authentication. Use this only for tests.

This is a breaking change for deployments that set `NATS_NATS_HOST` to an
address like `0.0.0.0`, for example the Helm chart and the Docker Compose
examples. Set the two variables for the nats service and for each process or
container that connects to it. The example deployments and the installer now
set these variables. The installer generates the password.

https://github.com/owncloud/ocis/pull/13820
https://github.com/owncloud/ocis/pull/12317
