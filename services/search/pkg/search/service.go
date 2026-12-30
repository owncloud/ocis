package search

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	gateway "github.com/cs3org/go-cs3apis/cs3/gateway/v1beta1"
	rpc "github.com/cs3org/go-cs3apis/cs3/rpc/v1beta1"
	rpcv1beta1 "github.com/cs3org/go-cs3apis/cs3/rpc/v1beta1"
	collaborationv1beta1 "github.com/cs3org/go-cs3apis/cs3/sharing/collaboration/v1beta1"
	provider "github.com/cs3org/go-cs3apis/cs3/storage/provider/v1beta1"
	revactx "github.com/owncloud/reva/v2/pkg/ctx"
	"github.com/owncloud/reva/v2/pkg/errtypes"
	"github.com/owncloud/reva/v2/pkg/rgrpc/todo/pool"
	sdk "github.com/owncloud/reva/v2/pkg/sdk/common"
	"github.com/owncloud/reva/v2/pkg/storage/utils/walker"
	"github.com/owncloud/reva/v2/pkg/storagespace"
	"github.com/owncloud/reva/v2/pkg/tags"
	"github.com/owncloud/reva/v2/pkg/utils"
	"github.com/rs/zerolog"
	"golang.org/x/sync/errgroup"
	"google.golang.org/protobuf/types/known/fieldmaskpb"

	libregraph "github.com/owncloud/libre-graph-api-go"
	"github.com/owncloud/ocis/v2/ocis-pkg/log"
	searchmsg "github.com/owncloud/ocis/v2/protogen/gen/ocis/messages/search/v0"
	searchsvc "github.com/owncloud/ocis/v2/protogen/gen/ocis/services/search/v0"
	"github.com/owncloud/ocis/v2/services/search/pkg/config"
	"github.com/owncloud/ocis/v2/services/search/pkg/content"
	"github.com/owncloud/ocis/v2/services/search/pkg/engine"
)

const (
	_spaceStateTrashed   = "trashed"
	_spaceTypeMountpoint = "mountpoint"
	_spaceTypePersonal   = "personal"
	_spaceTypeProject    = "project"
	_spaceTypeGrant      = "grant"
	_slowQueryDuration   = 500 * time.Millisecond
)

var (
	// _skipPathNames is a list of paths that should be skipped when walking the tree.
	// In case of directories, just the directory itself is skipped, not its content.
	_skipPathNames = []string{"."}
	// _skipPathDirs is a list of directories that should be skipped when walking the tree.
	// The directory itself and its content is skipped.
	_skipPathDirs = []string{"./.space"}
)

// Searcher is the interface to the SearchService
type Searcher interface {
	Search(ctx context.Context, req *searchsvc.SearchRequest) (*searchsvc.SearchResponse, error)
	IndexSpace(ctx context.Context, rID *provider.StorageSpaceId) error
	TrashItem(ctx context.Context, rID *provider.ResourceId)
	PurgeItem(ctx context.Context, rID *provider.ResourceId)
	UpsertItem(ctx context.Context, ref *provider.Reference)
	UpdateTags(ctx context.Context, ref *provider.Reference)
	RestoreItem(ctx context.Context, ref *provider.Reference)
	MoveItem(ctx context.Context, ref *provider.Reference)
}

// Service is responsible for indexing spaces and pass on a search
// to it's underlying engine.
type Service struct {
	logger          log.Logger
	gatewaySelector pool.Selectable[gateway.GatewayAPIClient]
	engine          engine.Engine
	extractor       content.Extractor

	serviceAccountID     string
	serviceAccountSecret string

	// maxConsecutiveFailures aborts an IndexSpace walk after this many
	// consecutive extraction failures. 0 disables the abort.
	maxConsecutiveFailures int
	// extractionRetryDelay is the pause between extraction retries in IndexSpace.
	extractionRetryDelay time.Duration
	// failedRetryInterval is how long an IndexSpace walk leaves an unchanged
	// file alone after its extraction failed. 0 retries it on every walk.
	failedRetryInterval time.Duration
	// now returns the current time; tests replace it.
	now func() time.Time
}

var errSkipSpace error

// NewService creates a new Provider instance.
func NewService(gatewaySelector pool.Selectable[gateway.GatewayAPIClient], eng engine.Engine, extractor content.Extractor, logger log.Logger, cfg *config.Config) *Service {
	var s = &Service{
		gatewaySelector: gatewaySelector,
		engine:          eng,
		logger:          logger,
		extractor:       extractor,

		serviceAccountID:     cfg.ServiceAccount.ServiceAccountID,
		serviceAccountSecret: cfg.ServiceAccount.ServiceAccountSecret,

		maxConsecutiveFailures: cfg.Extractor.MaxConsecutiveFailures,
		extractionRetryDelay:   _extractionRetryDelay,
		failedRetryInterval:    cfg.Extractor.FailedRetryInterval,
		now:                    time.Now,
	}

	if s.maxConsecutiveFailures == 0 {
		s.logger.Warn().Msg("SEARCH_EXTRACTOR_MAX_CONSECUTIVE_FAILURES is 0: a space reindex never aborts, even when the content extractor is down")
	}

	return s
}

// isShareJailRoot tells if the reference points to the root of the share jail
func isShareJailRoot(ref *provider.Reference) bool {
	id := ref.GetResourceId()
	if id.GetSpaceId() != utils.ShareStorageSpaceID {
		return false
	}
	if id.GetOpaqueId() != "" && id.GetOpaqueId() != utils.ShareStorageSpaceID {
		return false
	}
	p := ref.GetPath()
	return p == "" || p == "." || p == "/"
}

// resolveSearchScope resolves the reference a search is limited to into the root of its space
// and the path of the referenced resource in that space.
func resolveSearchScope(ctx context.Context, gatewayClient gateway.GatewayAPIClient, ref *provider.Reference) (*searchmsg.Reference, error) {
	statRes, err := gatewayClient.Stat(ctx, &provider.StatRequest{
		Ref:       ref,
		FieldMask: &fieldmaskpb.FieldMask{Paths: []string{"space"}},
	})
	if err != nil {
		return nil, err
	}
	if err := errtypes.NewErrtypeFromStatus(statRes.GetStatus()); err != nil {
		return nil, err
	}

	// get the full path of the resource in its space
	gpRes, err := gatewayClient.GetPath(ctx, &provider.GetPathRequest{
		ResourceId: statRes.GetInfo().GetId(),
	})
	if err != nil {
		return nil, err
	}
	if err := errtypes.NewErrtypeFromStatus(gpRes.GetStatus()); err != nil {
		return nil, err
	}

	root := statRes.GetInfo().GetSpace().GetRoot()
	return &searchmsg.Reference{
		ResourceId: &searchmsg.ResourceID{
			StorageId: root.GetStorageId(),
			SpaceId:   root.GetSpaceId(),
			OpaqueId:  root.GetOpaqueId(),
		},
		Path: gpRes.GetPath(),
	}, nil
}

// Search processes a search request and passes it down to the engine.
func (s *Service) Search(ctx context.Context, req *searchsvc.SearchRequest) (*searchsvc.SearchResponse, error) {
	s.logger.Debug().Str("query", req.Query).Msg("performing a search")

	gatewayClient, err := s.gatewaySelector.Next()
	if err != nil {
		return nil, err
	}
	currentUser := revactx.ContextMustGetUser(ctx)

	// Extract vault mode and scope from query if set
	query, isVaultRequested := ParseVaultMode(req.Query)
	if isVaultRequested && !revactx.HasMFA(ctx) {
		// Refuse instead of falling back to a regular search: the client asked for vault
		// results and must not receive drive results in their place
		return nil, errtypes.PermissionDenied("vault search requires multi-factor authentication")
	}

	query, scope := ParseScope(query)
	if query == "" {
		return nil, errtypes.BadRequest("empty query provided")
	}
	req.Query = query
	var scopeRef *provider.Reference
	switch {
	case len(scope) > 0:
		// A scope in the query takes precedence over the reference of the request
		scopedID, err := storagespace.ParseID(scope)
		if err != nil {
			s.logger.Error().Err(err).Msg("failed to parse scope")
		}
		scopeRef = &provider.Reference{ResourceId: &scopedID}
	case req.GetRef().GetResourceId() != nil:
		scopeRef = &provider.Reference{
			ResourceId: &provider.ResourceId{
				StorageId: req.GetRef().GetResourceId().GetStorageId(),
				SpaceId:   req.GetRef().GetResourceId().GetSpaceId(),
				OpaqueId:  req.GetRef().GetResourceId().GetOpaqueId(),
			},
			Path: req.GetRef().GetPath(),
		}
	}
	// The share jail is a virtual space without an index, search all received shares instead
	onlyShares := isShareJailRoot(scopeRef)
	switch {
	case onlyShares:
		req.Ref = nil
	case scopeRef != nil:
		req.Ref, err = resolveSearchScope(ctx, gatewayClient, scopeRef)
		if err != nil {
			return nil, err
		}
	}
	filters := []*provider.ListStorageSpacesRequest_Filter{
		{
			Type: provider.ListStorageSpacesRequest_Filter_TYPE_USER,
			Term: &provider.ListStorageSpacesRequest_Filter_User{User: currentUser.GetId()},
		},
		{
			Type: provider.ListStorageSpacesRequest_Filter_TYPE_SPACE_TYPE,
			Term: &provider.ListStorageSpacesRequest_Filter_SpaceType{SpaceType: "+grant"},
		},
	}

	// Get the spaces to search
	spaces := []*provider.StorageSpace{}
	lssReq := &provider.ListStorageSpacesRequest{Filters: filters}
	listSpacesRes, err := gatewayClient.ListStorageSpaces(ctx, lssReq)
	if err != nil {
		s.logger.Error().Err(err).Msg("failed to list the user's storage spaces")
		return nil, err
	}
	if isVaultRequested {
		// When the "storage_id" is set the ListStorageSpaces request omits "+grant"
		// spaces, so we have to make an additional request to get the vault space in vault mode
		lssReq.Opaque = utils.AppendPlainToOpaque(lssReq.Opaque, "storage_id", utils.VaultStorageProviderID)
		listVaultSpacesRes, err := gatewayClient.ListStorageSpaces(ctx, lssReq)
		if err != nil {
			s.logger.Error().Err(err).Msg("failed to list the user's storage spaces")
			return nil, err
		}
		if len(listVaultSpacesRes.StorageSpaces) > 0 {
			listSpacesRes.StorageSpaces = append(listSpacesRes.StorageSpaces, listVaultSpacesRes.StorageSpaces...)
		}
	}
	for _, space := range listSpacesRes.StorageSpaces {
		if utils.ReadPlainFromOpaque(space.Opaque, "trashed") == _spaceStateTrashed {
			// Do not consider disabled spaces
			continue
		}
		{
			// Filter out spaces that don't match the current mode (vault or regular)
			opaqueMap := sdk.DecodeOpaqueMap(space.Opaque)
			var storageID string
			if space.SpaceType == _spaceTypeMountpoint {
				storageID = opaqueMap["grantStorageID"]
			} else {
				storageID = space.Root.GetStorageId()
			}
			isVaultSpace := storageID == utils.VaultStorageProviderID
			if isVaultRequested && !isVaultSpace {
				continue // vault mode: skip non-vault spaces
			}
			if !isVaultRequested && isVaultSpace {
				continue // regular mode: skip vault spaces
			}
		}
		if onlyShares && space.SpaceType != _spaceTypeGrant && space.SpaceType != _spaceTypeMountpoint {
			continue
		}
		if space.SpaceType != "mountpoint" && req.Ref != nil && (req.Ref.GetResourceId().GetSpaceId() != space.Root.GetSpaceId()) {
			// Do not search (non-mountpoint) spaces that do not match the given scope (if a scope is set)
			// We still need the mountpoint in order to map the result paths to the according share
			continue
		}
		spaces = append(spaces, space)
	}

	mountpointMap := map[string]string{}
	for _, space := range spaces {
		if space.SpaceType != _spaceTypeMountpoint {
			continue
		}
		opaqueMap := sdk.DecodeOpaqueMap(space.Opaque)
		grantSpaceID := storagespace.FormatResourceID(&provider.ResourceId{
			StorageId: opaqueMap["grantStorageID"],
			SpaceId:   opaqueMap["grantSpaceID"],
			OpaqueId:  opaqueMap["grantOpaqueID"],
		})
		mountpointMap[grantSpaceID] = space.Id.OpaqueId
	}

	matches := matchArray{}
	total := int32(0)

	errg, ctx := errgroup.WithContext(ctx)
	work := make(chan *provider.StorageSpace, len(spaces))
	results := make(chan *searchsvc.SearchIndexResponse, len(spaces))

	// Distribute work
	errg.Go(func() error {
		defer close(work)
		for _, space := range spaces {
			select {
			case work <- space:
			case <-ctx.Done():
				return ctx.Err()
			}
		}
		return nil
	})

	// Spawn workers that'll concurrently work the queue
	numWorkers := min(len(spaces), 20)
	for i := 0; i < numWorkers; i++ {
		errg.Go(func() error {
			for space := range work {
				res, err := s.searchIndex(ctx, req, space, mountpointMap[space.Id.OpaqueId])
				if err != nil && err != errSkipSpace {
					return err
				}

				select {
				case results <- res:
				case <-ctx.Done():
					return ctx.Err()
				}
			}
			return nil
		})
	}

	// Wait for things to settle down, then close results chan
	go func() {
		_ = errg.Wait() // error is checked later
		close(results)
	}()

	responses := make([]*searchsvc.SearchIndexResponse, len(spaces))
	i := 0
	for r := range results {
		responses[i] = r
		i++
	}

	if err := errg.Wait(); err != nil {
		return nil, err
	}

	for _, res := range responses {
		if res == nil {
			continue
		}
		total += res.TotalMatches
		for _, match := range res.Matches {
			matches = append(matches, match)
		}
	}

	// compile one sorted list of matches from all spaces and apply the limit if needed
	sort.Sort(matches)
	limit := req.PageSize
	if limit == 0 {
		limit = 200
	}
	if int32(len(matches)) > limit && limit != -1 {
		matches = matches[0:limit]
	}

	return &searchsvc.SearchResponse{
		Matches:      matches,
		TotalMatches: total,
	}, nil
}

func (s *Service) searchIndex(ctx context.Context, req *searchsvc.SearchRequest, space *provider.StorageSpace, mountpointID string) (*searchsvc.SearchIndexResponse, error) {
	if req.Ref != nil &&
		(req.Ref.ResourceId.StorageId != space.Root.StorageId ||
			req.Ref.ResourceId.SpaceId != space.Root.SpaceId) {
		return nil, errSkipSpace
	}

	searchRootID := &searchmsg.ResourceID{
		StorageId: space.Root.StorageId,
		SpaceId:   space.Root.SpaceId,
		OpaqueId:  space.Root.OpaqueId,
	}

	var (
		mountpointRootID *searchmsg.ResourceID
		rootName         string
		permissions      *provider.ResourcePermissions
		remoteItemId     *searchmsg.ResourceID
	)
	mountpointPrefix := ""
	searchPathPrefix := req.Ref.GetPath()
	switch space.SpaceType {
	case _spaceTypeMountpoint:
		return nil, errSkipSpace // mountpoint spaces are only "links" to the shared spaces. we have to search the shared "grant" space instead
	case _spaceTypeGrant:
		// In case of grant spaces we search the root of the outer space and translate the paths to the according mountpoint
		searchRootID.OpaqueId = space.Root.SpaceId
		if mountpointID == "" {
			s.logger.Warn().Interface("space", space).Msg("could not find mountpoint space for grant space")
			return nil, errSkipSpace
		}

		gatewayClient, err := s.gatewaySelector.Next()
		if err != nil {
			return nil, err
		}

		serviceCtx, err := getAuthContext(ctx, s.serviceAccountID, s.gatewaySelector, s.serviceAccountSecret, s.logger)
		if err != nil {
			return nil, err
		}

		gpRes, err := gatewayClient.GetPath(serviceCtx, &provider.GetPathRequest{
			ResourceId: space.Root,
		})
		if err != nil {
			s.logger.Error().Err(err).Str("space", space.Id.OpaqueId).Msg("failed to get path for grant space root")
			return nil, errSkipSpace
		}
		if gpRes.Status.Code != rpcv1beta1.Code_CODE_OK {
			s.logger.Error().Interface("status", gpRes.Status).Str("space", space.Id.OpaqueId).Msg("failed to get path for grant space root")
			return nil, errSkipSpace
		}
		mountpointPrefix = utils.MakeRelativePath(gpRes.Path)
		if searchPathPrefix == "" {
			searchPathPrefix = mountpointPrefix
		}
		sid, spid, oid, err := storagespace.SplitID(mountpointID)
		if err != nil {
			s.logger.Error().Err(err).Str("space", space.Id.OpaqueId).Str("mountpointId", mountpointID).Msg("invalid mountpoint space id")
			return nil, errSkipSpace
		}
		// exclude the hidden shares
		rs, err := gatewayClient.GetReceivedShare(ctx, &collaborationv1beta1.GetReceivedShareRequest{
			Ref: &collaborationv1beta1.ShareReference{
				Spec: &collaborationv1beta1.ShareReference_Id{
					Id: &collaborationv1beta1.ShareId{
						OpaqueId: oid,
					},
				},
			},
		})
		if err != nil {
			s.logger.Error().Err(err).Str("space", space.Id.OpaqueId).Str("shareId", oid).Msg("invalid receive share")
		}
		if rs.GetStatus().GetCode() == rpcv1beta1.Code_CODE_OK && rs.GetShare().GetHidden() {
			return nil, errSkipSpace
		}

		mountpointRootID = &searchmsg.ResourceID{
			StorageId: sid,
			SpaceId:   spid,
			OpaqueId:  oid,
		}
		rootName = space.GetRootInfo().GetPath()
		permissions = space.GetRootInfo().GetPermissionSet()
		remoteItemId = &searchmsg.ResourceID{
			StorageId: space.GetRootInfo().GetId().GetStorageId(),
			SpaceId:   space.GetRootInfo().GetId().GetSpaceId(),
			OpaqueId:  space.GetRootInfo().GetId().GetOpaqueId(),
		}
		s.logger.Debug().Interface("grantSpace", space).Interface("mountpointRootId", mountpointRootID).Msg("searching a grant")
	case _spaceTypePersonal, _spaceTypeProject:
		permissions = space.GetRootInfo().GetPermissionSet()
	}

	searchRequest := &searchsvc.SearchIndexRequest{
		Query: req.Query,
		Ref: &searchmsg.Reference{
			ResourceId: searchRootID,
			Path:       searchPathPrefix,
		},
		PageSize: req.PageSize,
	}
	start := time.Now()
	res, err := s.engine.Search(ctx, searchRequest)
	duration := time.Since(start)
	if err != nil {
		s.logger.Error().Err(err).Str("duration", fmt.Sprint(duration)).Str("space", space.Id.OpaqueId).Msg("failed to search the index")
		return nil, err
	}

	if duration > _slowQueryDuration {
		s.logger.Info().Interface("searchRequest", searchRequest).Str("duration", fmt.Sprint(duration)).Str("space", space.Id.OpaqueId).Int("hits", len(res.Matches)).Msg("slow space search")
	} else {
		s.logger.Debug().Interface("searchRequest", searchRequest).Str("duration", fmt.Sprint(duration)).Str("space", space.Id.OpaqueId).Int("hits", len(res.Matches)).Msg("space search done")
	}

	matches := make([]*searchmsg.Match, 0, len(res.Matches))

	for _, match := range res.Matches {
		if mountpointPrefix != "" {
			match.Entity.Ref.Path = utils.MakeRelativePath(strings.TrimPrefix(match.Entity.Ref.Path, mountpointPrefix))
		}
		if mountpointRootID != nil {
			match.Entity.Ref.ResourceId = mountpointRootID
		}
		match.Entity.ShareRootName = rootName
		match.Entity.RemoteItemId = remoteItemId

		isShared := match.GetEntity().GetRef().GetResourceId().GetSpaceId() == utils.ShareStorageSpaceID
		isMountpoint := isShared && match.GetEntity().GetRef().GetPath() == "."
		isDir := match.GetEntity().GetMimeType() == "httpd/unix-directory"
		match.Entity.Permissions = convertToWebDAVPermissions(isShared, isMountpoint, isDir, permissions)

		if req.Ref != nil && searchPathPrefix == "/"+match.Entity.Name {
			continue
		}

		matches = append(matches, match)
	}

	res.Matches = matches

	return res, nil
}

// Retry and outage constants for IndexSpace.
const (
	_extractionRetries    = 5               // max retry attempts per file
	_extractionRetryDelay = 1 * time.Second // default delay between retries
	// A walk in which at least _missingMinCount files were not found, and they
	// are more than half of the files that needed work, fails at the end: the
	// gateway answers NOT_FOUND when it cannot reach the storage provider, and
	// that must not report the space as indexed.
	_missingMinCount = 5
)

// IndexSpace (re)indexes all resources of a given space.
func (s *Service) IndexSpace(ctx context.Context, spaceID *provider.StorageSpaceId) error {
	ownerCtx, err := getAuthContext(ctx, s.serviceAccountID, s.gatewaySelector, s.serviceAccountSecret, s.logger)
	if err != nil {
		return err
	}

	rootID, err := storagespace.ParseID(spaceID.OpaqueId)
	if err != nil {
		s.logger.Error().Err(err).Msg("invalid space id")
		return err
	}
	if rootID.StorageId == "" || rootID.SpaceId == "" {
		s.logger.Error().Err(err).Msg("invalid space id")
		return fmt.Errorf("invalid space id")
	}
	rootID.OpaqueId = rootID.SpaceId

	// failures counts extraction failures in a row. A file that was indexed or
	// was already indexed and unchanged resets it; a file that is not found
	// (deleted since it was listed) neither counts nor resets it.
	// recordedInStreak holds the files whose failure was recorded during the
	// current run of failures.
	var (
		failures                                  int
		indexedCount, unchangedCount, failedCount int
		missingCount, failedEarlierCount          int
		recordedInStreak                          []string
	)

	w := walker.NewWalker(s.gatewaySelector)
	err = w.Walk(ownerCtx, &rootID, func(wd string, info *provider.ResourceInfo, err error) error {
		if err != nil {
			s.logger.Error().Err(err).Msg("error walking the tree")
			return err
		}

		if info == nil {
			return nil
		}

		// A cancelled or timed-out walk must stop with an error, not carry on
		// with failing lookups.
		if err := ownerCtx.Err(); err != nil {
			return fmt.Errorf("index walk stopped: %w", err)
		}

		relPath := utils.MakeRelativePath(filepath.Join(wd, info.Path))
		if slices.Contains(_skipPathDirs, relPath) {
			s.logger.Info().Str("path", relPath).Msg("skipping directory from being indexed")
			return filepath.SkipDir
		}
		if slices.Contains(_skipPathNames, relPath) {
			return nil // the space root itself is never indexed
		}

		s.logger.Debug().Str("path", relPath).Msg("Walking tree")
		// Skip nodes still in postprocessing — their blob isn't in the
		// blobstore yet. Their own UploadReady will re-trigger IndexSpace.
		if utils.ReadPlainFromOpaque(info.Opaque, "status") == "processing" {
			return nil
		}

		resourceID := storagespace.FormatResourceID(info.Id)
		r, err := s.engine.Lookup(resourceID)
		if err == nil && r.Extracted {
			fileMtime := utils.TSToTime(info.Mtime)
			docMtime, parseErr := time.Parse(time.RFC3339Nano, r.Mtime)
			if parseErr == nil && !docMtime.Before(fileMtime) {
				if info.Type == provider.ResourceType_RESOURCE_TYPE_CONTAINER {
					// Always descend into directories — a directory's
					// mtime only reflects direct child add/remove, not
					// whether all children were successfully indexed.
					// With O(1) DocID lookups the cost is negligible.
					return nil
				}
				s.logger.Debug().Str("path", relPath).Msg("element hasn't changed. Skipping.")
				unchangedCount++
				failures = 0
				recordedInStreak = nil
				return nil
			}
		}
		if err == nil && s.failedEarlierAndUnchanged(r, info) {
			// Extracting it again would most likely fail the same way, and a
			// file that times out the extractor costs minutes on every walk.
			// It neither counts towards nor resets the abort threshold.
			s.logger.Debug().Str("path", relPath).Str("failed_at", r.ExtractionFailedAt).
				Msg("extraction failed earlier and the file hasn't changed. Skipping.")
			failedEarlierCount++
			return nil
		}

		// Resolve the node by its path. A stale node fails a Stat by path but
		// the ID the walker listed still finds it. So retry by ID only after
		// a not-found: a healthy file costs no extra GetPath call.
		ref := &provider.Reference{Path: relPath, ResourceId: &rootID}
		recorded, err := s.upsertItem(ownerCtx, ref, _extractionRetries, true)
		if errors.Is(err, errResourceNotFound) && info.GetId() != nil {
			s.logger.Debug().Str("path", relPath).Msg("resource not found by path, retrying by ID")
			recorded, err = s.upsertItem(ownerCtx, &provider.Reference{ResourceId: info.GetId()}, _extractionRetries, true)
		}
		if recorded {
			recordedInStreak = append(recordedInStreak, resourceID)
		}
		if err != nil {
			if errors.Is(err, errResourceNotFound) {
				missingCount++
				s.logger.Debug().Err(err).Str("path", relPath).Msg("skipping resource that no longer exists")
				return nil
			}

			failures++
			failedCount++
			s.logger.Warn().Err(err).
				Int("failures", failures).
				Str("path", relPath).
				Msg("extraction failed after retries")

			if s.maxConsecutiveFailures > 0 && failures >= s.maxConsecutiveFailures {
				// A run of failures long enough to abort points at the extractor,
				// not at these files: forget the failures recorded during it, so
				// the files are tried again on the next walk.
				s.forgetFailedExtractions(recordedInStreak)
				return fmt.Errorf("aborting index walk: %d consecutive extraction failures, last error: %w", failures, err)
			}
			return nil
		}

		indexedCount++
		failures = 0
		recordedInStreak = nil
		return nil
	})

	// The context check comes first: a walk cut short reports that, whatever
	// the last file's error was.
	if ctxErr := ownerCtx.Err(); ctxErr != nil {
		return fmt.Errorf("index walk stopped: %w", ctxErr)
	}

	level := zerolog.InfoLevel
	if failedCount > 0 || missingCount > 0 {
		level = zerolog.WarnLevel
	}
	s.logger.WithLevel(level).Str("space", spaceID.GetOpaqueId()).
		Int("indexed", indexedCount).
		Int("unchanged", unchangedCount).
		Int("failed", failedCount).
		Int("not_found", missingCount).
		Int("failed_earlier", failedEarlierCount).
		Msg("index walk finished")

	if err != nil {
		return err
	}

	if attempted := indexedCount + failedCount + missingCount; missingCount >= _missingMinCount && missingCount*2 > attempted {
		return fmt.Errorf("index walk incomplete: %d of %d files were not found, which suggests the storage provider was unreachable", missingCount, attempted)
	}

	logDocCount(s.engine, s.logger)

	return nil
}

// TrashItem marks the item as deleted.
func (s *Service) TrashItem(_ context.Context, rID *provider.ResourceId) {
	err := s.engine.Delete(storagespace.FormatResourceID(rID))
	if err != nil {
		s.logger.Error().Err(err).Interface("Id", rID).Msg("failed to remove item from index")
	}
}

// PurgeItem removes a resource purged from the trash from the index, and with a
// folder its trashed descendants.
func (s *Service) PurgeItem(_ context.Context, rID *provider.ResourceId) {
	if err := s.engine.Purge(storagespace.FormatResourceID(rID)); err != nil {
		s.logger.Error().Err(err).Interface("Id", rID).Msg("failed to purge item from index")
	}
}

// UpsertItem indexes or stores Resource data fields.
func (s *Service) UpsertItem(ctx context.Context, ref *provider.Reference) {
	// A single extraction attempt that fails here (an upload while the
	// extractor restarts, say) is not recorded: the next walk tries the file
	// again, as before.
	_, err := s.upsertItem(ctx, ref, 0, false)
	switch {
	case err == nil:
	case errors.Is(err, errResourceNotFound):
		s.logger.Debug().Err(err).Msg("resource to upsert no longer exists")
	default:
		s.logger.Error().Err(err).Msg("failed to upsert resource")
	}
}

// upsertItem is the core extraction-and-index method. When retries > 0,
// a failed extraction is retried up to that many times with a fixed delay.
// With recordFailure, a failed extraction that is down to the file is recorded
// (see recordFailedExtraction); recorded reports whether that happened.
func (s *Service) upsertItem(ctx context.Context, ref *provider.Reference, retries int, recordFailure bool) (recorded bool, err error) {
	ctx2, stat, path, err := s.resolve(ctx, ref)
	if err != nil {
		return false, fmt.Errorf("could not resolve resource info for %s: %w", refString(ref), err)
	}

	if slices.Contains(_skipPathNames, path) || slices.Contains(_skipPathDirs, path) {
		s.logger.Info().Str("path", path).Msg("file won't be indexed")
		return false, nil
	}

	for _, skipPath := range _skipPathDirs {
		if strings.HasPrefix(path, skipPath+"/") {
			s.logger.Info().Str("path", path).Msg("file is in a directory that won't be indexed")
			return false, nil
		}
	}

	resourceID := storagespace.FormatResourceID(stat.Info.Id)

	var doc content.Document
	// fileFailed: at least one attempt reached the extractor and failed on
	// this file. When every attempt failed to connect, the extractor was down
	// and the failure says nothing about the file. An extractor that hits its
	// own timeout typically restarts, so the attempts after the first one fail
	// to connect: one attempt that got through is enough.
	fileFailed := false
	for attempt := range retries + 1 {
		doc, err = s.extractor.Extract(ctx2, stat.Info)
		if err == nil {
			break
		}
		if !unreachable(err) {
			fileFailed = true
		}
		if attempt < retries {
			s.logger.Debug().Err(err).
				Int("attempt", attempt+1).
				Str("path", path).
				Msg("extraction attempt failed, retrying")
			t := time.NewTimer(s.extractionRetryDelay)
			select {
			case <-ctx.Done():
				t.Stop()
				return false, fmt.Errorf("extraction for %s stopped: %w", path, ctx.Err())
			case <-t.C:
			}
		}
	}
	if err != nil {
		err = fmt.Errorf("extraction failed for %s: %w", path, err)
		// An extraction cut short by the context ending says nothing about the file.
		if recordFailure && fileFailed && ctx.Err() == nil {
			recorded = s.recordFailedExtraction(ctx2, resourceID, path, stat.GetInfo())
		}
		return recorded, err
	}

	r := newResource(resourceID, path, stat.GetInfo(), doc)
	r.Extracted = true

	if err = s.engine.Upsert(r.ID, r); err != nil {
		return false, fmt.Errorf("index upsert for %s: %w", path, err)
	}

	logDocCount(s.engine, s.logger)
	s.storeExtractedMetadata(ctx2, ref, stat.GetInfo().GetArbitraryMetadata().GetMetadata(), doc)
	return false, nil
}

// unreachable reports whether err says a service could not be connected to at
// all, as when the extractor is restarting, rather than failing while it
// worked on the file.
func unreachable(err error) bool {
	var opErr *net.OpError
	return errors.As(err, &opErr) && opErr.Op == "dial"
}

// newResource builds the index entry for a resource from its stat info and
// extracted document.
func newResource(resourceID, path string, info *provider.ResourceInfo, doc content.Document) engine.Resource {
	r := engine.Resource{
		ID: resourceID,
		RootID: storagespace.FormatResourceID(&provider.ResourceId{
			StorageId: info.GetId().GetStorageId(),
			OpaqueId:  info.GetId().GetSpaceId(),
			SpaceId:   info.GetId().GetSpaceId(),
		}),
		Path:     utils.MakeRelativePath(path),
		Type:     uint64(info.GetType()), //nolint:gosec // a resource type is a small non-negative enum value
		Document: doc,
	}
	r.Hidden = strings.HasPrefix(r.Path, ".")

	if parentID := info.GetParentId(); parentID != nil {
		r.ParentID = storagespace.FormatResourceID(parentID)
	}
	return r
}

// recordFailedExtraction notes in the index that the content extraction of a
// file failed and when, so that IndexSpace can leave the file alone until it
// changes or failedRetryInterval has passed. It reports whether it recorded
// anything; it does nothing when failedRetryInterval is 0.
//
// An entry that already exists keeps what was indexed before (its content,
// photo and location metadata, tags and Deleted flag): only the fields that say
// which version of the file failed, and when, change. A file with no entry yet
// gets one with its name and metadata only.
func (s *Service) recordFailedExtraction(ctx context.Context, resourceID, path string, info *provider.ResourceInfo) bool {
	if s.failedRetryInterval <= 0 {
		return false
	}

	// A file trashed or deleted while it was being extracted, a likely cause of
	// the failure, must not come back into the index.
	if _, err := statResource(ctx, &provider.Reference{ResourceId: info.GetId()}, s.gatewaySelector); err != nil {
		s.logger.Debug().Err(err).Str("path", path).Msg("not recording the failed extraction: the file is gone")
		return false
	}

	// Basic extraction only reads the stat info, so it cannot fail like the
	// content extraction did.
	basic, err := content.NewBasicExtractor(s.logger)
	if err == nil {
		var doc content.Document
		doc, err = basic.Extract(ctx, info)
		if err == nil {
			failedAt := s.now().UTC().Format(time.RFC3339Nano)
			err = s.engine.Update(resourceID, func(r *engine.Resource) {
				r.Mtime = doc.Mtime
				r.Size = doc.Size
				r.Extracted = false
				r.ExtractionFailedAt = failedAt
			})
			if errors.Is(err, engine.ErrResourceNotFound) {
				r := newResource(resourceID, path, info, doc)
				r.ExtractionFailedAt = failedAt
				err = s.engine.Upsert(r.ID, r)
			}
		}
	}
	if err != nil {
		s.logger.Error().Err(err).Str("path", path).Msg("could not record the failed extraction in the index")
		return false
	}
	return true
}

// forgetFailedExtractions clears the recorded failures of the given index
// entries, so that the next walk tries those files again.
func (s *Service) forgetFailedExtractions(ids []string) {
	for _, id := range ids {
		if err := s.engine.Update(id, func(r *engine.Resource) { r.ExtractionFailedAt = "" }); err != nil {
			s.logger.Error().Err(err).Str("id", id).Msg("could not clear a recorded failed extraction")
		}
	}
}

// failedEarlierAndUnchanged reports whether the indexed resource r records a
// failed extraction that is younger than failedRetryInterval, for a file that
// has not changed since. Any other mtime or size counts as a change, an older
// mtime included (restoring an earlier version), and a failure dated in the
// future (clock skew) counts as expired.
func (s *Service) failedEarlierAndUnchanged(r *engine.Resource, info *provider.ResourceInfo) bool {
	if s.failedRetryInterval <= 0 || r == nil || r.Extracted || r.ExtractionFailedAt == "" {
		return false
	}
	if info.GetType() != provider.ResourceType_RESOURCE_TYPE_FILE {
		return false
	}
	failedAt, err := time.Parse(time.RFC3339Nano, r.ExtractionFailedAt)
	now := s.now()
	if err != nil || failedAt.After(now) || now.Sub(failedAt) >= s.failedRetryInterval {
		return false
	}
	docMtime, err := time.Parse(time.RFC3339Nano, r.Mtime)
	if err != nil || !docMtime.Equal(utils.TSToTime(info.GetMtime())) || r.Size != info.GetSize() {
		return false
	}
	return true
}

// storeExtractedMetadata persists Tika-extracted audio, image, location, and
// photo metadata back to the storage provider so it is available outside the
// search index.
func (s *Service) storeExtractedMetadata(ctx context.Context, ref *provider.Reference, stored map[string]string, doc content.Document) {
	metadata := map[string]string{}
	addAudioMetadata(metadata, doc.Audio)
	addImageMetadata(metadata, doc.Image)
	addLocationMetadata(metadata, doc.Location)
	addPhotoMetadata(metadata, doc.Photo)

	// keys stored by an earlier extraction that this one no longer produced
	var stale []string
	for k := range stored {
		if _, ok := metadata[k]; !ok && isExtractedFacetKey(k) {
			stale = append(stale, k)
		}
	}
	slices.Sort(stale)

	if len(metadata) == 0 && len(stale) == 0 {
		return
	}

	s.logger.Trace().Str("name", doc.Name).Interface("metadata", metadata).Strs("stale", stale).Msg("Storing metadata")

	gatewayClient, err := s.gatewaySelector.Next()
	if err != nil {
		s.logger.Error().Err(err).Msg("could not retrieve client to store metadata")
		return
	}

	if len(stale) > 0 {
		resp, err := gatewayClient.UnsetArbitraryMetadata(ctx, &provider.UnsetArbitraryMetadataRequest{
			Ref:                   ref,
			ArbitraryMetadataKeys: stale,
		})
		if err != nil || resp.GetStatus().GetCode() != rpc.Code_CODE_OK {
			s.logger.Error().Err(err).Int32("status", int32(resp.GetStatus().GetCode())).Msg("error unsetting stale metadata")
		}
	}

	if len(metadata) == 0 {
		return
	}
	resp, err := gatewayClient.SetArbitraryMetadata(ctx, &provider.SetArbitraryMetadataRequest{
		Ref: ref,
		ArbitraryMetadata: &provider.ArbitraryMetadata{
			Metadata: metadata,
		},
	})
	if err != nil || resp.GetStatus().GetCode() != rpc.Code_CODE_OK {
		s.logger.Error().Err(err).Int32("status", int32(resp.GetStatus().GetCode())).Msg("error storing metadata")
	}
}

func isExtractedFacetKey(k string) bool {
	for _, p := range []string{"libre.graph.audio.", "libre.graph.image.", "libre.graph.location.", "libre.graph.photo."} {
		if strings.HasPrefix(k, p) {
			return true
		}
	}
	return false
}

// UpdateTags updates only the tags of an already-indexed resource without
// triggering a full content re-extraction via Tika. If the resource is not
// yet in the index it falls back to a full UpsertItem.
func (s *Service) UpdateTags(ctx context.Context, ref *provider.Reference) {
	_, stat, _ := s.resInfo(ctx, ref)
	if stat == nil {
		return
	}

	resourceID := storagespace.FormatResourceID(stat.Info.Id)

	// Read the current tags from ArbitraryMetadata.
	var newTags []string
	if m := stat.Info.ArbitraryMetadata.GetMetadata(); m != nil {
		if t, ok := m["tags"]; ok {
			newTags = tags.New(t).AsSlice()
		}
	}

	// Update only the tags field on the existing indexed resource. This
	// includes an entry recorded for a failed extraction: a tag change does
	// not change the content, so it does not retry the extraction. The walk
	// does, once the file changes or the retry interval has passed.
	err := s.engine.Update(resourceID, func(r *engine.Resource) {
		r.Tags = newTags
	})
	if err == nil {
		return
	}

	if errors.Is(err, engine.ErrResourceNotFound) {
		// Resource is not yet indexed — fall back to the full extraction path.
		s.logger.Debug().Str("id", resourceID).Msg("resource not in index, falling back to full upsert for tag update")
		s.UpsertItem(ctx, ref)
		return
	}

	s.logger.Error().Err(err).Str("id", resourceID).Msg("failed to update tags in index")
}

func addAudioMetadata(metadata map[string]string, audio *libregraph.Audio) {
	if audio == nil {
		return
	}
	marshalToStringMap(audio, metadata, "libre.graph.audio.")
}

func addImageMetadata(metadata map[string]string, image *libregraph.Image) {
	if image == nil {
		return
	}
	marshalToStringMap(image, metadata, "libre.graph.image.")
}

func addLocationMetadata(metadata map[string]string, location *libregraph.GeoCoordinates) {
	if location == nil {
		return
	}
	marshalToStringMap(location, metadata, "libre.graph.location.")
}

func addPhotoMetadata(metadata map[string]string, photo *libregraph.Photo) {
	if photo == nil {
		return
	}
	marshalToStringMap(photo, metadata, "libre.graph.photo.")
}

func marshalToStringMap[T libregraph.MappedNullable](source T, target map[string]string, prefix string) {
	// ToMap never returns a non-nil error ...
	m, _ := source.ToMap()

	for k, v := range m {
		if v == nil || isNonFinite(v) {
			continue
		}
		target[prefix+k] = valueToString(v)
	}
}

func isNonFinite(v any) bool {
	var f float64
	switch x := v.(type) {
	case *float32:
		f = float64(*x)
	case *float64:
		f = *x
	default:
		return false
	}
	return math.IsInf(f, 0) || math.IsNaN(f)
}

func valueToString(value any) string {
	if value == nil {
		return ""
	}

	switch v := value.(type) {
	case *string:
		return *v
	case *int32:
		return strconv.FormatInt(int64(*v), 10)
	case *int64:
		return strconv.FormatInt(*v, 10)
	case *float32:
		return strconv.FormatFloat(float64(*v), 'f', -1, 32)
	case *float64:
		return strconv.FormatFloat(*v, 'f', -1, 64)
	case *bool:
		return strconv.FormatBool(*v)
	case *time.Time:
		return v.Format(time.RFC3339)
	default:
		return fmt.Sprintf("%v", v)
	}
}

// RestoreItem makes the item available again.
func (s *Service) RestoreItem(ctx context.Context, ref *provider.Reference) {
	ctx2, stat, path := s.resInfo(ctx, ref)
	if ctx2 == nil || stat == nil || path == "" {
		return
	}

	restored, err := s.engine.Restore(storagespace.FormatResourceID(stat.Info.Id))
	if err != nil {
		s.logger.Error().Err(err).Msg("failed to restore the changed resource in the index")
	}
	s.purgeMissing(ctx2, restored)
}

// purgeMissing removes from the index the entries, among ids, whose resource
// no longer exists. Restoring a folder restores every entry indexed under its
// path, including those of resources purged from the trash meanwhile (for
// instance by a purge that failed part-way); left alone they would show up in
// search results again. An entry is removed only when the storage says it is
// not found: on any other answer it is kept.
func (s *Service) purgeMissing(ctx context.Context, ids []string) {
	if len(ids) == 0 {
		return
	}
	gatewayClient, err := s.gatewaySelector.Next()
	if err != nil {
		s.logger.Error().Err(err).Msg("could not check the restored entries: no gateway client")
		return
	}
	purged := 0
	for _, id := range ids {
		rid, err := storagespace.ParseID(id)
		if err != nil {
			continue
		}
		res, err := gatewayClient.Stat(ctx, &provider.StatRequest{Ref: &provider.Reference{ResourceId: &rid}})
		if err != nil || res.GetStatus().GetCode() != rpc.Code_CODE_NOT_FOUND {
			continue
		}
		if err := s.engine.Purge(id); err != nil {
			s.logger.Error().Err(err).Str("id", id).Msg("failed to purge a restored entry whose resource no longer exists")
			continue
		}
		purged++
	}
	if purged > 0 {
		s.logger.Info().Int("purged", purged).Int("checked", len(ids)).
			Msg("purged restored index entries whose resources no longer exist")
	}
}

// MoveItem updates the resource location and all of its necessary fields.
func (s *Service) MoveItem(ctx context.Context, ref *provider.Reference) {
	ctx2, stat, path := s.resInfo(ctx, ref)
	if ctx2 == nil || stat == nil || path == "" {
		return
	}

	if err := s.engine.Move(storagespace.FormatResourceID(stat.GetInfo().GetId()), storagespace.FormatResourceID(stat.GetInfo().GetParentId()), path); err != nil {
		s.logger.Error().Err(err).Msg("failed to move the changed resource in the index")
	}
}

// resInfo is resolve for the event handlers (UpdateTags, RestoreItem, MoveItem).
// It logs a failure once and returns nils, except when only the path could not
// be resolved: then it still returns the Stat result with an empty path, as
// before, so UpdateTags (which needs only the Stat result) still works.
func (s *Service) resInfo(ctx context.Context, ref *provider.Reference) (context.Context, *provider.StatResponse, string) {
	ctx2, stat, path, err := s.resolve(ctx, ref)
	switch {
	case err == nil:
		return ctx2, stat, path
	case errors.Is(err, errPathNotResolved):
		s.logger.Debug().Err(err).Str("ref", refString(ref)).Msg("could not resolve the resource's path")
		return ctx2, stat, ""
	case errors.Is(err, errResourceNotFound):
		s.logger.Debug().Err(err).Str("ref", refString(ref)).Msg("resource no longer exists")
	default:
		s.logger.Warn().Err(err).Str("ref", refString(ref)).Msg("could not resolve resource info")
	}
	return nil, nil, ""
}

// resolve returns the auth context, Stat response and space-relative path of
// ref. Stat CODE_NOT_FOUND is errResourceNotFound and a non-OK GetPath is
// errPathNotResolved (with the Stat result still returned); every other
// failure (auth, gateway, transport, deadline) is returned as its own error.
func (s *Service) resolve(ctx context.Context, ref *provider.Reference) (context.Context, *provider.StatResponse, string, error) {
	ownerCtx, err := getAuthContext(ctx, s.serviceAccountID, s.gatewaySelector, s.serviceAccountSecret, s.logger)
	if err != nil {
		return nil, nil, "", fmt.Errorf("auth context: %w", err)
	}

	statRes, err := statResource(ownerCtx, ref, s.gatewaySelector)
	if err != nil {
		return nil, nil, "", err
	}

	r, err := ResolveReference(ownerCtx, ref, statRes.GetInfo(), s.gatewaySelector)
	if err != nil {
		if errors.Is(err, errPathNotResolved) {
			return ownerCtx, statRes, "", err
		}
		return nil, nil, "", fmt.Errorf("get path: %w", err)
	}
	if r.GetPath() == "" {
		return ownerCtx, statRes, "", errPathNotResolved
	}

	return ownerCtx, statRes, r.GetPath(), nil
}

// refString describes ref for logs and errors: its path, or its resource ID.
func refString(ref *provider.Reference) string {
	if p := ref.GetPath(); p != "" {
		return p
	}
	return storagespace.FormatResourceID(ref.GetResourceId())
}
