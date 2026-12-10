package svc_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"

	gateway "github.com/cs3org/go-cs3apis/cs3/gateway/v1beta1"
	userv1beta1 "github.com/cs3org/go-cs3apis/cs3/identity/user/v1beta1"
	invitepb "github.com/cs3org/go-cs3apis/cs3/ocm/invite/v1beta1"
	permissions "github.com/cs3org/go-cs3apis/cs3/permissions/v1beta1"
	cs3rpc "github.com/cs3org/go-cs3apis/cs3/rpc/v1beta1"
	provider "github.com/cs3org/go-cs3apis/cs3/storage/provider/v1beta1"
	typesv1beta1 "github.com/cs3org/go-cs3apis/cs3/types/v1beta1"
	"github.com/go-chi/chi/v5"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	libregraph "github.com/owncloud/libre-graph-api-go"
	revactx "github.com/owncloud/reva/v2/pkg/ctx"
	"github.com/owncloud/reva/v2/pkg/events"
	"github.com/owncloud/reva/v2/pkg/permission"
	"github.com/owncloud/reva/v2/pkg/rgrpc/status"
	"github.com/owncloud/reva/v2/pkg/rgrpc/todo/pool"
	cs3mocks "github.com/owncloud/reva/v2/tests/cs3mocks/mocks"
	"github.com/stretchr/testify/mock"
	"go-micro.dev/v4/client"
	gmmetadata "go-micro.dev/v4/metadata"
	"google.golang.org/grpc"
	"google.golang.org/protobuf/types/known/emptypb"

	"github.com/owncloud/ocis/v2/ocis-pkg/middleware"
	"github.com/owncloud/ocis/v2/ocis-pkg/shared"
	settingsmsg "github.com/owncloud/ocis/v2/protogen/gen/ocis/messages/settings/v0"
	settings "github.com/owncloud/ocis/v2/protogen/gen/ocis/services/settings/v0"
	settingsmocks "github.com/owncloud/ocis/v2/protogen/gen/ocis/services/settings/v0/mocks"
	"github.com/owncloud/ocis/v2/services/graph/mocks"
	"github.com/owncloud/ocis/v2/services/graph/pkg/config"
	"github.com/owncloud/ocis/v2/services/graph/pkg/config/defaults"
	"github.com/owncloud/ocis/v2/services/graph/pkg/identity"
	identitymocks "github.com/owncloud/ocis/v2/services/graph/pkg/identity/mocks"
	"github.com/owncloud/ocis/v2/services/graph/pkg/identity/schoolinfo"
	service "github.com/owncloud/ocis/v2/services/graph/pkg/service/v0"
	ocissettingssvc "github.com/owncloud/ocis/v2/services/settings/pkg/service/v0"
)

type userList struct {
	Value []*service.UserWithAttributes
}

var _ = Describe("Users", func() {
	var (
		svc               service.Service
		ctx               context.Context
		cfg               *config.Config
		gatewayClient     *cs3mocks.GatewayAPIClient
		gatewaySelector   pool.Selectable[gateway.GatewayAPIClient]
		eventsPublisher   mocks.Publisher
		roleService       *mocks.RoleService
		valueService      *settingsmocks.ValueService
		permissionService *mocks.Permissions
		identityBackend   *identitymocks.Backend

		rr *httptest.ResponseRecorder

		currentUser = &userv1beta1.User{
			Id: &userv1beta1.UserId{
				OpaqueId: "user",
			},
		}
	)

	BeforeEach(func() {
		eventsPublisher.On("Publish", mock.Anything, mock.Anything, mock.Anything).Return(nil)

		pool.RemoveSelector("GatewaySelector" + "com.owncloud.api.gateway")
		gatewayClient = &cs3mocks.GatewayAPIClient{}
		gatewaySelector = pool.GetSelector[gateway.GatewayAPIClient](
			"GatewaySelector",
			"com.owncloud.api.gateway",
			func(cc grpc.ClientConnInterface) gateway.GatewayAPIClient {
				return gatewayClient
			},
		)

		identityBackend = &identitymocks.Backend{}
		roleService = &mocks.RoleService{}
		valueService = &settingsmocks.ValueService{}
		permissionService = &mocks.Permissions{}

		rr = httptest.NewRecorder()
		ctx = context.Background()

		cfg = defaults.FullDefaultConfig()
		cfg.Identity.LDAP.CACert = "" // skip the startup checks, we don't use LDAP at all in this tests
		cfg.TokenManager.JWTSecret = "loremipsum"
		cfg.Commons = &shared.Commons{}
		cfg.GRPCClientTLS = &shared.GRPCClientTLS{}
		cfg.Application.ID = "some-application-ID"

	})

	// newGraphService builds a service.Service from the current cfg/mocks, the same 7-option
	// call every test in this file otherwise repeated by hand.
	newGraphService := func() (service.Service, error) {
		return service.NewService(
			service.Config(cfg),
			service.WithGatewaySelector(gatewaySelector),
			service.EventsPublisher(&eventsPublisher),
			service.WithIdentityBackend(identityBackend),
			service.WithRoleService(roleService),
			service.WithValueService(valueService),
			service.PermissionService(permissionService),
		)
	}

	When("OCM is disabled", func() {
		BeforeEach(func() {
			svc, _ = service.NewService(
				service.Config(cfg),
				service.WithGatewaySelector(gatewaySelector),
				service.EventsPublisher(&eventsPublisher),
				service.WithIdentityBackend(identityBackend),
				service.WithRoleService(roleService),
				service.WithValueService(valueService),
				service.PermissionService(permissionService),
			)
		})

		Describe("GetMe", func() {
			It("handles missing user", func() {
				r := httptest.NewRequest(http.MethodGet, "/graph/v1.0/me", nil)
				svc.GetMe(rr, r)

				Expect(rr.Code).To(Equal(http.StatusInternalServerError))
			})

			It("gets the information", func() {
				user := &libregraph.User{
					Id: new("user"),
					Identities: []libregraph.ObjectIdentity{
						{
							Issuer:           new("https://idp.example.com"),
							IssuerAssignedId: new("the-oidc-sub"),
						},
					},
				}
				identityBackend.On("GetUser", mock.Anything, mock.Anything, mock.Anything).Return(user, nil)
				valueService.On("GetValueByUniqueIdentifiers", mock.Anything, mock.Anything, mock.Anything).
					Return(&settings.GetValueResponse{
						Value: &settingsmsg.ValueWithIdentifier{
							Value: &settingsmsg.Value{
								Value: &settingsmsg.Value_ListValue{
									ListValue: &settingsmsg.ListValue{
										Values: []*settingsmsg.ListOptionValue{
											{
												Option: &settingsmsg.ListOptionValue_StringValue{
													StringValue: "it",
												},
											},
										},
									},
								},
							},
						},
					}, nil)

				r := httptest.NewRequest(http.MethodGet, "/graph/v1.0/me", nil)
				r = r.WithContext(revactx.ContextSetUser(ctx, currentUser))
				svc.GetMe(rr, r)

				Expect(rr.Code).To(Equal(http.StatusOK))

				data, err := io.ReadAll(rr.Body)
				Expect(err).ToNot(HaveOccurred())

				responseUser := &libregraph.User{}
				err = json.Unmarshal(data, &responseUser)
				Expect(err).ToNot(HaveOccurred())

				// The identity (issuerAssignedId, the OIDC sub) must come from the
				// backend, not be fabricated from the internal user UUID. See
				// OCISDEV-751.
				Expect(responseUser.GetIdentities()).To(HaveLen(1))
				Expect(responseUser.GetIdentities()[0].GetIssuerAssignedId()).To(Equal("the-oidc-sub"))
			})

			It("falls back to the default language when the settings lookup fails", func() {
				cfg.Spaces.DefaultLanguage = "de"
				identityBackend.On("GetUser", mock.Anything, mock.Anything, mock.Anything).
					Return(&libregraph.User{Id: new("user")}, nil)
				valueService.On("GetValueByUniqueIdentifiers", mock.Anything, mock.Anything, mock.Anything).
					Return(nil, errors.New(`{"id":"go.micro.client","code":408,"detail":"context deadline exceeded","status":"Request Timeout"}`))

				r := httptest.NewRequest(http.MethodGet, "/graph/v1.0/me", nil)
				r = r.WithContext(revactx.ContextSetUser(ctx, currentUser))
				svc.GetMe(rr, r)

				Expect(rr.Code).To(Equal(http.StatusOK))

				data, err := io.ReadAll(rr.Body)
				Expect(err).ToNot(HaveOccurred())
				responseUser := &libregraph.User{}
				Expect(json.Unmarshal(data, &responseUser)).To(Succeed())

				Expect(responseUser.GetId()).To(Equal("user"))
				Expect(responseUser.GetPreferredLanguage()).To(Equal("de"))
			})

			It("falls back to english when the settings lookup fails and the default is unchanged", func() {
				identityBackend.On("GetUser", mock.Anything, mock.Anything, mock.Anything).
					Return(&libregraph.User{Id: new("user")}, nil)
				valueService.On("GetValueByUniqueIdentifiers", mock.Anything, mock.Anything, mock.Anything).
					Return(nil, errors.New("no language value found"))

				r := httptest.NewRequest(http.MethodGet, "/graph/v1.0/me", nil)
				r = r.WithContext(revactx.ContextSetUser(ctx, currentUser))
				svc.GetMe(rr, r)

				Expect(rr.Code).To(Equal(http.StatusOK))

				data, err := io.ReadAll(rr.Body)
				Expect(err).ToNot(HaveOccurred())
				responseUser := &libregraph.User{}
				Expect(json.Unmarshal(data, &responseUser)).To(Succeed())

				Expect(responseUser.GetPreferredLanguage()).To(Equal("en"))
			})

			It("expands the memberOf", func() {
				user := &libregraph.User{
					Id: new("user1"),
					MemberOf: []libregraph.Group{
						{DisplayName: new("somegroup")},
					},
				}
				identityBackend.On("GetUser", mock.Anything, mock.Anything, mock.Anything).Return(user, nil)
				valueService.On("GetValueByUniqueIdentifiers", mock.Anything, mock.Anything, mock.Anything).
					Return(&settings.GetValueResponse{
						Value: &settingsmsg.ValueWithIdentifier{
							Value: &settingsmsg.Value{
								Value: &settingsmsg.Value_ListValue{
									ListValue: &settingsmsg.ListValue{
										Values: []*settingsmsg.ListOptionValue{
											{
												Option: &settingsmsg.ListOptionValue_StringValue{
													StringValue: "it",
												},
											},
										},
									},
								},
							},
						},
					}, nil)
				r := httptest.NewRequest(http.MethodGet, "/graph/v1.0/me?$expand=memberOf", nil)
				r = r.WithContext(revactx.ContextSetUser(ctx, currentUser))
				svc.GetMe(rr, r)

				Expect(rr.Code).To(Equal(http.StatusOK))
				data, err := io.ReadAll(rr.Body)
				Expect(err).ToNot(HaveOccurred())

				responseUser := &libregraph.User{}
				err = json.Unmarshal(data, &responseUser)
				Expect(err).ToNot(HaveOccurred())

				Expect(responseUser.GetId()).To(Equal("user1"))
				Expect(responseUser.GetMemberOf()).To(HaveLen(1))
				Expect(responseUser.GetMemberOf()[0].GetDisplayName()).To(Equal("somegroup"))

			})

			It("expands the appRoleAssignments", func() {
				assignments := []*settingsmsg.UserRoleAssignment{
					{
						Id:          "some-appRoleAssignment-ID",
						AccountUuid: "user",
						RoleId:      "some-appRole-ID",
					},
				}
				user := &libregraph.User{
					Id: new("user"),
				}
				identityBackend.On("GetUser", mock.Anything, mock.Anything, mock.Anything).Return(user, nil)
				roleService.On("ListRoleAssignmentsFiltered", mock.Anything, mock.Anything, mock.Anything).Return(&settings.ListRoleAssignmentsResponse{Assignments: assignments}, nil)
				valueService.On("GetValueByUniqueIdentifiers", mock.Anything, mock.Anything, mock.Anything).
					Return(&settings.GetValueResponse{
						Value: &settingsmsg.ValueWithIdentifier{
							Value: &settingsmsg.Value{
								Value: &settingsmsg.Value_ListValue{
									ListValue: &settingsmsg.ListValue{
										Values: []*settingsmsg.ListOptionValue{
											{
												Option: &settingsmsg.ListOptionValue_StringValue{
													StringValue: "it",
												},
											},
										},
									},
								},
							},
						},
					}, nil)
				r := httptest.NewRequest(http.MethodGet, "/graph/v1.0/me?$expand=appRoleAssignments", nil)
				r = r.WithContext(revactx.ContextSetUser(ctx, currentUser))
				svc.GetMe(rr, r)

				Expect(rr.Code).To(Equal(http.StatusOK))

				data, err := io.ReadAll(rr.Body)
				Expect(err).ToNot(HaveOccurred())

				responseUser := &libregraph.User{}
				err = json.Unmarshal(data, &responseUser)
				Expect(err).ToNot(HaveOccurred())

				Expect(responseUser.GetId()).To(Equal("user"))
				Expect(responseUser.GetAppRoleAssignments()).To(HaveLen(1))
				Expect(responseUser.GetAppRoleAssignments()[0].GetId()).To(Equal("some-appRoleAssignment-ID"))
				Expect(responseUser.GetAppRoleAssignments()[0].GetAppRoleId()).To(Equal("some-appRole-ID"))
				Expect(responseUser.GetAppRoleAssignments()[0].GetPrincipalId()).To(Equal("user"))
				Expect(responseUser.GetAppRoleAssignments()[0].GetResourceId()).To(Equal("some-application-ID"))
			})
		})

		Describe("GetUsers", func() {
			It("handles invalid requests", func() {
				r := httptest.NewRequest(http.MethodGet, "/graph/v1.0/users?$invalid=true", nil)
				svc.GetUsers(rr, r)

				Expect(rr.Code).To(Equal(http.StatusBadRequest))
			})

			It("lists the users with 2fa", func() {
				permissionService.On("GetPermissionByID", mock.Anything, mock.Anything).Return(&settings.GetPermissionByIDResponse{
					Permission: &settingsmsg.Permission{
						Operation:  settingsmsg.Permission_OPERATION_UNKNOWN,
						Constraint: settingsmsg.Permission_CONSTRAINT_ALL,
					},
				}, nil)

				user := &libregraph.User{}
				user.SetId("user1")
				users := []*libregraph.User{user}

				identityBackend.On("GetUsers", mock.Anything, mock.Anything, mock.Anything).Return(users, nil)

				r := httptest.NewRequest(http.MethodGet, "/graph/v1.0/users", nil)
				r = r.WithContext(revactx.SetMFA(r.Context()))
				svc.GetUsers(rr, r)

				Expect(rr.Code).To(Equal(http.StatusOK))
				data, err := io.ReadAll(rr.Body)
				Expect(err).ToNot(HaveOccurred())

				res := userList{}
				err = json.Unmarshal(data, &res)
				Expect(err).ToNot(HaveOccurred())

				Expect(len(res.Value)).To(Equal(1))
				Expect(res.Value[0].GetId()).To(Equal("user1"))
			})
			It("denies listing without 2fa", func() {
				permissionService.On("GetPermissionByID", mock.Anything, mock.Anything).Return(&settings.GetPermissionByIDResponse{
					Permission: &settingsmsg.Permission{
						Operation:  settingsmsg.Permission_OPERATION_UNKNOWN,
						Constraint: settingsmsg.Permission_CONSTRAINT_ALL,
					},
				}, nil)
				r := httptest.NewRequest(http.MethodGet, "/graph/v1.0/users", nil)
				svc.GetUsers(rr, r)

				Expect(rr.Code).To(Equal(http.StatusForbidden))
				Expect(rr.Header().Get("X-Ocis-Mfa-Required")).To(Equal("true"))
			})
			It("denies listing for unprivileged users", func() {
				permissionService.On("GetPermissionByID", mock.Anything, mock.Anything).Return(&settings.GetPermissionByIDResponse{}, nil)
				r := httptest.NewRequest(http.MethodGet, "/graph/v1.0/users", nil)
				svc.GetUsers(rr, r)

				Expect(rr.Code).To(Equal(http.StatusForbidden))
			})
			It("denies using to short search terms for unprivileged users", func() {
				permissionService.On("GetPermissionByID", mock.Anything, mock.Anything).Return(&settings.GetPermissionByIDResponse{}, nil)
				r := httptest.NewRequest(http.MethodGet, "/graph/v1.0/users?$search=a", nil)
				svc.GetUsers(rr, r)

				Expect(rr.Code).To(Equal(http.StatusForbidden))
			})
			It("denies using to short quoted search terms for unprivileged users", func() {
				permissionService.On("GetPermissionByID", mock.Anything, mock.Anything).Return(&settings.GetPermissionByIDResponse{}, nil)
				r := httptest.NewRequest(http.MethodGet, "/graph/v1.0/users?$search=%22ab%22", nil)
				svc.GetUsers(rr, r)

				Expect(rr.Code).To(Equal(http.StatusForbidden))
			})
			It("denies filters other that 'userType eq ...' for unprivileged users", func() {
				permissionService.On("GetPermissionByID", mock.Anything, mock.Anything).Return(&settings.GetPermissionByIDResponse{}, nil)
				r := httptest.NewRequest(http.MethodGet, "/graph/v1.0/users?$search=%22abc%22&$filter="+url.QueryEscape("memberOf/any(n:n/id eq 25cb7bc0-3168-4a0c-adbe-396f478ad494)"), nil)
				svc.GetUsers(rr, r)

				Expect(rr.Code).To(Equal(http.StatusForbidden))
			})

			It("only returns a restricted set of attributes for unprivileged users", func() {
				permissionService.On("GetPermissionByID", mock.Anything, mock.Anything).Return(&settings.GetPermissionByIDResponse{}, nil)
				user := libregraph.NewUser("abc user", "username")
				user.SetId("user1")
				user.SetPasswordProfile(
					libregraph.PasswordProfile{
						Password: new("password"),
					},
				)
				user.SetUserType("usertype")
				users := []*libregraph.User{user}

				identityBackend.On("GetUsers", mock.Anything, mock.Anything, mock.Anything).Return(users, nil)
				r := httptest.NewRequest(http.MethodGet, "/graph/v1.0/users?$search=abc", nil)
				svc.GetUsers(rr, r)

				Expect(rr.Code).To(Equal(http.StatusOK))
				data, err := io.ReadAll(rr.Body)
				Expect(err).ToNot(HaveOccurred())

				res := userList{}
				err = json.Unmarshal(data, &res)
				Expect(err).ToNot(HaveOccurred())
				userMap, err := res.Value[0].ToMap()
				Expect(err).ToNot(HaveOccurred())
				for k := range userMap {
					Expect(k).Should(BeElementOf([]string{"displayName", "onPremisesSamAccountName", "mail", "id", "userType"}))
				}
			})

			Describe("user attributes", func() {
				var (
					user  *libregraph.User
					users []*libregraph.User
				)

				BeforeEach(func() {
					cfg.API.UserSearchDisplayedAttributes = []string{"displayName", "onPremisesSamAccountName", "mail"}

					user = libregraph.NewUser("Albert Einstein", "einstein")
					user.SetId("user1")
					user.SetMail("albert.einstein@example.com")
					user.SetUserType("Member")
					user.SetPasswordProfile(libregraph.PasswordProfile{Password: new("secret")})
					users = []*libregraph.User{user}

					identityBackend.On("GetUsers", mock.Anything, mock.Anything, mock.Anything).Return(users, nil)
				})

				It("returns full user objects and configured attributes for privileged users", func() {
					permissionService.On("GetPermissionByID", mock.Anything, mock.Anything).Return(&settings.GetPermissionByIDResponse{
						Permission: &settingsmsg.Permission{
							Constraint: settingsmsg.Permission_CONSTRAINT_ALL,
						},
					}, nil)

					r := httptest.NewRequest(http.MethodGet, "/graph/v1.0/users?$search=einstein", nil)
					r = r.WithContext(revactx.SetMFA(r.Context()))
					svc.GetUsers(rr, r)

					Expect(rr.Code).To(Equal(http.StatusOK))
					data, err := io.ReadAll(rr.Body)
					Expect(err).ToNot(HaveOccurred())

					var res userList
					err = json.Unmarshal(data, &res)
					Expect(err).ToNot(HaveOccurred())

					Expect(res.Value).To(HaveLen(1))

					Expect(res.Value[0].User.GetId()).To(Equal("user1"))
					Expect(res.Value[0].User.GetDisplayName()).To(Equal("Albert Einstein"))
					Expect(res.Value[0].User.GetOnPremisesSamAccountName()).To(Equal("einstein"))
					Expect(res.Value[0].User.GetMail()).To(Equal("albert.einstein@example.com"))
					Expect(res.Value[0].User.HasPasswordProfile()).To(BeTrue())

					Expect(res.Value[0].Attributes).To(ConsistOf(
						"Albert Einstein",
						"einstein",
						"albert.einstein@example.com",
					))
				})

				It("returns restricted user objects and configured attributes for unprivileged users", func() {
					permissionService.On("GetPermissionByID", mock.Anything, mock.Anything).Return(&settings.GetPermissionByIDResponse{}, nil)

					r := httptest.NewRequest(http.MethodGet, "/graph/v1.0/users?$search=einstein", nil)
					svc.GetUsers(rr, r)

					Expect(rr.Code).To(Equal(http.StatusOK))
					data, err := io.ReadAll(rr.Body)
					Expect(err).ToNot(HaveOccurred())

					var res userList
					err = json.Unmarshal(data, &res)
					Expect(err).ToNot(HaveOccurred())

					Expect(res.Value).To(HaveLen(1))

					Expect(res.Value[0].User.GetId()).To(Equal("user1"))
					Expect(res.Value[0].User.GetDisplayName()).To(Equal("Albert Einstein"))
					Expect(res.Value[0].User.GetUserType()).To(Equal("Member"))
					Expect(res.Value[0].User.GetOnPremisesSamAccountName()).To(Equal(""))
					Expect(res.Value[0].User.HasMail()).To(BeTrue())
					Expect(res.Value[0].User.HasPasswordProfile()).To(BeFalse())

					Expect(res.Value[0].Attributes).To(ConsistOf(
						"Albert Einstein",
						"einstein",
						"albert.einstein@example.com",
					))
				})
			})

			Describe("school role and home school attributes", func() {
				var schoolSvc service.Service

				newSchoolSvc := func(mapping []string) {
					cfg.API.UserSearchSchoolRoleMapping = mapping
					var err error
					schoolSvc, err = newGraphService()
					Expect(err).ToNot(HaveOccurred())
				}

				// expectFullPerms stubs the permission check so the caller is treated as an
				// admin, i.e. sees the full, unfiltered attribute set.
				expectFullPerms := func() {
					permissionService.On("GetPermissionByID", mock.Anything, mock.Anything).Return(&settings.GetPermissionByIDResponse{
						Permission: &settingsmsg.Permission{Constraint: settingsmsg.Permission_CONSTRAINT_ALL},
					}, nil)
				}

				// fillCollector returns a mock.Call.Run callback that stands in for the identity
				// backend: it finds the schoolinfo.Collector the service put on the search's
				// context and fills it, the way the LDAP backend fills it while it converts
				// search results. It does nothing if no collector is found, which happens when
				// the request never asked for schoolRole or homeSchool.
				fillCollector := func(info map[string]schoolinfo.SchoolInfo) func(mock.Arguments) {
					return func(args mock.Arguments) {
						ctx, ok := args.Get(0).(context.Context)
						if !ok {
							return
						}
						collector, ok := schoolinfo.FromContext(ctx)
						if !ok {
							return
						}
						for id, i := range info {
							collector.Put(id, i)
						}
					}
				}

				// searchAttributes runs r through schoolSvc.GetUsers and decodes the response,
				// returning the HTTP status and the Attributes of every result user, in order.
				searchAttributes := func(r *http.Request) (int, [][]string) {
					schoolSvc.GetUsers(rr, r)
					data, err := io.ReadAll(rr.Body)
					Expect(err).ToNot(HaveOccurred())
					var res userList
					Expect(json.Unmarshal(data, &res)).To(Succeed())
					attrs := make([][]string, len(res.Value))
					for i, v := range res.Value {
						attrs[i] = v.Attributes
					}
					return rr.Code, attrs
				}

				It("emits schoolRole and homeSchool translated and in configured order", func() {
					expectFullPerms()
					cfg.API.UserSearchDisplayedAttributes = []string{"onPremisesSamAccountName", "schoolRole", "homeSchool"}
					newSchoolSvc([]string{"lehrer:teacher"})

					user := libregraph.NewUser("Max Muster", "max.muster")
					user.SetId("user1")
					users := []*libregraph.User{user}
					identityBackend.On("GetUsers", mock.Anything, mock.Anything, mock.Anything).
						Run(fillCollector(map[string]schoolinfo.SchoolInfo{
							"user1": {UserClass: []string{"lehrer"}, HomeSchool: "1234"},
						})).
						Return(users, nil)
					valueService.On("GetValueByUniqueIdentifiers", mock.Anything, mock.Anything, mock.Anything).
						Return(nil, errors.New("no language value found"))

					r := httptest.NewRequest(http.MethodGet, "/graph/v1.0/users?$search=muster", nil)
					code, attrs := searchAttributes(r)

					Expect(code).To(Equal(http.StatusOK))
					Expect(attrs).To(Equal([][]string{{"max.muster", "Teacher", "1234"}}))
				})

				It("omits schoolRole and homeSchool, with no placeholder, when the role is unmapped and no home school resolves", func() {
					expectFullPerms()
					cfg.API.UserSearchDisplayedAttributes = []string{"onPremisesSamAccountName", "schoolRole", "homeSchool"}
					newSchoolSvc([]string{"lehrer:teacher"})

					user := libregraph.NewUser("No Role", "noRole")
					user.SetId("user2")
					users := []*libregraph.User{user}
					identityBackend.On("GetUsers", mock.Anything, mock.Anything, mock.Anything).
						Run(fillCollector(map[string]schoolinfo.SchoolInfo{
							"user2": {UserClass: []string{"hausmeister"}, HomeSchool: ""},
						})).
						Return(users, nil)
					valueService.On("GetValueByUniqueIdentifiers", mock.Anything, mock.Anything, mock.Anything).
						Return(nil, errors.New("no language value found"))

					r := httptest.NewRequest(http.MethodGet, "/graph/v1.0/users?$search=noRole", nil)
					code, attrs := searchAttributes(r)

					Expect(code).To(Equal(http.StatusOK))
					Expect(attrs).To(Equal([][]string{{"noRole"}}))
				})

				It("puts no collector on the context, and so the response is unchanged, when neither schoolRole nor homeSchool is configured", func() {
					expectFullPerms()
					cfg.API.UserSearchDisplayedAttributes = []string{"onPremisesSamAccountName"}
					newSchoolSvc([]string{"lehrer:teacher"})

					user := libregraph.NewUser("Plain", "plain")
					user.SetId("user3")
					users := []*libregraph.User{user}
					sawCollector := false
					identityBackend.On("GetUsers", mock.Anything, mock.Anything, mock.Anything).
						Run(func(args mock.Arguments) {
							ctx, ok := args.Get(0).(context.Context)
							Expect(ok).To(BeTrue())
							_, sawCollector = schoolinfo.FromContext(ctx)
						}).
						Return(users, nil)

					r := httptest.NewRequest(http.MethodGet, "/graph/v1.0/users?$search=plain", nil)
					code, attrs := searchAttributes(r)

					Expect(code).To(Equal(http.StatusOK))
					Expect(sawCollector).To(BeFalse())
					Expect(attrs).To(Equal([][]string{{"plain"}}))
				})

				It("emits the same new attributes for non-admin callers", func() {
					permissionService.On("GetPermissionByID", mock.Anything, mock.Anything).Return(&settings.GetPermissionByIDResponse{}, nil)
					cfg.API.UserSearchDisplayedAttributes = []string{"onPremisesSamAccountName", "schoolRole", "homeSchool"}
					newSchoolSvc([]string{"lehrer:teacher"})

					user := libregraph.NewUser("Non Admin Target", "max.muster")
					user.SetId("user5")
					users := []*libregraph.User{user}
					identityBackend.On("GetUsers", mock.Anything, mock.Anything, mock.Anything).
						Run(fillCollector(map[string]schoolinfo.SchoolInfo{
							"user5": {UserClass: []string{"lehrer"}, HomeSchool: "1234"},
						})).
						Return(users, nil)
					valueService.On("GetValueByUniqueIdentifiers", mock.Anything, mock.Anything, mock.Anything).
						Return(nil, errors.New("no language value found"))

					r := httptest.NewRequest(http.MethodGet, "/graph/v1.0/users?$search=muster", nil)
					code, attrs := searchAttributes(r)

					Expect(code).To(Equal(http.StatusOK))
					Expect(attrs).To(Equal([][]string{{"max.muster", "Teacher", "1234"}}))
				})

				It("resolves the caller's locale once per request and translates the role label (English-only assertion)", func() {
					expectFullPerms()
					cfg.API.UserSearchDisplayedAttributes = []string{"onPremisesSamAccountName", "schoolRole"}
					newSchoolSvc([]string{"schueler:student"})

					user := libregraph.NewUser("Locale Student", "a.student")
					user.SetId("user6")
					users := []*libregraph.User{user}
					identityBackend.On("GetUsers", mock.Anything, mock.Anything, mock.Anything).
						Run(fillCollector(map[string]schoolinfo.SchoolInfo{
							"user6": {UserClass: []string{"schueler"}},
						})).
						Return(users, nil)
					// the caller's preferred locale is "de"; the German wording itself is a
					// Transifex follow-up not part of this change, so only the English fallback
					// is asserted here.
					valueService.On("GetValueByUniqueIdentifiers", mock.Anything, mock.Anything, mock.Anything).
						Return(&settings.GetValueResponse{
							Value: &settingsmsg.ValueWithIdentifier{
								Value: &settingsmsg.Value{
									Value: &settingsmsg.Value_ListValue{
										ListValue: &settingsmsg.ListValue{
											Values: []*settingsmsg.ListOptionValue{
												{Option: &settingsmsg.ListOptionValue_StringValue{StringValue: "de"}},
											},
										},
									},
								},
							},
						}, nil)

					r := httptest.NewRequest(http.MethodGet, "/graph/v1.0/users?$search=student", nil)
					r = r.WithContext(revactx.ContextSetUser(r.Context(), currentUser))
					code, attrs := searchAttributes(r)

					Expect(code).To(Equal(http.StatusOK))
					Expect(attrs).To(Equal([][]string{{"a.student", "Student"}}))
				})

				It("resolves the caller's locale exactly once for several result users, not once per user", func() {
					expectFullPerms()
					cfg.API.UserSearchDisplayedAttributes = []string{"onPremisesSamAccountName", "schoolRole", "homeSchool"}
					newSchoolSvc([]string{"lehrer:teacher", "schueler:student"})

					teacher := libregraph.NewUser("Teacher", "teacher.one")
					teacher.SetId("user7")
					student := libregraph.NewUser("Student", "student.one")
					student.SetId("user8")
					users := []*libregraph.User{teacher, student}
					identityBackend.On("GetUsers", mock.Anything, mock.Anything, mock.Anything).
						Run(fillCollector(map[string]schoolinfo.SchoolInfo{
							"user7": {UserClass: []string{"lehrer"}, HomeSchool: "1234"},
							"user8": {UserClass: []string{"schueler"}, HomeSchool: "1235"},
						})).
						Return(users, nil)
					valueService.On("GetValueByUniqueIdentifiers", mock.Anything, mock.Anything, mock.Anything).
						Return(nil, errors.New("no language value found"))

					r := httptest.NewRequest(http.MethodGet, "/graph/v1.0/users?$search=one", nil)
					code, attrs := searchAttributes(r)

					Expect(code).To(Equal(http.StatusOK))
					Expect(attrs).To(ConsistOf(
						[]string{"teacher.one", "Teacher", "1234"},
						[]string{"student.one", "Student", "1235"},
					))
					valueService.AssertNumberOfCalls(GinkgoT(), "GetValueByUniqueIdentifiers", 1)
				})

				It("keeps the collector through the vaultEligible $filter route and still shows the computed attributes", func() {
					expectFullPerms()
					cfg.API.UserSearchDisplayedAttributes = []string{"onPremisesSamAccountName", "schoolRole", "homeSchool"}
					newSchoolSvc([]string{"lehrer:teacher"})

					const vaultGrantingRole = "vault-granting-role-ID"

					user := libregraph.NewUser("Vault Teacher", "vault.teacher")
					user.SetId("user9")
					users := []*libregraph.User{user}
					identityBackend.On("GetUsers", mock.Anything, mock.Anything).
						Run(fillCollector(map[string]schoolinfo.SchoolInfo{
							"user9": {UserClass: []string{"lehrer"}, HomeSchool: "1234"},
						})).
						Return(users, nil)
					roleService.On("ListRoles", mock.Anything, mock.Anything, mock.Anything).Return(&settings.ListBundlesResponse{
						Bundles: []*settingsmsg.Bundle{
							{
								Id:   vaultGrantingRole,
								Type: settingsmsg.Bundle_TYPE_ROLE,
								Settings: []*settingsmsg.Setting{
									{
										Name:  permission.VaultMode,
										Value: &settingsmsg.Setting_PermissionValue{PermissionValue: &settingsmsg.Permission{}},
									},
								},
							},
						},
					}, nil)
					roleService.On("ListRoleAssignments", mock.Anything, mock.MatchedBy(func(in *settings.ListRoleAssignmentsRequest) bool {
						return in.GetAccountUuid() == "user9"
					}), mock.Anything).Return(&settings.ListRoleAssignmentsResponse{Assignments: []*settingsmsg.UserRoleAssignment{
						{Id: "assignment-vault", AccountUuid: "user9", RoleId: vaultGrantingRole},
					}}, nil)
					valueService.On("GetValueByUniqueIdentifiers", mock.Anything, mock.Anything, mock.Anything).
						Return(nil, errors.New("no language value found"))

					r := httptest.NewRequest(http.MethodGet,
						"/graph/v1.0/users?"+"$filter="+url.QueryEscape("vaultEligible eq true"), nil)
					r = r.WithContext(revactx.SetMFA(r.Context()))
					code, attrs := searchAttributes(r)

					Expect(code).To(Equal(http.StatusOK))
					Expect(attrs).To(Equal([][]string{{"vault.teacher", "Teacher", "1234"}}))
				})
			})

			It("sorts", func() {
				user := &libregraph.User{}
				user.SetId("user1")
				user.SetMail("z@example.com")
				user.SetDisplayName("9")
				user.SetOnPremisesSamAccountName("9")
				user2 := &libregraph.User{}
				user2.SetId("user2")
				user2.SetMail("a@example.com")
				user2.SetDisplayName("1")
				user2.SetOnPremisesSamAccountName("1")
				users := []*libregraph.User{user, user2}

				identityBackend.On("GetUsers", mock.Anything, mock.Anything, mock.Anything).Return(users, nil)

				permissionService.On("GetPermissionByID", mock.Anything, mock.Anything).Return(&settings.GetPermissionByIDResponse{
					Permission: &settingsmsg.Permission{
						Operation:  settingsmsg.Permission_OPERATION_UNKNOWN,
						Constraint: settingsmsg.Permission_CONSTRAINT_ALL,
					},
				}, nil)

				getUsers := func(path string) []*service.UserWithAttributes {
					r := httptest.NewRequest(http.MethodGet, path, nil)
					r = r.WithContext(revactx.SetMFA(r.Context()))
					rec := httptest.NewRecorder()
					svc.GetUsers(rec, r)

					Expect(rec.Code).To(Equal(http.StatusOK))
					data, err := io.ReadAll(rec.Body)
					Expect(err).ToNot(HaveOccurred())

					res := userList{}
					err = json.Unmarshal(data, &res)
					Expect(err).ToNot(HaveOccurred())
					return res.Value
				}

				unsorted := getUsers("/graph/v1.0/users")
				Expect(len(unsorted)).To(Equal(2))
				Expect(unsorted[0].GetId()).To(Equal("user1"))
				Expect(unsorted[1].GetId()).To(Equal("user2"))

				byMail := getUsers("/graph/v1.0/users?$orderby=mail")
				Expect(len(byMail)).To(Equal(2))
				Expect(byMail[0].GetId()).To(Equal("user2"))
				Expect(byMail[1].GetId()).To(Equal("user1"))
				byMail = getUsers("/graph/v1.0/users?$orderby=mail%20asc")
				Expect(len(byMail)).To(Equal(2))
				Expect(byMail[0].GetId()).To(Equal("user2"))
				Expect(byMail[1].GetId()).To(Equal("user1"))
				byMail = getUsers("/graph/v1.0/users?$orderby=mail%20desc")
				Expect(len(byMail)).To(Equal(2))
				Expect(byMail[0].GetId()).To(Equal("user1"))
				Expect(byMail[1].GetId()).To(Equal("user2"))

				byDisplayName := getUsers("/graph/v1.0/users?$orderby=displayName")
				Expect(len(byDisplayName)).To(Equal(2))
				Expect(byDisplayName[0].GetId()).To(Equal("user2"))
				Expect(byDisplayName[1].GetId()).To(Equal("user1"))
				byDisplayName = getUsers("/graph/v1.0/users?$orderby=displayName%20asc")
				Expect(len(byDisplayName)).To(Equal(2))
				Expect(byDisplayName[0].GetId()).To(Equal("user2"))
				Expect(byDisplayName[1].GetId()).To(Equal("user1"))
				byDisplayName = getUsers("/graph/v1.0/users?$orderby=displayName%20desc")
				Expect(len(byDisplayName)).To(Equal(2))
				Expect(byDisplayName[0].GetId()).To(Equal("user1"))
				Expect(byDisplayName[1].GetId()).To(Equal("user2"))

				byOnPremisesSamAccountName := getUsers("/graph/v1.0/users?$orderby=onPremisesSamAccountName")
				Expect(len(byOnPremisesSamAccountName)).To(Equal(2))
				Expect(byOnPremisesSamAccountName[0].GetId()).To(Equal("user2"))
				Expect(byOnPremisesSamAccountName[1].GetId()).To(Equal("user1"))
				byOnPremisesSamAccountName = getUsers("/graph/v1.0/users?$orderby=onPremisesSamAccountName%20asc")
				Expect(len(byOnPremisesSamAccountName)).To(Equal(2))
				Expect(byOnPremisesSamAccountName[0].GetId()).To(Equal("user2"))
				Expect(byOnPremisesSamAccountName[1].GetId()).To(Equal("user1"))
				byOnPremisesSamAccountName = getUsers("/graph/v1.0/users?$orderby=onPremisesSamAccountName%20desc")
				Expect(len(byOnPremisesSamAccountName)).To(Equal(2))
				Expect(byOnPremisesSamAccountName[0].GetId()).To(Equal("user1"))
				Expect(byOnPremisesSamAccountName[1].GetId()).To(Equal("user2"))

				// Handles invalid sort field
				r := httptest.NewRequest(http.MethodGet, "/graph/v1.0/users?$orderby=invalid", nil)
				r = r.WithContext(revactx.SetMFA(r.Context()))
				svc.GetUsers(rr, r)

				Expect(rr.Code).To(Equal(http.StatusBadRequest))
			})

			It("expands the appRoleAssignments", func() {

				user := &libregraph.User{}
				user.SetId("user1")
				user.SetMail("z@example.com")
				user.SetDisplayName("9")
				user.SetOnPremisesSamAccountName("9")
				user2 := &libregraph.User{}
				user2.SetId("user2")
				user2.SetMail("a@example.com")
				user2.SetDisplayName("1")
				user2.SetOnPremisesSamAccountName("1")
				users := []*libregraph.User{user, user2}
				identityBackend.On("GetUsers", mock.Anything, mock.Anything, mock.Anything).Return(users, nil)

				permissionService.On("GetPermissionByID", mock.Anything, mock.Anything).Return(&settings.GetPermissionByIDResponse{
					Permission: &settingsmsg.Permission{
						Operation:  settingsmsg.Permission_OPERATION_UNKNOWN,
						Constraint: settingsmsg.Permission_CONSTRAINT_ALL,
					},
				}, nil)
				roleService.On("ListRoleAssignmentsFiltered", mock.Anything, mock.Anything, mock.Anything).Return(func(ctx context.Context, in *settings.ListRoleAssignmentsFilteredRequest, opts ...client.CallOption) *settings.ListRoleAssignmentsResponse {
					assignments := make([]*settingsmsg.UserRoleAssignment, 0, len(in.GetFilters()))
					for _, f := range in.GetFilters() {
						assignments = append(assignments, &settingsmsg.UserRoleAssignment{
							Id:          "some-appRoleAssignment-ID",
							AccountUuid: f.GetAccountUuid(),
							RoleId:      "some-appRole-ID",
						})
					}
					return &settings.ListRoleAssignmentsResponse{Assignments: assignments}
				}, nil)

				r := httptest.NewRequest(http.MethodGet, "/graph/v1.0/users?$expand=appRoleAssignments", nil)
				r = r.WithContext(revactx.ContextSetUser(ctx, currentUser))
				r = r.WithContext(revactx.SetMFA(r.Context()))
				svc.GetUsers(rr, r)

				Expect(rr.Code).To(Equal(http.StatusOK))

				data, err := io.ReadAll(rr.Body)
				Expect(err).ToNot(HaveOccurred())

				res := userList{}
				err = json.Unmarshal(data, &res)
				Expect(err).ToNot(HaveOccurred())

				responseUsers := res.Value
				Expect(len(responseUsers)).To(Equal(2))
				Expect(responseUsers[0].GetId()).To(Equal("user1"))
				Expect(responseUsers[0].GetAppRoleAssignments()).To(HaveLen(1))
				Expect(responseUsers[0].GetAppRoleAssignments()[0].GetId()).To(Equal("some-appRoleAssignment-ID"))
				Expect(responseUsers[0].GetAppRoleAssignments()[0].GetAppRoleId()).To(Equal("some-appRole-ID"))
				Expect(responseUsers[0].GetAppRoleAssignments()[0].GetPrincipalId()).To(Equal("user1"))
				Expect(responseUsers[0].GetAppRoleAssignments()[0].GetResourceId()).To(Equal("some-application-ID"))

				Expect(responseUsers[1].GetId()).To(Equal("user2"))
				Expect(responseUsers[1].GetAppRoleAssignments()).To(HaveLen(1))
				Expect(responseUsers[1].GetAppRoleAssignments()[0].GetId()).To(Equal("some-appRoleAssignment-ID"))
				Expect(responseUsers[1].GetAppRoleAssignments()[0].GetAppRoleId()).To(Equal("some-appRole-ID"))
				Expect(responseUsers[1].GetAppRoleAssignments()[0].GetPrincipalId()).To(Equal("user2"))
				Expect(responseUsers[1].GetAppRoleAssignments()[0].GetResourceId()).To(Equal("some-application-ID"))

			})

			It("resolves appRoleAssignments for all users in a single bulk call, not one per user", func() {
				const numUsers = 20
				users := make([]*libregraph.User, 0, numUsers)
				for i := 0; i < numUsers; i++ {
					u := &libregraph.User{}
					u.SetId(fmt.Sprintf("user%d", i))
					u.SetMail(fmt.Sprintf("user%d@example.com", i))
					users = append(users, u)
				}
				identityBackend.On("GetUsers", mock.Anything, mock.Anything, mock.Anything).Return(users, nil)

				permissionService.On("GetPermissionByID", mock.Anything, mock.Anything).Return(&settings.GetPermissionByIDResponse{
					Permission: &settingsmsg.Permission{
						Operation:  settingsmsg.Permission_OPERATION_UNKNOWN,
						Constraint: settingsmsg.Permission_CONSTRAINT_ALL,
					},
				}, nil)
				roleService.On("ListRoleAssignments", mock.Anything, mock.Anything, mock.Anything).Return(&settings.ListRoleAssignmentsResponse{}, nil)
				roleService.On("ListRoleAssignmentsFiltered", mock.Anything, mock.Anything, mock.Anything).Return(&settings.ListRoleAssignmentsResponse{}, nil)

				r := httptest.NewRequest(http.MethodGet, "/graph/v1.0/users?$expand=appRoleAssignments", nil)
				r = r.WithContext(revactx.ContextSetUser(ctx, currentUser))
				r = r.WithContext(revactx.SetMFA(r.Context()))
				svc.GetUsers(rr, r)

				Expect(rr.Code).To(Equal(http.StatusOK))
				roleService.AssertNumberOfCalls(GinkgoT(), "ListRoleAssignmentsFiltered", 1)
				roleService.AssertNumberOfCalls(GinkgoT(), "ListRoleAssignments", 0)
			})
		})

		// vaultRole is a role bundle that grants vault mode, vaultLessRole is one that does not.
		const (
			vaultRole     = "vault-granting-role-ID"
			vaultLessRole = "ordinary-role-ID"
			eligibleUser  = "25cb7bc0-3168-4a0c-adbe-396f478ad494"
			otherUser     = "2713f1d5-6822-42bd-ad56-9f6c55a3a8fa"
		)

		// expectRoles makes the settings service report both roles, only one of which
		// carries the vault mode permission.
		expectRoles := func() {
			roleService.On("ListRoles", mock.Anything, mock.Anything, mock.Anything).Return(&settings.ListBundlesResponse{
				Bundles: []*settingsmsg.Bundle{
					{
						Id:   vaultRole,
						Type: settingsmsg.Bundle_TYPE_ROLE,
						Settings: []*settingsmsg.Setting{
							{
								Name:  permission.VaultMode,
								Value: &settingsmsg.Setting_PermissionValue{PermissionValue: &settingsmsg.Permission{}},
							},
						},
					},
					{
						Id:   vaultLessRole,
						Type: settingsmsg.Bundle_TYPE_ROLE,
						Settings: []*settingsmsg.Setting{
							{
								Name:  "Some.OtherPermission",
								Value: &settingsmsg.Setting_PermissionValue{PermissionValue: &settingsmsg.Permission{}},
							},
						},
					},
				},
			}, nil)
		}

		// expectAssignments stubs ListRoleAssignments (the per-account assignment lookup)
		// for a single account.
		expectAssignments := func(accountUUID string, assignments []*settingsmsg.UserRoleAssignment, err error) {
			roleService.On("ListRoleAssignments", mock.Anything, mock.MatchedBy(
				func(in *settings.ListRoleAssignmentsRequest) bool {
					return in.GetAccountUuid() == accountUUID
				}), mock.Anything).Return(&settings.ListRoleAssignmentsResponse{Assignments: assignments}, err)
		}

		Describe("GetUsers with a cross-instance search string", func() {
			BeforeEach(func() {
				cfg.MultiInstance.Enabled = true
				cfg.MultiInstance.QueryRegexp = `^([^@]+)@([^.]+)\.example\.test$`
				permissionService.On("GetPermissionByID", mock.Anything, mock.Anything).Return(&settings.GetPermissionByIDResponse{
					Permission: &settingsmsg.Permission{
						Operation:  settingsmsg.Permission_OPERATION_UNKNOWN,
						Constraint: settingsmsg.Permission_CONSTRAINT_ALL,
					},
				}, nil)
			})

			// vaultEligible is excluded here; it does reach GetPreciseUser — see "the vaultEligible filter, with a cross-instance match" below
			DescribeTable("does not resolve via GetPreciseUser",
				func(search string, filter string, permissionGranted bool, needsMFA bool) {
					identityBackend.On("GetUsers", mock.Anything, mock.Anything).Return([]*libregraph.User{}, nil)
					student := &libregraph.User{}
					student.SetId("precise-student")
					identityBackend.On("GetPreciseUser", mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return(student, nil)

					if !permissionGranted {
						permissionService.On("GetPermissionByID", mock.Anything, mock.Anything).Unset()
						permissionService.On("GetPermissionByID", mock.Anything, mock.Anything).Return(&settings.GetPermissionByIDResponse{}, nil)
					}

					path := "/graph/v1.0/users"
					if search != "" {
						path += "?$search=" + url.QueryEscape(search)
					}
					if filter != "" {
						sep := "?"
						if search != "" {
							sep = "&"
						}
						path += sep + "$filter=" + url.QueryEscape(filter)
					}
					r := httptest.NewRequest(http.MethodGet, path, nil)
					if needsMFA {
						r = r.WithContext(revactx.SetMFA(r.Context()))
					}
					svc.GetUsers(rr, r)

					Expect(rr.Code).To(Equal(http.StatusOK))
					identityBackend.AssertNotCalled(GinkgoT(), "GetPreciseUser", mock.Anything, mock.Anything, mock.Anything, mock.Anything)
				},
				Entry("a non-vaultEligible filter is present, even though the search string also matches the cross-instance pattern",
					`"student@other-instance.example.test"`, "userType eq 'Member'", true, false),
				Entry("search string doesn't match the cross-instance pattern",
					`"not-a-cross-instance-string"`, "", true, false),
				Entry("no $search present at all",
					"", "", true, true),
				Entry("caller lacks external-share permission",
					`"student@school4.example.test"`, "", false, false),
			)

			It("resolves a legitimate cross-instance share when no $filter is present", func() {
				student := &libregraph.User{}
				student.SetId("precise-student")
				identityBackend.On("GetPreciseUser", mock.Anything, "student", "school2", mock.Anything).
					Return(student, nil)

				r := httptest.NewRequest(http.MethodGet,
					"/graph/v1.0/users?$search="+url.QueryEscape(`"student@school2.example.test"`), nil)
				svc.GetUsers(rr, r)

				Expect(rr.Code).To(Equal(http.StatusOK))
				data, err := io.ReadAll(rr.Body)
				Expect(err).ToNot(HaveOccurred())
				res := userList{}
				Expect(json.Unmarshal(data, &res)).To(Succeed())

				Expect(res.Value).To(HaveLen(1))
				Expect(res.Value[0].GetId()).To(Equal("precise-student"))
				identityBackend.AssertNotCalled(GinkgoT(), "GetUsers", mock.Anything, mock.Anything)
			})

			It("still runs the filter end-to-end — keeping the eligible user and dropping the ineligible one — when the search string also matches the cross-instance pattern", func() {
				eligible := &libregraph.User{}
				eligible.SetId(eligibleUser)
				ineligible := &libregraph.User{}
				ineligible.SetId(otherUser)
				identityBackend.On("GetUsers", mock.Anything, mock.Anything).
					Return([]*libregraph.User{eligible, ineligible}, nil)
				// no cross-instance account behind this reference; GetPreciseUser finds nothing
				identityBackend.On("GetPreciseUser", mock.Anything, mock.Anything, mock.Anything, mock.Anything).
					Return(nil, identity.ErrNotFound)

				expectRoles()
				expectAssignments(eligibleUser, []*settingsmsg.UserRoleAssignment{
					{Id: "assignment-ID", AccountUuid: eligibleUser, RoleId: vaultRole},
				}, nil)
				expectAssignments(otherUser, []*settingsmsg.UserRoleAssignment{
					{Id: "other-assignment-ID", AccountUuid: otherUser, RoleId: vaultLessRole},
				}, nil)

				r := httptest.NewRequest(http.MethodGet,
					"/graph/v1.0/users?$search="+url.QueryEscape(`"student@school3.example.test"`)+
						"&$filter="+url.QueryEscape("vaultEligible eq true"), nil)
				svc.GetUsers(rr, r)

				Expect(rr.Code).To(Equal(http.StatusOK))
				data, err := io.ReadAll(rr.Body)
				Expect(err).ToNot(HaveOccurred())
				res := userList{}
				Expect(json.Unmarshal(data, &res)).To(Succeed())

				ids := make([]string, 0, len(res.Value))
				for _, u := range res.Value {
					ids = append(ids, u.GetId())
				}
				Expect(ids).To(ConsistOf(eligibleUser))
			})

			Describe("the vaultEligible filter, with a cross-instance match", func() {
				const crossInstanceUser = "cross-instance-user"

				It("includes a cross-instance match that holds the vault-granting role", func() {
					crossInstance := &libregraph.User{}
					crossInstance.SetId(crossInstanceUser)
					identityBackend.On("GetUsers", mock.Anything, mock.Anything).Return([]*libregraph.User{}, nil)
					identityBackend.On("GetPreciseUser", mock.Anything, "teacher", "school5", mock.Anything).
						Return(crossInstance, nil)

					expectRoles()
					expectAssignments(crossInstanceUser, []*settingsmsg.UserRoleAssignment{
						{Id: "assignment-ID", AccountUuid: crossInstanceUser, RoleId: vaultRole},
					}, nil)

					r := httptest.NewRequest(http.MethodGet,
						"/graph/v1.0/users?$search="+url.QueryEscape(`"teacher@school5.example.test"`)+
							"&$filter="+url.QueryEscape("vaultEligible eq true"), nil)
					svc.GetUsers(rr, r)

					Expect(rr.Code).To(Equal(http.StatusOK))
					data, err := io.ReadAll(rr.Body)
					Expect(err).ToNot(HaveOccurred())
					res := userList{}
					Expect(json.Unmarshal(data, &res)).To(Succeed())

					Expect(res.Value).To(HaveLen(1))
					Expect(res.Value[0].GetId()).To(Equal(crossInstanceUser))
				})

				It("excludes a cross-instance match that lacks the vault-granting role", func() {
					crossInstance := &libregraph.User{}
					crossInstance.SetId(crossInstanceUser)
					identityBackend.On("GetUsers", mock.Anything, mock.Anything).Return([]*libregraph.User{}, nil)
					identityBackend.On("GetPreciseUser", mock.Anything, "student", "school5", mock.Anything).
						Return(crossInstance, nil)

					expectRoles()
					expectAssignments(crossInstanceUser, nil, nil)

					r := httptest.NewRequest(http.MethodGet,
						"/graph/v1.0/users?$search="+url.QueryEscape(`"student@school5.example.test"`)+
							"&$filter="+url.QueryEscape("vaultEligible eq true"), nil)
					svc.GetUsers(rr, r)

					Expect(rr.Code).To(Equal(http.StatusOK))
					data, err := io.ReadAll(rr.Body)
					Expect(err).ToNot(HaveOccurred())
					res := userList{}
					Expect(json.Unmarshal(data, &res)).To(Succeed())

					Expect(res.Value).To(BeEmpty())
				})
			})

			Describe("the vaultEligible filter, with a cross-instance match without a role here", func() {
				const (
					crossInstanceUser = "cross-instance-user"
					localUser         = "local-user"
					guestRole         = "user-light"
					vaultGuestRole    = "user-light-vault"
				)
				mapping := []string{"lehrer:" + vaultGuestRole, "Nutzerverwalter:" + vaultGuestRole}

				// search runs the vaultEligible search for a cross-instance match with the given
				// userClass and membership, in a service with the given guest role mapping.
				search := func(mapping []string, userClass []string, member bool, assignments []*settingsmsg.UserRoleAssignment) []string {
					cfg.MultiInstance.GuestRoleMapping = mapping
					mappedSvc, err := service.NewService(
						service.Config(cfg),
						service.WithGatewaySelector(gatewaySelector),
						service.EventsPublisher(&eventsPublisher),
						service.WithIdentityBackend(identityBackend),
						service.WithRoleService(roleService),
						service.WithValueService(valueService),
						service.PermissionService(permissionService),
					)
					Expect(err).ToNot(HaveOccurred())

					crossInstance := &libregraph.User{}
					crossInstance.SetId(crossInstanceUser)
					identityBackend.On("GetPreciseUser", mock.Anything, "someone", "school5", mock.Anything).
						Return(crossInstance, nil)
					identityBackend.On("GetUserClass", mock.Anything, crossInstanceUser).Return(userClass, member, nil)
					expectAssignments(crossInstanceUser, assignments, nil)

					// the mapping names roles, so the bundles need their names
					roleService.On("ListRoles", mock.Anything, mock.Anything, mock.Anything).Return(&settings.ListBundlesResponse{
						Bundles: []*settingsmsg.Bundle{
							{
								Id:   vaultRole,
								Name: vaultGuestRole,
								Type: settingsmsg.Bundle_TYPE_ROLE,
								Settings: []*settingsmsg.Setting{
									{
										Name:  permission.VaultMode,
										Value: &settingsmsg.Setting_PermissionValue{PermissionValue: &settingsmsg.Permission{}},
									},
								},
							},
							{
								Id:   vaultLessRole,
								Name: guestRole,
								Type: settingsmsg.Bundle_TYPE_ROLE,
							},
						},
					}, nil)

					r := httptest.NewRequest(http.MethodGet,
						"/graph/v1.0/users?$search="+url.QueryEscape(`"someone@school5.example.test"`)+
							"&$filter="+url.QueryEscape("vaultEligible eq true"), nil)
					mappedSvc.GetUsers(rr, r)

					Expect(rr.Code).To(Equal(http.StatusOK))
					data, err := io.ReadAll(rr.Body)
					Expect(err).ToNot(HaveOccurred())
					res := userList{}
					Expect(json.Unmarshal(data, &res)).To(Succeed())

					ids := make([]string, 0, len(res.Value))
					for _, u := range res.Value {
						ids = append(ids, u.GetId())
					}
					return ids
				}

				DescribeTable("checks the role their first login here will give them",
					func(mapping []string, userClass []string, member bool, included bool) {
						identityBackend.On("GetUsers", mock.Anything, mock.Anything).Return([]*libregraph.User{}, nil)

						ids := search(mapping, userClass, member, nil)
						if included {
							Expect(ids).To(ConsistOf(crossInstanceUser))
						} else {
							Expect(ids).To(BeEmpty())
						}
					},
					Entry("includes a teacher", mapping, []string{"lehrer"}, false, true),
					Entry("includes a local admin", mapping, []string{"Nutzerverwalter"}, false, true),
					Entry("excludes a student, no mapping matches", mapping, []string{"schueler"}, false, false),
					Entry("excludes a user without userClass", mapping, nil, false, false),
					Entry("excludes everyone without a mapping", nil, []string{"lehrer"}, false, false),
					Entry("excludes a member of this instance, who gets the role of members at login",
						mapping, []string{"lehrer"}, true, false),
					Entry("matches a regular expression", []string{"lehr.*:" + vaultGuestRole}, []string{"lehrer"}, false, true),
					Entry("excludes when the first matching mapping gives a role without vault mode",
						[]string{"lehrer:" + guestRole, "lehrer:" + vaultGuestRole}, []string{"lehrer"}, false, false),
				)

				It("keeps the role the user got at a login here", func() {
					identityBackend.On("GetUsers", mock.Anything, mock.Anything).Return([]*libregraph.User{}, nil)

					ids := search(mapping, []string{"lehrer"}, false, []*settingsmsg.UserRoleAssignment{
						{Id: "assignment-ID", AccountUuid: crossInstanceUser, RoleId: vaultLessRole},
					})
					Expect(ids).To(BeEmpty())
					identityBackend.AssertNotCalled(GinkgoT(), "GetUserClass", mock.Anything, mock.Anything)
				})

				It("does not apply the mapping to users of this instance without a role", func() {
					local := &libregraph.User{}
					local.SetId(localUser)
					identityBackend.On("GetUsers", mock.Anything, mock.Anything).Return([]*libregraph.User{local}, nil)
					expectAssignments(localUser, nil, nil)

					ids := search(mapping, []string{"lehrer"}, false, nil)
					Expect(ids).To(ConsistOf(crossInstanceUser))
					identityBackend.AssertNotCalled(GinkgoT(), "GetUserClass", mock.Anything, localUser)
				})

				It("refuses to start with an invalid mapping", func() {
					cfg.MultiInstance.GuestRoleMapping = []string{"lehrer"}
					_, err := service.NewService(
						service.Config(cfg),
						service.WithGatewaySelector(gatewaySelector),
						service.EventsPublisher(&eventsPublisher),
						service.WithIdentityBackend(identityBackend),
						service.WithRoleService(roleService),
						service.WithValueService(valueService),
						service.PermissionService(permissionService),
					)
					Expect(err).To(HaveOccurred())
				})
			})
		})

		Describe("the school role mapping", func() {
			It("refuses to start with an invalid mapping", func() {
				cfg.API.UserSearchSchoolRoleMapping = []string{"lehrer"}
				_, err := newGraphService()
				Expect(err).To(HaveOccurred())
			})

			It("refuses to start with a role that is neither teacher nor student", func() {
				cfg.API.UserSearchSchoolRoleMapping = []string{"lehrer:admin"}
				_, err := newGraphService()
				Expect(err).To(HaveOccurred())
			})

			It("starts with a valid mapping", func() {
				cfg.API.UserSearchSchoolRoleMapping = []string{"lehrer:teacher", "schueler:student"}
				_, err := newGraphService()
				Expect(err).ToNot(HaveOccurred())
			})
		})

		Describe("withGuestVaultRole", func() {
			const (
				guestUser      = "guest-user"
				guestRole      = "user-light"
				vaultGuestRole = "user-light-vault"
				serviceAccount = "service-account-ID"
			)
			vaultMapping := []string{"lehrer:" + vaultGuestRole}
			var (
				guestSvc service.Graph
				// a publisher of its own: the shared one keeps the events of other tests
				guestEvents *mocks.Publisher
			)

			// newGuestService creates a service with the given guest role mapping
			newGuestService := func(mapping []string) {
				cfg.MultiInstance.Enabled = true
				cfg.MultiInstance.GuestRoleMapping = mapping
				cfg.ServiceAccount.ServiceAccountID = serviceAccount
				guestEvents = &mocks.Publisher{}
				guestEvents.On("Publish", mock.Anything, mock.Anything, mock.Anything).Return(nil)
				var err error
				guestSvc, err = service.NewService(
					service.Config(cfg),
					service.WithGatewaySelector(gatewaySelector),
					service.EventsPublisher(guestEvents),
					service.WithIdentityBackend(identityBackend),
					service.WithRoleService(roleService),
					service.WithValueService(valueService),
					service.PermissionService(permissionService),
				)
				Expect(err).ToNot(HaveOccurred())
			}
			// expectUserClass reports the guest as a user of another instance with the given userClass
			expectUserClass := func(userClass ...string) {
				identityBackend.On("GetUserClass", mock.Anything, guestUser).Return(userClass, false, nil)
			}
			// the mapping names roles, so the bundles need their names
			expectNamedRoles := func() {
				roleService.On("ListRoles", mock.Anything, mock.Anything, mock.Anything).Return(&settings.ListBundlesResponse{
					Bundles: []*settingsmsg.Bundle{
						{
							Id:   vaultRole,
							Name: vaultGuestRole,
							Type: settingsmsg.Bundle_TYPE_ROLE,
							Settings: []*settingsmsg.Setting{
								{
									Name:  permission.VaultMode,
									Value: &settingsmsg.Setting_PermissionValue{PermissionValue: &settingsmsg.Permission{}},
								},
							},
						},
						{
							Id:   vaultLessRole,
							Name: guestRole,
							Type: settingsmsg.Bundle_TYPE_ROLE,
						},
					},
				}, nil)
			}
			expectAssignRole := func(err error) {
				gatewayClient.On("Authenticate", mock.Anything, mock.Anything).
					Return(&gateway.AuthenticateResponse{Status: status.NewOK(ctx), Token: "service-token"}, nil)
				roleService.On("AssignRoleToUser",
					// as the service account, and without the role ids of the sharing user
					mock.MatchedBy(func(ctx context.Context) bool {
						accountID, _ := gmmetadata.Get(ctx, middleware.AccountID)
						_, hasRoleIDs := gmmetadata.Get(ctx, middleware.RoleIDs)
						return accountID == serviceAccount && !hasRoleIDs
					}),
					mock.MatchedBy(func(in *settings.AssignRoleToUserRequest) bool {
						return in.GetAccountUuid() == guestUser && in.GetRoleId() == vaultRole
					}),
					mock.Anything,
				).Return(&settings.AssignRoleToUserResponse{
					Assignment: &settingsmsg.UserRoleAssignment{Id: "new-assignment-ID", AccountUuid: guestUser, RoleId: vaultRole},
				}, err)
			}
			// expectPersonalSpace answers the Drives.Create check of the new role and lists the
			// guest's personal spaces
			expectPersonalSpace := func(drivesCreate *cs3rpc.Status, spaces ...*provider.StorageSpace) {
				gatewayClient.On("GetUser", mock.Anything, mock.Anything).Return(&userv1beta1.GetUserResponse{
					Status: status.NewOK(ctx),
					User:   &userv1beta1.User{Id: &userv1beta1.UserId{OpaqueId: guestUser}},
				}, nil)
				gatewayClient.On("CheckPermission", mock.Anything, mock.MatchedBy(func(in *permissions.CheckPermissionRequest) bool {
					return in.GetPermission() == "Drives.Create"
				})).Return(&permissions.CheckPermissionResponse{Status: drivesCreate}, nil)
				gatewayClient.On("ListStorageSpaces", mock.Anything, mock.Anything).Return(&provider.ListStorageSpacesResponse{
					Status:        status.NewOK(ctx),
					StorageSpaces: spaces,
				}, nil)
			}
			sharerCtx := func() context.Context {
				return revactx.ContextSetUser(gmmetadata.Set(ctx, middleware.RoleIDs, `["teacher-role-ID"]`), currentUser)
			}

			expectRemoveRole := func() {
				roleService.On("RemoveRoleFromUser", mock.Anything, mock.MatchedBy(func(in *settings.RemoveRoleFromUserRequest) bool {
					return in.GetId() == "new-assignment-ID"
				}), mock.Anything).Return(&emptypb.Empty{}, nil)
			}
			roleChanged := mock.MatchedBy(func(e events.UserFeatureChanged) bool {
				return e.UserID == guestUser && e.Executant.GetOpaqueId() == currentUser.GetId().GetOpaqueId() &&
					len(e.Features) == 1 && e.Features[0].Name == "roleChanged" && e.Features[0].Value == vaultRole
			})
			// expectAssignedRole sets up a guest without a role whose userClass maps to the vault role
			expectAssignedRole := func() {
				newGuestService(vaultMapping)
				expectAssignments(guestUser, nil, nil)
				expectUserClass("lehrer")
				expectNamedRoles()
				expectAssignRole(nil)
			}
			// shareOK and shareFails stand in for the share creation
			shareOK := func() error { return nil }
			shareFails := func() error { return errors.New("the share already exists") }

			It("assigns the role before the share is created and finishes it afterwards", func() {
				expectAssignedRole()
				// a guest usually has no personal space here, then there is nothing to disable
				expectPersonalSpace(status.NewPermissionDenied(ctx, nil, "no Drives.Create"))

				shared := false
				Expect(guestSvc.WithGuestVaultRole(sharerCtx(), guestUser, func() error {
					shared = true
					roleService.AssertNumberOfCalls(GinkgoT(), "AssignRoleToUser", 1)
					// nothing else happens before the share exists
					gatewayClient.AssertNotCalled(GinkgoT(), "ListStorageSpaces", mock.Anything, mock.Anything)
					guestEvents.AssertNotCalled(GinkgoT(), "Publish", mock.Anything, roleChanged, mock.Anything)
					return nil
				})).To(Succeed())
				Expect(shared).To(BeTrue())
				gatewayClient.AssertNotCalled(GinkgoT(), "DeleteStorageSpace", mock.Anything, mock.Anything)
				guestEvents.AssertCalled(GinkgoT(), "Publish", mock.Anything, roleChanged, mock.Anything)
			})

			It("removes the role again when the share fails, and returns its error", func() {
				expectAssignedRole()
				expectRemoveRole()

				Expect(guestSvc.WithGuestVaultRole(sharerCtx(), guestUser, shareFails)).To(MatchError("the share already exists"))
				roleService.AssertNumberOfCalls(GinkgoT(), "RemoveRoleFromUser", 1)
				gatewayClient.AssertNotCalled(GinkgoT(), "ListStorageSpaces", mock.Anything, mock.Anything)
				guestEvents.AssertNotCalled(GinkgoT(), "Publish", mock.Anything, roleChanged, mock.Anything)
			})

			It("disables a personal space the guest role has no Drives.Create for", func() {
				expectAssignedRole()
				expectPersonalSpace(status.NewPermissionDenied(ctx, nil, "no Drives.Create"), &provider.StorageSpace{
					Id:        &provider.StorageSpaceId{OpaqueId: "personal-space-ID"},
					SpaceType: "personal",
				})
				gatewayClient.On("DeleteStorageSpace", mock.Anything, mock.MatchedBy(func(in *provider.DeleteStorageSpaceRequest) bool {
					return in.GetId().GetOpaqueId() == "personal-space-ID"
				})).Return(&provider.DeleteStorageSpaceResponse{Status: status.NewOK(ctx)}, nil)

				Expect(guestSvc.WithGuestVaultRole(sharerCtx(), guestUser, shareOK)).To(Succeed())
				gatewayClient.AssertNumberOfCalls(GinkgoT(), "DeleteStorageSpace", 1)
			})

			// the share exists in both cases, so the role stays and there is no error
			It("keeps the role and leaves the personal space as it is when its Drives.Create permission can't be determined", func() {
				expectAssignedRole()
				expectPersonalSpace(status.NewInternal(ctx, "settings unavailable"))

				Expect(guestSvc.WithGuestVaultRole(sharerCtx(), guestUser, shareOK)).To(Succeed())
				roleService.AssertNotCalled(GinkgoT(), "RemoveRoleFromUser", mock.Anything, mock.Anything, mock.Anything)
				gatewayClient.AssertNotCalled(GinkgoT(), "ListStorageSpaces", mock.Anything, mock.Anything)
				guestEvents.AssertCalled(GinkgoT(), "Publish", mock.Anything, roleChanged, mock.Anything)
			})

			It("keeps the role when the personal space can't be adjusted", func() {
				expectAssignedRole()
				expectPersonalSpace(status.NewPermissionDenied(ctx, nil, "no Drives.Create"), &provider.StorageSpace{
					Id:        &provider.StorageSpaceId{OpaqueId: "personal-space-ID"},
					SpaceType: "personal",
				})
				gatewayClient.On("DeleteStorageSpace", mock.Anything, mock.Anything).
					Return(&provider.DeleteStorageSpaceResponse{Status: status.NewInternal(ctx, "storage unavailable")}, nil)

				Expect(guestSvc.WithGuestVaultRole(sharerCtx(), guestUser, shareOK)).To(Succeed())
				roleService.AssertNotCalled(GinkgoT(), "RemoveRoleFromUser", mock.Anything, mock.Anything, mock.Anything)
				guestEvents.AssertCalled(GinkgoT(), "Publish", mock.Anything, roleChanged, mock.Anything)
			})

			It("still creates the share when the role can't be assigned", func() {
				newGuestService(vaultMapping)
				expectAssignments(guestUser, nil, nil)
				expectUserClass("lehrer")
				expectNamedRoles()
				expectAssignRole(errors.New("forbidden"))

				shared := false
				Expect(guestSvc.WithGuestVaultRole(sharerCtx(), guestUser, func() error {
					shared = true
					return nil
				})).To(Succeed())
				Expect(shared).To(BeTrue())
				roleService.AssertNotCalled(GinkgoT(), "RemoveRoleFromUser", mock.Anything, mock.Anything, mock.Anything)
			})

			// expectNothingAssigned checks that the share is created without assigning, removing or
			// finishing a role, and that a failing share still returns its error
			expectNothingAssigned := func() {
				Expect(guestSvc.WithGuestVaultRole(sharerCtx(), guestUser, shareOK)).To(Succeed())
				Expect(guestSvc.WithGuestVaultRole(sharerCtx(), guestUser, shareFails)).To(MatchError("the share already exists"))
				roleService.AssertNotCalled(GinkgoT(), "AssignRoleToUser", mock.Anything, mock.Anything, mock.Anything)
				roleService.AssertNotCalled(GinkgoT(), "RemoveRoleFromUser", mock.Anything, mock.Anything, mock.Anything)
				gatewayClient.AssertNotCalled(GinkgoT(), "ListStorageSpaces", mock.Anything, mock.Anything)
			}

			It("keeps a role the user already has", func() {
				newGuestService(vaultMapping)
				expectAssignments(guestUser, []*settingsmsg.UserRoleAssignment{
					{Id: "assignment-ID", AccountUuid: guestUser, RoleId: vaultLessRole},
				}, nil)

				expectNothingAssigned()
				identityBackend.AssertNotCalled(GinkgoT(), "GetUserClass", mock.Anything, mock.Anything)
			})

			DescribeTable("does not assign a role",
				func(mapping []string, userClass []string) {
					newGuestService(mapping)
					expectAssignments(guestUser, nil, nil)
					expectUserClass(userClass...)
					expectNamedRoles()

					expectNothingAssigned()
				},
				Entry("to a student, no mapping matches", vaultMapping, []string{"schueler"}),
				Entry("to a user without userClass", vaultMapping, nil),
				Entry("when the mapped role has no vault mode", []string{"lehrer:" + guestRole}, []string{"lehrer"}),
			)

			It("does not assign a guest role to a member of this instance", func() {
				newGuestService(vaultMapping)
				expectAssignments(guestUser, nil, nil)
				identityBackend.On("GetUserClass", mock.Anything, guestUser).Return([]string{"lehrer"}, true, nil)

				expectNothingAssigned()
			})

			It("does nothing without a mapping", func() {
				newGuestService(nil)

				expectNothingAssigned()
				roleService.AssertNotCalled(GinkgoT(), "ListRoleAssignments", mock.Anything, mock.Anything, mock.Anything)
			})

			It("does nothing without multi-instance", func() {
				newGuestService(vaultMapping)
				cfg.MultiInstance.Enabled = false

				expectNothingAssigned()
				roleService.AssertNotCalled(GinkgoT(), "ListRoleAssignments", mock.Anything, mock.Anything, mock.Anything)
			})
		})

		DescribeTable("GetUsers handles unsupported or invalid filters",
			func(filter string, status int) {
				permissionService.On("GetPermissionByID", mock.Anything, mock.Anything).Return(&settings.GetPermissionByIDResponse{
					Permission: &settingsmsg.Permission{
						Operation:  settingsmsg.Permission_OPERATION_UNKNOWN,
						Constraint: settingsmsg.Permission_CONSTRAINT_ALL,
					},
				}, nil)

				r := httptest.NewRequest(http.MethodGet, "/graph/v1.0/users?$filter="+url.QueryEscape(filter), nil)
				r = r.WithContext(revactx.SetMFA(r.Context()))
				svc.GetUsers(rr, r)

				Expect(rr.Code).To(Equal(status))
			},
			Entry("with invalid filter", "invalid", http.StatusBadRequest),
			Entry("with unsupported filter for user property", "mail eq 'unsupported'", http.StatusNotImplemented),
			Entry("with unsupported filter operation", "mail add 10", http.StatusBadRequest),
			Entry("with unsupported logical operation", "memberOf/any(n:n/id eq 1) or memberOf/any(n:n/id eq 2)", http.StatusNotImplemented),
			Entry("with unsupported lambda query ", `drives/any(n:n/id eq '1')`, http.StatusNotImplemented),
			Entry("with unsupported lambda token ", "memberOf/all(n:n/id eq 1)", http.StatusNotImplemented),
			Entry("with unsupported filter operation ", "memberOf/any(n:n/id ne 1)", http.StatusNotImplemented),
			Entry("with unsupported filter operand type", "memberOf/any(n:n/id eq 1)", http.StatusNotImplemented),
			Entry("with unsupported memberOf lambda filter property", "memberOf/any(n:n/name eq 'name')", http.StatusNotImplemented),
			Entry("with unsupported appRoleAssignments lambda filter property", "appRoleAssignments/any(n:n/id eq 'id')", http.StatusNotImplemented),
			Entry("with unsupported appRoleAssignments lambda filter property",
				"appRoleAssignments/any(n:n/id eq 'id') and appRoleAssignments/any(n:n/id eq 'id')", http.StatusNotImplemented),
			Entry("with unsupported appRoleAssignments lambda filter operation",
				"appRoleAssignments/all(n:n/appRoleId eq 'id') and appRoleAssignments/any(n:n/appRoleId eq 'id')", http.StatusNotImplemented),
			Entry("with unsupported appRoleAssignments lambda filter operation",
				"appRoleAssignments/any(n:n/appRoleId ne 'id') and appRoleAssignments/any(n:n/appRoleId eq 'id')", http.StatusNotImplemented),
			Entry("with unsupported userType in filter", "userType eq 'unsupported'", http.StatusNotImplemented),
			Entry("with unsupported property in eq filter", "unsupported eq 'unsupported'", http.StatusNotImplemented),
		)

		DescribeTable("With a valid filter",
			func(filter string, status int) {
				permissionService.On("GetPermissionByID", mock.Anything, mock.Anything).Return(&settings.GetPermissionByIDResponse{
					Permission: &settingsmsg.Permission{
						Operation:  settingsmsg.Permission_OPERATION_UNKNOWN,
						Constraint: settingsmsg.Permission_CONSTRAINT_ALL,
					},
				}, nil)

				user := &libregraph.User{}
				user.SetId("25cb7bc0-3168-4a0c-adbe-396f478ad494")
				users := []*libregraph.User{user}
				identityBackend.On("GetGroupMembers", mock.Anything, "25cb7bc0-3168-4a0c-adbe-396f478ad494", mock.Anything).Return(users, nil)
				identityBackend.On("GetGroupMembers", mock.Anything, "2713f1d5-6822-42bd-ad56-9f6c55a3a8fa", mock.Anything).Return([]*libregraph.User{}, nil)
				identityBackend.On("GetUsers", mock.Anything, mock.Anything).Return([]*libregraph.User{user}, nil)
				roleService.On("ListRoleAssignmentsFiltered", mock.Anything, mock.Anything, mock.Anything).
					Return(func(ctx context.Context, in *settings.ListRoleAssignmentsFilteredRequest, opts ...client.CallOption) *settings.ListRoleAssignmentsResponse {
						return &settings.ListRoleAssignmentsResponse{Assignments: []*settingsmsg.UserRoleAssignment{
							{
								Id:          "some-appRoleAssignment-ID",
								AccountUuid: user.GetId(),
								RoleId:      "some-appRole-ID",
							},
						}}
					}, nil)
				roleService.On("ListRoleAssignments", mock.Anything, mock.Anything, mock.Anything).
					Return(func(ctx context.Context, in *settings.ListRoleAssignmentsRequest, opts ...client.CallOption) *settings.ListRoleAssignmentsResponse {
						return &settings.ListRoleAssignmentsResponse{Assignments: []*settingsmsg.UserRoleAssignment{
							{
								Id:          "some-appRoleAssignment-ID",
								AccountUuid: user.GetId(),
								RoleId:      "some-appRole-ID",
							},
						}}
					}, nil)
				r := httptest.NewRequest(http.MethodGet, "/graph/v1.0/users?$filter="+url.QueryEscape(filter), nil)
				r = r.WithContext(revactx.SetMFA(r.Context()))
				svc.GetUsers(rr, r)

				Expect(rr.Code).To(Equal(status))
			},
			Entry("with memberOf lambda filter with UUID", "memberOf/any(n:n/id eq 25cb7bc0-3168-4a0c-adbe-396f478ad494)", http.StatusOK),
			Entry("with memberOf lambda filter with UUID string", "memberOf/any(n:n/id eq '25cb7bc0-3168-4a0c-adbe-396f478ad494')", http.StatusOK),
			Entry("with appRoleAssignments lambda filter with appRoleId", "appRoleAssignments/any(n:n/appRoleId eq 'some-appRole-ID')", http.StatusOK),
			Entry("with two memberOf lambda filters combined with and",
				"memberOf/any(n:n/id eq 25cb7bc0-3168-4a0c-adbe-396f478ad494) and memberOf/any(n:n/id eq 2713f1d5-6822-42bd-ad56-9f6c55a3a8fa)",
				http.StatusOK),
			Entry("with two memberOf lambda filters combined with or",
				"memberOf/any(n:n/id eq 25cb7bc0-3168-4a0c-adbe-396f478ad494) or memberOf/any(n:n/id eq 2713f1d5-6822-42bd-ad56-9f6c55a3a8fa)",
				http.StatusOK),
			Entry("with supported appRoleAssignments lambda filter property",
				"appRoleAssignments/any(n:n/appRoleId eq 'some-appRoleAssignment-ID') and memberOf/any(n:n/id eq 2713f1d5-6822-42bd-ad56-9f6c55a3a8fa)",
				http.StatusOK),
		)

		Describe("the vaultEligible filter", func() {
			const thirdUser = "3a6e6e0e-3f8b-4e3e-9f8b-1a2b3c4d5e6f"

			// requestVaultEligibleUsers builds a GetUsers request for filter, executes it against
			// svc, and unmarshals a successful response body into a userList. It fails the test
			// if the response isn't 200.
			requestVaultEligibleUsers := func(filter string) userList {
				r := httptest.NewRequest(http.MethodGet, "/graph/v1.0/users?$filter="+url.QueryEscape(filter), nil)
				r = r.WithContext(revactx.SetMFA(r.Context()))
				svc.GetUsers(rr, r)

				Expect(rr.Code).To(Equal(http.StatusOK))

				data, err := io.ReadAll(rr.Body)
				Expect(err).ToNot(HaveOccurred())
				res := userList{}
				Expect(json.Unmarshal(data, &res)).To(Succeed())
				return res
			}

			BeforeEach(func() {
				permissionService.On("GetPermissionByID", mock.Anything, mock.Anything).Return(&settings.GetPermissionByIDResponse{
					Permission: &settingsmsg.Permission{
						Operation:  settingsmsg.Permission_OPERATION_UNKNOWN,
						Constraint: settingsmsg.Permission_CONSTRAINT_ALL,
					},
				}, nil)

				eligible := &libregraph.User{}
				eligible.SetId(eligibleUser)
				ineligible := &libregraph.User{}
				ineligible.SetId(otherUser)
				identityBackend.On("GetUsers", mock.Anything, mock.Anything).Return([]*libregraph.User{eligible, ineligible}, nil)
			})

			DescribeTable("returns only the users assigned to a role that grants vault mode",
				func(filter string) {
					expectRoles()
					// Only the eligible user's own assignments hold the vault-granting role;
					// the other user holds a role that doesn't grant it.
					expectAssignments(eligibleUser, []*settingsmsg.UserRoleAssignment{
						{Id: "assignment-ID", AccountUuid: eligibleUser, RoleId: vaultRole},
					}, nil)
					expectAssignments(otherUser, []*settingsmsg.UserRoleAssignment{
						{Id: "other-assignment-ID", AccountUuid: otherUser, RoleId: vaultLessRole},
					}, nil)

					res := requestVaultEligibleUsers(filter)
					Expect(res.Value).To(HaveLen(1))
					Expect(res.Value[0].GetId()).To(Equal(eligibleUser))

					roleService.AssertNotCalled(GinkgoT(), "ListRoleAssignmentsFiltered", mock.Anything, mock.Anything, mock.Anything)
				},
				Entry("plain", "vaultEligible eq true"),
				Entry("parenthesized", "(vaultEligible eq true)"),
			)

			It("drops a user with no role assignments at all, as a normal (non-error) outcome", func() {
				expectRoles()
				expectAssignments(eligibleUser, []*settingsmsg.UserRoleAssignment{
					{Id: "assignment-ID", AccountUuid: eligibleUser, RoleId: vaultRole},
				}, nil)
				expectAssignments(otherUser, nil, nil)

				res := requestVaultEligibleUsers("vaultEligible eq true")
				Expect(res.Value).To(HaveLen(1))
				Expect(res.Value[0].GetId()).To(Equal(eligibleUser))
			})

			It("returns nobody when no role grants vault mode, without listing anyone's assignments", func() {
				roleService.On("ListRoles", mock.Anything, mock.Anything, mock.Anything).Return(&settings.ListBundlesResponse{
					Bundles: []*settingsmsg.Bundle{{Id: vaultLessRole, Type: settingsmsg.Bundle_TYPE_ROLE}},
				}, nil)

				res := requestVaultEligibleUsers("vaultEligible eq true")
				Expect(res.Value).To(BeEmpty())

				roleService.AssertNotCalled(GinkgoT(), "ListRoleAssignments", mock.Anything, mock.Anything, mock.Anything)
				roleService.AssertNotCalled(GinkgoT(), "ListRoleAssignmentsFiltered", mock.Anything, mock.Anything, mock.Anything)
			})

			It("makes no calls to the role service when the directory search returns no users", func() {
				identityBackend.On("GetUsers", mock.Anything, mock.Anything).Unset()
				identityBackend.On("GetUsers", mock.Anything, mock.Anything).Return([]*libregraph.User{}, nil)

				res := requestVaultEligibleUsers("vaultEligible eq true")
				Expect(res.Value).To(BeEmpty())

				roleService.AssertNotCalled(GinkgoT(), "ListRoles", mock.Anything, mock.Anything, mock.Anything)
				roleService.AssertNotCalled(GinkgoT(), "ListRoleAssignments", mock.Anything, mock.Anything, mock.Anything)
				roleService.AssertNotCalled(GinkgoT(), "ListRoleAssignmentsFiltered", mock.Anything, mock.Anything, mock.Anything)
			})

			It("fails the request when the role list cannot be fetched", func() {
				roleService.On("ListRoles", mock.Anything, mock.Anything, mock.Anything).
					Return(nil, errors.New("settings service unavailable"))

				r := httptest.NewRequest(http.MethodGet, "/graph/v1.0/users?$filter="+url.QueryEscape("vaultEligible eq true"), nil)
				r = r.WithContext(revactx.SetMFA(r.Context()))
				svc.GetUsers(rr, r)

				Expect(rr.Code).ToNot(Equal(http.StatusOK))
			})

			It("fails the request when a per-user role assignment check fails", func() {
				expectRoles()
				expectAssignments(eligibleUser, []*settingsmsg.UserRoleAssignment{
					{Id: "assignment-ID", AccountUuid: eligibleUser, RoleId: vaultRole},
				}, nil)
				expectAssignments(otherUser, nil, errors.New("settings service unavailable"))

				r := httptest.NewRequest(http.MethodGet, "/graph/v1.0/users?$filter="+url.QueryEscape("vaultEligible eq true"), nil)
				r = r.WithContext(revactx.SetMFA(r.Context()))
				svc.GetUsers(rr, r)

				Expect(rr.Code).ToNot(Equal(http.StatusOK))
			})

			It("preserves the directory search's original order under concurrent completion, dropping a middle ineligible user", func() {
				identityBackend.On("GetUsers", mock.Anything, mock.Anything).Unset()
				first := &libregraph.User{}
				first.SetId(thirdUser)
				second := &libregraph.User{}
				second.SetId(eligibleUser)
				third := &libregraph.User{}
				third.SetId(otherUser)
				// Deliberately not alphabetical/sorted, so that a concurrency bug that
				// reorders results would be caught.
				identityBackend.On("GetUsers", mock.Anything, mock.Anything).Return([]*libregraph.User{first, second, third}, nil)

				expectRoles()

				// Force the first user's lookup to finish last: it blocks on lastDone, which the
				// last user's lookup closes only after it has already returned. Since SetLimit
				// is 10, all three per-user goroutines run concurrently (the middle and last
				// lookups aren't blocked waiting on the first), so this reliably makes completion
				// order (third, second, first) the reverse of directory order (first, second,
				// third) without any sleeps.
				lastDone := make(chan struct{})
				roleService.On("ListRoleAssignments", mock.Anything, mock.MatchedBy(
					func(in *settings.ListRoleAssignmentsRequest) bool {
						return in.GetAccountUuid() == thirdUser
					}), mock.Anything).Run(func(mock.Arguments) {
					<-lastDone
				}).Return(&settings.ListRoleAssignmentsResponse{Assignments: []*settingsmsg.UserRoleAssignment{
					{Id: "assignment-1", AccountUuid: thirdUser, RoleId: vaultRole},
				}}, nil)

				// The middle user holds no vault-granting role, so it must be dropped from the
				// result rather than just reordered.
				expectAssignments(eligibleUser, []*settingsmsg.UserRoleAssignment{
					{Id: "assignment-2", AccountUuid: eligibleUser, RoleId: vaultLessRole},
				}, nil)

				roleService.On("ListRoleAssignments", mock.Anything, mock.MatchedBy(
					func(in *settings.ListRoleAssignmentsRequest) bool {
						return in.GetAccountUuid() == otherUser
					}), mock.Anything).Run(func(mock.Arguments) {
					close(lastDone)
				}).Return(&settings.ListRoleAssignmentsResponse{Assignments: []*settingsmsg.UserRoleAssignment{
					{Id: "assignment-3", AccountUuid: otherUser, RoleId: vaultRole},
				}}, nil)

				res := requestVaultEligibleUsers("vaultEligible eq true")
				Expect(res.Value).To(HaveLen(2))
				Expect(res.Value[0].GetId()).To(Equal(thirdUser))
				Expect(res.Value[1].GetId()).To(Equal(otherUser))
			})

			DescribeTable("rejects everything but 'eq true'",
				func(filter string, status int) {
					r := httptest.NewRequest(http.MethodGet, "/graph/v1.0/users?$filter="+url.QueryEscape(filter), nil)
					r = r.WithContext(revactx.SetMFA(r.Context()))
					svc.GetUsers(rr, r)

					Expect(rr.Code).To(Equal(status))
				},
				Entry("with 'false'", "vaultEligible eq false", http.StatusNotImplemented),
				Entry("with a string operand", "vaultEligible eq 'true'", http.StatusNotImplemented),
				Entry("with a numeric operand", "vaultEligible eq 1", http.StatusNotImplemented),
			)

			// The picker is used by ordinary users, so the filter has to survive the guard that
			// otherwise restricts unprivileged users to 'userType eq ...'.
			It("is allowed for an unprivileged user", func() {
				expectRoles()
				expectAssignments(eligibleUser, []*settingsmsg.UserRoleAssignment{
					{Id: "assignment-ID", AccountUuid: eligibleUser, RoleId: vaultRole},
				}, nil)
				expectAssignments(otherUser, nil, nil)
				permissionService.On("GetPermissionByID", mock.Anything, mock.Anything).Unset()
				permissionService.On("GetPermissionByID", mock.Anything, mock.Anything).
					Return(&settings.GetPermissionByIDResponse{}, nil)

				r := httptest.NewRequest(http.MethodGet,
					`/graph/v1.0/users?$search=%22abc%22&$filter=`+url.QueryEscape("vaultEligible eq true"), nil)
				svc.GetUsers(rr, r)

				Expect(rr.Code).To(Equal(http.StatusOK))
			})
		})

		Describe("GetUser", func() {
			It("handles missing userids", func() {
				r := httptest.NewRequest(http.MethodGet, "/graph/v1.0/users", nil)
				svc.GetUser(rr, r)

				Expect(rr.Code).To(Equal(http.StatusBadRequest))
			})

			It("gets the user", func() {
				user := &libregraph.User{}
				user.SetId("user1")

				// anyone can get the userId
				permissionService.On("GetPermissionByID", mock.Anything, mock.Anything).Return(&settings.GetPermissionByIDResponse{}, nil)

				identityBackend.On("GetUser", mock.Anything, mock.Anything, mock.Anything).Return(user, nil)
				valueService.On("GetValueByUniqueIdentifiers", mock.Anything, mock.Anything, mock.Anything).
					Return(&settings.GetValueResponse{
						Value: &settingsmsg.ValueWithIdentifier{
							Value: &settingsmsg.Value{
								Value: &settingsmsg.Value_ListValue{
									ListValue: &settingsmsg.ListValue{
										Values: []*settingsmsg.ListOptionValue{
											{
												Option: &settingsmsg.ListOptionValue_StringValue{
													StringValue: "it",
												},
											},
										},
									},
								},
							},
						},
					}, nil)
				r := httptest.NewRequest(http.MethodGet, "/graph/v1.0/users", nil)
				rctx := chi.NewRouteContext()
				rctx.URLParams.Add("userID", *user.Id)
				r = r.WithContext(context.WithValue(revactx.ContextSetUser(ctx, currentUser), chi.RouteCtxKey, rctx))
				svc.GetUser(rr, r)

				Expect(rr.Code).To(Equal(http.StatusOK))
				data, err := io.ReadAll(rr.Body)

				Expect(err).ToNot(HaveOccurred())
				responseUser := &libregraph.User{}
				err = json.Unmarshal(data, &responseUser)
				Expect(err).ToNot(HaveOccurred())
				Expect(responseUser.GetId()).To(Equal("user1"))
				Expect(len(responseUser.GetDrives())).To(Equal(0))
			})

			It("includes the personal space if requested", func() {
				user := &libregraph.User{}
				user.SetId("user1")

				// requires privileges
				permissionService.On("GetPermissionByID", mock.Anything, mock.Anything).Return(&settings.GetPermissionByIDResponse{
					Permission: &settingsmsg.Permission{
						Constraint: settingsmsg.Permission_CONSTRAINT_ALL,
					},
				}, nil)

				identityBackend.On("GetUser", mock.Anything, mock.Anything, mock.Anything).Return(user, nil)
				gatewayClient.On("GetQuota", mock.Anything, mock.Anything, mock.Anything).Return(&provider.GetQuotaResponse{
					Status:     status.NewOK(ctx),
					TotalBytes: 10,
				}, nil)
				gatewayClient.On("ListStorageSpaces", mock.Anything, mock.Anything, mock.Anything).Return(&provider.ListStorageSpacesResponse{
					Status: status.NewOK(ctx),
					StorageSpaces: []*provider.StorageSpace{
						{
							Id:        &provider.StorageSpaceId{OpaqueId: "drive1"},
							Root:      &provider.ResourceId{SpaceId: "space", OpaqueId: "space"},
							SpaceType: "project",
						},
						{
							Id:        &provider.StorageSpaceId{OpaqueId: "personal"},
							Owner:     &userv1beta1.User{Id: &userv1beta1.UserId{OpaqueId: "user1"}},
							Root:      &provider.ResourceId{SpaceId: "personal", OpaqueId: "personal"},
							SpaceType: "personal",
						},
					},
				}, nil)
				valueService.On("GetValueByUniqueIdentifiers", mock.Anything, mock.Anything, mock.Anything).
					Return(&settings.GetValueResponse{
						Value: &settingsmsg.ValueWithIdentifier{
							Value: &settingsmsg.Value{
								Value: &settingsmsg.Value_ListValue{
									ListValue: &settingsmsg.ListValue{
										Values: []*settingsmsg.ListOptionValue{
											{
												Option: &settingsmsg.ListOptionValue_StringValue{
													StringValue: "it",
												},
											},
										},
									},
								},
							},
						},
					}, nil)
				r := httptest.NewRequest(http.MethodGet, "/graph/v1.0/users?$expand=drive", nil)
				rctx := chi.NewRouteContext()
				rctx.URLParams.Add("userID", *user.Id)
				r = r.WithContext(context.WithValue(revactx.ContextSetUser(ctx, currentUser), chi.RouteCtxKey, rctx))
				svc.GetUser(rr, r)

				Expect(rr.Code).To(Equal(http.StatusOK))
				data, err := io.ReadAll(rr.Body)
				Expect(err).ToNot(HaveOccurred())
				responseUser := &libregraph.User{}
				err = json.Unmarshal(data, &responseUser)
				Expect(err).ToNot(HaveOccurred())
				Expect(responseUser.GetId()).To(Equal("user1"))
				Expect(*responseUser.GetDrive().Id).To(Equal("personal"))
			})

			It("includes the drives if requested", func() {
				user := &libregraph.User{}
				user.SetId("user1")

				// requires privileges
				permissionService.On("GetPermissionByID", mock.Anything, mock.Anything).Return(&settings.GetPermissionByIDResponse{
					Permission: &settingsmsg.Permission{
						Constraint: settingsmsg.Permission_CONSTRAINT_ALL,
					},
				}, nil)

				identityBackend.On("GetUser", mock.Anything, mock.Anything, mock.Anything).Return(user, nil)
				gatewayClient.On("GetQuota", mock.Anything, mock.Anything, mock.Anything).Return(&provider.GetQuotaResponse{
					Status:     status.NewOK(ctx),
					TotalBytes: 10,
				}, nil)
				gatewayClient.On("ListStorageSpaces", mock.Anything, mock.Anything, mock.Anything).Return(&provider.ListStorageSpacesResponse{
					Status: status.NewOK(ctx),
					StorageSpaces: []*provider.StorageSpace{
						{
							Id:   &provider.StorageSpaceId{OpaqueId: "drive1"},
							Root: &provider.ResourceId{SpaceId: "space", OpaqueId: "space"},
						},
					},
				}, nil)
				valueService.On("GetValueByUniqueIdentifiers", mock.Anything, mock.Anything, mock.Anything).
					Return(&settings.GetValueResponse{
						Value: &settingsmsg.ValueWithIdentifier{
							Value: &settingsmsg.Value{
								Value: &settingsmsg.Value_ListValue{
									ListValue: &settingsmsg.ListValue{
										Values: []*settingsmsg.ListOptionValue{
											{
												Option: &settingsmsg.ListOptionValue_StringValue{
													StringValue: "it",
												},
											},
										},
									},
								},
							},
						},
					}, nil)
				r := httptest.NewRequest(http.MethodGet, "/graph/v1.0/users?$expand=drives", nil)
				rctx := chi.NewRouteContext()
				rctx.URLParams.Add("userID", *user.Id)
				r = r.WithContext(context.WithValue(revactx.ContextSetUser(ctx, currentUser), chi.RouteCtxKey, rctx))
				svc.GetUser(rr, r)

				Expect(rr.Code).To(Equal(http.StatusOK))
				data, err := io.ReadAll(rr.Body)
				Expect(err).ToNot(HaveOccurred())
				responseUser := &libregraph.User{}
				err = json.Unmarshal(data, &responseUser)
				Expect(err).ToNot(HaveOccurred())
				Expect(responseUser.GetId()).To(Equal("user1"))
				Expect(len(responseUser.GetDrives())).To(Equal(1))
			})

			It("expands the appRoleAssignments", func() {
				user := &libregraph.User{}
				user.SetId("user1")

				// requires privileges
				permissionService.On("GetPermissionByID", mock.Anything, mock.Anything).Return(&settings.GetPermissionByIDResponse{
					Permission: &settingsmsg.Permission{
						Constraint: settingsmsg.Permission_CONSTRAINT_ALL,
					},
				}, nil)

				identityBackend.On("GetUser", mock.Anything, mock.Anything, mock.Anything).Return(user, nil)

				assignments := []*settingsmsg.UserRoleAssignment{
					{
						Id:          "some-appRoleAssignment-ID",
						AccountUuid: "user1",
						RoleId:      "some-appRole-ID",
					},
				}
				roleService.On("ListRoleAssignmentsFiltered", mock.Anything, mock.Anything, mock.Anything).Return(&settings.ListRoleAssignmentsResponse{Assignments: assignments}, nil)
				valueService.On("GetValueByUniqueIdentifiers", mock.Anything, mock.Anything, mock.Anything).
					Return(&settings.GetValueResponse{
						Value: &settingsmsg.ValueWithIdentifier{
							Value: &settingsmsg.Value{
								Value: &settingsmsg.Value_ListValue{
									ListValue: &settingsmsg.ListValue{
										Values: []*settingsmsg.ListOptionValue{
											{
												Option: &settingsmsg.ListOptionValue_StringValue{
													StringValue: "it",
												},
											},
										},
									},
								},
							},
						},
					}, nil)
				r := httptest.NewRequest(http.MethodGet, "/graph/v1.0/users/user1?$expand=appRoleAssignments", nil)
				rctx := chi.NewRouteContext()
				rctx.URLParams.Add("userID", user.GetId())
				r = r.WithContext(context.WithValue(revactx.ContextSetUser(ctx, currentUser), chi.RouteCtxKey, rctx))
				svc.GetUser(rr, r)

				Expect(rr.Code).To(Equal(http.StatusOK))

				data, err := io.ReadAll(rr.Body)
				Expect(err).ToNot(HaveOccurred())

				responseUser := &libregraph.User{}
				err = json.Unmarshal(data, &responseUser)
				Expect(err).ToNot(HaveOccurred())

				Expect(responseUser.GetId()).To(Equal("user1"))
				Expect(responseUser.GetAppRoleAssignments()).To(HaveLen(1))
				Expect(responseUser.GetAppRoleAssignments()[0].GetId()).To(Equal("some-appRoleAssignment-ID"))
				Expect(responseUser.GetAppRoleAssignments()[0].GetAppRoleId()).To(Equal("some-appRole-ID"))
				Expect(responseUser.GetAppRoleAssignments()[0].GetPrincipalId()).To(Equal("user1"))
				Expect(responseUser.GetAppRoleAssignments()[0].GetResourceId()).To(Equal("some-application-ID"))
			})
		})

		Describe("GetUserDrive", func() {
			// grantPerms sets the permission constraint returned for every
			// GetPermissionByID call. CONSTRAINT_ALL makes
			// contextUserHasFullAccountPerms return true (admin); CONSTRAINT_OWN
			// makes it return false (non-admin).
			grantPerms := func(c settingsmsg.Permission_Constraint) {
				permissionService.On("GetPermissionByID", mock.Anything, mock.Anything).Return(&settings.GetPermissionByIDResponse{
					Permission: &settingsmsg.Permission{Constraint: c},
				}, nil)
			}
			// expectPersonalSpace mocks a successful personal-drive listing owned by ownerID.
			expectPersonalSpace := func(ownerID string) {
				gatewayClient.On("GetQuota", mock.Anything, mock.Anything, mock.Anything).Return(&provider.GetQuotaResponse{
					Status:     status.NewOK(ctx),
					TotalBytes: 10,
				}, nil)
				gatewayClient.On("ListStorageSpaces", mock.Anything, mock.Anything, mock.Anything).Return(&provider.ListStorageSpacesResponse{
					Status: status.NewOK(ctx),
					StorageSpaces: []*provider.StorageSpace{
						{
							Id:        &provider.StorageSpaceId{OpaqueId: "personal"},
							Owner:     &userv1beta1.User{Id: &userv1beta1.UserId{OpaqueId: ownerID}},
							Root:      &provider.ResourceId{SpaceId: "personal", OpaqueId: "personal"},
							SpaceType: "personal",
						},
					},
				}, nil)
			}

			doRequest := func(userID string) {
				r := httptest.NewRequest(http.MethodGet, "/graph/v1.0/users/"+userID+"/drive", nil)
				rctx := chi.NewRouteContext()
				rctx.URLParams.Add("userID", userID)
				r = r.WithContext(context.WithValue(revactx.ContextSetUser(ctx, currentUser), chi.RouteCtxKey, rctx))
				svc.GetUserDrive(rr, r)
			}

			It("returns the caller's own drive (self, non-admin)", func() {
				grantPerms(settingsmsg.Permission_CONSTRAINT_OWN)
				expectPersonalSpace("user")

				doRequest("user")

				Expect(rr.Code).To(Equal(http.StatusOK))
				data, err := io.ReadAll(rr.Body)
				Expect(err).ToNot(HaveOccurred())
				drive := &libregraph.Drive{}
				Expect(json.Unmarshal(data, drive)).To(Succeed())
				Expect(drive.GetId()).To(Equal("personal"))
			})

			It("returns the personal drive for the /me path (empty userID)", func() {
				grantPerms(settingsmsg.Permission_CONSTRAINT_OWN)
				expectPersonalSpace("user")

				doRequest("")

				Expect(rr.Code).To(Equal(http.StatusOK))
			})

			It("allows a full-account admin to read another user's drive", func() {
				grantPerms(settingsmsg.Permission_CONSTRAINT_ALL)
				expectPersonalSpace("other")

				doRequest("other")

				Expect(rr.Code).To(Equal(http.StatusOK))
			})

			It("denies a non-admin reading another user's drive (IDOR), without listing spaces", func() {
				grantPerms(settingsmsg.Permission_CONSTRAINT_OWN)

				doRequest("other")

				Expect(rr.Code).To(Equal(http.StatusNotFound))
				data, err := io.ReadAll(rr.Body)
				Expect(err).ToNot(HaveOccurred())
				Expect(string(data)).To(ContainSubstring("no drive returned from storage"))
				gatewayClient.AssertNotCalled(GinkgoT(), "ListStorageSpaces", mock.Anything, mock.Anything, mock.Anything)
			})
		})

		Describe("PostUser", func() {
			var (
				user *libregraph.User

				assertHandleBadAttributes = func(user *libregraph.User) {
					userJson, err := json.Marshal(user)
					Expect(err).ToNot(HaveOccurred())

					r := httptest.NewRequest(http.MethodPost, "/graph/v1.0/users", bytes.NewBuffer(userJson))
					svc.PostUser(rr, r)

					Expect(rr.Code).To(Equal(http.StatusBadRequest))
				}
			)

			BeforeEach(func() {
				user = libregraph.NewUser("Display Name", "user")
			})

			It("handles invalid bodies", func() {
				r := httptest.NewRequest(http.MethodPost, "/graph/v1.0/users?$invalid=true", nil)
				svc.PostUser(rr, r)

				Expect(rr.Code).To(Equal(http.StatusBadRequest))
			})

			It("handles missing display names", func() {
				user.SetDisplayName("")
				assertHandleBadAttributes(user)
			})

			It("handles missing OnPremisesSamAccountName", func() {
				user.SetOnPremisesSamAccountName("")
				assertHandleBadAttributes(user)
			})

			It("handles bad Mails", func() {
				user.SetMail("not-a-mail-address")
				assertHandleBadAttributes(user)
			})

			It("handles set Ids - they are read-only", func() {
				user.SetId("/users/user")
				assertHandleBadAttributes(user)
			})

			It("handles set memberOf - it's read-only", func() {
				group := libregraph.Group{}
				group.SetId("/groups/group")
				group.SetDisplayName("Group")
				user.SetMemberOf([]libregraph.Group{group})
				assertHandleBadAttributes(user)
			})

			It("rejects an invalid userType", func() {
				user.SetUserType("not-a-valid-usertype")
				assertHandleBadAttributes(user)
			})

			It("honors an explicit valid userType like Guest, assigning the lightweight role", func() {
				roleService.On("AssignRoleToUser", mock.Anything, mock.MatchedBy(func(req *settings.AssignRoleToUserRequest) bool {
					return req.RoleId == ocissettingssvc.BundleUUIDRoleUserLight
				})).Return(&settings.AssignRoleToUserResponse{}, nil)
				identityBackend.On("CreateUser", mock.Anything, mock.Anything).Return(func(ctx context.Context, u libregraph.User) *libregraph.User {
					u.SetId("/users/guest")
					return &u
				}, nil)
				user.SetUserType("Guest")
				userJson, err := json.Marshal(user)
				Expect(err).ToNot(HaveOccurred())

				r := httptest.NewRequest(http.MethodPost, "/graph/v1.0/users", bytes.NewBuffer(userJson))
				r = r.WithContext(revactx.ContextSetUser(ctx, currentUser))
				svc.PostUser(rr, r)

				Expect(rr.Code).To(Equal(http.StatusCreated))
				createdUser := libregraph.User{}
				Expect(json.Unmarshal(rr.Body.Bytes(), &createdUser)).To(Succeed())
				Expect(createdUser.GetUserType()).To(Equal("Guest"))
				roleService.AssertExpectations(GinkgoT())
			})

			It("normalizes a differently-cased userType before storing and assigns the role for its canonical form", func() {
				roleService.On("AssignRoleToUser", mock.Anything, mock.MatchedBy(func(req *settings.AssignRoleToUserRequest) bool {
					return req.RoleId == ocissettingssvc.BundleUUIDRoleUserLight
				})).Return(&settings.AssignRoleToUserResponse{}, nil)
				var createdWith libregraph.User
				identityBackend.On("CreateUser", mock.Anything, mock.Anything).Return(func(ctx context.Context, u libregraph.User) *libregraph.User {
					createdWith = u
					u.SetId("/users/guest")
					return &u
				}, nil)
				user.SetUserType("gUeSt")
				userJson, err := json.Marshal(user)
				Expect(err).ToNot(HaveOccurred())

				r := httptest.NewRequest(http.MethodPost, "/graph/v1.0/users", bytes.NewBuffer(userJson))
				r = r.WithContext(revactx.ContextSetUser(ctx, currentUser))
				svc.PostUser(rr, r)

				Expect(rr.Code).To(Equal(http.StatusCreated))
				// The backend must have been asked to persist the canonical form, not
				// the caller's original casing.
				Expect(createdWith.GetUserType()).To(Equal("Guest"))
				createdUser := libregraph.User{}
				Expect(json.Unmarshal(rr.Body.Bytes(), &createdUser)).To(Succeed())
				Expect(createdUser.GetUserType()).To(Equal("Guest"))
				roleService.AssertExpectations(GinkgoT())
			})

			It("creates a user, assigning the full user role", func() {
				roleService.On("AssignRoleToUser", mock.Anything, mock.MatchedBy(func(req *settings.AssignRoleToUserRequest) bool {
					return req.RoleId == ocissettingssvc.BundleUUIDRoleUser
				})).Return(&settings.AssignRoleToUserResponse{}, nil)
				identityBackend.On("CreateUser", mock.Anything, mock.Anything).Return(func(ctx context.Context, user libregraph.User) *libregraph.User {
					user.SetId("/users/user")
					return &user
				}, nil)
				userJson, err := json.Marshal(user)
				Expect(err).ToNot(HaveOccurred())

				r := httptest.NewRequest(http.MethodPost, "/graph/v1.0/users", bytes.NewBuffer(userJson))
				r = r.WithContext(revactx.ContextSetUser(ctx, currentUser))
				svc.PostUser(rr, r)

				Expect(rr.Code).To(Equal(http.StatusCreated))
				data, err := io.ReadAll(rr.Body)
				Expect(err).ToNot(HaveOccurred())

				createdUser := libregraph.User{}
				err = json.Unmarshal(data, &createdUser)
				Expect(err).ToNot(HaveOccurred())
				Expect(createdUser.GetUserType()).To(Equal("Member"))
				roleService.AssertExpectations(GinkgoT())
			})

			It("creates a member user", func() {
				roleService.On("AssignRoleToUser", mock.Anything, mock.Anything).Return(&settings.AssignRoleToUserResponse{}, nil)
				identityBackend.On("CreateUser", mock.Anything, mock.Anything).Return(func(ctx context.Context, user libregraph.User) *libregraph.User {
					user.SetId("/users/user")
					return &user
				}, nil)

				userJson, err := json.Marshal(user)
				Expect(err).ToNot(HaveOccurred())

				r := httptest.NewRequest(http.MethodPost, "/graph/v1.0/users", bytes.NewBuffer(userJson))
				r = r.WithContext(revactx.ContextSetUser(ctx, currentUser))
				svc.PostUser(rr, r)

				Expect(rr.Code).To(Equal(http.StatusCreated))
				data, err := io.ReadAll(rr.Body)
				Expect(err).ToNot(HaveOccurred())

				createdUser := libregraph.User{}
				err = json.Unmarshal(data, &createdUser)
				Expect(err).ToNot(HaveOccurred())
				Expect(createdUser.GetUserType()).To(Equal("Member"))
			})

			Describe("Handling usernames with spaces", func() {
				var (
					newSvc = func(usernameMatch string) service.Service {
						localCfg := defaults.FullDefaultConfig()
						localCfg.Identity.LDAP.CACert = "" // skip the startup checks, we don't use LDAP at all in this tests
						localCfg.TokenManager.JWTSecret = "loremipsum"
						localCfg.Commons = &shared.Commons{}
						localCfg.GRPCClientTLS = &shared.GRPCClientTLS{}

						localCfg.API.UsernameMatch = usernameMatch

						localSvc, _ := service.NewService(
							service.Config(localCfg),
							service.WithGatewaySelector(gatewaySelector),
							service.EventsPublisher(&eventsPublisher),
							service.WithIdentityBackend(identityBackend),
							service.WithRoleService(roleService),
						)

						return localSvc
					}
				)

				BeforeEach(func() {
					user.SetOnPremisesSamAccountName("username with spaces")
				})

				It("rejects a username with spaces if match regex is default", func() {
					userJson, err := json.Marshal(user)
					Expect(err).ToNot(HaveOccurred())

					r := httptest.NewRequest(http.MethodPost, "/graph/v1.0/me/users", bytes.NewBuffer(userJson))
					r = r.WithContext(revactx.ContextSetUser(ctx, currentUser))

					newSvc("default").PostUser(rr, r)
					Expect(rr.Code).To(Equal(http.StatusBadRequest))
				})

				It("creates a user with spaces in username if regex is none", func() {
					roleService.On("AssignRoleToUser", mock.Anything, mock.Anything).Return(&settings.AssignRoleToUserResponse{}, nil)
					identityBackend.On("CreateUser", mock.Anything, mock.Anything).Return(func(ctx context.Context, user libregraph.User) *libregraph.User {
						user.SetId("/users/user")
						return &user
					}, nil)
					userJson, err := json.Marshal(user)
					Expect(err).ToNot(HaveOccurred())

					r := httptest.NewRequest(http.MethodPost, "/graph/v1.0/me/users", bytes.NewBuffer(userJson))
					r = r.WithContext(revactx.ContextSetUser(ctx, currentUser))
					newSvc("none").PostUser(rr, r)

					Expect(rr.Code).To(Equal(http.StatusCreated))
				})
			})

		})

		Describe("DeleteUser", func() {
			It("handles missing userids", func() {
				r := httptest.NewRequest(http.MethodDelete, "/graph/v1.0/users/{userid}", nil)
				svc.DeleteUser(rr, r)

				Expect(rr.Code).To(Equal(http.StatusBadRequest))
			})

			It("prevents a user from deleting themselves", func() {
				lu := libregraph.User{}
				lu.SetId(currentUser.Id.OpaqueId)
				identityBackend.On("GetUser", mock.Anything, mock.Anything, mock.Anything).Return(&lu, nil)

				r := httptest.NewRequest(http.MethodDelete, "/graph/v1.0/users/{userid}", nil)
				rctx := chi.NewRouteContext()
				rctx.URLParams.Add("userID", currentUser.Id.OpaqueId)
				r = r.WithContext(context.WithValue(revactx.ContextSetUser(ctx, currentUser), chi.RouteCtxKey, rctx))
				svc.DeleteUser(rr, r)

				Expect(rr.Code).To(Equal(http.StatusForbidden))
			})

			It("deletes a user from deleting themselves", func() {
				otheruser := &userv1beta1.User{
					Id: &userv1beta1.UserId{
						OpaqueId: "otheruser",
					},
				}

				lu := libregraph.User{}
				lu.SetId(otheruser.Id.OpaqueId)
				identityBackend.On("GetUser", mock.Anything, mock.Anything, mock.Anything).Return(&lu, nil)
				identityBackend.On("DeleteUser", mock.Anything, mock.Anything).Return(nil)
				gatewayClient.On("DeleteStorageSpace", mock.Anything, mock.Anything).Return(&provider.DeleteStorageSpaceResponse{
					Status: status.NewOK(ctx),
				}, nil)
				gatewayClient.On("ListStorageSpaces", mock.Anything, mock.Anything, mock.Anything).Return(&provider.ListStorageSpacesResponse{
					Status: status.NewOK(ctx),
					StorageSpaces: []*provider.StorageSpace{
						{
							Opaque:    &typesv1beta1.Opaque{},
							Id:        &provider.StorageSpaceId{OpaqueId: "drive1"},
							Root:      &provider.ResourceId{SpaceId: "space", OpaqueId: "space"},
							SpaceType: "personal",
							Owner:     otheruser,
						},
					},
				}, nil)

				r := httptest.NewRequest(http.MethodDelete, "/graph/v1.0/users/{userid}", nil)
				rctx := chi.NewRouteContext()
				rctx.URLParams.Add("userID", lu.GetId())
				r = r.WithContext(context.WithValue(revactx.ContextSetUser(ctx, currentUser), chi.RouteCtxKey, rctx))
				svc.DeleteUser(rr, r)

				Expect(rr.Code).To(Equal(http.StatusNoContent))
				gatewayClient.AssertNumberOfCalls(GinkgoT(), "DeleteStorageSpace", 2) // 2 calls for the home space. first trash, then purge
			})
		})

		Describe("PatchMe", func() {
			It("rejects passwordProfile changes (CWE-620)", func() {
				update := libregraph.NewUserUpdate()
				pp := libregraph.NewPasswordProfile()
				pp.SetPassword("newpassword")
				update.SetPasswordProfile(*pp)
				body, err := json.Marshal(update)
				Expect(err).ToNot(HaveOccurred())

				r := httptest.NewRequest(http.MethodPatch, "/graph/v1.0/me", bytes.NewBuffer(body))
				r = r.WithContext(revactx.ContextSetUser(ctx, currentUser))
				svc.PatchMe(rr, r)

				Expect(rr.Code).To(Equal(http.StatusBadRequest))
			})

			It("rejects accountEnabled changes", func() {
				update := libregraph.NewUserUpdate()
				update.SetAccountEnabled(false)
				body, err := json.Marshal(update)
				Expect(err).ToNot(HaveOccurred())

				r := httptest.NewRequest(http.MethodPatch, "/graph/v1.0/me", bytes.NewBuffer(body))
				r = r.WithContext(revactx.ContextSetUser(ctx, currentUser))
				svc.PatchMe(rr, r)

				Expect(rr.Code).To(Equal(http.StatusBadRequest))
			})

			It("rejects onPremisesSamAccountName changes", func() {
				update := libregraph.NewUserUpdate()
				update.SetOnPremisesSamAccountName("newusername")
				body, err := json.Marshal(update)
				Expect(err).ToNot(HaveOccurred())

				r := httptest.NewRequest(http.MethodPatch, "/graph/v1.0/me", bytes.NewBuffer(body))
				r = r.WithContext(revactx.ContextSetUser(ctx, currentUser))
				svc.PatchMe(rr, r)

				Expect(rr.Code).To(Equal(http.StatusBadRequest))
			})
		})

		Describe("PatchUser", func() {
			var (
				user                      *libregraph.User
				userUpdate                *libregraph.UserUpdate
				expectedUser              *libregraph.User
				assertHandleBadAttributes = func(userid string, update *libregraph.UserUpdate) {
					userJson, err := json.Marshal(update)
					Expect(err).ToNot(HaveOccurred())

					r := httptest.NewRequest(http.MethodPatch, "/graph/v1.0/users/{userid}", bytes.NewBuffer(userJson))
					rctx := chi.NewRouteContext()
					rctx.URLParams.Add("userID", userid)
					r = r.WithContext(context.WithValue(revactx.ContextSetUser(ctx, currentUser), chi.RouteCtxKey, rctx))
					svc.PatchUser(rr, r)

					Expect(rr.Code).To(Equal(http.StatusBadRequest))
				}
			)

			BeforeEach(func() {
				user = libregraph.NewUser("Display Name", "user")
				user.SetMail("user@example.com")
				user.SetId("/users/user")

				userUpdate = libregraph.NewUserUpdate()

				expectedUser = libregraph.NewUser("Display Name", "user")
				expectedUser.SetMail(user.GetMail())
				expectedUser.SetId(user.GetId())

				identityBackend.On("GetUser", mock.Anything, mock.Anything, mock.Anything).Return(user, nil)
			})

			It("handles missing userids", func() {
				r := httptest.NewRequest(http.MethodPatch, "/graph/v1.0/users/{userid}", nil)
				svc.PatchUser(rr, r)

				Expect(rr.Code).To(Equal(http.StatusBadRequest))
			})

			It("handles invalid bodies", func() {
				r := httptest.NewRequest(http.MethodPost, "/graph/v1.0/users?$invalid=true", nil)
				rctx := chi.NewRouteContext()
				rctx.URLParams.Add("userID", user.GetId())
				r = r.WithContext(context.WithValue(revactx.ContextSetUser(ctx, currentUser), chi.RouteCtxKey, rctx))
				svc.PatchUser(rr, r)

				Expect(rr.Code).To(Equal(http.StatusBadRequest))
			})

			It("handles set Ids - they are read-only", func() {
				userUpdate.SetId("/users/user")
				assertHandleBadAttributes(user.GetId(), userUpdate)
			})

			It("handles set memberOf - it's read-only", func() {
				group := libregraph.Group{}
				group.SetId("/groups/group")
				group.SetDisplayName("Group")
				userUpdate.SetMemberOf([]libregraph.Group{group})
				assertHandleBadAttributes(user.GetId(), userUpdate)
			})

			It("handles set userType - it's read-only", func() {
				userUpdate.SetUserType("Member")
				assertHandleBadAttributes(user.GetId(), userUpdate)
			})

			It("handles invalid email", func() {
				userUpdate.SetMail("invalid")
				data, err := json.Marshal(userUpdate)
				Expect(err).ToNot(HaveOccurred())

				r := httptest.NewRequest(http.MethodPost, "/graph/v1.0/users?$invalid=true", bytes.NewBuffer(data))
				rctx := chi.NewRouteContext()
				rctx.URLParams.Add("userID", userUpdate.GetId())
				r = r.WithContext(context.WithValue(revactx.ContextSetUser(ctx, currentUser), chi.RouteCtxKey, rctx))
				svc.PatchUser(rr, r)

				Expect(rr.Code).To(Equal(http.StatusBadRequest))
			})

			It("updates attributes", func() {
				userUpdate.SetMail("mail@mail.test")
				userUpdate.SetDisplayName("New Display Name")

				expectedUser.SetMail("mail@mail.test")
				expectedUser.SetDisplayName("New Display Name")
				// requires privileges
				permissionService.On("GetPermissionByID", mock.Anything, mock.Anything).Return(&settings.GetPermissionByIDResponse{
					Permission: &settingsmsg.Permission{
						Constraint: settingsmsg.Permission_CONSTRAINT_ALL,
					},
				}, nil)
				identityBackend.On("UpdateUser", mock.Anything, user.GetId(), mock.Anything).Return(expectedUser, nil)

				data, err := json.Marshal(userUpdate)
				Expect(err).ToNot(HaveOccurred())

				r := httptest.NewRequest(http.MethodPost, "/graph/v1.0/users", bytes.NewBuffer(data))
				rctx := chi.NewRouteContext()
				rctx.URLParams.Add("userID", user.GetId())
				r = r.WithContext(context.WithValue(revactx.ContextSetUser(ctx, currentUser), chi.RouteCtxKey, rctx))
				svc.PatchUser(rr, r)

				Expect(rr.Code).To(Equal(http.StatusOK))
				data, err = io.ReadAll(rr.Body)
				Expect(err).ToNot(HaveOccurred())

				unmarshaledUser := libregraph.User{}
				err = json.Unmarshal(data, &unmarshaledUser)
				Expect(err).ToNot(HaveOccurred())
				Expect(unmarshaledUser.GetMail()).To(Equal("mail@mail.test"))
				Expect(unmarshaledUser.GetDisplayName()).To(Equal("New Display Name"))
			})
		})
	})
	When("OCM is enabled", func() {
		BeforeEach(func() {
			cfg.IncludeOCMSharees = true
			svc, _ = service.NewService(
				service.Config(cfg),
				service.WithGatewaySelector(gatewaySelector),
				service.EventsPublisher(&eventsPublisher),
				service.WithIdentityBackend(identityBackend),
				service.WithRoleService(roleService),
				service.WithValueService(valueService),
				service.PermissionService(permissionService),
			)
		})
		Describe("GetUsers", func() {
			It("does not list the federated users without a filter", func() {
				gatewayClient.AssertNotCalled(GinkgoT(), "FindAcceptedUsers, mock.Anything, mock.Anything")
				permissionService.On("GetPermissionByID", mock.Anything, mock.Anything).Return(&settings.GetPermissionByIDResponse{}, nil)

				identityBackend.On("GetUsers", mock.Anything, mock.Anything, mock.Anything).Return(
					[]*libregraph.User{}, nil,
				)

				r := httptest.NewRequest(http.MethodGet, "/graph/v1.0/users?$search=user", nil)
				svc.GetUsers(rr, r)

				Expect(rr.Code).To(Equal(http.StatusOK))
				data, err := io.ReadAll(rr.Body)
				Expect(err).ToNot(HaveOccurred())

				res := userList{}
				err = json.Unmarshal(data, &res)
				Expect(err).ToNot(HaveOccurred())

				Expect(len(res.Value)).To(Equal(0))
			})
			It("does list federated users when the right filter is used", func() {
				gatewayClient.On("FindAcceptedUsers", mock.Anything, mock.Anything).Return(&invitepb.FindAcceptedUsersResponse{
					Status: status.NewOK(ctx),
					AcceptedUsers: []*userv1beta1.User{
						{
							Username: "federated",
							Id: &userv1beta1.UserId{
								OpaqueId: "federated",
								Type:     userv1beta1.UserType_USER_TYPE_FEDERATED,
							},
						},
					},
				}, nil)
				permissionService.On("GetPermissionByID", mock.Anything, mock.Anything).Return(&settings.GetPermissionByIDResponse{}, nil)

				identityBackend.On("GetUsers", mock.Anything, mock.Anything, mock.Anything).Return(
					[]*libregraph.User{}, nil,
				)

				r := httptest.NewRequest(http.MethodGet, "/graph/v1.0/users?$search=federated&$filter="+url.QueryEscape("userType eq 'Federated'"), nil)
				svc.GetUsers(rr, r)

				Expect(rr.Code).To(Equal(http.StatusOK))
				data, err := io.ReadAll(rr.Body)
				Expect(err).ToNot(HaveOccurred())

				res := userList{}
				err = json.Unmarshal(data, &res)
				Expect(err).ToNot(HaveOccurred())

				Expect(len(res.Value)).To(Equal(1))
				Expect(res.Value[0].GetId()).To(Equal("federated"))
				Expect(res.Value[0].GetUserType()).To(Equal("Federated"))
			})
			It("runs the Federated filter, not GetPreciseUser, when the search string also matches the cross-instance pattern", func() {
				cfg.MultiInstance.Enabled = true
				cfg.MultiInstance.QueryRegexp = `^([^@]+)@([^.]+)\.example\.test$`
				svc, _ = service.NewService(
					service.Config(cfg),
					service.WithGatewaySelector(gatewaySelector),
					service.EventsPublisher(&eventsPublisher),
					service.WithIdentityBackend(identityBackend),
					service.WithRoleService(roleService),
					service.WithValueService(valueService),
					service.PermissionService(permissionService),
				)

				gatewayClient.On("FindAcceptedUsers", mock.Anything, mock.Anything).Return(&invitepb.FindAcceptedUsersResponse{
					Status:        status.NewOK(ctx),
					AcceptedUsers: []*userv1beta1.User{},
				}, nil)
				permissionService.On("GetPermissionByID", mock.Anything, mock.Anything).Return(&settings.GetPermissionByIDResponse{
					Permission: &settingsmsg.Permission{
						Operation:  settingsmsg.Permission_OPERATION_UNKNOWN,
						Constraint: settingsmsg.Permission_CONSTRAINT_ALL,
					},
				}, nil)

				r := httptest.NewRequest(http.MethodGet,
					"/graph/v1.0/users?$search="+url.QueryEscape(`"student@school2.example.test"`)+
						"&$filter="+url.QueryEscape("userType eq 'Federated'"), nil)
				svc.GetUsers(rr, r)

				Expect(rr.Code).To(Equal(http.StatusOK))
				data, err := io.ReadAll(rr.Body)
				Expect(err).ToNot(HaveOccurred())
				res := userList{}
				Expect(json.Unmarshal(data, &res)).To(Succeed())

				Expect(res.Value).To(BeEmpty())
				identityBackend.AssertNotCalled(GinkgoT(), "GetPreciseUser", mock.Anything, mock.Anything, mock.Anything, mock.Anything)
			})
			It("does not list federated users when filtering for 'Member' users", func() {
				permissionService.On("GetPermissionByID", mock.Anything, mock.Anything).Return(&settings.GetPermissionByIDResponse{}, nil)

				user := &libregraph.User{}
				user.SetId("user1")
				user.SetUserType("Member")
				users := []*libregraph.User{user}

				identityBackend.On("GetUsers", mock.Anything, mock.Anything, mock.Anything).Return(
					users, nil,
				)

				r := httptest.NewRequest(http.MethodGet, "/graph/v1.0/users?$search=user&$filter="+url.QueryEscape("userType eq 'Member'"), nil)
				svc.GetUsers(rr, r)

				Expect(rr.Code).To(Equal(http.StatusOK))
				data, err := io.ReadAll(rr.Body)
				Expect(err).ToNot(HaveOccurred())

				res := userList{}
				err = json.Unmarshal(data, &res)
				Expect(err).ToNot(HaveOccurred())

				Expect(len(res.Value)).To(Equal(1))
				Expect(res.Value[0].GetId()).To(Equal("user1"))
				Expect(res.Value[0].GetUserType()).To(Equal("Member"))
			})
		})
	})
})
