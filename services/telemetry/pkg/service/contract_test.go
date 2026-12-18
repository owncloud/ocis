package service

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"reflect"
	"testing"

	"github.com/owncloud/ocis/v2/ocis-pkg/log"
)

// The API contract is the JSON posted to /ocis-telemetry. testdata/snapshot.v0.json is its reference;
// changing the format means changing the reference and SchemaVersion with it.

func golden(t *testing.T) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/snapshot.v0.json")
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func decode(t *testing.T, b []byte) any {
	t.Helper()
	var v any
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatal(err)
	}
	return v
}

// shape keeps the keys of the top level object and replaces every value by its JSON type.
func shape(v any) map[string]string {
	out := map[string]string{}
	for k, e := range v.(map[string]any) {
		out[k] = reflect.TypeOf(e).String()
	}
	return out
}

func TestSnapshotMatchesReference(t *testing.T) {
	var ref Snapshot
	dec := json.NewDecoder(bytes.NewReader(golden(t)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&ref); err != nil {
		t.Fatalf("reference does not decode into Snapshot: %v", err)
	}
	out, err := json.Marshal(ref)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(decode(t, out), decode(t, golden(t))) {
		t.Fatalf("Snapshot does not marshal to the reference\n got: %s\nwant: %s", out, golden(t))
	}
	if ref.SchemaVersion != SchemaVersion {
		t.Fatalf("reference schema_version %d, SchemaVersion %d", ref.SchemaVersion, SchemaVersion)
	}
}

func TestServicePostsTheReferenceShape(t *testing.T) {
	var posted []byte
	endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		posted, _ = io.ReadAll(r.Body)
		_, _ = io.WriteString(w, `{"ok":1}`)
	}))
	defer endpoint.Close()

	s := &Service{
		Log:        log.NopLogger(),
		Client:     http.DefaultClient,
		Endpoint:   endpoint.URL,
		InstanceID: "abcdef12",
		Version:    "9.0.0+abc1234",
		Edition:    "Community",
	}
	s.count("events.FileUploaded")
	s.count("events.FileUploaded")
	s.count("events.SpaceCreated")
	_, body, err := s.encode()
	if err != nil {
		t.Fatal(err)
	}
	if err := s.deliver(context.Background(), body); err != nil {
		t.Fatal(err)
	}

	dec := json.NewDecoder(bytes.NewReader(posted))
	dec.DisallowUnknownFields()
	var got Snapshot
	if err := dec.Decode(&got); err != nil {
		t.Fatalf("posted body does not decode into Snapshot: %v\n%s", err, posted)
	}
	if !reflect.DeepEqual(shape(decode(t, posted)), shape(decode(t, golden(t)))) {
		t.Fatalf("posted shape differs from the reference\n got: %s\nwant: %s", posted, golden(t))
	}
	if got.Events["events.FileUploaded"] != 2 || got.Events["events.SpaceCreated"] != 1 {
		t.Errorf("events: %v", got.Events)
	}
}
