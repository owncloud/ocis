package helpers_test

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"time"

	registryv1beta1 "github.com/cs3org/go-cs3apis/cs3/app/registry/v1beta1"
	gatewayv1beta1 "github.com/cs3org/go-cs3apis/cs3/gateway/v1beta1"
	rpcv1beta1 "github.com/cs3org/go-cs3apis/cs3/rpc/v1beta1"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	"github.com/owncloud/reva/v2/pkg/rgrpc/todo/pool"
	cs3mocks "github.com/owncloud/reva/v2/tests/cs3mocks/mocks"
	"github.com/stretchr/testify/mock"
	"google.golang.org/grpc"

	"github.com/owncloud/ocis/v2/ocis-pkg/log"
	"github.com/owncloud/ocis/v2/services/collaboration/pkg/config"
	"github.com/owncloud/ocis/v2/services/collaboration/pkg/helpers"
)

// fakeAppRegistry mimics the in-memory app registry behind the gateway
type fakeAppRegistry struct {
	mu        sync.Mutex
	providers map[string]*registryv1beta1.ProviderInfo
	adds      atomic.Int32
	lists     atomic.Int32
	failAdds  atomic.Int32
	failLists atomic.Bool
}

func (r *fakeAppRegistry) restart() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.providers = map[string]*registryv1beta1.ProviderInfo{}
}

func (r *fakeAppRegistry) seed(p *registryv1beta1.ProviderInfo) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.providers[p.GetAddress()] = p
}

func (r *fakeAppRegistry) addAppProvider(_ context.Context, req *registryv1beta1.AddAppProviderRequest, _ ...grpc.CallOption) (*registryv1beta1.AddAppProviderResponse, error) {
	r.adds.Add(1)
	if r.failAdds.Load() > 0 {
		r.failAdds.Add(-1)
		return nil, errors.New("gateway unavailable")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.providers[req.GetProvider().GetAddress()] = req.GetProvider()
	return &registryv1beta1.AddAppProviderResponse{Status: &rpcv1beta1.Status{Code: rpcv1beta1.Code_CODE_OK}}, nil
}

func (r *fakeAppRegistry) listSupportedMimeTypes(_ context.Context, _ *registryv1beta1.ListSupportedMimeTypesRequest, _ ...grpc.CallOption) (*registryv1beta1.ListSupportedMimeTypesResponse, error) {
	r.lists.Add(1)
	if r.failLists.Load() {
		return nil, errors.New("gateway unavailable")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	byMime := map[string]*registryv1beta1.MimeTypeInfo{}
	for _, p := range r.providers {
		for _, m := range p.GetMimeTypes() {
			if byMime[m] == nil {
				byMime[m] = &registryv1beta1.MimeTypeInfo{MimeType: m}
			}
			// like the real app registry, the response doesn't carry the provider's mime types
			byMime[m].AppProviders = append(byMime[m].AppProviders, &registryv1beta1.ProviderInfo{
				Name:    p.GetName(),
				Address: p.GetAddress(),
			})
		}
	}
	res := &registryv1beta1.ListSupportedMimeTypesResponse{Status: &rpcv1beta1.Status{Code: rpcv1beta1.Code_CODE_OK}}
	for _, m := range byMime {
		res.MimeTypes = append(res.MimeTypes, m)
	}
	return res, nil
}

var _ = Describe("Registration", func() {
	const selectorKey = "collaboration-registration-test"

	var (
		cfg     *config.Config
		reg     *fakeAppRegistry
		gws     pool.Selectable[gatewayv1beta1.GatewayAPIClient]
		appUrls map[string]map[string]string
		cancel  context.CancelFunc
		done    chan struct{}
	)

	start := func() {
		var ctx context.Context
		ctx, cancel = context.WithCancel(context.Background())
		done = make(chan struct{})
		go func() {
			defer close(done)
			helpers.KeepAppProviderRegistered(ctx, cfg, log.NopLogger(), gws, appUrls)
		}()
	}

	BeforeEach(func() {
		pool.RemoveSelector(selectorKey + "com.owncloud.api.gateway")

		cfg = &config.Config{}
		cfg.App.Name = "OnlyOffice"
		cfg.GRPC.Namespace = "com.owncloud.api"
		cfg.Service.Name = "collaboration"
		cfg.CS3Api.AppRegistrationInterval = 10 * time.Millisecond

		appUrls = map[string]map[string]string{
			"edit": {
				".docx": "https://office.example.test/edit",
				".xlsx": "https://office.example.test/edit",
			},
		}

		reg = &fakeAppRegistry{providers: map[string]*registryv1beta1.ProviderInfo{}}
		gwc := &cs3mocks.GatewayAPIClient{}
		gwc.On("AddAppProvider", mock.Anything, mock.Anything).Return(reg.addAppProvider).Maybe()
		gwc.On("ListSupportedMimeTypes", mock.Anything, mock.Anything).Return(reg.listSupportedMimeTypes).Maybe()
		gws = pool.GetSelector[gatewayv1beta1.GatewayAPIClient](
			selectorKey,
			"com.owncloud.api.gateway",
			func(_ grpc.ClientConnInterface) gatewayv1beta1.GatewayAPIClient {
				return gwc
			},
		)
		cancel = func() {}
	})

	AfterEach(func() {
		cancel()
		if done != nil {
			Eventually(done).WithTimeout(time.Second).Should(BeClosed())
		}
		pool.RemoveSelector(selectorKey + "com.owncloud.api.gateway")
	})

	Describe("KeepAppProviderRegistered", func() {
		It("doesn't register again while the app registry still lists the provider", func() {
			start()

			Eventually(reg.lists.Load).WithTimeout(time.Second).Should(BeNumerically(">=", 5))
			Expect(reg.adds.Load()).To(Equal(int32(1)))
		})

		It("registers again after the app registry lost the registration", func() {
			start()
			Eventually(reg.adds.Load).WithTimeout(time.Second).Should(Equal(int32(1)))

			reg.restart()

			Eventually(reg.adds.Load).WithTimeout(time.Second).Should(Equal(int32(2)))
			Consistently(reg.adds.Load, 50*time.Millisecond).Should(Equal(int32(2)))
		})

		It("keeps retrying failed registrations", func() {
			reg.failAdds.Store(2)
			start()

			Eventually(reg.adds.Load).WithTimeout(time.Second).Should(Equal(int32(3)))
			Consistently(reg.adds.Load, 50*time.Millisecond).Should(Equal(int32(3)))
		})

		It("registers at startup even if the app registry already lists the provider", func() {
			reg.seed(&registryv1beta1.ProviderInfo{
				Name:      "OnlyOffice",
				Address:   "com.owncloud.api.collaboration.OnlyOffice",
				MimeTypes: []string{"application/vnd.openxmlformats-officedocument.wordprocessingml.document", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"},
			})
			start()

			Eventually(reg.adds.Load).WithTimeout(time.Second).Should(Equal(int32(1)))
			Consistently(reg.adds.Load, 50*time.Millisecond).Should(Equal(int32(1)))
		})

		It("keeps registering until the first success when the app registry can't be listed", func() {
			reg.failLists.Store(true)
			reg.failAdds.Store(2)
			start()

			Eventually(reg.adds.Load).WithTimeout(time.Second).Should(Equal(int32(3)))
			Consistently(reg.adds.Load, 50*time.Millisecond).Should(Equal(int32(3)))
		})

		It("doesn't register again when the app registry can't be listed after the registration", func() {
			start()
			Eventually(reg.adds.Load).WithTimeout(time.Second).Should(Equal(int32(1)))

			reg.failLists.Store(true)
			listed := reg.lists.Load()

			Eventually(reg.lists.Load).WithTimeout(time.Second).Should(BeNumerically(">=", listed+3))
			Expect(reg.adds.Load()).To(Equal(int32(1)))
		})

		It("doesn't evict another provider with the same name", func() {
			start()
			Eventually(reg.adds.Load).WithTimeout(time.Second).Should(Equal(int32(1)))

			// another deployment with the same app name took over the mime types
			reg.restart()
			reg.seed(&registryv1beta1.ProviderInfo{
				Name:      "OnlyOffice",
				Address:   "com.owncloud.api.other.OnlyOffice",
				MimeTypes: []string{"application/vnd.openxmlformats-officedocument.wordprocessingml.document"},
			})
			listed := reg.lists.Load()

			Eventually(reg.lists.Load).WithTimeout(time.Second).Should(BeNumerically(">=", listed+3))
			Expect(reg.adds.Load()).To(Equal(int32(1)))
		})

		It("stops when the context is done", func() {
			start()
			Eventually(reg.lists.Load).WithTimeout(time.Second).Should(BeNumerically(">=", 2))

			cancel()
			Eventually(done).WithTimeout(time.Second).Should(BeClosed())

			stopped := reg.lists.Load()
			Consistently(reg.lists.Load, 50*time.Millisecond).Should(Equal(stopped))
		})

		It("registers only once when the interval is not positive", func() {
			cfg.CS3Api.AppRegistrationInterval = 0
			start()

			Eventually(done).WithTimeout(time.Second).Should(BeClosed())
			Expect(reg.adds.Load()).To(Equal(int32(1)))
		})
	})
})
