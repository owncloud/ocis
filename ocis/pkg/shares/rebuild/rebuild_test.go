package rebuild

import (
	"context"
	"errors"
	"fmt"
	"path"
	"reflect"
	"strings"
	"testing"
	"time"

	userpb "github.com/cs3org/go-cs3apis/cs3/identity/user/v1beta1"
	rpc "github.com/cs3org/go-cs3apis/cs3/rpc/v1beta1"
	collaboration "github.com/cs3org/go-cs3apis/cs3/sharing/collaboration/v1beta1"
	provider "github.com/cs3org/go-cs3apis/cs3/storage/provider/v1beta1"
	"github.com/owncloud/reva/v2/pkg/errtypes"
	"github.com/owncloud/reva/v2/pkg/share/manager/jsoncs3/receivedsharecache"
	"github.com/owncloud/reva/v2/pkg/utils"

	"github.com/owncloud/ocis/v2/ocis/pkg/shares/stuckupload"
)

func resetCfg() Config {
	return Config{UserID: testUser, Mode: ModeReset, DryRun: false, MinAge: 24 * time.Hour, AutoAcceptDefault: true}
}

func missingCfg() Config {
	return Config{UserID: testUser, Mode: ModeMissing, DryRun: false, MinAge: 24 * time.Hour, AutoAcceptDefault: true}
}

func settingValue(v bool) UserSettingFunc {
	return func(context.Context, *userpb.UserId) (bool, bool, error) { return v, true, nil }
}

func wantCode(t *testing.T, err error, code int) {
	t.Helper()
	var e *Error
	if code == 0 {
		if err != nil {
			t.Fatalf("err = %v, want nil", err)
		}
		return
	}
	if !errors.As(err, &e) {
		t.Fatalf("err = %v, want *Error with code %d", err, code)
	}
	if e.Code != code {
		t.Fatalf("exit code = %d (%v), want %d", e.Code, e.Err, code)
	}
}

func TestResetAcceptsAllUserShares(t *testing.T) {
	f := newFixture(t)
	t0 := f.now.Add(-30 * 24 * time.Hour)
	f.addUserShare("s1", testUser, "r1", "Maths", t0)
	f.addUserShare("s2", testUser, "r2", "Physics", t0.Add(time.Hour))
	f.addUserShare("s3", testUser, "r3", "Chemistry", t0.Add(2*time.Hour))
	f.stuck(f.now.Add(-48 * time.Hour))

	res, err := f.deps(nil).Run(context.Background(), resetCfg())
	wantCode(t, err, 0)

	if res.Planned != 3 || res.Accepted != 3 || res.Skipped != 0 || res.Failed != 0 {
		t.Errorf("result = %+v", res)
	}
	if f.storage.get(receivedPath(testUser)).processing {
		t.Error("received.json is still processing")
	}
	states := f.receivedStates()
	for id, name := range map[string]string{"s1": "Maths", "s2": "Physics", "s3": "Chemistry"} {
		st := states[id]
		if st == nil || st.State != collaboration.ShareState_SHARE_STATE_ACCEPTED || st.MountPoint.GetPath() != name {
			t.Errorf("state of %s = %+v, want accepted at %q", id, st, name)
		}
	}
	if len(states) != 3 {
		t.Errorf("received.json has %d states, want 3: the reset must drop the old content", len(states))
	}
	if res.EtagBefore == "" || res.EtagAfter == "" || res.EtagBefore == res.EtagAfter {
		t.Errorf("etags before %q after %q", res.EtagBefore, res.EtagAfter)
	}
}

func TestPlanKeepsOnlyUserSharesOfTheUser(t *testing.T) {
	f := newFixture(t)
	t0 := f.now.Add(-30 * 24 * time.Hour)
	f.addUserShare("mine", testUser, "r1", "Maths", t0)
	f.addUserShare("other", otherUser, "r2", "Physics", t0)
	f.addGroupShare("group", "teachers", "r3", "Chemistry", t0)
	f.stuck(f.now.Add(-48 * time.Hour))

	res, err := f.deps(nil).Run(context.Background(), resetCfg())
	wantCode(t, err, 0)

	if !reflect.DeepEqual(f.gw.accepted, []string{"mine"}) {
		t.Errorf("accepted = %v, want [mine]", f.gw.accepted)
	}
	if res.Planned != 1 {
		t.Errorf("planned = %d, want 1", res.Planned)
	}
	if _, ok := f.receivedStates()["other"]; ok {
		t.Error("the share of another user is in received.json")
	}
}

func TestAcceptInCtimeOrder(t *testing.T) {
	f := newFixture(t)
	t0 := f.now.Add(-30 * 24 * time.Hour)
	// The newer share has the lower ID, so an ID order gives the wrong result.
	f.addUserShare("a-new", testUser, "r2", "Homework", t0.Add(time.Hour))
	f.addUserShare("b-old", testUser, "r1", "Homework", t0)
	f.stuck(f.now.Add(-48 * time.Hour))

	_, err := f.deps(nil).Run(context.Background(), resetCfg())
	wantCode(t, err, 0)

	if !reflect.DeepEqual(f.gw.accepted, []string{"b-old", "a-new"}) {
		t.Errorf("accept order = %v, want [b-old a-new]", f.gw.accepted)
	}
	states := f.receivedStates()
	if got := states["b-old"].MountPoint.GetPath(); got != "Homework" {
		t.Errorf("older share mount point = %q, want Homework", got)
	}
	if got := states["a-new"].MountPoint.GetPath(); got != "Homework (1)" {
		t.Errorf("newer share mount point = %q, want Homework (1)", got)
	}
}

func TestDryRunWritesNothing(t *testing.T) {
	f := newFixture(t)
	f.addUserShare("s1", testUser, "r1", "Maths", f.now.Add(-30*24*time.Hour))
	f.stuck(f.now.Add(-48 * time.Hour))
	before := f.storage.get(receivedPath(testUser))

	cfg := resetCfg()
	cfg.DryRun = true
	deps := f.deps(nil)
	res, err := deps.Run(context.Background(), cfg)
	wantCode(t, err, 0)

	after := f.storage.get(receivedPath(testUser))
	if after.etag != before.etag || !after.processing {
		t.Errorf("dry run changed received.json: before %+v after %+v", before, after)
	}
	if len(f.gw.accepted) != 0 {
		t.Errorf("dry run accepted %v", f.gw.accepted)
	}
	if res.Planned != 1 || res.Accepted != 0 || !res.DryRun {
		t.Errorf("result = %+v", res)
	}
	out := deps.Out.(*strings.Builder).String()
	if !strings.Contains(out, "s1") {
		t.Errorf("plan output does not name share s1:\n%s", out)
	}
	if strings.Contains(out, "Maths") {
		t.Errorf("plan output contains a resource name:\n%s", out)
	}
}

func TestGuards(t *testing.T) {
	old := func(f *fixture) time.Time { return f.now.Add(-48 * time.Hour) }

	tests := []struct {
		name    string
		cfg     func() Config
		setup   func(f *fixture)
		setting UserSettingFunc
		code    int
	}{
		{
			name: "reset refuses a readable node that is not processing",
			cfg:  resetCfg,
			setup: func(f *fixture) {
				// Old enough, so only the processing guard can stop the run.
				f.storage.put(receivedPath(testUser), []byte(`{"Spaces":{}}`), old(f), false)
			},
			code: ExitGuard,
		},
		{
			name: "reset refuses a young unreadable node",
			cfg:  resetCfg,
			setup: func(f *fixture) {
				f.storage.put(receivedPath(testUser), []byte(`{"Spaces":{}}`), f.now.Add(-time.Hour), false)
				f.storage.failWith[receivedPath(testUser)] = errMissingBlob(receivedPath(testUser))
			},
			code: ExitGuard,
		},
		{
			name: "reset refuses an unreadable node that can be read again",
			cfg:  resetCfg,
			setup: func(f *fixture) {
				f.storage.put(receivedPath(testUser), []byte(`{"Spaces":{}}`), old(f), false)
				// Only the read in step 1 fails.
				f.storage.readErrs[receivedPath(testUser)] = []error{errMissingBlob(receivedPath(testUser))}
			},
			code: ExitGuard,
		},
		{
			name: "reset refuses a node whose read fails with a storage error",
			cfg:  resetCfg,
			setup: func(f *fixture) {
				f.storage.put(receivedPath(testUser), []byte(`{"Spaces":{}}`), old(f), false)
				f.storage.failRead[receivedPath(testUser)] = true
			},
			code: ExitPlan,
		},
		{
			name: "reset refuses a node whose download cannot be initiated",
			cfg:  resetCfg,
			setup: func(f *fixture) {
				f.storage.put(receivedPath(testUser), []byte(`{"Spaces":{}}`), old(f), false)
				f.storage.failWith[receivedPath(testUser)] = errInitiate(receivedPath(testUser))
			},
			code: ExitPlan,
		},
		{
			name: "reset refuses a node whose second read fails with a storage error",
			cfg:  resetCfg,
			setup: func(f *fixture) {
				f.storage.put(receivedPath(testUser), []byte(`{"Spaces":{}}`), old(f), false)
				f.storage.readErrs[receivedPath(testUser)] = []error{errMissingBlob(receivedPath(testUser)), errStorage}
			},
			code: ExitPlan,
		},
		{
			name: "missing refuses an unreadable node",
			cfg:  missingCfg,
			setup: func(f *fixture) {
				f.storage.put(receivedPath(testUser), []byte(`{"Spaces":{}}`), old(f), false)
				f.storage.failRead[receivedPath(testUser)] = true
			},
			code: ExitPlan,
		},
		{
			name: "missing refuses a node with a missing blob",
			cfg:  missingCfg,
			setup: func(f *fixture) {
				f.storage.put(receivedPath(testUser), []byte(`{"Spaces":{}}`), old(f), false)
				f.storage.failWith[receivedPath(testUser)] = errMissingBlob(receivedPath(testUser))
			},
			code: ExitPlan,
		},
		{
			name:  "reset needs an existing node",
			cfg:   resetCfg,
			setup: func(f *fixture) {},
			code:  ExitGuard,
		},
		{
			name:  "missing refuses a processing node",
			cfg:   missingCfg,
			setup: func(f *fixture) { f.stuck(old(f)) },
			code:  ExitGuard,
		},
		{
			name:  "reset refuses a young node",
			cfg:   resetCfg,
			setup: func(f *fixture) { f.stuck(f.now.Add(-time.Hour)) },
			code:  ExitGuard,
		},
		{
			name: "accept group shares with the auto-accept off for the user",
			cfg: func() Config {
				c := resetCfg()
				c.AcceptGroupShares = true
				return c
			},
			setup:   func(f *fixture) { f.stuck(old(f)) },
			setting: settingValue(false),
			code:    ExitGuard,
		},
		{
			name: "accept group shares with the auto-accept off by default",
			cfg: func() Config {
				c := resetCfg()
				c.AcceptGroupShares = true
				c.AutoAcceptDefault = false
				return c
			},
			setup: func(f *fixture) { f.stuck(old(f)) },
			code:  ExitGuard,
		},
		{
			name:  "user setting cannot be read",
			cfg:   resetCfg,
			setup: func(f *fixture) { f.stuck(old(f)) },
			setting: func(context.Context, *userpb.UserId) (bool, bool, error) {
				return false, false, errors.New("settings down")
			},
			code: ExitPlan,
		},
		{
			name: "user does not exist",
			cfg:  resetCfg,
			setup: func(f *fixture) {
				f.stuck(old(f))
				delete(f.gw.users, testUser)
			},
			code: ExitPlan,
		},
		{
			name: "space share file cannot be read",
			cfg:  resetCfg,
			setup: func(f *fixture) {
				f.stuck(old(f))
				f.storage.failRead[path.Join("storages", testStorageID, testSpaceID+".json")] = true
			},
			code: ExitPlan,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newFixture(t)
			f.addUserShare("s1", testUser, "r1", "Maths", f.now.Add(-30*24*time.Hour))
			tt.setup(f)
			before := f.storage.get(receivedPath(testUser))

			_, err := f.deps(tt.setting).Run(context.Background(), tt.cfg())
			wantCode(t, err, tt.code)

			after := f.storage.get(receivedPath(testUser))
			if !reflect.DeepEqual(before, after) {
				t.Errorf("received.json changed: before %+v after %+v", before, after)
			}
			if len(f.gw.accepted) != 0 {
				t.Errorf("accepted %v", f.gw.accepted)
			}
		})
	}
}

func TestMissingModeNeedsNoMinimumAge(t *testing.T) {
	f := newFixture(t)
	f.addUserShare("s1", testUser, "r1", "Maths", f.now.Add(-30*24*time.Hour))
	f.received(&receivedsharecache.Spaces{}) // written just now by a stopped run

	_, err := f.deps(nil).Run(context.Background(), missingCfg())
	wantCode(t, err, 0)
	if !reflect.DeepEqual(f.gw.accepted, []string{"s1"}) {
		t.Errorf("accepted = %v, want [s1]", f.gw.accepted)
	}
}

func TestResetDoesNotOverwriteAChangedNode(t *testing.T) {
	f := newFixture(t)
	f.addUserShare("s1", testUser, "r1", "Maths", f.now.Add(-30*24*time.Hour))
	f.stuck(f.now.Add(-48 * time.Hour))
	f.storage.beforeUpload = func() {
		f.storage.put(receivedPath(testUser), []byte(`{"Spaces":{"new":{}}}`), f.now, false)
	}

	_, err := f.deps(nil).Run(context.Background(), resetCfg())
	wantCode(t, err, ExitReset)

	if got := string(f.storage.get(receivedPath(testUser)).content); got != `{"Spaces":{"new":{}}}` {
		t.Errorf("received.json = %s, the tool overwrote the change", got)
	}
	if len(f.gw.accepted) != 0 {
		t.Errorf("accepted %v", f.gw.accepted)
	}
}

func TestResetRefusesAnEmptyEtag(t *testing.T) {
	f := newFixture(t)
	f.addUserShare("s1", testUser, "r1", "Maths", f.now.Add(-30*24*time.Hour))
	f.stuck(f.now.Add(-48 * time.Hour))
	f.storage.files[clean(receivedPath(testUser))].etag = ""

	_, err := f.deps(nil).Run(context.Background(), resetCfg())
	wantCode(t, err, ExitGuard)
	if !f.storage.get(receivedPath(testUser)).processing {
		t.Error("the tool overwrote the node without a condition")
	}
}

// A resource in the trash or in a disabled space cannot be accepted: the
// server stats the resource for the mount point. Without a state in
// received.json, the user never sees the share again, also after a restore.
// A pending write does not stat the resource.
func TestTrashedResourceIsWrittenAsPending(t *testing.T) {
	f := newFixture(t)
	t0 := f.now.Add(-30 * 24 * time.Hour)
	f.addUserShare("s1", testUser, "r1", "Maths", t0)
	f.addUserShare("trashed", testUser, "r2", "Physics", t0.Add(time.Hour))
	f.addUserShare("s3", testUser, "r3", "Chemistry", t0.Add(2*time.Hour))
	f.gw.resources["r2"].deleted = true
	f.stuck(f.now.Add(-48 * time.Hour))

	deps := f.deps(nil)
	res, err := deps.Run(context.Background(), resetCfg())
	wantCode(t, err, 0)

	if res.Planned != 3 || res.Accepted != 2 || res.Pending != 1 || res.Skipped != 0 || res.Failed != 0 {
		t.Errorf("result = %+v", res)
	}
	if !reflect.DeepEqual(res.PendingNotFound, []string{"trashed"}) {
		t.Errorf("pending_not_found = %v, want [trashed]", res.PendingNotFound)
	}
	states := f.receivedStates()
	if st := states["trashed"]; st == nil || st.State != collaboration.ShareState_SHARE_STATE_PENDING || st.MountPoint.GetPath() != "" {
		t.Errorf("state of the trashed share = %+v, want pending without a mount point", st)
	}
	for _, id := range []string{"s1", "s3"} {
		if st := states[id]; st == nil || st.State != collaboration.ShareState_SHARE_STATE_ACCEPTED {
			t.Errorf("state of %s = %+v, want accepted", id, st)
		}
	}
	if out := deps.Out.(*strings.Builder).String(); !strings.Contains(out, "pending trashed: the resource is not found") {
		t.Errorf("output does not tell why the share is pending:\n%s", out)
	}
}

// The gateway also answers NOT_FOUND when it finds no storage provider, for
// example during a restart of storage-users. The share is healthy then. The
// run must not write it as pending, because --mode missing never retries it.
func TestRegistryMissFailsTheShareWithoutAPendingWrite(t *testing.T) {
	f := newFixture(t)
	f.addUserShare("s1", testUser, "r1", "Maths", f.now.Add(-30*24*time.Hour))
	f.gw.registryMiss = true
	f.stuck(f.now.Add(-48 * time.Hour))

	res, err := f.deps(nil).Run(context.Background(), resetCfg())
	wantCode(t, err, ExitWrite)

	if res.Failed != 1 || res.Pending != 0 || res.Skipped != 0 {
		t.Errorf("result = %+v", res)
	}
	if got := f.gw.calls("s1"); !reflect.DeepEqual(got, []collaboration.ShareState{collaboration.ShareState_SHARE_STATE_ACCEPTED}) {
		t.Errorf("writes of the share = %v, want accepted only", got)
	}
}

// Decomposedfs answers NOT_FOUND for the root of a disabled space, also for
// the service account. The space still exists, so the run writes the share
// as pending. Else the user does not see the share after the space is enabled.
func TestDisabledSpaceIsWrittenAsPending(t *testing.T) {
	f := newFixture(t)
	f.addUserShare("s1", testUser, "r1", "Maths", f.now.Add(-30*24*time.Hour))
	f.gw.disabledSpace = true
	f.stuck(f.now.Add(-48 * time.Hour))

	res, err := f.deps(nil).Run(context.Background(), resetCfg())
	wantCode(t, err, 0)

	if res.Pending != 1 || res.Failed != 0 || res.Skipped != 0 {
		t.Errorf("result = %+v", res)
	}
	if !reflect.DeepEqual(res.PendingNotFound, []string{"s1"}) {
		t.Errorf("pending_not_found = %v, want [s1]", res.PendingNotFound)
	}
	if st := f.receivedStates()["s1"]; st == nil || st.State != collaboration.ShareState_SHARE_STATE_PENDING {
		t.Errorf("state of the share = %+v, want pending", st)
	}
}

// The share itself can be gone between the plan and the write. Then the
// pending write also fails, and the share is skipped.
func TestDeletedShareIsSkipped(t *testing.T) {
	f := newFixture(t)
	t0 := f.now.Add(-30 * 24 * time.Hour)
	f.addUserShare("s1", testUser, "r1", "Maths", t0)
	f.addUserShare("gone", testUser, "r2", "Physics", t0.Add(time.Hour))
	delete(f.gw.shares, "gone")
	f.stuck(f.now.Add(-48 * time.Hour))

	res, err := f.deps(nil).Run(context.Background(), resetCfg())
	wantCode(t, err, 0)

	if res.Accepted != 1 || res.Pending != 0 || res.Skipped != 1 {
		t.Errorf("result = %+v", res)
	}
	if got := f.gw.calls("gone"); !reflect.DeepEqual(got, []collaboration.ShareState{
		collaboration.ShareState_SHARE_STATE_ACCEPTED, collaboration.ShareState_SHARE_STATE_PENDING,
	}) {
		t.Errorf("writes of the share = %v, want accepted, then pending", got)
	}
	if f.receivedStates()["gone"] != nil {
		t.Error("received.json has a state for the deleted share")
	}
}

// With the auto-accept off, the first write is already pending. The run
// does not write it again.
func TestPendingNotFoundIsSkippedWithoutARetry(t *testing.T) {
	f := newFixture(t)
	f.addUserShare("gone", testUser, "r1", "Maths", f.now.Add(-30*24*time.Hour))
	delete(f.gw.shares, "gone")
	f.stuck(f.now.Add(-48 * time.Hour))

	res, err := f.deps(settingValue(false)).Run(context.Background(), resetCfg())
	wantCode(t, err, 0)

	if res.Pending != 0 || res.Skipped != 1 {
		t.Errorf("result = %+v", res)
	}
	if got := f.gw.calls("gone"); len(got) != 1 {
		t.Errorf("writes of the share = %v, want one", got)
	}
}

func TestExpiredShareIsNotPlanned(t *testing.T) {
	f := newFixture(t)
	t0 := f.now.Add(-30 * 24 * time.Hour)
	f.addUserShare("s1", testUser, "r1", "Maths", t0)
	expired := f.addUserShare("expired", testUser, "r2", "Physics", t0)
	expired.Expiration = utils.TimeToTS(time.Now().Add(-time.Hour))
	f.addShare(expired, "Physics")
	f.stuck(f.now.Add(-48 * time.Hour))

	res, err := f.deps(nil).Run(context.Background(), resetCfg())
	wantCode(t, err, 0)

	if !reflect.DeepEqual(f.gw.accepted, []string{"s1"}) {
		t.Errorf("accepted = %v, want [s1]", f.gw.accepted)
	}
	if res.Expired != 1 {
		t.Errorf("expired = %d, want 1", res.Expired)
	}
}

func TestMissingAcceptsOnlyTheMissingShares(t *testing.T) {
	f := newFixture(t)
	t0 := f.now.Add(-30 * 24 * time.Hour)
	f.addUserShare("s1", testUser, "r1", "Maths", t0)
	f.addUserShare("s2", testUser, "r2", "Physics", t0.Add(time.Hour))
	f.addUserShare("s3", testUser, "r3", "Chemistry", t0.Add(2*time.Hour))
	f.addUserShare("s4", testUser, "r4", "Biology", t0.Add(3*time.Hour))
	spaceKey := testStorageID + ":" + testSpaceID
	existing := map[string]*receivedsharecache.State{
		"s1": {State: collaboration.ShareState_SHARE_STATE_ACCEPTED, MountPoint: &provider.Reference{Path: "My maths"}},
		"s3": {State: collaboration.ShareState_SHARE_STATE_REJECTED, Hidden: true},
	}
	f.received(&receivedsharecache.Spaces{Spaces: map[string]*receivedsharecache.Space{spaceKey: {States: existing}}})

	res, err := f.deps(nil).Run(context.Background(), missingCfg())
	wantCode(t, err, 0)

	if !reflect.DeepEqual(f.gw.accepted, []string{"s2", "s4"}) {
		t.Errorf("accepted = %v, want [s2 s4]", f.gw.accepted)
	}
	if res.Planned != 2 || res.Accepted != 2 {
		t.Errorf("result = %+v", res)
	}
	states := f.receivedStates()
	if !reflect.DeepEqual(states["s1"], existing["s1"]) || !reflect.DeepEqual(states["s3"], existing["s3"]) {
		t.Errorf("existing entries changed: s1 %+v s3 %+v", states["s1"], states["s3"])
	}
}

func TestFailedShareDoesNotStopTheRun(t *testing.T) {
	f := newFixture(t)
	t0 := f.now.Add(-30 * 24 * time.Hour)
	f.addUserShare("s1", testUser, "r1", "Maths", t0)
	f.addUserShare("s2", testUser, "r2", "Physics", t0.Add(time.Hour))
	f.addUserShare("s3", testUser, "r3", "Chemistry", t0.Add(2*time.Hour))
	f.stuck(f.now.Add(-48 * time.Hour))
	f.gw.failStatus["s2"] = rpc.Code_CODE_INTERNAL

	deps := f.deps(nil)
	res, err := deps.Run(context.Background(), resetCfg())
	wantCode(t, err, ExitWrite)
	if res.Accepted != 2 || res.Failed != 1 {
		t.Errorf("first run result = %+v", res)
	}
	if !reflect.DeepEqual(f.gw.accepted, []string{"s1", "s2", "s3"}) {
		t.Errorf("first run calls = %v, want [s1 s2 s3]", f.gw.accepted)
	}
	if states := f.receivedStates(); len(states) != 2 || states["s1"] == nil || states["s3"] == nil {
		t.Errorf("first run states = %v", states)
	}
	out := deps.Out.(*strings.Builder).String()
	if !strings.Contains(out, "failed s2: ") || !strings.Contains(err.Error(), "1 shares failed: s2") {
		t.Errorf("the output does not name the failed share:\n%s\n%v", out, err)
	}

	// The same share fails again. The run writes nothing else and does
	// not stop before the end.
	f.gw.accepted = nil
	res, err = f.deps(nil).Run(context.Background(), missingCfg())
	wantCode(t, err, ExitWrite)
	if !reflect.DeepEqual(f.gw.accepted, []string{"s2"}) || res.Failed != 1 {
		t.Errorf("second run calls = %v, result = %+v", f.gw.accepted, res)
	}

	delete(f.gw.failStatus, "s2")
	f.gw.accepted = nil
	res, err = f.deps(nil).Run(context.Background(), missingCfg())
	wantCode(t, err, 0)
	if !reflect.DeepEqual(f.gw.accepted, []string{"s2"}) || res.Accepted != 1 {
		t.Errorf("third run calls = %v, result = %+v", f.gw.accepted, res)
	}
	if len(f.receivedStates()) != 3 {
		t.Errorf("states = %v", f.receivedStates())
	}
}

func TestTransportErrorStopsTheRun(t *testing.T) {
	f := newFixture(t)
	t0 := f.now.Add(-30 * 24 * time.Hour)
	f.addUserShare("s1", testUser, "r1", "Maths", t0)
	f.addUserShare("s2", testUser, "r2", "Physics", t0.Add(time.Hour))
	f.addUserShare("s3", testUser, "r3", "Chemistry", t0.Add(2*time.Hour))
	f.stuck(f.now.Add(-48 * time.Hour))
	f.gw.failErr["s2"] = errors.New("connection refused")

	res, err := f.deps(nil).Run(context.Background(), resetCfg())
	wantCode(t, err, ExitWrite)
	if !reflect.DeepEqual(f.gw.accepted, []string{"s1", "s2"}) || res.Accepted != 1 || res.Failed != 1 {
		t.Errorf("calls = %v, result = %+v", f.gw.accepted, res)
	}
	if !strings.Contains(err.Error(), "Run again with --mode missing") {
		t.Errorf("error = %v", err)
	}
}

func TestVerifyDetectsAMissingState(t *testing.T) {
	f := newFixture(t)
	f.addUserShare("s1", testUser, "r1", "Maths", f.now.Add(-30*24*time.Hour))
	f.stuck(f.now.Add(-48 * time.Hour))
	f.gw.noWrite = true

	_, err := f.deps(nil).Run(context.Background(), resetCfg())
	wantCode(t, err, ExitWrite)
}

func TestEmptySpaceShareFileIsIgnored(t *testing.T) {
	f := newFixture(t)
	f.addUserShare("s1", testUser, "r1", "Maths", f.now.Add(-30*24*time.Hour))
	f.storage.put(path.Join("storages", testStorageID, "empty-space.json"), nil, f.now, false)
	f.stuck(f.now.Add(-48 * time.Hour))

	res, err := f.deps(nil).Run(context.Background(), resetCfg())
	wantCode(t, err, 0)
	if res.Accepted != 1 {
		t.Errorf("result = %+v", res)
	}
}

func TestGroupSharesAreCountedButNotAccepted(t *testing.T) {
	f := newFixture(t)
	t0 := f.now.Add(-30 * 24 * time.Hour)
	f.addUserShare("u1", testUser, "r1", "Maths", t0)
	f.addGroupShare("g1", testGroup, "r2", "Biology", t0.Add(time.Hour))
	f.addGroupShare("g2", testGroup, "r3", "History", t0.Add(2*time.Hour))
	f.addGroupShare("g-other", otherGroup, "r4", "Sailing", t0)
	f.stuck(f.now.Add(-48 * time.Hour))

	deps := f.deps(nil)
	res, err := deps.Run(context.Background(), resetCfg())
	wantCode(t, err, 0)

	if !reflect.DeepEqual(f.gw.accepted, []string{"u1"}) {
		t.Errorf("accepted = %v, want [u1]", f.gw.accepted)
	}
	if res.Planned != 1 || res.GroupShares != 2 || res.AcceptGroupShares {
		t.Errorf("result = %+v, want planned 1, group shares 2", res)
	}
	out := deps.Out.(*strings.Builder).String()
	if !strings.Contains(out, "group shares of the current groups: 2") {
		t.Errorf("plan output does not count the group shares:\n%s", out)
	}
	if strings.Contains(out, "g1") || strings.Contains(out, "g2") {
		t.Errorf("plan output lists a group share that is not in the plan:\n%s", out)
	}
}

func TestAcceptGroupShares(t *testing.T) {
	f := newFixture(t)
	t0 := f.now.Add(-30 * 24 * time.Hour)
	f.addUserShare("u-maths", testUser, "r1", "Maths", t0.Add(time.Hour))
	// Older than the user share, so it gets the plain name.
	f.addGroupShare("g-maths", testGroup, "r2", "Maths", t0)
	f.addGroupShare("g-bio", testGroup, "r3", "Biology", t0.Add(2*time.Hour))
	f.addGroupShare("g-other", otherGroup, "r4", "Sailing", t0)
	f.stuck(f.now.Add(-48 * time.Hour))

	cfg := resetCfg()
	cfg.AcceptGroupShares = true
	deps := f.deps(nil)
	res, err := deps.Run(context.Background(), cfg)
	wantCode(t, err, 0)

	if !reflect.DeepEqual(f.gw.accepted, []string{"g-maths", "u-maths", "g-bio"}) {
		t.Errorf("accepted = %v, want [g-maths u-maths g-bio]", f.gw.accepted)
	}
	if res.Planned != 3 || res.Accepted != 3 || res.GroupShares != 2 || !res.AcceptGroupShares {
		t.Errorf("result = %+v", res)
	}
	states := f.receivedStates()
	if got := states["g-maths"].MountPoint.GetPath(); got != "Maths" {
		t.Errorf("group share mount point = %q, want Maths", got)
	}
	if got := states["u-maths"].MountPoint.GetPath(); got != "Maths (1)" {
		t.Errorf("user share mount point = %q, want Maths (1)", got)
	}
	if _, ok := states["g-other"]; ok {
		t.Error("a share to a group of which the user is not a member is in received.json")
	}
	if out := deps.Out.(*strings.Builder).String(); !strings.Contains(out, "g-maths") {
		t.Errorf("plan output does not list the group share:\n%s", out)
	}
}

func TestAcceptGroupSharesInMissingMode(t *testing.T) {
	f := newFixture(t)
	t0 := f.now.Add(-30 * 24 * time.Hour)
	f.addGroupShare("g-declined", testGroup, "r1", "Maths", t0)
	f.addGroupShare("g-new", testGroup, "r2", "Biology", t0.Add(time.Hour))
	spaceKey := testStorageID + ":" + testSpaceID
	declined := &receivedsharecache.State{State: collaboration.ShareState_SHARE_STATE_REJECTED}
	f.received(&receivedsharecache.Spaces{Spaces: map[string]*receivedsharecache.Space{
		spaceKey: {States: map[string]*receivedsharecache.State{"g-declined": declined}},
	}})

	cfg := missingCfg()
	cfg.AcceptGroupShares = true
	res, err := f.deps(nil).Run(context.Background(), cfg)
	wantCode(t, err, 0)

	if !reflect.DeepEqual(f.gw.accepted, []string{"g-new"}) {
		t.Errorf("accepted = %v, want [g-new]", f.gw.accepted)
	}
	if res.GroupShares != 1 {
		t.Errorf("group shares = %d, want 1: the declined share is in the file", res.GroupShares)
	}
	if got := f.receivedStates()["g-declined"]; !reflect.DeepEqual(got, declined) {
		t.Errorf("declined group share changed: %+v", got)
	}
}

func TestExpiredGroupShareIsNotPlanned(t *testing.T) {
	f := newFixture(t)
	g := f.addGroupShare("g-expired", testGroup, "r1", "Maths", f.now.Add(-30*24*time.Hour))
	g.Expiration = utils.TimeToTS(time.Now().Add(-time.Hour))
	f.addShare(g, "Maths")
	f.stuck(f.now.Add(-48 * time.Hour))

	cfg := resetCfg()
	cfg.AcceptGroupShares = true
	res, err := f.deps(nil).Run(context.Background(), cfg)
	wantCode(t, err, 0)

	if len(f.gw.accepted) != 0 || res.GroupShares != 0 || res.Expired != 1 {
		t.Errorf("accepted %v, result %+v", f.gw.accepted, res)
	}
}

// addEmptySpaceFiles adds n space share files without shares to the storage.
func (f *fixture) addEmptySpaceFiles(storageID string, n int) {
	for i := 0; i < n; i++ {
		f.storage.put(path.Join("storages", storageID, fmt.Sprintf("empty-%03d.json", i)), nil, f.now, false)
	}
}

func TestScanProgress(t *testing.T) {
	f := newFixture(t)
	f.addUserShare("s1", testUser, "r1", "Maths", f.now.Add(-30*24*time.Hour))
	f.addEmptySpaceFiles(testStorageID, 249) // with space-1.json: 250 files
	f.addEmptySpaceFiles("storage-2", 3)
	f.stuck(f.now.Add(-48 * time.Hour))

	cfg := resetCfg()
	cfg.DryRun = true
	deps := f.deps(nil)
	_, err := deps.Run(context.Background(), cfg)
	wantCode(t, err, 0)
	out := deps.Out.(*strings.Builder).String()

	for _, want := range []string{
		"scan storage 1/2 " + testStorageID + ": 250 space files\n",
		"scan storage 2/2 storage-2: 3 space files\n",
		// ReadDir sorts the names, so space-1.json is file 250.
		"scan: 100/253 space files, 0 shares for the user found\n",
		"scan: 200/253 space files, 0 shares for the user found\n",
		"scan: 253/253 space files, 1 shares for the user found\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output has no line %q:\n%s", want, out)
		}
	}
	if strings.Count(out, "scan: ") != 3 {
		t.Errorf("want 3 counter lines, got %d:\n%s", strings.Count(out, "scan: "), out)
	}
	if strings.Contains(out, "read storages/") {
		t.Errorf("output has a line for each space without --verbose:\n%s", out)
	}
	if strings.Index(out, "scan: 253/253") > strings.Index(out, "plan for user") {
		t.Errorf("the scan lines must come before the plan:\n%s", out)
	}
}

func TestScanProgressSmall(t *testing.T) {
	f := newFixture(t)
	f.addUserShare("s1", testUser, "r1", "Maths", f.now.Add(-30*24*time.Hour))
	f.stuck(f.now.Add(-48 * time.Hour))

	deps := f.deps(nil)
	_, err := deps.Run(context.Background(), resetCfg())
	wantCode(t, err, 0)

	if out := deps.Out.(*strings.Builder).String(); !strings.Contains(out, "scan: 1/1 space files, 1 shares for the user found\n") {
		t.Errorf("output has no final counter line:\n%s", out)
	}
}

func TestScanProgressVerbose(t *testing.T) {
	f := newFixture(t)
	f.addUserShare("s1", testUser, "r1", "Maths", f.now.Add(-30*24*time.Hour))
	f.addEmptySpaceFiles("storage-2", 2)
	f.stuck(f.now.Add(-48 * time.Hour))

	cfg := resetCfg()
	cfg.DryRun = true
	cfg.Verbose = true
	deps := f.deps(nil)
	_, err := deps.Run(context.Background(), cfg)
	wantCode(t, err, 0)
	out := deps.Out.(*strings.Builder).String()

	for _, want := range []string{
		"  read storages/" + testStorageID + "/" + testSpaceID + ".json\n",
		"  read storages/storage-2/empty-000.json\n",
		"  read storages/storage-2/empty-001.json\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output has no line %q:\n%s", want, out)
		}
	}
}

func TestScanProgressNamesTheFileBeforeAHang(t *testing.T) {
	f := newFixture(t)
	f.addUserShare("s1", testUser, "r1", "Maths", f.now.Add(-30*24*time.Hour))
	f.stuck(f.now.Add(-48 * time.Hour))
	bad := path.Join("storages", testStorageID, testSpaceID+".json")
	f.storage.failRead[bad] = true

	cfg := resetCfg()
	cfg.Verbose = true
	deps := f.deps(nil)
	_, err := deps.Run(context.Background(), cfg)
	wantCode(t, err, ExitPlan)

	// The line comes before the read, so it names the file also when the read hangs.
	if out := deps.Out.(*strings.Builder).String(); !strings.Contains(out, "  read "+bad+"\n") {
		t.Errorf("output does not name the file before the read:\n%s", out)
	}
}

// wantPending checks that received.json has the shares as pending without a
// mount point, and that the run sent the state pending.
func wantPending(t *testing.T, f *fixture, ids ...string) {
	t.Helper()
	states := f.receivedStates()
	for _, id := range ids {
		st := states[id]
		if st == nil || st.State != collaboration.ShareState_SHARE_STATE_PENDING || st.MountPoint != nil {
			t.Errorf("state of %s = %+v, want pending without a mount point", id, st)
		}
		if got := f.gw.states[id]; got != collaboration.ShareState_SHARE_STATE_PENDING {
			t.Errorf("requested state of %s = %v, want pending", id, got)
		}
	}
}

func TestAutoAcceptOffForTheUserWritesPending(t *testing.T) {
	f := newFixture(t)
	t0 := f.now.Add(-30 * 24 * time.Hour)
	f.addUserShare("s1", testUser, "r1", "Maths", t0)
	f.addUserShare("s2", testUser, "r2", "Physics", t0.Add(time.Hour))
	f.addGroupShare("g1", testGroup, "r3", "Biology", t0)
	f.stuck(f.now.Add(-48 * time.Hour))

	deps := f.deps(settingValue(false))
	res, err := deps.Run(context.Background(), resetCfg())
	wantCode(t, err, 0)

	if !reflect.DeepEqual(f.gw.accepted, []string{"s1", "s2"}) {
		t.Errorf("written = %v, want [s1 s2]", f.gw.accepted)
	}
	wantPending(t, f, "s1", "s2")
	if _, ok := f.receivedStates()["g1"]; ok {
		t.Error("the group share is in received.json. It is pending without an entry")
	}
	if res.AutoAccept || res.Planned != 2 || res.Accepted != 0 || res.Pending != 2 || res.GroupShares != 1 {
		t.Errorf("result = %+v", res)
	}
	out := deps.Out.(*strings.Builder).String()
	for _, want := range []string{
		"auto-accept for the user: off (user setting)\n",
		"user shares to write as pending: 2\n",
		"pending s1\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output has no line %q:\n%s", want, out)
		}
	}
}

func TestAutoAcceptOffByDefaultWritesPending(t *testing.T) {
	f := newFixture(t)
	f.addUserShare("s1", testUser, "r1", "Maths", f.now.Add(-30*24*time.Hour))
	f.stuck(f.now.Add(-48 * time.Hour))

	cfg := resetCfg()
	cfg.AutoAcceptDefault = false
	deps := f.deps(nil) // the user has no value
	res, err := deps.Run(context.Background(), cfg)
	wantCode(t, err, 0)

	wantPending(t, f, "s1")
	if res.AutoAccept || res.Pending != 1 || res.Accepted != 0 {
		t.Errorf("result = %+v", res)
	}
	if out := deps.Out.(*strings.Builder).String(); !strings.Contains(out, "auto-accept for the user: off (instance default)\n") {
		t.Errorf("output does not name the source of the setting:\n%s", out)
	}
}

func TestUserSettingOverridesTheDefault(t *testing.T) {
	f := newFixture(t)
	f.addUserShare("s1", testUser, "r1", "Maths", f.now.Add(-30*24*time.Hour))
	f.stuck(f.now.Add(-48 * time.Hour))

	cfg := resetCfg()
	cfg.AutoAcceptDefault = false
	res, err := f.deps(settingValue(true)).Run(context.Background(), cfg)
	wantCode(t, err, 0)

	st := f.receivedStates()["s1"]
	if st == nil || st.State != collaboration.ShareState_SHARE_STATE_ACCEPTED || st.MountPoint.GetPath() != "Maths" {
		t.Errorf("state of s1 = %+v, want accepted at Maths", st)
	}
	if !res.AutoAccept || res.Accepted != 1 || res.Pending != 0 {
		t.Errorf("result = %+v", res)
	}
}

func TestMissingModeWritesOnlyTheMissingSharesAsPending(t *testing.T) {
	f := newFixture(t)
	t0 := f.now.Add(-30 * 24 * time.Hour)
	f.addUserShare("s1", testUser, "r1", "Maths", t0)
	f.addUserShare("s2", testUser, "r2", "Physics", t0.Add(time.Hour))
	spaceKey := testStorageID + ":" + testSpaceID
	accepted := &receivedsharecache.State{State: collaboration.ShareState_SHARE_STATE_ACCEPTED, MountPoint: &provider.Reference{Path: "Maths"}}
	f.received(&receivedsharecache.Spaces{Spaces: map[string]*receivedsharecache.Space{
		spaceKey: {States: map[string]*receivedsharecache.State{"s1": accepted}},
	}})

	_, err := f.deps(settingValue(false)).Run(context.Background(), missingCfg())
	wantCode(t, err, 0)

	if !reflect.DeepEqual(f.gw.accepted, []string{"s2"}) {
		t.Errorf("written = %v, want [s2]", f.gw.accepted)
	}
	wantPending(t, f, "s2")
	if got := f.receivedStates()["s1"]; !reflect.DeepEqual(got, accepted) {
		t.Errorf("existing entry changed: %+v", got)
	}
}

func TestVerifyDetectsAMissingPendingState(t *testing.T) {
	f := newFixture(t)
	f.addUserShare("s1", testUser, "r1", "Maths", f.now.Add(-30*24*time.Hour))
	f.stuck(f.now.Add(-48 * time.Hour))
	f.gw.noWrite = true

	_, err := f.deps(settingValue(false)).Run(context.Background(), resetCfg())
	wantCode(t, err, ExitWrite)
}

func TestDenialShareIsAcceptedAndVerified(t *testing.T) {
	f := newFixture(t)
	t0 := f.now.Add(-30 * 24 * time.Hour)
	f.addUserShare("s1", testUser, "r1", "Maths", t0)
	f.addDenialShare("deny", testUser, "r2", "Secret", t0.Add(time.Hour))
	f.stuck(f.now.Add(-48 * time.Hour))

	res, err := f.deps(nil).Run(context.Background(), resetCfg())
	wantCode(t, err, 0)

	// The frontend auto-accept also accepts a denial share.
	if !reflect.DeepEqual(f.gw.accepted, []string{"s1", "deny"}) {
		t.Errorf("accepted = %v, want [s1 deny]", f.gw.accepted)
	}
	if st := f.receivedStates()["deny"]; st == nil || st.State != collaboration.ShareState_SHARE_STATE_ACCEPTED {
		t.Errorf("state of the denial share = %+v, want accepted", st)
	}
	if res.Accepted != 2 {
		t.Errorf("result = %+v", res)
	}
}

func TestVerifyChecksTheFileForADenialShare(t *testing.T) {
	f := newFixture(t)
	f.addDenialShare("deny", testUser, "r1", "Secret", f.now.Add(-30*24*time.Hour))
	f.stuck(f.now.Add(-48 * time.Hour))
	f.gw.noWrite = true

	_, err := f.deps(nil).Run(context.Background(), resetCfg())
	wantCode(t, err, ExitWrite)
}

func TestResetAcceptsAnUnreadableNode(t *testing.T) {
	f := newFixture(t)
	t0 := f.now.Add(-30 * 24 * time.Hour)
	f.addUserShare("s1", testUser, "r1", "Maths", t0)
	f.addUserShare("s2", testUser, "r2", "Physics", t0.Add(time.Hour))
	// The blob of received.json is missing: the node is not processing, and
	// the download fails with NotFound.
	f.storage.put(receivedPath(testUser), []byte(`{"Spaces":{"old":{}}}`), f.now.Add(-48*time.Hour), false)
	f.storage.failWith[receivedPath(testUser)] = errMissingBlob(receivedPath(testUser))
	// The reset writes a new blob, so the node can be read again.
	f.storage.beforeUpload = func() { delete(f.storage.failWith, receivedPath(testUser)) }

	deps := f.deps(nil)
	res, err := deps.Run(context.Background(), resetCfg())
	wantCode(t, err, 0)

	if !res.Unreadable || res.Accepted != 2 {
		t.Errorf("result = %+v", res)
	}
	states := f.receivedStates()
	if len(states) != 2 || states["s1"] == nil || states["s2"] == nil {
		t.Errorf("states = %v", states)
	}
	if out := deps.Out.(*strings.Builder).String(); !strings.Contains(out, "is not processing, but the file is broken") {
		t.Errorf("output does not tell that the node is unreadable:\n%s", out)
	}
}

func TestResetAcceptsANodeThatDoesNotDecode(t *testing.T) {
	for name, content := range map[string]string{
		"empty file":  "",
		"broken json": `{"Spaces":{"old":`,
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			t0 := f.now.Add(-30 * 24 * time.Hour)
			f.addUserShare("s1", testUser, "r1", "Maths", t0)
			f.addUserShare("s2", testUser, "r2", "Physics", t0.Add(time.Hour))
			f.storage.put(receivedPath(testUser), []byte(content), f.now.Add(-48*time.Hour), false)

			// missing mode cannot read the node, and tells to use reset.
			_, err := f.deps(nil).Run(context.Background(), missingCfg())
			wantCode(t, err, ExitPlan)
			if !strings.Contains(err.Error(), "use --mode reset") {
				t.Errorf("missing mode error = %v", err)
			}

			res, err := f.deps(nil).Run(context.Background(), resetCfg())
			wantCode(t, err, 0)
			if !res.Unreadable || res.Accepted != 2 {
				t.Errorf("result = %+v", res)
			}
			if states := f.receivedStates(); len(states) != 2 {
				t.Errorf("states = %v", states)
			}
		})
	}
}

func TestDryRunReportsAnUnreadableNode(t *testing.T) {
	f := newFixture(t)
	f.addUserShare("s1", testUser, "r1", "Maths", f.now.Add(-30*24*time.Hour))
	f.storage.put(receivedPath(testUser), []byte(`{"Spaces":{}}`), f.now.Add(-48*time.Hour), false)
	f.storage.failWith[receivedPath(testUser)] = errMissingBlob(receivedPath(testUser))
	before := f.storage.get(receivedPath(testUser))

	cfg := resetCfg()
	cfg.DryRun = true
	res, err := f.deps(nil).Run(context.Background(), cfg)
	wantCode(t, err, 0)

	if !res.Unreadable || res.Planned != 1 || res.Accepted != 0 {
		t.Errorf("result = %+v", res)
	}
	if after := f.storage.get(receivedPath(testUser)); !reflect.DeepEqual(before, after) {
		t.Errorf("dry run changed received.json: before %+v after %+v", before, after)
	}
}

func TestResetFailureTellsToRunResetAgain(t *testing.T) {
	f := newFixture(t)
	f.addUserShare("s1", testUser, "r1", "Maths", f.now.Add(-30*24*time.Hour))
	f.stuck(f.now.Add(-48 * time.Hour))
	f.storage.uploadKeepsMarker = true // the upload works, but the node stays processing

	_, err := f.deps(nil).Run(context.Background(), resetCfg())
	wantCode(t, err, ExitReset)
	if !strings.Contains(err.Error(), "--mode reset") {
		t.Errorf("message = %q, want the hint --mode reset", err)
	}
	if len(f.gw.accepted) != 0 {
		t.Errorf("accepted %v after a failed reset", f.gw.accepted)
	}

	// The node is still processing, so missing mode refuses it.
	_, err = f.deps(nil).Run(context.Background(), missingCfg())
	wantCode(t, err, ExitGuard)

	// The node changed just now, so the second reset needs a lower minimum age.
	cfg := resetCfg()
	cfg.MinAge = 0
	_, err = f.deps(nil).Run(context.Background(), cfg)
	wantCode(t, err, 0)
	if !reflect.DeepEqual(f.gw.accepted, []string{"s1"}) {
		t.Errorf("accepted = %v, want [s1]", f.gw.accepted)
	}
}

func TestIsMissingBlob(t *testing.T) {
	file := receivedPath(testUser)
	tests := []struct {
		name string
		err  error
		want bool
	}{
		{"HTTP 404 of the data GET", errtypes.NotFound("/data/spaces/abc"), true},
		// The error of metadata.CS3.Download when InitiateFileDownload fails.
		{"InitiateFileDownload failed", errtypes.NotFound("./users/" + testUser + "/received.json"), false},
		{"storage error", errors.New("read failed"), false},
		{"internal error", errtypes.InternalError("boom"), false},
		{"too early", errtypes.TooEarly("node"), false},
		{"wrapped HTTP 404", fmt.Errorf("download: %w", errtypes.NotFound("/data/spaces/abc")), true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := isMissingBlob(tt.err, file); got != tt.want {
				t.Errorf("isMissingBlob(%v) = %v, want %v", tt.err, got, tt.want)
			}
		})
	}
}

// A storage error must never lead to the reset of a healthy file. The
// operator gets the hint to run again later, not the hint to use reset.
func TestStorageErrorDoesNotTellToReset(t *testing.T) {
	for name, cfg := range map[string]func() Config{"reset": resetCfg, "missing": missingCfg} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			f.addUserShare("s1", testUser, "r1", "Maths", f.now.Add(-30*24*time.Hour))
			f.storage.put(receivedPath(testUser), []byte(`{"Spaces":{}}`), f.now.Add(-48*time.Hour), false)
			f.storage.failWith[receivedPath(testUser)] = errInitiate(receivedPath(testUser))

			res, err := f.deps(nil).Run(context.Background(), cfg())
			wantCode(t, err, ExitPlan)
			if !strings.Contains(err.Error(), "Run again later") || strings.Contains(err.Error(), "use --mode reset") {
				t.Errorf("message = %q, want the hint to run again later", err)
			}
			if res.Unreadable {
				t.Errorf("result = %+v, want unreadable false", res)
			}
		})
	}
}

func TestMissingModeTellsToResetABrokenFile(t *testing.T) {
	f := newFixture(t)
	f.addUserShare("s1", testUser, "r1", "Maths", f.now.Add(-30*24*time.Hour))
	f.storage.put(receivedPath(testUser), []byte(`{"Spaces":{}}`), f.now.Add(-48*time.Hour), false)
	f.storage.failWith[receivedPath(testUser)] = errMissingBlob(receivedPath(testUser))

	_, err := f.deps(nil).Run(context.Background(), missingCfg())
	wantCode(t, err, ExitPlan)
	if !strings.Contains(err.Error(), "use --mode reset") {
		t.Errorf("message = %q, want the hint to use reset", err)
	}
}

// wantUnchanged checks that the run did not reset received.json and wrote
// no share.
func wantUnchanged(t *testing.T, f *fixture, before *fakeFile) {
	t.Helper()
	after := f.storage.get(receivedPath(testUser))
	if after.etag != before.etag || !after.processing {
		t.Errorf("received.json changed: before %+v after %+v", before, after)
	}
	if len(f.gw.accepted) != 0 {
		t.Errorf("the run wrote shares %v", f.gw.accepted)
	}
}

func TestResetChecksTheDiskWithTheNodeID(t *testing.T) {
	f := newFixture(t)
	f.addUserShare("s1", testUser, "r1", "Maths", f.now.Add(-30*24*time.Hour))
	f.stuck(f.now.Add(-48 * time.Hour))

	_, err := f.deps(nil).Run(context.Background(), resetCfg())
	wantCode(t, err, 0)

	// Step 1 reads the disk, and the reset reads it again.
	want := []string{nodeID(receivedPath(testUser)), nodeID(receivedPath(testUser))}
	if !reflect.DeepEqual(f.diskReads, want) {
		t.Errorf("disk reads = %v, want %v", f.diskReads, want)
	}
}

func TestResetOfAProcessingNodeGuards(t *testing.T) {
	stuckNode := func(n stuckupload.Node) func(string) (stuckupload.Node, error) {
		return func(string) (stuckupload.Node, error) { return n, nil }
	}
	tests := []struct {
		name string
		disk func(string) (stuckupload.Node, error)
		code int
		want string // part of the error
	}{
		{
			name: "the blob exists",
			disk: stuckNode(stuckupload.Node{Name: "received.json", BlobID: "b1", Status: "processing:b1", BlobExists: true}),
			code: ExitGuard,
			want: "move-stuck-upload-blobs",
		},
		{
			name: "the upload file exists",
			disk: stuckNode(stuckupload.Node{Name: "received.json", BlobID: "b1", Status: "processing:b1", UploadExists: true}),
			code: ExitGuard,
			want: "move-stuck-upload-blobs",
		},
		{
			name: "the node on the disk is not processing",
			disk: stuckNode(stuckupload.Node{Name: "received.json", BlobID: "b1"}),
			code: ExitGuard,
			want: "not processing on the disk",
		},
		{
			name: "the node on the disk has the marker of another blob",
			disk: stuckNode(stuckupload.Node{Name: "received.json", BlobID: "b1", Status: "processing:b2"}),
			code: ExitGuard,
			want: "not processing on the disk",
		},
		{
			name: "the node on the disk is another file",
			disk: stuckNode(stuckupload.Node{Name: "created.json", BlobID: "b1", Status: "processing:b1"}),
			code: ExitGuard,
			want: "created.json",
		},
		{
			name: "the disk read fails",
			disk: func(string) (stuckupload.Node, error) { return stuckupload.Node{}, errors.New("permission denied") },
			code: ExitPlan,
			want: "permission denied",
		},
	}
	for _, tt := range tests {
		for _, dryRun := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, dry run %v", tt.name, dryRun), func(t *testing.T) {
				f := newFixture(t)
				f.addUserShare("s1", testUser, "r1", "Maths", f.now.Add(-30*24*time.Hour))
				f.stuck(f.now.Add(-48 * time.Hour))
				f.disk = tt.disk
				before := f.storage.get(receivedPath(testUser))

				cfg := resetCfg()
				cfg.DryRun = dryRun
				_, err := f.deps(nil).Run(context.Background(), cfg)
				wantCode(t, err, tt.code)
				if !strings.Contains(err.Error(), tt.want) {
					t.Errorf("error %q does not contain %q", err, tt.want)
				}
				wantUnchanged(t, f, before)
			})
		}
	}
}

func TestResetOfAProcessingNodeNeedsTheDisk(t *testing.T) {
	f := newFixture(t)
	f.addUserShare("s1", testUser, "r1", "Maths", f.now.Add(-30*24*time.Hour))
	f.stuck(f.now.Add(-48 * time.Hour))
	before := f.storage.get(receivedPath(testUser))

	deps := f.deps(nil)
	deps.ReadDiskNode = nil
	_, err := deps.Run(context.Background(), resetCfg())
	wantCode(t, err, ExitGuard)
	if !strings.Contains(err.Error(), "--basepath") {
		t.Errorf("error %q does not name --basepath", err)
	}
	wantUnchanged(t, f, before)
}

func TestResetChecksTheDiskAgainBeforeTheReset(t *testing.T) {
	f := newFixture(t)
	f.addUserShare("s1", testUser, "r1", "Maths", f.now.Add(-30*24*time.Hour))
	f.stuck(f.now.Add(-48 * time.Hour))
	before := f.storage.get(receivedPath(testUser))
	// move-stuck-upload-blobs restores the blob after step 1. The etag
	// does not change, so the conditional upload cannot see it.
	f.disk = func(string) (stuckupload.Node, error) {
		n, _ := missingOnDisk("")
		n.BlobExists = len(f.diskReads) > 1
		return n, nil
	}

	_, err := f.deps(nil).Run(context.Background(), resetCfg())
	wantCode(t, err, ExitGuard)
	wantUnchanged(t, f, before)
}

func TestResetOfAnUnreadableNodeNeedsNoDisk(t *testing.T) {
	f := newFixture(t)
	f.addUserShare("s1", testUser, "r1", "Maths", f.now.Add(-30*24*time.Hour))
	// The download of a node that is not processing tells that the blob is
	// missing. The disk check is for a processing node only.
	f.storage.put(receivedPath(testUser), []byte(`{"Spaces":{"old":{}}}`), f.now.Add(-48*time.Hour), false)
	f.storage.failWith[receivedPath(testUser)] = errMissingBlob(receivedPath(testUser))
	f.storage.beforeUpload = func() { delete(f.storage.failWith, receivedPath(testUser)) }

	deps := f.deps(nil)
	deps.ReadDiskNode = nil
	res, err := deps.Run(context.Background(), resetCfg())
	wantCode(t, err, 0)
	if res.Accepted != 1 {
		t.Errorf("result = %+v", res)
	}
}

func TestMissingModeNeedsNoDisk(t *testing.T) {
	f := newFixture(t)
	f.addUserShare("s1", testUser, "r1", "Maths", f.now.Add(-30*24*time.Hour))
	f.received(&receivedsharecache.Spaces{Spaces: map[string]*receivedsharecache.Space{}})

	deps := f.deps(nil)
	deps.ReadDiskNode = nil
	res, err := deps.Run(context.Background(), missingCfg())
	wantCode(t, err, 0)
	if res.Accepted != 1 {
		t.Errorf("result = %+v", res)
	}
}
