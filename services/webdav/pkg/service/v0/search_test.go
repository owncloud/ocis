package svc

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/owncloud/ocis/v2/ocis-pkg/log"
	searchmsg "github.com/owncloud/ocis/v2/protogen/gen/ocis/messages/search/v0"
	searchsvc "github.com/owncloud/ocis/v2/protogen/gen/ocis/services/search/v0"
	searchmocks "github.com/owncloud/ocis/v2/protogen/gen/ocis/services/search/v0/mocks"
	"github.com/owncloud/ocis/v2/services/webdav/pkg/config"
	"github.com/owncloud/reva/v2/pkg/utils"
	"github.com/stretchr/testify/mock"
	"go-micro.dev/v4/client"
	merrors "go-micro.dev/v4/errors"
	"google.golang.org/protobuf/proto"
)

// a file found in a project space
func newSearchMatch() *searchmsg.Match {
	return &searchmsg.Match{
		Entity: &searchmsg.Entity{
			Ref: &searchmsg.Reference{
				ResourceId: &searchmsg.ResourceID{StorageId: "storage-1", SpaceId: "space-1"},
				Path:       "./a.txt",
			},
			Id:   &searchmsg.ResourceID{StorageId: "storage-1", SpaceId: "space-1", OpaqueId: "opaque-1"},
			Name: "a.txt",
		},
	}
}

// propValue returns the value of the named property of a search result
func propValue(t *testing.T, match *searchmsg.Match, publicURL, name string) (string, bool) {
	t.Helper()
	rsp, err := matchToPropResponse(match, "/remote.php/dav/spaces", publicURL)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	for _, propstat := range rsp.Propstat {
		for _, p := range propstat.Prop {
			if p.XMLName.Local == name {
				return string(p.InnerXML), true
			}
		}
	}
	return "", false
}

// a file found in a share, its reference points into the share jail but its id is the one of the file
func newShareSearchMatch() *searchmsg.Match {
	match := newSearchMatch()
	match.Entity.Ref.ResourceId = &searchmsg.ResourceID{
		StorageId: utils.ShareStorageProviderID,
		SpaceId:   utils.ShareStorageSpaceID,
		OpaqueId:  "share-1",
	}
	return match
}

// the "!" of the file id is escaped, the same as in the permanent link of a PROPFIND response
const expectedPrivateLink = "https://cloud.example.com/f/storage-1$space-1%21opaque-1"

func TestMatchToPropResponsePrivateLink(t *testing.T) {
	tests := []struct {
		name      string
		match     *searchmsg.Match
		publicURL string
		expected  string
	}{
		{"public url", newSearchMatch(), "https://cloud.example.com", expectedPrivateLink},
		{"public url with a trailing slash", newSearchMatch(), "https://cloud.example.com/", expectedPrivateLink},
		{"public url with a path", newSearchMatch(), "https://example.com/cloud", "https://example.com/cloud/f/storage-1$space-1%21opaque-1"},
		{"file in a share", newShareSearchMatch(), "https://cloud.example.com", expectedPrivateLink},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			link, ok := propValue(t, tt.match, tt.publicURL, "oc:privatelink")
			if !ok {
				t.Fatal("expected oc:privatelink in the search result")
			}
			if link != tt.expected {
				t.Errorf("expected oc:privatelink %q, got %q", tt.expected, link)
			}
		})
	}
}

func TestMatchToPropResponseWithoutAValidPublicURL(t *testing.T) {
	if link, ok := propValue(t, newSearchMatch(), "://no-scheme", "oc:privatelink"); ok {
		t.Errorf("expected no oc:privatelink, got %q", link)
	}
}

func TestSendSearchResponseUsesThePublicURL(t *testing.T) {
	g := Webdav{
		config: &config.Config{OcisPublicURL: "https://cloud.example.com"},
		log:    log.NopLogger(),
	}
	w := httptest.NewRecorder()
	r := httptest.NewRequest("REPORT", "/remote.php/dav/spaces/", nil)

	g.sendSearchResponse(&searchsvc.SearchResponse{
		Matches:      []*searchmsg.Match{newSearchMatch()},
		TotalMatches: 1,
	}, w, r)

	if w.Code != http.StatusMultiStatus {
		t.Fatalf("expected status %d, got %d", http.StatusMultiStatus, w.Code)
	}
	expected := "<oc:privatelink>" + expectedPrivateLink + "</oc:privatelink>"
	if body := w.Body.String(); !strings.Contains(body, expected) {
		t.Errorf("expected the response to contain %q, got %s", expected, body)
	}
}

func TestSearchErrorResponse(t *testing.T) {
	tests := []struct {
		name       string
		err        error
		wantStatus int
		wantMsg    string
	}{
		{"bad request", merrors.BadRequest("search", "empty query provided"), http.StatusBadRequest, "empty query provided"},
		{"forbidden", merrors.Forbidden("search", "vault search requires multi-factor authentication"), http.StatusForbidden, "vault search requires multi-factor authentication"},
		{"not found", merrors.NotFound("search", "space not found"), http.StatusNotFound, "space not found"},
		{"anything else", merrors.InternalServerError("search", "boom"), http.StatusInternalServerError, "could not get search results"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := searchErrorResponse(tt.err)
			if got.HTTPStatusCode != tt.wantStatus {
				t.Errorf("status = %d, want %d", got.HTTPStatusCode, tt.wantStatus)
			}
			if got.Message != tt.wantMsg {
				t.Errorf("message = %q, want %q", got.Message, tt.wantMsg)
			}
		})
	}
}

func TestSearchScopesToTheRequestPath(t *testing.T) {
	tests := []struct {
		name    string
		path    string
		wantRef *searchmsg.Reference
	}{
		{"spaces root", "/dav/spaces", nil},
		{"spaces root with slash", "/dav/spaces/", nil},
		{"remote.php spaces root", "/remote.php/dav/spaces", nil},
		{"remote.php spaces root with slash", "/remote.php/dav/spaces/", nil},
		{"files endpoint", "/dav/files/admin", nil},
		{"legacy webdav endpoint", "/webdav/folder", nil},
		{
			"space",
			"/dav/spaces/storage-1$space-1",
			&searchmsg.Reference{
				ResourceId: &searchmsg.ResourceID{StorageId: "storage-1", SpaceId: "space-1"},
				Path:       ".",
			},
		},
		{
			"remote.php space",
			"/remote.php/dav/spaces/storage-1$space-1/",
			&searchmsg.Reference{
				ResourceId: &searchmsg.ResourceID{StorageId: "storage-1", SpaceId: "space-1"},
				Path:       ".",
			},
		},
		{
			"folder in a space",
			"/dav/spaces/storage-1$space-1/folder/sub",
			&searchmsg.Reference{
				ResourceId: &searchmsg.ResourceID{StorageId: "storage-1", SpaceId: "space-1"},
				Path:       "./folder/sub",
			},
		},
		{
			"remote.php folder addressed by node id",
			"/remote.php/dav/spaces/storage-1$space-1!opaque-1/sub",
			&searchmsg.Reference{
				ResourceId: &searchmsg.ResourceID{StorageId: "storage-1", SpaceId: "space-1", OpaqueId: "opaque-1"},
				Path:       "./sub",
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			searchClient := searchmocks.NewSearchProviderService(t)
			var got *searchsvc.SearchRequest
			searchClient.EXPECT().Search(mock.Anything, mock.Anything).
				RunAndReturn(func(_ context.Context, req *searchsvc.SearchRequest, _ ...client.CallOption) (*searchsvc.SearchResponse, error) {
					got = req
					return &searchsvc.SearchResponse{}, nil
				})
			g := Webdav{
				config:       &config.Config{},
				log:          log.NopLogger(),
				searchClient: searchClient,
			}
			body := `<oc:search-files xmlns:oc="http://owncloud.org/ns"><oc:search><oc:pattern>foo</oc:pattern><oc:limit>5</oc:limit></oc:search></oc:search-files>`
			w := httptest.NewRecorder()
			r := httptest.NewRequest("REPORT", tt.path, strings.NewReader(body))

			g.Search(w, r)

			if w.Code != http.StatusMultiStatus {
				t.Fatalf("expected status %d, got %d", http.StatusMultiStatus, w.Code)
			}
			if got.GetQuery() != "foo" || got.GetPageSize() != 5 {
				t.Errorf("unexpected query %q or page size %d", got.GetQuery(), got.GetPageSize())
			}
			if !proto.Equal(got.GetRef(), tt.wantRef) {
				t.Errorf("ref = %v, want %v", got.GetRef(), tt.wantRef)
			}
		})
	}
}
