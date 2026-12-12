---
document this deployment example in: docs/ocis/deployment/ocis_full.md
---

# Infinite Scale WOPI Deployment Example

This deployment example is documented in two locations for different audiences:

* In the [Admin Documentation](https://doc.owncloud.com/ocis/latest/index.html)\
  Providing two variants using detailed configuration step by step guides:\
  [Local Production Setup](https://doc.owncloud.com/ocis/next/depl-examples/ubuntu-compose/ubuntu-compose-prod.html) and [Deploy Infinite Scale on the Hetzner Cloud](https://doc.owncloud.com/ocis/next/depl-examples/ubuntu-compose/ubuntu-compose-hetzner.html).\
  Note that these examples use LetsEncrypt certificates and are intended for production use.

* In the [Developer Documentation](https://owncloud.dev/ocis/deployment/ocis_full/)\
  Providing details which are more developer focused. This description can also be used when deviating from the default.\
  Note that this examples uses self signed certificates and is intended for testing purposes.

## Data Storage

All persistent runtime data (oCIS config/data, S3 storage, database, virus
definitions, web app extensions, etc.) is bind-mounted from a `./data/`
directory next to this compose project, rather than docker-managed named
volumes. The oCIS config/data paths can be redirected elsewhere via the
`OCIS_CONFIG_DIR`/`OCIS_DATA_DIR` variables in `.env`.

Upgrading an existing deployment that still has data in the old named
volumes? Run `./migrate-volumes.sh` once, before starting the stack, to copy
data from the old volumes into the new `./data/` directories.

## Collabora

When Collabora is enabled (`COLLABORA=:collabora.yml`), the example uses the following recommended configuration:

- `COLLABORA_ADMIN_USER` and `COLLABORA_ADMIN_PASSWORD` must be set in `.env`. There are no defaults.
- Collabora runs on its own internal network (`collabora-net`) that is only shared with the proxy and the
  collaboration service. It has no access to the other services of the example.
- `config/coolwsd/coolwsd.xml` is mounted into the Collabora container. It restricts the hosts Collabora may
  talk to (the WOPI host, i.e. the collaboration service) and pins the accepted WOPI host. If you change the
  WOPI source of the collaboration service, adjust the host in this file accordingly.
- The file is based on the default configuration of the Collabora image tag set in `COLLABORA_DOCKER_TAG`.
  When you update the tag, compare it with the default `/etc/coolwsd/coolwsd.xml` of the new image and merge
  changes.

## Optional Services

### Keycloak

Keycloak can be optionally enabled by uncommenting the corresponding variables in the `.env` file:
- `KEYCLOAK=:keycloak.yml`

Note that Keycloak requires the default `ocis` Identity Provider to be disabled, which is automatically handled when the `keycloak.yml` configuration is used.

### oCIS Workflows

[oCIS Workflows](https://github.com/owncloud/ocis-workflows) is an AI-powered file workflow automation extension. It can be optionally enabled by uncommenting the corresponding variables in the `.env` file:
- `WORKFLOWS=:workflows.yml`

Note that Workflows requires the `ocis-apps` volume provided by the web extensions configuration, so `EXTENSIONS=:web_extensions/extensions.yml` must also be enabled. You also need to set `WORKFLOWS_ENCRYPTION_KEY` (e.g. via `openssl rand -base64 32`) and point `WORKFLOWS_LLM_ENDPOINT` / `WORKFLOWS_LLM_MODEL` / `WORKFLOWS_LLM_API_KEY` at an OpenAI-compatible LLM backend.

To use Workflows *automations* (scheduled or event-triggered runs, rather than only manual "Run now"), the backend mints oCIS app-passwords on the user's behalf, which requires oCIS's `auth-app` service. App-password support (`PROXY_ENABLE_APP_AUTH`) and the `auth-app` service are both off by default, since they widen the oCIS instance's authentication surface, so you must explicitly:
- Set `PROXY_ENABLE_APP_AUTH=true` in the `.env` file.
- Add `auth-app` to `START_ADDITIONAL_SERVICES` in the `.env` file, e.g. `START_ADDITIONAL_SERVICES="notifications,auth-app"`.

### MCP Server

The [oCIS MCP Server](https://github.com/owncloud/ocis-mcp-server) exposes this deployment as a set of AI-accessible tools over the Model Context Protocol (MCP), so AI assistants such as Claude can manage users, spaces, files and shares through natural language. It can be optionally enabled by uncommenting the corresponding variable in the `.env` file:
- `OCIS_MCP=:mcp.yml`

It is reachable at `https://${OCIS_MCP_DOMAIN:-mcp.owncloud.test}` once enabled. Two things must be configured in `.env` before it will start:
- `OCIS_MCP_HTTP_SECRET` — a shared secret every MCP client must send as `Authorization: Bearer <secret>`. The container refuses to start without it.
- `OCIS_MCP_APP_TOKEN_USER` / `OCIS_MCP_APP_TOKEN_VALUE` — an oCIS app token, created with `docker-compose exec ocis ocis auth-app create --user-name="admin" --expiration="8760h"`.
  **Note:** the `auth-app` service is not started by default — add `auth-app` to `START_ADDITIONAL_SERVICES` in `.env` first, or the command above will silently create an empty token.

### Branded Email Template

The folder `config/ocis/notifications` holds a custom email template set in the ownCloud brand: palette, font stack, inline logo and the tagline "ownCloud - a Kiteworks Company. Open Source. Original. Yours." in the footer. It is optional, the embedded default templates are unchanged. To enable it, uncomment the corresponding variable in the `.env` file:
- `BRANDED_EMAIL=:notifications_branded_template.yml`

The overlay mounts the folder read-only at `/etc/ocis-notifications` and sets `NOTIFICATIONS_EMAIL_TEMPLATE_PATH` to it. To look at the mails, also enable the Mailpit mail catcher with `MAIL_SERVER=:mailserver.yml`. For other deployments, copy the folder and point `NOTIFICATIONS_EMAIL_TEMPLATE_PATH` at it.

Design rules of the example:
- Table layout with inline CSS and one `<style>` rule. No scripts, forms, remote images, fonts, web beacons or hidden content. The only link in a mail is the one the service generates.
- Brand colours only, no pure black, at least 14px text. The font stack starts with Source Sans and falls back to system fonts, no web font is loaded.
- The text and HTML parts carry the same message.
- The logo is a PNG rendered from the official ownCloud SVG and attached inline (`cid:owncloud-logo.png`), because most mail clients do not render SVG. This is the only deviation from using the SVG unchanged.
- The card is fluid (`width:100%;max-width:600px`) so it fits phones. Outlook desktop ignores `max-width` and may stretch it to the window width.
- The call to action is a styled callout, not a button, because the service only provides `{{ .CallToAction }}` as ready-made markup.

See the [notifications service documentation](https://github.com/owncloud/ocis/tree/master/services/notifications#limits-of-custom-templates) for the limits of custom templates.

### Tracing with Grafana Tempo

[Grafana Tempo](https://grafana.com/oss/tempo/) stores the traces of oCIS, and Grafana shows them. Use this setup only for tests and debugging. Grafana gives admin access with no login.

To enable it, uncomment this variable in the `.env` file:
- `TEMPO=:monitoring_tracing/tempo.yml`

The file sets the tracing settings of oCIS. It sends the traces to `tempo:4317`, also when `MONITORING` is enabled. oCIS waits only 1 second for the trace endpoint at the start, so the file starts Tempo before oCIS.

Open Grafana at `http://localhost:3000`, then select **Explore** and the **Tempo** data source. 

Lost spans under load: the OpenTelemetry SDK keeps at most 2048 spans in its queue, and it drops new spans when the queue is full. It does not log this. For a load test, raise the limit in the environment of oCIS, for example `OTEL_BSP_MAX_QUEUE_SIZE=65536`. Otherwise the counts from the traces are too low.

Large traces: Tempo drops the spans of a trace that is larger than 5 MB. This is the default limit. A trace of a load test can have 6 to 25 MB. The file `config/tempo/tempo.yaml` sets the limit to 100 MB (`overrides.defaults.global.max_bytes_per_trace`). It also raises the ingestion rate limit, the limit for live traces, the gRPC message sizes and the timeout of a trace lookup. Tempo needs more memory for these traces. Give the Docker host at least 2 to 4 GB for the Tempo container. Traces that Tempo cut before you changed the limits stay cut. When a limit is hit, Tempo logs `TRACE_TOO_LARGE` or `RATE_LIMITED`. Check the log with `docker logs <tempo container>`.

The ports of Tempo (`4317` for OTLP gRPC and `3200` for the HTTP API) and of Grafana (`3000`) are open only on `127.0.0.1`. You can change them with `TEMPO_OTLP_GRPC_PORT`, `TEMPO_HTTP_PORT` and `GRAFANA_PORT`.

To trace an oCIS binary that runs on the host, enable `TEMPO` in the `.env` file. Then start only Tempo and Grafana:

```bash
docker compose up -d tempo grafana
OCIS_TRACING_ENABLED=true OCIS_TRACING_TYPE=otlp OCIS_TRACING_ENDPOINT=localhost:4317 ocis server
```

The traces stay in the `tempo-data` volume. Remove the volume to delete them.
