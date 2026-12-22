Enhancement: Generate the NATS credentials with ocis init

The `ocis init` command now writes a `nats_auth` section into the
`ocis.yaml` file. This section holds the username `ocis` and a random
password. The nats service and all its NATS clients use these credentials. So
a new deployment has NATS authentication without more configuration.

The `OCIS_NATS_AUTH_USERNAME` and `OCIS_NATS_AUTH_PASSWORD` variables take
precedence over the `nats_auth` section. An `ocis.yaml` file from an older
version has no `nats_auth` section. Run `ocis init --diff` to add the section.

https://github.com/owncloud/ocis/pull/13827
