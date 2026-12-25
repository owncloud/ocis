package bleve_test

import (
	"fmt"
	"runtime"
	"strings"
	"testing"

	bleveSearch "github.com/blevesearch/bleve/v2"
	"github.com/blevesearch/bleve/v2/index/scorch"
)

// A small document must not reserve memory based on the size of the document
// that was indexed before it. An existing index keeps the segment version it was
// created with, so this has to hold for every version bleve supports.
func TestIndexSmallDocumentAfterLargeOne(t *testing.T) {
	// TotalAlloc also counts what other tests of the package allocate in the background,
	// so leave some room. Without the fix the small document allocates more than 500 MiB.
	const maxAlloc = 128 << 20

	// zapx keeps the size of the last segment in a sync.Pool, with a single P the
	// second document always gets the entry the first one left there
	defer runtime.GOMAXPROCS(runtime.GOMAXPROCS(1))

	var text strings.Builder
	for i := 0; text.Len() < 512<<10; i++ {
		fmt.Fprintf(&text, "word%d ", i)
	}

	for _, segmentType := range scorch.SupportedSegmentTypes() {
		for _, version := range scorch.SupportedSegmentTypeVersions(segmentType) {
			t.Run(fmt.Sprintf("%s v%d", segmentType, version), func(t *testing.T) {
				idx, err := bleveSearch.NewUsing(
					t.TempDir(),
					bleveSearch.NewIndexMapping(),
					bleveSearch.Config.DefaultIndexType,
					bleveSearch.Config.DefaultKVStore,
					map[string]any{
						"forceSegmentType":    segmentType,
						"forceSegmentVersion": int(version),
					},
				)
				if err != nil {
					t.Fatal(err)
				}
				defer idx.Close()

				if err := idx.Index("large", map[string]any{"Content": text.String()}); err != nil {
					t.Fatal(err)
				}

				var before, after runtime.MemStats
				runtime.GC()
				runtime.ReadMemStats(&before)
				if err := idx.Index("small", map[string]any{"Content": "small"}); err != nil {
					t.Fatal(err)
				}
				runtime.ReadMemStats(&after)

				if allocated := after.TotalAlloc - before.TotalAlloc; allocated > maxAlloc {
					t.Errorf("indexing a small document after a large one allocated %d MiB", allocated>>20)
				}
			})
		}
	}
}
