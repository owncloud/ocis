// Package service collects the telemetry snapshot and posts it to the telemetry endpoint.
package service

// SchemaVersion is the version of the snapshot format.
const SchemaVersion = 0

// Snapshot is the API contract: the JSON document that is POSTed to /ocis-telemetry.
// Keep testdata/snapshot.v0.json and SchemaVersion in step with this type.
//
// TODO: instance state (users, groups, spaces, storage used). libregraph serves the lists behind MFA
// (RequireMFA on /drives, MFA-gated /users), which a service account cannot satisfy. Pick another
// source (OCS, CS3 gateway) and add a "state" object.
type Snapshot struct {
	SchemaVersion int               `json:"schema_version"`
	InstanceID    string            `json:"instance_id"`
	TS            string            `json:"ts"` // RFC 3339, UTC
	OcisVersion   string            `json:"ocis_version"`
	Edition       string            `json:"edition"`
	Events        map[string]uint64 `json:"events"` // event type -> count since 00:00 UTC of the day of ts
}
