// Minimal /ocis-telemetry endpoint for community and local setups. Each valid snapshot is stored as
// <day>/<instance_id>.json in an S3 bucket, so a same-day POST replaces the earlier one.
// Rejected requests still get 200 {"ok":1} and are only logged; a failing bucket gives 503.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
)

const maxBody = 1 << 20

var idRe = regexp.MustCompile(`^[A-Za-z0-9_-]{8,64}$`)

func getenv(k, d string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return d
}

func main() {
	ctx := context.Background()
	ep := getenv("S3_ENDPOINT", "http://minio:9000")
	bucket := getenv("TELEMETRY_BUCKET", "ocis-telemetry")
	c, err := minio.New(strings.TrimPrefix(strings.TrimPrefix(ep, "https://"), "http://"), &minio.Options{
		Creds:  credentials.NewStaticV4(getenv("S3_ACCESS_KEY", "ocis"), getenv("S3_SECRET_KEY", "ocis-secret-key"), ""),
		Secure: strings.HasPrefix(ep, "https://"),
	})
	if err != nil {
		log.Fatal(err)
	}
	for { // MinIO may not be up yet
		ok, err := c.BucketExists(ctx, bucket)
		if err == nil && !ok {
			err = c.MakeBucket(ctx, bucket, minio.MakeBucketOptions{})
		}
		if err == nil {
			break
		}
		log.Println("waiting for the object store:", err)
		time.Sleep(2 * time.Second)
	}

	http.HandleFunc("/ocis-telemetry", func(w http.ResponseWriter, r *http.Request) {
		reply := func(code int, body string) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(code)
			_, _ = io.WriteString(w, body)
		}
		if r.Method != http.MethodPost {
			reply(http.StatusMethodNotAllowed, `{"ok":0}`)
			return
		}
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxBody))
		var doc map[string]json.RawMessage
		var id string
		switch {
		case err != nil:
			log.Println("reject: cannot read the body (too large?):", err)
		case json.Unmarshal(body, &doc) != nil:
			log.Println("reject: not a JSON object")
		case json.Unmarshal(doc["instance_id"], &id) != nil || !idRe.MatchString(id):
			log.Println("reject: missing or invalid instance_id")
		default:
			key := time.Now().UTC().Format("2006-01-02") + "/" + id + ".json"
			if _, err := c.PutObject(r.Context(), bucket, key, bytes.NewReader(body), int64(len(body)), minio.PutObjectOptions{ContentType: "application/json"}); err != nil {
				log.Println("storage error:", err)
				reply(http.StatusServiceUnavailable, `{"ok":0}`)
				return
			}
			log.Println("stored", key, len(body), "bytes")
		}
		reply(http.StatusOK, `{"ok":1}`)
	})
	srv := &http.Server{Addr: ":8080", ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 30 * time.Second}
	log.Fatal(srv.ListenAndServe())
}
