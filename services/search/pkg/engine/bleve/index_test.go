package bleve_test

import (
	"sync"
	"testing"

	bleveSearch "github.com/blevesearch/bleve/v2"

	"github.com/owncloud/ocis/v2/services/search/pkg/engine/bleve"
)

// Concurrent first calls must not open an index another caller is still
// creating ("error parsing mapping JSON: unexpected end of JSON input").
func TestIndexGetterConcurrentFirstUse(t *testing.T) {
	tests := []struct {
		name       string
		newGetter  func(dir string) bleve.IndexGetter
		sharedOpen bool // the getter caches the index and keeps it open
	}{
		{
			name: "persistent",
			newGetter: func(dir string) bleve.IndexGetter {
				return bleve.NewIndexGetterPersistent(dir, bleveSearch.NewIndexMapping())
			},
			sharedOpen: true,
		},
		{
			name: "persistent-scale",
			newGetter: func(dir string) bleve.IndexGetter {
				return bleve.NewIndexGetterPersistentScale(dir, bleveSearch.NewIndexMapping())
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for round := 0; round < 20; round++ {
				getter := tt.newGetter(t.TempDir())

				const callers = 16
				var (
					wg     sync.WaitGroup
					mu     sync.Mutex
					errs   []error
					shared bleveSearch.Index
				)
				for c := 0; c < callers; c++ {
					wg.Add(1)
					go func() {
						defer wg.Done()
						idx, closeFn, err := getter.GetIndex()
						mu.Lock()
						defer mu.Unlock()
						if err != nil {
							errs = append(errs, err)
							return
						}
						shared = idx
						closeFn() // closes the index unless the getter keeps it open
					}()
				}
				wg.Wait()

				if len(errs) > 0 {
					t.Fatalf("round %d: GetIndex failed: %v", round, errs[0])
				}
				if tt.sharedOpen && shared != nil {
					_ = shared.Close()
				}
			}
		})
	}
}
