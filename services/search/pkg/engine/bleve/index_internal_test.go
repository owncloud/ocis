package bleve

import (
	"testing"
	"time"

	bleveSearch "github.com/blevesearch/bleve/v2"
)

// Opening an existing index must not take the creation lock, otherwise a slow
// open (bolt file lock wait, segment load) would block every other caller.
func TestIndexGetterPersistentScaleOpenExistingDoesNotTakeLock(t *testing.T) {
	root := t.TempDir()
	getter := NewIndexGetterPersistentScale(root, bleveSearch.NewIndexMapping())

	// create the index
	idx, closeFn, err := getter.GetIndex()
	if err != nil {
		t.Fatal(err)
	}
	closeFn()
	_ = idx

	// Pretend another caller is busy creating an index.
	getter.mu.Lock()
	defer getter.mu.Unlock()

	done := make(chan error, 1)
	go func() {
		idx, closeFn, err := getter.GetIndex(ReadOnly(true))
		if err == nil {
			closeFn()
			_ = idx
		}
		done <- err
	}()

	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("GetIndex failed: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("GetIndex blocked on the creation lock although the index exists")
	}
}
