#!/bin/sh
# View over the snapshot objects; ClickHouse reads them from MinIO in place.
set -e
clickhouse-client --user "$CLICKHOUSE_USER" --password "$CLICKHOUSE_PASSWORD" --multiquery <<SQL
CREATE VIEW default.telemetry_snapshots AS
SELECT
    toDate(substring(_path, position(_path, '/', 2) + 1, 10)) AS day,
    instance_id,
    parseDateTimeBestEffort(ts) AS ts,
    ocis_version,
    edition,
    events
FROM s3('${S3_ENDPOINT}/${TELEMETRY_BUCKET}/*/*.json', '${S3_ACCESS_KEY}', '${S3_SECRET_KEY}', 'JSONEachRow',
        'instance_id String, ts String, ocis_version String, edition String, events Map(String, UInt32)');
SQL
