package store

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"

	. "github.com/onsi/gomega"
	olog "github.com/owncloud/ocis/v2/ocis-pkg/log"
	settingsmsg "github.com/owncloud/ocis/v2/protogen/gen/ocis/messages/settings/v0"
	"github.com/owncloud/ocis/v2/services/settings/pkg/config/defaults"
	rdefaults "github.com/owncloud/ocis/v2/services/settings/pkg/store/defaults"
	"github.com/owncloud/ocis/v2/reva/pkg/errtypes"
)

const (
	// account UUIDs
	accountUUID1 = "c4572da7-6142-4383-8fc6-efde3d463036"
	//accountUUID2 = "e11f9769-416a-427d-9441-41a0e51391d7"
	//accountUUID3 = "633ecd77-1980-412a-8721-bf598a330bb4"

	// extension names
	extension1 = "test-extension-1"
	extension2 = "test-extension-2"

	// bundle ids
	bundle1 = "2f06addf-4fd2-49d5-8f71-00fbd3a3ec47"
	bundle2 = "2d745744-749c-4286-8e92-74a24d8331c5"
	bundle3 = "d8fd27d1-c00b-4794-a658-416b756a72ff"

	// setting ids
	setting1 = "c7ebbc8b-d15a-4f2e-9d7d-d6a4cf858d1a"
	setting2 = "3fd9a3d9-20b7-40d4-9294-b22bb5868c10"
	setting3 = "24bb9535-3df4-42f1-a622-7c0562bec99f"

	// value ids
	value1 = "fd3b6221-dc13-4a22-824d-2480495f1cdb"
	value2 = "2a0bd9b0-ca1d-491a-8c56-d2ddfd68ded8"
	value3 = "b42702d2-5e4d-4d73-b133-e1f9e285355e"
)

// use "unit" or "integration" do define test type. You need a running ocis instance for integration tests
var testtype = "unit"

// MockedMetadataClient mocks the metadataservice inmemory
type MockedMetadataClient struct {
	data map[string][]byte
}

// NewMDC instantiates a mocked MetadataClient
func NewMDC(s *Store) error {
	var mdc MetadataClient
	switch testtype {
	case "unit":
		mdc = &MockedMetadataClient{data: make(map[string][]byte)}
	case "integration":
		mdc = NewMetadataClient(defaults.DefaultConfig().Metadata)
	}
	return s.initMetadataClient(mdc)
}

// SimpleDownload returns errtypes.NotFound if not found
func (m *MockedMetadataClient) SimpleDownload(_ context.Context, id string) ([]byte, error) {
	if data, ok := m.data[id]; ok {
		return data, nil
	}
	return nil, errtypes.NotFound("not found")
}

// SimpleUpload can't error
func (m *MockedMetadataClient) SimpleUpload(_ context.Context, id string, content []byte) error {
	m.data[id] = content
	return nil
}

// Delete can't error either
func (m *MockedMetadataClient) Delete(_ context.Context, id string) error {
	for k := range m.data {
		if strings.HasPrefix(k, id) {
			delete(m.data, k)
		}
	}
	return nil
}

// ReadDir returns nil, nil if not found
func (m *MockedMetadataClient) ReadDir(_ context.Context, id string) ([]string, error) {
	var out []string
	for k := range m.data {
		if strings.HasPrefix(k, id) {
			dir := strings.TrimPrefix(k, id+"/")
			// filter subfolders the lame way
			s := strings.Trim(strings.SplitAfter(dir, "/")[0], "/")
			out = append(out, s)
		}
	}
	return out, nil
}

// MakeDirIfNotExist does nothing
func (*MockedMetadataClient) MakeDirIfNotExist(_ context.Context, _ string) error {
	return nil
}

// Init does nothing
func (*MockedMetadataClient) Init(_ context.Context, _ string) error {
	return nil
}

// failingInitMetadataClient always fails on Init to simulate a metadata space
// owner/system-user mismatch.
type failingInitMetadataClient struct {
	MockedMetadataClient
}

func (*failingInitMetadataClient) Init(_ context.Context, id string) error {
	return errtypes.AlreadyExists("user X does not have access to metadata space " + id + ", but it exists")
}

// IDExists is a helper to check if an id exists
func (m *MockedMetadataClient) IDExists(id string) bool {
	_, ok := m.data[id]
	return ok
}

// IDHasContent returns true if the value stored under id has the given content (converted to string)
func (m *MockedMetadataClient) IDHasContent(id string, content []byte) bool {
	return string(m.data[id]) == string(content)
}

// TestInitFailurePropagates verifies that when the metadata client cannot be
// initialized (e.g. the settings metadata space is owned by a different user
// than the configured system user), the store methods return the underlying
// init error instead of panicking with a nil pointer dereference.
func TestInitFailurePropagates(t *testing.T) {
	RegisterTestingT(t)
	s := &Store{
		Logger: olog.NewLogger(),
		cfg:    defaults.DefaultConfig(),
		l:      &sync.Mutex{},
		newMDC: func() MetadataClient { return &failingInitMetadataClient{} },
	}

	// A public store call must not panic; it must return the init error.
	_, err := s.ListRoleAssignments(accountUUID1)
	Expect(err).To(HaveOccurred())
	Expect(err.Error()).To(ContainSubstring("does not have access to metadata space"))

	// mdc must remain nil so a later call retries initialization.
	Expect(s.mdc).To(BeNil())
}

// TestInitDefaultsMetadataClientFactory verifies that a Store built via a
// struct literal (without newMDC set) does not panic when the metadata client
// is constructed, but falls back to the default factory.
func TestInitDefaultsMetadataClientFactory(t *testing.T) {
	RegisterTestingT(t)
	s := &Store{
		Logger: olog.NewLogger(),
		cfg:    defaults.DefaultConfig(),
		l:      &sync.Mutex{},
	}

	var mdc MetadataClient
	Expect(func() { mdc = s.metadataClient() }).ToNot(Panic())
	Expect(mdc).ToNot(BeNil())
}

// newFailingInitStore builds a store whose metadata client always fails to
// initialize.
func newFailingInitStore() *Store {
	return &Store{
		Logger: olog.NewLogger(),
		cfg:    defaults.DefaultConfig(),
		l:      &sync.Mutex{},
		newMDC: func() MetadataClient { return &failingInitMetadataClient{} },
	}
}

// TestPermissionsInitFailurePropagates verifies that the permission lookups
// surface the metadata client init error instead of silently reporting "no
// permissions found".
func TestPermissionsInitFailurePropagates(t *testing.T) {
	RegisterTestingT(t)
	roleIDs := []string{"f36db5e6-a03c-40df-8413-711c67e40b47"}

	s := newFailingInitStore()
	_, err := s.ListPermissionsByResource(&settingsmsg.Resource{Type: settingsmsg.Resource_TYPE_BUNDLE}, roleIDs)
	Expect(err).To(HaveOccurred())
	Expect(err.Error()).To(ContainSubstring("does not have access to metadata space"))

	s = newFailingInitStore()
	_, err = s.ReadPermissionByID("readID", roleIDs)
	Expect(err).To(HaveOccurred())
	Expect(err.Error()).To(ContainSubstring("does not have access to metadata space"))

	s = newFailingInitStore()
	_, err = s.ReadPermissionByName("read", roleIDs)
	Expect(err).To(HaveOccurred())
	Expect(err.Error()).To(ContainSubstring("does not have access to metadata space"))
}

// TestAdminUserIDInit test the happy path during initialization
func TestAdminUserIDInit(t *testing.T) {
	RegisterTestingT(t)
	s := &Store{
		cfg: defaults.DefaultConfig(),
	}
	s.cfg.Bundles = rdefaults.GenerateBundlesDefaultRoles()
	s.cfg.AdminUserID = "admin"

	// the first assignment is always happening during the initialisation of the metadata client
	err := NewMDC(s)
	Expect(err).To(BeNil())

	assID, err := s.mdc.ReadDir(context.TODO(), accountPath(s.cfg.AdminUserID))
	Expect(len(assID)).To(Equal(1))
	ass, err := s.mdc.SimpleDownload(context.TODO(), assignmentPath(s.cfg.AdminUserID, assID[0]))
	Expect(ass).ToNot(BeNil())

	assignment := &settingsmsg.UserRoleAssignment{}
	err = json.Unmarshal(ass, assignment)
	Expect(err).To(BeNil())
	Expect(assignment.RoleId).To(Equal(rdefaults.BundleUUIDRoleAdmin))
}

// TestAdminUserIDUpdate test the update on following initialisations
func TestAdminUserIDUpdate(t *testing.T) {
	RegisterTestingT(t)
	s := &Store{
		cfg: defaults.DefaultConfig(),
	}
	s.cfg.Bundles = rdefaults.GenerateBundlesDefaultRoles()
	s.cfg.AdminUserID = "admin"

	// the first assignment is always happening during the initialisation of the metadata client
	err := NewMDC(s)
	Expect(err).To(BeNil())

	// read assignment
	assID, err := s.mdc.ReadDir(context.TODO(), accountPath(s.cfg.AdminUserID))
	Expect(len(assID)).To(Equal(1))

	// set assignment to user role
	userRoleAssignment := &settingsmsg.UserRoleAssignment{
		AccountUuid: s.cfg.AdminUserID,
		RoleId:      rdefaults.BundleUUIDRoleUser,
	}
	b, err := json.Marshal(userRoleAssignment)
	err = s.mdc.Delete(context.TODO(), assignmentPath(s.cfg.AdminUserID, assID[0]))
	Expect(err).To(BeNil())
	err = s.mdc.SimpleUpload(context.TODO(), assignmentPath(s.cfg.AdminUserID, assID[0]), b)
	Expect(err).To(BeNil())

	// this happens on every Read / Write on the store
	// the actual init is only done if the metadata client has not been initialized before
	// this normally needs a restart of the service
	err = s.initMetadataClient(s.mdc)
	Expect(err).To(BeNil())

	// read assignment id, changes every time the assignment is written
	assID, err = s.mdc.ReadDir(context.TODO(), accountPath(s.cfg.AdminUserID))
	Expect(len(assID)).To(Equal(1))

	// check if the assignment is the admin role again
	ass, err := s.mdc.SimpleDownload(context.TODO(), assignmentPath(s.cfg.AdminUserID, assID[0]))
	Expect(ass).ToNot(BeNil())
	assignment := &settingsmsg.UserRoleAssignment{}
	err = json.Unmarshal(ass, assignment)
	Expect(err).To(BeNil())
	Expect(assignment.RoleId).To(Equal(rdefaults.BundleUUIDRoleAdmin))
}
