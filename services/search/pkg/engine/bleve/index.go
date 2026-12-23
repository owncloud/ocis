package bleve

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/blevesearch/bleve/v2"
	"github.com/blevesearch/bleve/v2/mapping"

	"github.com/owncloud/ocis/v2/ocis-pkg/log"
)

// IndexGetter is an interface that provides a way to get an index.
// Implementations might differ in how the index is created and how the
// index is gotten (reused, created on the fly, etc).
//
// The GetIndex method returns a function that must be called to close the index.
// Some implementations might require the index to be kept opened, meaning
// the index should be closed only when the application is shutting down. In
// this case, the returned function to close the index should do nothing (not
// closing the index). If the index can be closed and reopened safely at any
// time, the returned function should close the index.
// Calling the returned function to close the index is fine regardless of the
// implementation, and it will act as a no-op if the index should be kept opened.
type IndexGetter interface {
	GetIndex(opts ...GetIndexOption) (bleve.Index, func(), error)
}

// IndexGetterMemory is an implementation of IndexGetter that uses an in-memory
// index. The implementation caches the index and returns the same index every
// time GetIndex is called.
// The data won't be persisted between runs, and closing the index will wipe
// the data.
// The close function returned by GetIndex won't do anything. The index should
// be kept opened until the application is shutting down.
// This is useful for testing and small datasets.
type IndexGetterMemory struct {
	mapping mapping.IndexMapping
	index   bleve.Index
}

// NewIndexGetterMemory creates a new IndexGetterMemory. This implementation
// creates a new in-memory index every time GetIndex is called. As such, the
// index must be kept opened. Closing the index will result in wiping the
// data.
func NewIndexGetterMemory(mapping mapping.IndexMapping) *IndexGetterMemory {
	return &IndexGetterMemory{
		mapping: mapping,
	}
}

// GetIndex creates a new in-memory index every time it is called.
// The options are ignored in this implementation.
func (i *IndexGetterMemory) GetIndex(_ ...GetIndexOption) (bleve.Index, func(), error) {
	closeFn := func() {} // no-op
	if i.index != nil {
		return i.index, closeFn, nil
	}

	index, err := bleve.NewMemOnly(i.mapping)
	if err != nil {
		return nil, closeFn, err
	}

	i.index = index
	return i.index, closeFn, nil
}

// IndexGetterPersistent is an implementation of IndexGetter that persists the
// index on the filesystem. The implementation caches the index and returns the
// same index every time GetIndex is called.
// The close function returned by GetIndex won't do anything. The index should
// be kept opened until the application is shutting down.
type IndexGetterPersistent struct {
	mu      sync.Mutex
	rootDir string
	mapping mapping.IndexMapping
	index   bleve.Index
}

// NewIndexGetterPersistent creates a new IndexGetterPersistent. The index
// will be persisted on the FS. If the index does not exist, it will be
// created. If the index exists, it will be opened.
//
// The index will be cached and reused every time GetIndex is called. You
// should not close the index unless you are shutting down the application.
func NewIndexGetterPersistent(rootDir string, mapping mapping.IndexMapping) *IndexGetterPersistent {
	return &IndexGetterPersistent{
		rootDir: rootDir,
		mapping: mapping,
	}
}

// GetIndex returns the cached index. The options are ignored in this
// implementation.
func (i *IndexGetterPersistent) GetIndex(_ ...GetIndexOption) (bleve.Index, func(), error) {
	// Serialize callers: a concurrent first call must not open an index that
	// another caller is still creating, which fails with an empty mapping.
	i.mu.Lock()
	defer i.mu.Unlock()

	closeFn := func() {} // no-op
	if i.index != nil {
		return i.index, closeFn, nil
	}

	destination := filepath.Join(i.rootDir, "bleve")
	index, err := bleve.Open(destination)
	if errors.Is(bleve.ErrorIndexPathDoesNotExist, err) {
		index, err = bleve.New(destination, i.mapping)
		if err != nil {
			return nil, closeFn, err
		}
	} else if isEmptyMappingError(err) {
		// The index directory exists but was never fully initialised: the mapping
		// record is missing, so bleve can never open it and every call would fail
		// until someone removes the directory by hand. The index only holds
		// derived data, so set the unusable directory aside (not delete it) and
		// start a fresh index. Re-indexing restores the content.
		backup := fmt.Sprintf("%s.broken-%d", destination, time.Now().UnixNano())
		if rerr := os.Rename(destination, backup); rerr != nil {
			return nil, closeFn, fmt.Errorf("%w (moving the unusable index aside failed: %v)", err, rerr)
		}
		index, err = bleve.New(destination, i.mapping)
		if err != nil {
			return nil, closeFn, err
		}
		l := log.NewLogger(log.Name("search"))
		l.Warn().Str("index", destination).Str("movedTo", backup).
			Msg("search index had no mapping and was unusable; created a new empty index, re-index to restore the content")
	} else if err != nil {
		return nil, closeFn, err
	}

	i.index = index
	return i.index, closeFn, nil
}

// isEmptyMappingError reports whether err is the error bleve returns when an
// existing index has an empty mapping record.
func isEmptyMappingError(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, "error parsing mapping JSON") &&
		strings.Contains(msg, "unexpected end of JSON input")
}

// IndexGetterPersistentScale is an implementation of IndexGetter that persists
// the index on the filesystem. The implementation does not cache the index and
// creates a new connection to the index every time GetIndex is called.
// The close function returned by GetIndex must be called to close the index, as
// soon as you the operations on the index are done.
type IndexGetterPersistentScale struct {
	// mu serializes opening and creating the index within this process, so a
	// caller never opens an index that another caller is still creating.
	mu      sync.Mutex
	rootDir string
	mapping mapping.IndexMapping
}

// NewIndexGetterPersistentScale creates a new IndexGetterPersistentScale.
// The index will be persisted on the FS. If the index does not exist, it will
// be created. If the index exists, it will be opened.
// The GetIndex method will create a new connection to the index every time
// it is called. That connection must be closed after use.
func NewIndexGetterPersistentScale(rootDir string, mapping mapping.IndexMapping) *IndexGetterPersistentScale {
	return &IndexGetterPersistentScale{
		rootDir: rootDir,
		mapping: mapping,
	}
}

// GetIndex creates a new connection to the index every time it is called.
// You can use the ReadOnly option to open the index in read-only mode. This
// allow read-only operations to be performed in parallel.
// In order to avoid blocking write operations, you should close the index
// as soon as you are done with it.
func (i *IndexGetterPersistentScale) GetIndex(opts ...GetIndexOption) (bleve.Index, func(), error) {
	options := newGetIndexOptions(opts...)
	destination := filepath.Join(i.rootDir, "bleve")
	params := map[string]any{
		"read_only": options.ReadOnly,
	}

	i.mu.Lock()
	defer i.mu.Unlock()

	closeFn := func() {} // no-op
	index, err := bleve.OpenUsing(destination, params)
	if errors.Is(bleve.ErrorIndexPathDoesNotExist, err) {
		index, err = bleve.New(destination, i.mapping)
		if err != nil {
			return nil, closeFn, err
		}
	} else if err != nil {
		return nil, closeFn, err
	}

	return index, func() { index.Close() }, nil
}
