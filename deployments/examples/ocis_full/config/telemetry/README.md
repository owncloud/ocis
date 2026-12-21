# Telemetry

oCIS telemetry service -> receiver -> MinIO -> ClickHouse -> Grafana.

```
MINIO_IMAGE=quay.io/minio/minio:latest MINIO_TMPFS=1 OCIS_DOCKER_TAG=dev ./demo.sh
```

Grafana: http://localhost:3000/d/ocis-telemetry. The API contract is `services/telemetry/pkg/service/testdata/snapshot.v0.json`.
