package search_test

import (
	"context"

	gateway "github.com/cs3org/go-cs3apis/cs3/gateway/v1beta1"
	userv1beta1 "github.com/cs3org/go-cs3apis/cs3/identity/user/v1beta1"
	sprovider "github.com/cs3org/go-cs3apis/cs3/storage/provider/v1beta1"
	typesv1beta1 "github.com/cs3org/go-cs3apis/cs3/types/v1beta1"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/owncloud/ocis/v2/ocis-pkg/log"
	"github.com/owncloud/ocis/v2/services/search/pkg/config"
	"github.com/owncloud/ocis/v2/services/search/pkg/content"
	contentMocks "github.com/owncloud/ocis/v2/services/search/pkg/content/mocks"
	"github.com/owncloud/ocis/v2/services/search/pkg/engine"
	bleveEngine "github.com/owncloud/ocis/v2/services/search/pkg/engine/bleve"
	"github.com/owncloud/ocis/v2/services/search/pkg/search"
	revactx "github.com/owncloud/reva/v2/pkg/ctx"
	"github.com/owncloud/reva/v2/pkg/rgrpc/status"
	"github.com/owncloud/reva/v2/pkg/rgrpc/todo/pool"
	cs3mocks "github.com/owncloud/reva/v2/tests/cs3mocks/mocks"
	"github.com/stretchr/testify/mock"
	"google.golang.org/grpc"
)

// End to end with the real Bleve engine: a file purged from storage while its
// folder was in the trash must not come back into the index when the folder is
// restored (#13236).
var _ = Describe("Restoring a folder whose child was purged", func() {
	It("does not bring the purged child back into the index", func() {
		mapping, err := engine.BuildBleveMapping()
		Expect(err).ToNot(HaveOccurred())
		indexGetter := bleveEngine.NewIndexGetterMemory(mapping)
		idx, _, err := indexGetter.GetIndex()
		Expect(err).ToNot(HaveOccurred())
		eng := engine.NewBleveEngine(indexGetter, nil)

		folder := &sprovider.ResourceInfo{
			Id:       &sprovider.ResourceId{StorageId: "storageid", SpaceId: "spaceid", OpaqueId: "folder"},
			ParentId: &sprovider.ResourceId{StorageId: "storageid", SpaceId: "spaceid", OpaqueId: "spaceid"},
			Type:     sprovider.ResourceType_RESOURCE_TYPE_CONTAINER,
			Path:     "./a",
			Mtime:    &typesv1beta1.Timestamp{Seconds: 4000},
		}
		Expect(eng.Upsert("storageid$spaceid!folder", engine.Resource{
			ID: "storageid$spaceid!folder", RootID: "storageid$spaceid!spaceid", ParentID: "storageid$spaceid!spaceid",
			Path: "./a", Type: uint64(sprovider.ResourceType_RESOURCE_TYPE_CONTAINER), Document: content.Document{Name: "a"},
		})).To(Succeed())
		Expect(eng.Upsert("storageid$spaceid!purged", engine.Resource{
			ID: "storageid$spaceid!purged", RootID: "storageid$spaceid!spaceid", ParentID: "storageid$spaceid!folder",
			Path: "./a/file.txt", Type: uint64(sprovider.ResourceType_RESOURCE_TYPE_FILE), Document: content.Document{Name: "file.txt"},
		})).To(Succeed())

		// The folder goes to the trash; the file inside it is then purged from storage.
		Expect(eng.Delete("storageid$spaceid!folder")).To(Succeed())

		gatewayClient := &cs3mocks.GatewayAPIClient{}
		pool.RemoveSelector("GatewaySelector" + "com.owncloud.api.gateway")
		selector := pool.GetSelector[gateway.GatewayAPIClient]("GatewaySelector", "com.owncloud.api.gateway",
			func(cc grpc.ClientConnInterface) gateway.GatewayAPIClient { return gatewayClient })
		gatewayClient.On("Authenticate", mock.Anything, mock.Anything).Return(&gateway.AuthenticateResponse{
			Status: status.NewOK(context.Background()), Token: "authtoken",
		}, nil)
		gatewayClient.On("GetPath", mock.Anything, mock.MatchedBy(func(r *sprovider.GetPathRequest) bool {
			return r.GetResourceId().GetOpaqueId() == "folder"
		})).Return(&sprovider.GetPathResponse{Status: status.NewOK(context.Background()), Path: "./a"}, nil)
		gatewayClient.On("Stat", mock.Anything, mock.MatchedBy(func(r *sprovider.StatRequest) bool {
			return r.GetRef().GetResourceId().GetOpaqueId() == "folder"
		})).Return(&sprovider.StatResponse{Status: status.NewOK(context.Background()), Info: folder}, nil)
		gatewayClient.On("Stat", mock.Anything, mock.MatchedBy(func(r *sprovider.StatRequest) bool {
			return r.GetRef().GetResourceId().GetOpaqueId() == "purged"
		})).Return(&sprovider.StatResponse{Status: status.NewNotFound(context.Background(), "purged")}, nil)

		s := search.NewService(selector, eng, &contentMocks.Extractor{}, log.NewLogger(), &config.Config{})
		ctx := revactx.ContextSetUser(context.Background(), &userv1beta1.User{Id: &userv1beta1.UserId{OpaqueId: "user"}})
		s.RestoreItem(ctx, &sprovider.Reference{ResourceId: folder.Id})

		doc, err := idx.Document("storageid$spaceid!purged")
		Expect(err).ToNot(HaveOccurred())
		Expect(doc).To(BeNil(), "the purged file is back in the index, marked not deleted")
		folderDoc, err := idx.Document("storageid$spaceid!folder")
		Expect(err).ToNot(HaveOccurred())
		Expect(folderDoc).ToNot(BeNil(), "the restored folder stays in the index")
	})
})
