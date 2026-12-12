package command

import (
	"context"
	"testing"

	gateway "github.com/cs3org/go-cs3apis/cs3/gateway/v1beta1"
	rpc "github.com/cs3org/go-cs3apis/cs3/rpc/v1beta1"
	collaboration "github.com/cs3org/go-cs3apis/cs3/sharing/collaboration/v1beta1"
	provider "github.com/cs3org/go-cs3apis/cs3/storage/provider/v1beta1"
	"github.com/owncloud/reva/v2/pkg/rgrpc/todo/pool"
	cs3mocks "github.com/owncloud/reva/v2/tests/cs3mocks/mocks"
	"github.com/stretchr/testify/mock"
	"google.golang.org/grpc"
)

func testGatewaySelector(t *testing.T, gwc gateway.GatewayAPIClient) pool.Selectable[gateway.GatewayAPIClient] {
	t.Helper()
	t.Cleanup(func() {
		pool.RemoveSelector("GatewaySelector" + t.Name())
	})
	return pool.GetSelector[gateway.GatewayAPIClient](
		"GatewaySelector",
		t.Name(),
		func(_ grpc.ClientConnInterface) gateway.GatewayAPIClient {
			return gwc
		},
	)
}

func TestRemoveReverseOrphanShare(t *testing.T) {
	share := &collaboration.Share{
		Id: &collaboration.ShareId{OpaqueId: "share-1"},
		ResourceId: &provider.ResourceId{
			StorageId: "storage-1",
			SpaceId:   "space-1",
			OpaqueId:  "node-1",
		},
	}
	grantNotFound := &collaboration.RemoveShareResponse{
		Status: &rpc.Status{Code: rpc.Code_CODE_NOT_FOUND, Message: "remove grant: error: not found: grant not found"},
	}
	listed := func(shares ...*collaboration.Share) *collaboration.ListSharesResponse {
		return &collaboration.ListSharesResponse{
			Status: &rpc.Status{Code: rpc.Code_CODE_OK},
			Shares: shares,
		}
	}

	t.Run("removed share", func(t *testing.T) {
		gwc := cs3mocks.NewGatewayAPIClient(t)
		gwc.EXPECT().RemoveShare(mock.Anything, mock.Anything).Return(&collaboration.RemoveShareResponse{
			Status: &rpc.Status{Code: rpc.Code_CODE_OK},
		}, nil)

		if err := removeReverseOrphanShare(context.Background(), testGatewaySelector(t, gwc), share); err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
	})

	t.Run("missing grant after the share entry is gone", func(t *testing.T) {
		gwc := cs3mocks.NewGatewayAPIClient(t)
		gwc.EXPECT().RemoveShare(mock.Anything, mock.Anything).Return(grantNotFound, nil)
		gwc.EXPECT().ListShares(mock.Anything, mock.Anything).Return(listed(
			&collaboration.Share{Id: &collaboration.ShareId{OpaqueId: "share-2"}},
		), nil)

		if err := removeReverseOrphanShare(context.Background(), testGatewaySelector(t, gwc), share); err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
	})

	t.Run("share entry is still listed", func(t *testing.T) {
		gwc := cs3mocks.NewGatewayAPIClient(t)
		gwc.EXPECT().RemoveShare(mock.Anything, mock.Anything).Return(grantNotFound, nil)
		gwc.EXPECT().ListShares(mock.Anything, mock.Anything).Return(listed(share), nil)

		if err := removeReverseOrphanShare(context.Background(), testGatewaySelector(t, gwc), share); err == nil {
			t.Fatal("expected an error")
		}
	})

	t.Run("shares cannot be listed", func(t *testing.T) {
		gwc := cs3mocks.NewGatewayAPIClient(t)
		gwc.EXPECT().RemoveShare(mock.Anything, mock.Anything).Return(grantNotFound, nil)
		gwc.EXPECT().ListShares(mock.Anything, mock.Anything).Return(&collaboration.ListSharesResponse{
			Status: &rpc.Status{Code: rpc.Code_CODE_INTERNAL},
		}, nil)

		if err := removeReverseOrphanShare(context.Background(), testGatewaySelector(t, gwc), share); err == nil {
			t.Fatal("expected an error")
		}
	})
}
