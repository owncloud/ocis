package engine

import (
	"context"
	"errors"
	"fmt"
	"io"
	"regexp"

	"github.com/blevesearch/bleve/v2/search"
	storageProvider "github.com/cs3org/go-cs3apis/cs3/storage/provider/v1beta1"

	searchMessage "github.com/owncloud/ocis/v2/protogen/gen/ocis/messages/search/v0"
	searchService "github.com/owncloud/ocis/v2/protogen/gen/ocis/services/search/v0"
	"github.com/owncloud/ocis/v2/services/search/pkg/config"
	"github.com/owncloud/ocis/v2/services/search/pkg/content"
	bleveEngine "github.com/owncloud/ocis/v2/services/search/pkg/engine/bleve"
	"github.com/owncloud/ocis/v2/services/search/pkg/query/bleve"
)

// ErrResourceNotFound is returned when a resource is not present in the index.
var ErrResourceNotFound = errors.New("entity not found")

var queryEscape = regexp.MustCompile(`([` + regexp.QuoteMeta(`+=&|><!(){}[]^\"~*?:\/`) + `\-\s])`)

// Engine is the interface to the search engine
type Engine interface {
	Search(ctx context.Context, req *searchService.SearchIndexRequest) (*searchService.SearchIndexResponse, error)
	Upsert(id string, r Resource) error
	Update(id string, mutateFn func(*Resource)) error
	Lookup(id string) (*Resource, error)
	Move(id string, parentid string, target string) error
	Delete(id string) error
	// Restore marks the resource and the entries indexed under it as not
	// deleted, and returns the ids of those entries (not the resource's own
	// id). An entry under a restored folder can be one that no longer exists,
	// so callers should check them.
	Restore(id string) ([]string, error)
	Purge(id string) error
	DocCount() (uint64, error)
	Optimize(ctx context.Context) error
}

// NewEngineFromConfig creates an Engine from the search service configuration.
// The returned io.Closer must be called to release the underlying index
// resources. This factory is used by CLI commands that need direct engine
// access without starting the full gRPC service.
func NewEngineFromConfig(cfg *config.Config) (Engine, io.Closer, error) {
	switch cfg.Engine.Type {
	case "bleve":
		bleveMapping, err := BuildBleveMapping()
		if err != nil {
			return nil, nil, err
		}

		var indexGetter bleveEngine.IndexGetter
		indexGetter = bleveEngine.NewIndexGetterPersistent(cfg.Engine.Bleve.Datapath, bleveMapping)
		if cfg.Engine.Bleve.Scale {
			indexGetter = bleveEngine.NewIndexGetterPersistentScale(cfg.Engine.Bleve.Datapath, bleveMapping)
		}

		eng := NewBleveEngine(indexGetter, bleve.DefaultCreator)
		return eng, eng, nil

	default:
		return nil, nil, fmt.Errorf("unknown search engine: %s", cfg.Engine.Type)
	}
}

// Resource is the entity that is stored in the index.
type Resource struct {
	content.Document

	ID        string
	RootID    string
	Path      string
	ParentID  string
	Type      uint64
	Deleted   bool
	Hidden    bool
	Extracted bool
	// ExtractionFailedAt is set (RFC 3339) when the content extraction of the
	// resource failed and it was indexed by its name and metadata only.
	ExtractionFailedAt string
}

func resourceIDtoSearchID(id storageProvider.ResourceId) *searchMessage.ResourceID {
	return &searchMessage.ResourceID{
		StorageId: id.GetStorageId(),
		SpaceId:   id.GetSpaceId(),
		OpaqueId:  id.GetOpaqueId()}
}

func escapeQuery(s string) string {
	return queryEscape.ReplaceAllString(s, "\\$1")
}

func getFragmentValue(m search.FieldFragmentMap, key string, idx int) string {
	val, ok := m[key]
	if !ok {
		return ""
	}

	if len(val) <= idx {
		return ""
	}

	return val[idx]
}

func getFieldValue[T any](m map[string]any, key string) (out T) {
	val, ok := m[key]
	if !ok {
		return
	}

	out, _ = val.(T)

	return
}

func getFieldSliceValue[T any](m map[string]any, key string) (out []T) {
	iv := getFieldValue[any](m, key)
	add := func(v any) {
		cv, ok := v.(T)
		if !ok {
			return
		}

		out = append(out, cv)
	}

	// bleve tend to convert []string{"foo"} to type string if slice contains only one value
	// bleve: []string{"foo"} -> "foo"
	// bleve: []string{"foo", "bar"} -> []string{"foo", "bar"}
	switch v := iv.(type) {
	case T:
		add(v)
	case []any:
		for _, rv := range v {
			add(rv)
		}
	}

	return
}
