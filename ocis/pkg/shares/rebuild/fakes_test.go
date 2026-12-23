package rebuild

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"reflect"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	gateway "github.com/cs3org/go-cs3apis/cs3/gateway/v1beta1"
	grouppb "github.com/cs3org/go-cs3apis/cs3/identity/group/v1beta1"
	userpb "github.com/cs3org/go-cs3apis/cs3/identity/user/v1beta1"
	rpc "github.com/cs3org/go-cs3apis/cs3/rpc/v1beta1"
	collaboration "github.com/cs3org/go-cs3apis/cs3/sharing/collaboration/v1beta1"
	provider "github.com/cs3org/go-cs3apis/cs3/storage/provider/v1beta1"
	"github.com/owncloud/reva/v2/pkg/errtypes"
	"github.com/owncloud/reva/v2/pkg/share/manager/jsoncs3/providercache"
	"github.com/owncloud/reva/v2/pkg/share/manager/jsoncs3/receivedsharecache"
	"github.com/owncloud/reva/v2/pkg/share/manager/jsoncs3/shareid"
	"github.com/owncloud/reva/v2/pkg/storage/utils/metadata"
	"github.com/owncloud/reva/v2/pkg/utils"
	"google.golang.org/grpc"

	"github.com/owncloud/ocis/v2/ocis/pkg/shares/stuckupload"
)

// errStorage is a storage error, for example HTTP 500 or a timeout of the
// data GET.
var errStorage = errors.New("read failed")

// errMissingBlob is the error of metadata.CS3.Download for a node without a
// blob. The data GET returns HTTP 404, and the error has the path of the
// data URL.
func errMissingBlob(p string) error {
	return errtypes.NotFound("/data/spaces/" + clean(p))
}

// errInitiate is the error of metadata.CS3.Download when the call
// InitiateFileDownload fails. The error is a NotFound with the relative path
// of the request (reva/pkg/storage/utils/metadata/cs3.go).
func errInitiate(p string) error {
	return errtypes.NotFound("./" + clean(p))
}

// fakeFile is one file in fakeStorage.
type fakeFile struct {
	content    []byte
	etag       string
	mtime      time.Time
	processing bool
}

// fakeStorage is an in-memory metadata.Storage. Like decomposedfs, it marks
// a processing node in the Stat opaque, it refuses the download of a
// processing node, and an upload clears the marker.
type fakeStorage struct {
	metadata.Storage // other methods panic

	mu      sync.Mutex
	files   map[string]*fakeFile
	etagSeq int
	now     time.Time
	// failRead makes each download of a path fail with a storage error.
	failRead map[string]bool
	// failWith makes each download of a path fail with the error.
	failWith map[string]error
	// readErrs holds the errors for the next downloads of a path, in order.
	readErrs map[string][]error

	// uploadKeepsMarker makes the next upload keep the processing marker.
	uploadKeepsMarker bool

	// beforeUpload runs once before the next upload, without the lock.
	beforeUpload func()
}

func newFakeStorage(now time.Time) *fakeStorage {
	return &fakeStorage{files: map[string]*fakeFile{}, now: now, failRead: map[string]bool{}, failWith: map[string]error{}, readErrs: map[string][]error{}}
}

// nodeID returns the node ID of the file at p.
func nodeID(p string) string {
	return "node:" + clean(p)
}

func clean(p string) string {
	return strings.TrimPrefix(path.Clean("/"+p), "/")
}

func (s *fakeStorage) nextEtag() string {
	s.etagSeq++
	return fmt.Sprintf(`"etag-%d"`, s.etagSeq)
}

// put writes a file directly, without the upload checks.
func (s *fakeStorage) put(p string, content []byte, mtime time.Time, processing bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.files[clean(p)] = &fakeFile{content: content, etag: s.nextEtag(), mtime: mtime, processing: processing}
}

func (s *fakeStorage) get(p string) *fakeFile {
	s.mu.Lock()
	defer s.mu.Unlock()
	f := s.files[clean(p)]
	if f == nil {
		return nil
	}
	c := *f
	return &c
}

func (s *fakeStorage) Stat(_ context.Context, p string) (*provider.ResourceInfo, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	f, ok := s.files[clean(p)]
	if !ok {
		return nil, errtypes.NotFound(p)
	}
	ri := &provider.ResourceInfo{
		Id:    &provider.ResourceId{SpaceId: "jsoncs3-share-manager-metadata", OpaqueId: nodeID(p)},
		Etag:  f.etag,
		Mtime: utils.TimeToTS(f.mtime),
		Size:  uint64(len(f.content)),
	}
	if f.processing {
		ri.Opaque = utils.AppendPlainToOpaque(ri.Opaque, "status", "processing")
	}
	return ri, nil
}

func (s *fakeStorage) Download(_ context.Context, req metadata.DownloadRequest) (*metadata.DownloadResponse, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.failRead[clean(req.Path)] {
		return nil, errStorage
	}
	if err := s.failWith[clean(req.Path)]; err != nil {
		return nil, err
	}
	if errs := s.readErrs[clean(req.Path)]; len(errs) > 0 {
		s.readErrs[clean(req.Path)] = errs[1:]
		return nil, errs[0]
	}
	f, ok := s.files[clean(req.Path)]
	if !ok {
		return nil, errtypes.NotFound(req.Path)
	}
	if f.processing {
		return nil, errtypes.TooEarly(req.Path)
	}
	return &metadata.DownloadResponse{Content: append([]byte(nil), f.content...), Etag: f.etag, Mtime: f.mtime}, nil
}

func (s *fakeStorage) SimpleDownload(ctx context.Context, p string) ([]byte, error) {
	res, err := s.Download(ctx, metadata.DownloadRequest{Path: p})
	if err != nil {
		return nil, err
	}
	return res.Content, nil
}

func (s *fakeStorage) Upload(_ context.Context, req metadata.UploadRequest) (*metadata.UploadResponse, error) {
	if hook := s.beforeUpload; hook != nil {
		s.beforeUpload = nil
		hook()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	p := clean(req.Path)
	f, exists := s.files[p]
	if req.IfMatchEtag != "" && (!exists || f.etag != req.IfMatchEtag) {
		return nil, errtypes.Aborted("etag mismatch")
	}
	if len(req.IfNoneMatch) > 0 && req.IfNoneMatch[0] == "*" && exists {
		return nil, errtypes.Aborted("etag mismatch, resource exists")
	}
	nf := &fakeFile{content: append([]byte(nil), req.Content...), etag: s.nextEtag(), mtime: s.now}
	if s.uploadKeepsMarker {
		s.uploadKeepsMarker = false
		nf.processing = true
	}
	s.files[p] = nf
	return &metadata.UploadResponse{Etag: nf.etag}, nil
}

func (s *fakeStorage) ReadDir(_ context.Context, p string) ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	dir := clean(p)
	if s.failRead[dir] {
		return nil, errors.New("read dir failed")
	}
	seen := map[string]bool{}
	for name := range s.files {
		if !strings.HasPrefix(name, dir+"/") {
			continue
		}
		seen[strings.SplitN(strings.TrimPrefix(name, dir+"/"), "/", 2)[0]] = true
	}
	if len(seen) == 0 {
		return nil, errtypes.NotFound(p)
	}
	out := make([]string, 0, len(seen))
	for n := range seen {
		out = append(out, n)
	}
	sort.Strings(out)
	return out, nil
}

// fakeResource is a resource in fakeGateway.
type fakeResource struct {
	name    string
	deleted bool
}

// fakeGateway acts as the gateway and the sharing service for the calls
// that the tool sends. Like the server, it computes the mount point of an
// accepted share from the resource name and the accepted shares of the
// user, and it writes the state into received.json in fakeStorage. A
// pending share gets no mount point. Like the server, the list never has a
// denial share.
type fakeGateway struct {
	gateway.GatewayAPIClient // other methods panic

	t         *testing.T
	storage   *fakeStorage
	users     map[string][]string // user ID -> group IDs
	shares    map[string]*collaboration.Share
	resources map[string]*fakeResource // key: resource opaque ID

	mu         sync.Mutex
	accepted   []string                            // share IDs in call order, for all states
	states     map[string]collaboration.ShareState // share ID -> requested state
	failStatus map[string]rpc.Code                 // share ID -> status to return
	failErr    map[string]error                    // share ID -> transport error to return
	noWrite    bool                                // answer OK, but do not write
	// registryMiss makes the gateway miss the storage provider. Like the
	// server, an accept and a Stat then answer NOT_FOUND.
	registryMiss bool
	// disabledSpace disables the space of each share. Like decomposedfs, an
	// accept and a Stat of the space root answer NOT_FOUND, but
	// ListStorageSpaces with an ID filter still lists the space.
	disabledSpace bool
	writes        map[string][]collaboration.ShareState // share ID -> requested states in call order
}

// calls returns the requested states of the share in call order.
func (g *fakeGateway) calls(shareID string) []collaboration.ShareState {
	g.mu.Lock()
	defer g.mu.Unlock()
	return append([]collaboration.ShareState(nil), g.writes[shareID]...)
}

func newFakeGateway(t *testing.T, s *fakeStorage) *fakeGateway {
	return &fakeGateway{
		t:          t,
		storage:    s,
		users:      map[string][]string{},
		shares:     map[string]*collaboration.Share{},
		resources:  map[string]*fakeResource{},
		failStatus: map[string]rpc.Code{},
		failErr:    map[string]error{},
		states:     map[string]collaboration.ShareState{},
		writes:     map[string][]collaboration.ShareState{},
	}
}

func (g *fakeGateway) GetUser(_ context.Context, req *userpb.GetUserRequest, _ ...grpc.CallOption) (*userpb.GetUserResponse, error) {
	groups, ok := g.users[req.GetUserId().GetOpaqueId()]
	if !ok {
		return &userpb.GetUserResponse{Status: &rpc.Status{Code: rpc.Code_CODE_NOT_FOUND}}, nil
	}
	u := &userpb.User{Id: req.GetUserId()}
	if !req.GetSkipFetchingUserGroups() {
		u.Groups = groups
	}
	return &userpb.GetUserResponse{Status: &rpc.Status{Code: rpc.Code_CODE_OK}, User: u}, nil
}

func (g *fakeGateway) readReceived(uid string) *receivedsharecache.Spaces {
	rs := &receivedsharecache.Spaces{Spaces: map[string]*receivedsharecache.Space{}}
	f := g.storage.get(path.Join("users", uid, "received.json"))
	if f == nil {
		return rs
	}
	if err := json.Unmarshal(f.content, rs); err != nil {
		g.t.Fatalf("fake gateway: decode received.json: %v", err)
	}
	if rs.Spaces == nil {
		rs.Spaces = map[string]*receivedsharecache.Space{}
	}
	return rs
}

func (g *fakeGateway) UpdateReceivedShare(ctx context.Context, req *collaboration.UpdateReceivedShareRequest, _ ...grpc.CallOption) (*collaboration.UpdateReceivedShareResponse, error) {
	g.mu.Lock()
	defer g.mu.Unlock()

	shareID := req.GetShare().GetShare().GetId().GetOpaqueId()
	var uid userpb.UserId
	if err := utils.ReadJSONFromOpaque(req.GetOpaque(), "userid", &uid); err != nil {
		g.t.Fatalf("fake gateway: no userid in opaque: %v", err)
	}
	state := req.GetShare().GetState()
	if state != collaboration.ShareState_SHARE_STATE_ACCEPTED && state != collaboration.ShareState_SHARE_STATE_PENDING {
		g.t.Fatalf("fake gateway: state = %v", state)
	}
	if !reflect.DeepEqual(req.GetUpdateMask().GetPaths(), []string{"state"}) {
		g.t.Fatalf("fake gateway: update mask = %v", req.GetUpdateMask().GetPaths())
	}
	g.accepted = append(g.accepted, shareID)
	g.states[shareID] = state
	g.writes[shareID] = append(g.writes[shareID], state)

	if err, ok := g.failErr[shareID]; ok {
		return nil, err
	}
	if code, ok := g.failStatus[shareID]; ok {
		return &collaboration.UpdateReceivedShareResponse{Status: &rpc.Status{Code: code, Message: "injected"}}, nil
	}
	share, ok := g.shares[shareID]
	if !ok {
		return &collaboration.UpdateReceivedShareResponse{Status: &rpc.Status{Code: rpc.Code_CODE_NOT_FOUND}}, nil
	}
	res := g.resources[share.GetResourceId().GetOpaqueId()]
	if (g.registryMiss || g.disabledSpace) && state == collaboration.ShareState_SHARE_STATE_ACCEPTED {
		return &collaboration.UpdateReceivedShareResponse{Status: &rpc.Status{Code: rpc.Code_CODE_NOT_FOUND, Message: "gateway could not find space"}}, nil
	}
	// Like setReceivedShareMountPoint in the reva usershareprovider, only an
	// accept stats the resource. A pending write does not.
	if state == collaboration.ShareState_SHARE_STATE_ACCEPTED && (res == nil || res.deleted) {
		return &collaboration.UpdateReceivedShareResponse{Status: &rpc.Status{Code: rpc.Code_CODE_NOT_FOUND}}, nil
	}
	if g.noWrite {
		return &collaboration.UpdateReceivedShareResponse{Status: &rpc.Status{Code: rpc.Code_CODE_OK}}, nil
	}

	rs := g.readReceived(uid.GetOpaqueId())
	taken := map[string]bool{}
	for _, sp := range rs.Spaces {
		for _, st := range sp.States {
			if st.State == collaboration.ShareState_SHARE_STATE_ACCEPTED && st.MountPoint != nil {
				taken[st.MountPoint.GetPath()] = true
			}
		}
	}
	var mountPoint *provider.Reference
	if state == collaboration.ShareState_SHARE_STATE_ACCEPTED {
		mount := res.name
		for i := 1; taken[mount]; i++ {
			mount = fmt.Sprintf("%s (%d)", res.name, i)
		}
		mountPoint = &provider.Reference{Path: mount}
	}
	spaceKey := share.GetResourceId().GetStorageId() + shareid.IDDelimiter + share.GetResourceId().GetSpaceId()
	if rs.Spaces[spaceKey] == nil {
		rs.Spaces[spaceKey] = &receivedsharecache.Space{States: map[string]*receivedsharecache.State{}}
	}
	rs.Spaces[spaceKey].States[shareID] = &receivedsharecache.State{
		State:      state,
		MountPoint: mountPoint,
	}
	b, _ := json.Marshal(rs)
	g.storage.put(path.Join("users", uid.GetOpaqueId(), "received.json"), b, g.storage.now, false)
	return &collaboration.UpdateReceivedShareResponse{Status: &rpc.Status{Code: rpc.Code_CODE_OK}}, nil
}

// Stat answers for the root of a space. The space of a trashed resource
// still exists. With registryMiss, the gateway finds no provider.
func (g *fakeGateway) Stat(_ context.Context, _ *provider.StatRequest, _ ...grpc.CallOption) (*provider.StatResponse, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.registryMiss || g.disabledSpace {
		return &provider.StatResponse{Status: &rpc.Status{Code: rpc.Code_CODE_NOT_FOUND, Message: "gateway could not find space"}}, nil
	}
	return &provider.StatResponse{Status: &rpc.Status{Code: rpc.Code_CODE_OK}}, nil
}

// ListStorageSpaces lists the space of the ID filter, also when it is
// disabled. With registryMiss, the gateway finds no provider and lists nothing.
func (g *fakeGateway) ListStorageSpaces(_ context.Context, req *provider.ListStorageSpacesRequest, _ ...grpc.CallOption) (*provider.ListStorageSpacesResponse, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	resp := &provider.ListStorageSpacesResponse{Status: &rpc.Status{Code: rpc.Code_CODE_OK}}
	if g.registryMiss {
		return resp, nil
	}
	for _, f := range req.GetFilters() {
		if f.GetType() == provider.ListStorageSpacesRequest_Filter_TYPE_ID {
			resp.StorageSpaces = append(resp.StorageSpaces, &provider.StorageSpace{Id: f.GetId()})
		}
	}
	return resp, nil
}

func (g *fakeGateway) ListReceivedShares(_ context.Context, req *collaboration.ListReceivedSharesRequest, _ ...grpc.CallOption) (*collaboration.ListReceivedSharesResponse, error) {
	var uid userpb.UserId
	if err := utils.ReadJSONFromOpaque(req.GetOpaque(), "userid", &uid); err != nil {
		g.t.Fatalf("fake gateway: no userid in opaque: %v", err)
	}
	out := []*collaboration.ReceivedShare{}
	for _, sp := range g.readReceived(uid.GetOpaqueId()).Spaces {
		for id, st := range sp.States {
			if sh := g.shares[id]; sh != nil && isDenial(sh) {
				continue // the server adds Filter_TYPE_EXCLUDE_DENIALS
			}
			out = append(out, &collaboration.ReceivedShare{
				Share:      &collaboration.Share{Id: &collaboration.ShareId{OpaqueId: id}},
				State:      st.State,
				MountPoint: st.MountPoint,
			})
		}
	}
	return &collaboration.ListReceivedSharesResponse{Status: &rpc.Status{Code: rpc.Code_CODE_OK}, Shares: out}, nil
}

// fixture builds the space share files in fakeStorage and the shares in
// fakeGateway.
type fixture struct {
	t       *testing.T
	now     time.Time
	storage *fakeStorage
	gw      *fakeGateway
	spaces  map[string]*providercache.Shares // key: storages/<storage>/<space>.json
	// disk returns the state on the disk for a node ID. The default is a
	// stuck node whose blob and upload file are missing.
	disk func(nodeID string) (stuckupload.Node, error)
	// diskReads holds the node IDs of the disk reads, in order.
	diskReads []string
}

// missingOnDisk is a stuck received.json on the disk without a blob and
// without an upload file.
func missingOnDisk(string) (stuckupload.Node, error) {
	return stuckupload.Node{Name: "received.json", BlobID: "b1", Status: "processing:b1"}, nil
}

const (
	testStorageID = "storage-1"
	testSpaceID   = "space-1"
	testUser      = "einstein"
	otherUser     = "marie"
	testGroup     = "teachers"
	otherGroup    = "sailing-lovers"
)

func newFixture(t *testing.T) *fixture {
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	s := newFakeStorage(now)
	gw := newFakeGateway(t, s)
	gw.users[testUser] = []string{testGroup}
	gw.users[otherUser] = []string{testGroup}
	return &fixture{t: t, now: now, storage: s, gw: gw, spaces: map[string]*providercache.Shares{}, disk: missingOnDisk}
}

// addUserShare adds a user share to resource resID with the name, created at ctime.
func (f *fixture) addUserShare(id, grantee, resID, name string, ctime time.Time) *collaboration.Share {
	s := &collaboration.Share{
		Id:         &collaboration.ShareId{OpaqueId: id},
		ResourceId: &provider.ResourceId{StorageId: testStorageID, SpaceId: testSpaceID, OpaqueId: resID},
		Grantee: &provider.Grantee{
			Type: provider.GranteeType_GRANTEE_TYPE_USER,
			Id:   &provider.Grantee_UserId{UserId: &userpb.UserId{OpaqueId: grantee}},
		},
		Ctime: utils.TimeToTS(ctime),
		Mtime: utils.TimeToTS(ctime),
	}
	f.addShare(s, name)
	return s
}

func (f *fixture) addGroupShare(id, group, resID, name string, ctime time.Time) *collaboration.Share {
	s := &collaboration.Share{
		Id:         &collaboration.ShareId{OpaqueId: id},
		ResourceId: &provider.ResourceId{StorageId: testStorageID, SpaceId: testSpaceID, OpaqueId: resID},
		Grantee: &provider.Grantee{
			Type: provider.GranteeType_GRANTEE_TYPE_GROUP,
			Id:   &provider.Grantee_GroupId{GroupId: &grouppb.GroupId{OpaqueId: group}},
		},
		Ctime: utils.TimeToTS(ctime),
		Mtime: utils.TimeToTS(ctime),
	}
	f.addShare(s, name)
	return s
}

func (f *fixture) addShare(s *collaboration.Share, name string) {
	key := path.Join("storages", testStorageID, testSpaceID+".json")
	if f.spaces[key] == nil {
		f.spaces[key] = &providercache.Shares{Shares: map[string]*collaboration.Share{}}
	}
	f.spaces[key].Shares[s.GetId().GetOpaqueId()] = s
	f.gw.shares[s.GetId().GetOpaqueId()] = s
	f.gw.resources[s.GetResourceId().GetOpaqueId()] = &fakeResource{name: name}
	b, err := json.Marshal(f.spaces[key])
	if err != nil {
		f.t.Fatal(err)
	}
	f.storage.put(key, b, f.now, false)
}

// stuck writes a stuck received.json for testUser, last changed at mtime.
func (f *fixture) stuck(mtime time.Time) {
	f.storage.put(receivedPath(testUser), []byte(`{"Spaces":{"old":{}}}`), mtime, true)
}

// received writes a healthy received.json for testUser.
func (f *fixture) received(rs *receivedsharecache.Spaces) {
	b, err := json.Marshal(rs)
	if err != nil {
		f.t.Fatal(err)
	}
	f.storage.put(receivedPath(testUser), b, f.now, false)
}

// addDenialShare adds a user share without permissions, a denial share.
func (f *fixture) addDenialShare(id, grantee, resID, name string, ctime time.Time) *collaboration.Share {
	s := f.addUserShare(id, grantee, resID, name, ctime)
	s.Permissions = &collaboration.SharePermissions{Permissions: &provider.ResourcePermissions{}}
	f.addShare(s, name)
	return s
}

func (f *fixture) deps(setting UserSettingFunc) *Rebuilder {
	if setting == nil {
		setting = func(context.Context, *userpb.UserId) (bool, bool, error) { return false, false, nil }
	}
	return &Rebuilder{
		Storage:     f.storage,
		Gateway:     f.gw,
		UserSetting: setting,
		Out:         &strings.Builder{},
		Now:         func() time.Time { return f.now },
		ReadDiskNode: func(_ context.Context, id string) (stuckupload.Node, error) {
			f.diskReads = append(f.diskReads, id)
			return f.disk(id)
		},
	}
}

// receivedStates returns the states in received.json of testUser by share ID.
func (f *fixture) receivedStates() map[string]*receivedsharecache.State {
	out := map[string]*receivedsharecache.State{}
	for _, sp := range f.gw.readReceived(testUser).Spaces {
		if sp == nil {
			continue
		}
		for id, st := range sp.States {
			out[id] = st
		}
	}
	return out
}
