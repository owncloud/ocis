package svc

import (
	"context"
	"net/http"
	"strings"

	gateway "github.com/cs3org/go-cs3apis/cs3/gateway/v1beta1"
	rpc "github.com/cs3org/go-cs3apis/cs3/rpc/v1beta1"
	provider "github.com/cs3org/go-cs3apis/cs3/storage/provider/v1beta1"
	"github.com/go-chi/render"
	libregraph "github.com/owncloud/libre-graph-api-go"
	searchsvc "github.com/owncloud/ocis/v2/protogen/gen/ocis/services/search/v0"
	"github.com/owncloud/ocis/v2/services/graph/pkg/errorcode"
	revaCtx "github.com/owncloud/ocis/v2/reva/pkg/ctx"
	"github.com/owncloud/ocis/v2/reva/pkg/events"
	"github.com/owncloud/ocis/v2/reva/pkg/storagespace"
	"github.com/owncloud/ocis/v2/reva/pkg/tags"
	"github.com/owncloud/ocis/v2/reva/pkg/utils"
	"go-micro.dev/v4/metadata"
)

// GetTags returns all available tags
func (g Graph) GetTags(w http.ResponseWriter, r *http.Request) {
	th := r.Header.Get(revaCtx.TokenHeader)
	ctx := revaCtx.ContextSetToken(r.Context(), th)
	ctx = metadata.Set(ctx, revaCtx.TokenHeader, th)
	sr, err := g.searchService.Search(ctx, &searchsvc.SearchRequest{
		Query:    "Tags:*",
		PageSize: -1,
	})
	if err != nil {
		g.logger.Error().Err(err).Msg("Could not search for tags")
		w.WriteHeader(http.StatusInternalServerError)
		return
	}

	tagList := tags.New("")
	for _, match := range sr.Matches {
		for _, tag := range match.Entity.Tags {
			tagList.Add(tag)
		}
	}

	tagCollection := libregraph.NewCollectionOfTags()
	tagCollection.Value = tagList.AsSlice()

	render.Status(r, http.StatusOK)
	render.JSON(w, r, tagCollection)
}

// AssignTags assigns a tag to a resource
func (g Graph) AssignTags(w http.ResponseWriter, r *http.Request) {
	var (
		assignment libregraph.TagAssignment
		ctx        = r.Context()
	)

	if err := StrictJSONUnmarshal(r.Body, &assignment); err != nil {
		g.logger.Debug().Err(err).Msg("could not decode tag assignment request")
		errorcode.InvalidRequest.Render(w, r, http.StatusBadRequest, "invalid body schema definition")
		return
	}

	rid, err := storagespace.ParseID(assignment.ResourceId)
	if err != nil {
		g.logger.Debug().Err(err).Msg("could not parse resourceId")
		errorcode.InvalidRequest.Render(w, r, http.StatusBadRequest, "invalid resourceId")
		return
	}

	client, err := g.gatewaySelector.Next()
	if err != nil {
		g.logger.Error().Err(err).Msg("error selecting next gateway client")
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	sres, err := client.Stat(ctx, &provider.StatRequest{
		Ref: &provider.Reference{ResourceId: &rid},
	})
	if err != nil {
		g.logger.Error().Err(err).Msg("error stating file")
		w.WriteHeader(http.StatusInternalServerError)
		return
	}

	if sres.GetStatus().GetCode() != rpc.Code_CODE_OK {
		errorcode.InvalidRequest.Render(w, r, http.StatusBadRequest, "can't stat resource")
		return
	}

	// use resource id from stat response to work on the actual resource and not a share jail item
	rid = *sres.GetInfo().GetId()

	pm := sres.GetInfo().GetPermissionSet()
	if pm == nil {
		g.logger.Error().Err(err).Msg("no permissionset on file")
		w.WriteHeader(http.StatusInternalServerError)
		return
	}

	// it says we need "write access" to set tags. One of those should do
	if !pm.InitiateFileUpload && !pm.CreateContainer {
		g.logger.Info().Msg("no permission to create a tag")
		w.WriteHeader(http.StatusForbidden)
		return
	}

	var currentTags string
	if m := sres.GetInfo().GetArbitraryMetadata().GetMetadata(); m != nil {
		currentTags = m["tags"]
	}

	allTags := tags.New(currentTags)
	ok, err := allTags.AddValidated(tags.MaxLengthValidator(g.config.Validation.MaxTagLength), assignment.Tags...)
	if err != nil {
		errorcode.InvalidRequest.Render(w, r, http.StatusBadRequest, err.Error())
		return
	}
	if !ok {
		errorcode.InvalidRequest.Render(w, r, http.StatusBadRequest, "no new tags in createtagsrequest or maximum reached")
		return
	}

	resp, err := client.SetArbitraryMetadata(ctx, &provider.SetArbitraryMetadataRequest{
		Ref: &provider.Reference{ResourceId: &rid},
		ArbitraryMetadata: &provider.ArbitraryMetadata{
			Metadata: map[string]string{
				"tags": allTags.AsList(),
			},
		},
	})
	if err != nil || resp.GetStatus().GetCode() != rpc.Code_CODE_OK {
		g.logger.Error().Err(err).Interface("status", resp.GetStatus()).Msg("error setting tags")
		if resp.GetStatus().GetCode() == rpc.Code_CODE_LOCKED {
			errorcode.InvalidRequest.Render(w, r, http.StatusLocked, "file is locked")
			return
		}
		w.WriteHeader(http.StatusInternalServerError)
		return
	}

	if g.eventsPublisher != nil {
		ev := events.TagsAdded{
			// The tags as requested, including any that were already present.
			Tags: strings.Join(assignment.Tags, ","),
			Ref: &provider.Reference{
				ResourceId: &rid,
				Path:       ".",
			},
			SpaceOwner: sres.Info.Owner,
			Executant:  revaCtx.ContextMustGetUser(r.Context()).Id,
			Timestamp:  utils.TSNow(),
		}
		if err := events.Publish(r.Context(), g.eventsPublisher, ev); err != nil {
			g.logger.Error().Err(err).Msg("Failed to publish TagsAdded event")

			// Roll back the metadata change so the search index and the
			// file metadata do not diverge. Not atomic, see publishTagsRemoved.
			if _, rollbackErr := client.SetArbitraryMetadata(ctx, &provider.SetArbitraryMetadataRequest{
				Ref: ev.Ref,
				ArbitraryMetadata: &provider.ArbitraryMetadata{
					Metadata: map[string]string{
						"tags": currentTags,
					},
				},
			}); rollbackErr != nil {
				g.logger.Error().Err(rollbackErr).Msg("failed to rollback tags after publish failure")
			}
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
	}
}

// UnassignTags removes a tag from a resource
func (g Graph) UnassignTags(w http.ResponseWriter, r *http.Request) {
	var (
		unassignment libregraph.TagUnassignment
		ctx          = r.Context()
	)

	if err := StrictJSONUnmarshal(r.Body, &unassignment); err != nil {
		g.logger.Debug().Err(err).Msg("could not decode tag assignment request")
		errorcode.InvalidRequest.Render(w, r, http.StatusBadRequest, "invalid body schema definition")
		return
	}

	rid, err := storagespace.ParseID(unassignment.ResourceId)
	if err != nil {
		g.logger.Debug().Err(err).Msg("could not parse resourceId")
		errorcode.InvalidRequest.Render(w, r, http.StatusBadRequest, "invalid resourceId")
		return
	}

	client, err := g.gatewaySelector.Next()
	if err != nil {
		g.logger.Error().Err(err).Msg("error selecting next gateway client")
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	sres, err := client.Stat(ctx, &provider.StatRequest{
		Ref: &provider.Reference{ResourceId: &rid},
	})
	if err != nil {
		g.logger.Error().Err(err).Msg("error stating file")
		w.WriteHeader(http.StatusInternalServerError)
		return
	}

	if sres.GetStatus().GetCode() != rpc.Code_CODE_OK {
		errorcode.InvalidRequest.Render(w, r, http.StatusBadRequest, "can't stat resource")
		return
	}

	// use resource id from stat response to work on the actual resource and not a share jail item
	rid = *sres.GetInfo().GetId()

	pm := sres.GetInfo().GetPermissionSet()
	if pm == nil {
		g.logger.Error().Err(err).Msg("no permissionset on file")
		w.WriteHeader(http.StatusInternalServerError)
		return
	}

	// it says we need "write access" to set tags. One of those should do
	if !pm.InitiateFileUpload && !pm.CreateContainer {
		g.logger.Info().Msg("no permission to create a tag")
		w.WriteHeader(http.StatusForbidden)
		return
	}

	var currentTags string
	if m := sres.GetInfo().GetArbitraryMetadata().GetMetadata(); m != nil {
		currentTags = m["tags"]
	}

	allTags := tags.New(currentTags)
	tagsChanged := allTags.Remove(unassignment.Tags...)
	if tagsChanged {
		// Tags were present in metadata — update the file.
		resp, err := client.SetArbitraryMetadata(ctx, &provider.SetArbitraryMetadataRequest{
			Ref: &provider.Reference{ResourceId: &rid},
			ArbitraryMetadata: &provider.ArbitraryMetadata{
				Metadata: map[string]string{
					"tags": allTags.AsList(),
				},
			},
		})
		if err != nil || resp.GetStatus().GetCode() != rpc.Code_CODE_OK {
			g.logger.Error().Err(err).Msg("error setting tags")
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
	}

	// Always publish the event so the search index gets updated,
	// even if the tag was already absent from file metadata.
	ev := events.TagsRemoved{
		// The tags as requested, including any that were not present.
		Tags: strings.Join(unassignment.Tags, ","),
		Ref: &provider.Reference{
			ResourceId: &rid,
			Path:       ".",
		},
		SpaceOwner: sres.Info.Owner,
		Executant:  revaCtx.ContextMustGetUser(ctx).Id,
		Timestamp:  utils.TSNow(),
	}
	if g.publishTagsRemoved(ctx, client, ev, tagsChanged, currentTags) != nil {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
}

// publishTagsRemoved publishes a TagsRemoved event and rolls back the metadata
// change if publishing fails. Returns nil on success or if no publisher is configured.
func (g Graph) publishTagsRemoved(ctx context.Context, client gateway.GatewayAPIClient, ev events.TagsRemoved, tagsChanged bool, previousTags string) error {
	if g.eventsPublisher == nil {
		return nil
	}

	if err := events.Publish(ctx, g.eventsPublisher, ev); err != nil {
		g.logger.Error().Err(err).Msg("Failed to publish TagsRemoved event")

		// Try to rollback the metadata change so we don't leave the
		// system in an inconsistent state (metadata updated but search
		// index not notified).
		// NOTE: this rollback is not atomic — another request could
		// modify the tags between our SetArbitraryMetadata and this
		// restore. A proper fix would require locking the resource.
		if tagsChanged {
			if _, rollbackErr := client.SetArbitraryMetadata(ctx, &provider.SetArbitraryMetadataRequest{
				Ref: ev.Ref,
				ArbitraryMetadata: &provider.ArbitraryMetadata{
					Metadata: map[string]string{
						"tags": previousTags,
					},
				},
			}); rollbackErr != nil {
				g.logger.Error().Err(rollbackErr).Msg("failed to rollback tags after publish failure")
			}
		}

		return err
	}

	return nil
}
