package service_test

import (
	"context"
	"encoding/json"
	"reflect"
	"time"

	settingsmsg "github.com/owncloud/ocis/v2/protogen/gen/ocis/messages/settings/v0"

	gateway "github.com/cs3org/go-cs3apis/cs3/gateway/v1beta1"
	user "github.com/cs3org/go-cs3apis/cs3/identity/user/v1beta1"
	rpc "github.com/cs3org/go-cs3apis/cs3/rpc/v1beta1"
	provider "github.com/cs3org/go-cs3apis/cs3/storage/provider/v1beta1"
	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/owncloud/ocis/v2/reva/pkg/events"
	"github.com/owncloud/ocis/v2/reva/pkg/rgrpc/todo/pool"
	"github.com/owncloud/ocis/v2/reva/pkg/store"
	"github.com/owncloud/ocis/v2/reva/pkg/utils"
	cs3mocks "github.com/owncloud/ocis/v2/reva/tests/cs3mocks/mocks"
	"github.com/stretchr/testify/mock"
	"go-micro.dev/v4/client"
	microevents "go-micro.dev/v4/events"
	microstore "go-micro.dev/v4/store"
	"go.opentelemetry.io/otel/trace"
	"google.golang.org/grpc"

	"github.com/owncloud/ocis/v2/ocis-pkg/log"
	ehmsg "github.com/owncloud/ocis/v2/protogen/gen/ocis/messages/eventhistory/v0"
	ehsvc "github.com/owncloud/ocis/v2/protogen/gen/ocis/services/eventhistory/v0"
	"github.com/owncloud/ocis/v2/protogen/gen/ocis/services/eventhistory/v0/mocks"
	settingssvc "github.com/owncloud/ocis/v2/protogen/gen/ocis/services/settings/v0"
	"github.com/owncloud/ocis/v2/services/userlog/pkg/config"
	"github.com/owncloud/ocis/v2/services/userlog/pkg/service"
)

var _ = Describe("UserlogService", func() {
	var (
		cfg = &config.Config{
			MaxConcurrency: 5,
		}

		ul  *service.UserlogService
		bus testBus
		sto microstore.Store

		gatewayClient   *cs3mocks.GatewayAPIClient
		gatewaySelector pool.Selectable[gateway.GatewayAPIClient]

		ehc mocks.EventHistoryService
		vc  settingssvc.MockValueService
	)

	BeforeEach(func() {
		var err error
		sto = store.Create()
		bus = testBus(make(chan events.Event))

		pool.RemoveSelector("GatewaySelector" + "com.owncloud.api.gateway")
		gatewayClient = &cs3mocks.GatewayAPIClient{}
		gatewaySelector = pool.GetSelector[gateway.GatewayAPIClient](
			"GatewaySelector",
			"com.owncloud.api.gateway",
			func(cc grpc.ClientConnInterface) gateway.GatewayAPIClient {
				return gatewayClient
			},
		)

		o := utils.AppendJSONToOpaque(nil, "grants", map[string]*provider.ResourcePermissions{"userid": {Stat: true}})
		gatewayClient.On("ListStorageSpaces", mock.Anything, mock.Anything).Return(&provider.ListStorageSpacesResponse{StorageSpaces: []*provider.StorageSpace{
			{
				Opaque:    o,
				SpaceType: "project",
			},
		}, Status: &rpc.Status{Code: rpc.Code_CODE_OK}}, nil)
		gatewayClient.On("GetUser", mock.Anything, mock.Anything).Return(&user.GetUserResponse{User: &user.User{Id: &user.UserId{OpaqueId: "userid"}}, Status: &rpc.Status{Code: rpc.Code_CODE_OK}}, nil)
		gatewayClient.On("Authenticate", mock.Anything, mock.Anything).Return(&gateway.AuthenticateResponse{Status: &rpc.Status{Code: rpc.Code_CODE_OK}}, nil)
		vc.GetValueByUniqueIdentifiersFunc = func(ctx context.Context, req *settingssvc.GetValueByUniqueIdentifiersRequest, opts ...client.CallOption) (*settingssvc.GetValueResponse, error) {
			return &settingssvc.GetValueResponse{
				Value: &settingsmsg.ValueWithIdentifier{
					Value: &settingsmsg.Value{
						Value: &settingsmsg.Value_CollectionValue{
							CollectionValue: &settingsmsg.CollectionValue{
								Values: []*settingsmsg.CollectionOption{
									{
										Key:    "in-app",
										Option: &settingsmsg.CollectionOption_BoolValue{BoolValue: true},
									},
								},
							},
						},
					},
				},
			}, nil
		}

		ul, err = service.NewUserlogService(
			service.Config(cfg),
			service.Stream(bus),
			service.Store(sto),
			service.Logger(log.NewLogger()),
			service.Mux(chi.NewMux()),
			service.GatewaySelector(gatewaySelector),
			service.HistoryClient(&ehc),
			service.ValueClient(&vc),
			service.RegisteredEvents([]events.Unmarshaller{
				events.SpaceDisabled{},
				events.PostprocessingStepFinished{},
				events.UploadReady{},
			}),
			service.TraceProvider(trace.NewNoopTracerProvider()),
		)
		Expect(err).ToNot(HaveOccurred())
	})

	It("it stores, returns and deletes a couple of events", func() {
		ids := make(map[string]struct{})
		ids[bus.publish(events.SpaceDisabled{Executant: &user.UserId{OpaqueId: "executinguserid"}})] = struct{}{}
		ids[bus.publish(events.SpaceDisabled{Executant: &user.UserId{OpaqueId: "executinguserid"}})] = struct{}{}
		ids[bus.publish(events.SpaceDisabled{Executant: &user.UserId{OpaqueId: "executinguserid"}})] = struct{}{}
		// ids[bus.Publish(events.SpaceMembershipExpired{SpaceOwner: &user.UserId{OpaqueId: "userid"}})] = struct{}{}
		// ids[bus.Publish(events.ShareCreated{Executant: &user.UserId{OpaqueId: "userid"}})] = struct{}{}

		time.Sleep(500 * time.Millisecond)

		var events []*ehmsg.Event
		for id := range ids {
			events = append(events, &ehmsg.Event{Id: id})
		}

		ehc.On("GetEvents", mock.Anything, mock.Anything).Return(&ehsvc.GetEventsResponse{Events: events}, nil)

		evs, err := ul.GetEvents(context.Background(), "userid")
		Expect(err).ToNot(HaveOccurred())
		Expect(len(evs)).To(Equal(len(ids)))

		var evids []string
		for _, e := range evs {
			_, exists := ids[e.Id]
			Expect(exists).To(BeTrue())
			delete(ids, e.Id)
			evids = append(evids, e.Id)
		}

		Expect(len(ids)).To(Equal(0))
		err = ul.DeleteEvents("userid", evids)
		Expect(err).ToNot(HaveOccurred())

		evs, err = ul.GetEvents(context.Background(), "userid")
		Expect(err).ToNot(HaveOccurred())
		Expect(len(evs)).To(Equal(0))
	})

	It("suppresses the generic Upload failed notification when a specific postprocessing failure notification already fired for the same UploadID", func() {
		executingUser := &user.User{Id: &user.UserId{OpaqueId: "userid"}}
		bus.publish(events.PostprocessingStepFinished{
			UploadID:      "upload1",
			ExecutingUser: executingUser,
			FinishedStep:  events.PPStepAntivirus,
			Result:        events.VirusscanResult{Infected: true},
		})

		// Wait for the first event's store write so the two don't race on the unsynchronized per-user list.
		Eventually(func() int { return storedEventCount(sto, "userid") }, "2s", "10ms").Should(Equal(1))

		bus.publish(events.UploadReady{
			UploadID:      "upload1",
			ExecutingUser: executingUser,
			Failed:        true,
		})

		Consistently(func() int { return storedEventCount(sto, "userid") }, "500ms", "50ms").Should(Equal(1))
	})

	It("still sends the generic Upload failed notification when no specific failure notification preceded it", func() {
		executingUser := &user.User{Id: &user.UserId{OpaqueId: "userid"}}
		bus.publish(events.UploadReady{
			UploadID:      "upload2",
			ExecutingUser: executingUser,
			Failed:        true,
		})

		Eventually(func() int { return storedEventCount(sto, "userid") }, "2s", "10ms").Should(Equal(1))
	})

	It("does not dedup across different UploadIDs", func() {
		executingUser := &user.User{Id: &user.UserId{OpaqueId: "userid"}}
		bus.publish(events.PostprocessingStepFinished{
			UploadID:      "upload3",
			ExecutingUser: executingUser,
			FinishedStep:  events.PPStepAntivirus,
			Result:        events.VirusscanResult{Infected: true},
		})

		Eventually(func() int { return storedEventCount(sto, "userid") }, "2s", "10ms").Should(Equal(1))

		bus.publish(events.UploadReady{
			UploadID:      "upload4",
			ExecutingUser: executingUser,
			Failed:        true,
		})

		Eventually(func() int { return storedEventCount(sto, "userid") }, "2s", "10ms").Should(Equal(2))
	})

	AfterEach(func() {
		close(bus)
	})
})

// reads the per-user event-ID list straight from the store, bypassing the mocked history client.
func storedEventCount(sto microstore.Store, userid string) int {
	recs, err := sto.Read(userid)
	if err != nil {
		if err == microstore.ErrNotFound {
			return 0
		}
		Expect(err).ToNot(HaveOccurred())
	}
	if len(recs) == 0 {
		return 0
	}
	var ids []string
	Expect(json.Unmarshal(recs[0].Value, &ids)).To(Succeed())
	return len(ids)
}

type testBus chan events.Event

func (tb testBus) Consume(_ string, _ ...microevents.ConsumeOption) (<-chan microevents.Event, error) {
	ch := make(chan microevents.Event)
	go func() {
		for ev := range tb {
			b, _ := json.Marshal(ev.Event)
			ch <- microevents.Event{
				Payload: b,
				Metadata: map[string]string{
					events.MetadatakeyEventID:   ev.ID,
					events.MetadatakeyEventType: ev.Type,
				},
			}
		}
	}()
	return ch, nil
}

func (tb testBus) Publish(_ string, _ any, _ ...microevents.PublishOption) error {
	return nil
}

func (tb testBus) publish(e any) string {
	ev := events.Event{
		ID:    uuid.New().String(),
		Type:  reflect.TypeOf(e).String(),
		Event: e,
	}

	tb <- ev
	return ev.ID
}
