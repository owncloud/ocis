#!/bin/sh
# Telemetry demo. Run it anywhere, it changes into deployments/examples/ocis_full.
# Needs docker compose and a golang image (build.sh builds the binaries into ./bin).
# MINIO_IMAGE: minio/minio no longer pulls from Docker Hub, point it at an image you have.
# MINIO_TMPFS=1 keeps the bucket in RAM (for hosts with a nearly full disk).
# OCIS_DOCKER_TAG: any ocis image, its binary is replaced by the one from ./bin.
set -e
cd "$(dirname "$0")/../.."
[ -x config/telemetry/bin/ocis ] || config/telemetry/build.sh
export COMPOSE_FILE="docker-compose.yml:ocis.yml:minio.yml:telemetry.yml"
export DEMO_USERS=true INSECURE=true TELEMETRY_INTERVAL="${TELEMETRY_INTERVAL:-20s}"
[ -n "$MINIO_TMPFS" ] && COMPOSE_FILE="$COMPOSE_FILE:$(pwd)/config/telemetry/minio-tmpfs.yml"
P="-p ocis-telemetry"
NET=ocis-telemetry_ocis-net
docker compose $P up -d traefik ocis minio telemetry-receiver clickhouse grafana
echo "waiting for oCIS ..."; sleep 60
docker compose $P run --rm telemetry-seed
E="docker run --rm --network $NET curlimages/curl -s -u einstein:relativity"
A="docker run --rm --network $NET curlimages/curl -s -u admin:admin"
for i in 1 2 3; do $E -o /dev/null -X PUT --data "file $i" "http://ocis:9200/remote.php/dav/files/einstein/demo$i.txt"; done
$A -o /dev/null -X POST -H 'Content-Type: application/json' -d '{"name":"Telemetry demo space"}' http://ocis:9200/graph/v1.0/drives
$A -o /dev/null -X POST -H 'Content-Type: application/json' -d '{"displayName":"Demo User","mail":"demo@example.org","onPremisesSamAccountName":"demouser","passwordProfile":{"password":"Demo-Passw0rd-123"}}' http://ocis:9200/graph/v1.0/users
sleep 30
docker compose $P exec clickhouse clickhouse-client --user telemetry --password telemetry -q "SELECT day, instance_id, ocis_version, events FROM telemetry_snapshots WHERE instance_id NOT LIKE 'seed%' FORMAT Vertical"
echo "Grafana: http://localhost:3000/d/ocis-telemetry"
