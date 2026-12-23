package bleve_test

import (
	"os"
	"path/filepath"
	"strings"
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

// An index directory whose mapping record is empty can never be opened by
// bleve. GetIndex must set it aside and create a fresh index instead of
// failing on every call.
func TestIndexGetterPersistentRecoversFromEmptyMapping(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "bleve")

	// Create a valid index, then blank its mapping record to simulate an index
	// that was never fully initialised.
	idx, err := bleveSearch.New(dir, bleveSearch.NewIndexMapping())
	if err != nil {
		t.Fatal(err)
	}
	if err := idx.SetInternal([]byte("_mapping"), []byte{}); err != nil {
		t.Fatal(err)
	}
	if err := idx.Close(); err != nil {
		t.Fatal(err)
	}

	// Sanity check: bleve really cannot open it.
	if broken, err := bleveSearch.Open(dir); err == nil {
		_ = broken.Close()
		t.Fatal("expected the index with an empty mapping to fail to open")
	} else if !strings.Contains(err.Error(), "error parsing mapping JSON") {
		t.Fatalf("unexpected error: %v", err)
	}

	getter := bleve.NewIndexGetterPersistent(root, bleveSearch.NewIndexMapping())
	got, closeFn, err := getter.GetIndex()
	if err != nil {
		t.Fatalf("GetIndex should recover from an empty mapping: %v", err)
	}
	defer func() { closeFn(); _ = got.Close() }()

	if err := got.Index("doc1", map[string]any{"Name": "hello"}); err != nil {
		t.Fatalf("the recovered index must be usable: %v", err)
	}

	// The unusable directory is kept, not deleted.
	matches, _ := filepath.Glob(dir + ".broken-*")
	if len(matches) != 1 {
		t.Fatalf("expected exactly one set-aside directory, got %v", matches)
	}
	if _, err := os.Stat(matches[0]); err != nil {
		t.Fatal(err)
	}
}
