// Writes backdated snapshots of three fake instances (2026-11-01 to 2026-12-14), so the month-over-month and
// version-over-version panels have history. Objects carry "seed": true.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
)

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
	from := time.Date(2026, 11, 1, 0, 0, 0, 0, time.UTC)
	to := time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC)
	n := 0
	for day := from; !day.After(to); day = day.AddDate(0, 0, 1) {
		i := int(day.Sub(from).Hours() / 24)
		version := "8.1.0+seed"
		if day.Month() == time.December {
			version = "8.2.0+seed"
		}
		for k := 1; k <= 3; k++ {
			scale := 20*k + i*k
			id := fmt.Sprintf("seed-instance-%04d", k)
			created := 0
			if i%5 == 0 {
				created = 1
			}
			b, _ := json.Marshal(map[string]any{
				"schema_version": 0, "seed": true, "instance_id": id,
				"ts":           day.Add(3 * time.Hour).Format(time.RFC3339),
				"ocis_version": version, "edition": "Community",
				"events": map[string]int{"events.FileUploaded": scale*3 + i, "events.ShareCreated": scale/4 + k, "events.UserCreated": created},
			})
			if _, err := c.PutObject(ctx, bucket, day.Format("2006-01-02")+"/"+id+".json", bytes.NewReader(b), int64(len(b)), minio.PutObjectOptions{ContentType: "application/json"}); err != nil {
				log.Fatal(err)
			}
			n++
		}
	}
	log.Println("seeded", n, "objects")
}
