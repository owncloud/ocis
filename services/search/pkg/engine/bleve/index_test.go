package bleve

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/blevesearch/bleve/v2"
)

// A leftover bleve.tmp from a process stopped during creation must not block the next start.
func TestGetIndexCreatesThroughTmpDir(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "bleve.tmp", "store"), 0o700); err != nil {
		t.Fatal(err)
	}

	for name, getter := range map[string]IndexGetter{
		"persistent":      NewIndexGetterPersistent(filepath.Join(root, "p"), bleve.NewIndexMapping()),
		"persistentScale": NewIndexGetterPersistentScale(root, bleve.NewIndexMapping()),
	} {
		t.Run(name, func(t *testing.T) {
			index, _, err := getter.GetIndex()
			if err != nil {
				t.Fatalf("GetIndex: %v", err)
			}
			if err := index.Close(); err != nil {
				t.Fatalf("Close: %v", err)
			}
		})
	}

	for _, dir := range []string{filepath.Join(root, "bleve"), filepath.Join(root, "p", "bleve")} {
		index, err := bleve.Open(dir)
		if err != nil {
			t.Fatalf("reopen %s: %v", dir, err)
		}
		if index.Mapping() == nil {
			t.Fatalf("reopen %s: no mapping", dir)
		}
		index.Close()
		if _, err := os.Stat(dir + ".tmp"); !os.IsNotExist(err) {
			t.Fatalf("%s.tmp left behind: %v", dir, err)
		}
	}
}
