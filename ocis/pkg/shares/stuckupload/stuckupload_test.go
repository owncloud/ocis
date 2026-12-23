package stuckupload

import (
	"context"
	"crypto/md5"
	"crypto/sha1"
	"errors"
	"hash/adler32"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/owncloud/reva/v2/pkg/storage/cache"
	"github.com/owncloud/reva/v2/pkg/storage/utils/decomposedfs/lookup"
	"github.com/owncloud/reva/v2/pkg/storage/utils/decomposedfs/metadata"
	"github.com/owncloud/reva/v2/pkg/storage/utils/decomposedfs/metadata/prefixes"
	"github.com/shamaton/msgpack/v2"
	"github.com/test-go/testify/require"
)

const (
	testNodeID = "0a63252d-8154-4673-baf1-bf2e827f4294"
	testBlobID = "429ef15d-1afd-4e52-be73-02d7455ddeb9"
)

var testContent = []byte(`{"Spaces":{"a:b":{"States":{"a:b:c":{"State":2}}}}}`)

// stuckFixture is one received.json node in the share manager space whose
// blob is missing, with an optional upload file in uploads/.
type stuckFixture struct {
	root     string
	nodePath string
	blobPath string
	binPath  string
	backend  metadata.Backend
}

type fixtureOpts struct {
	mtime     time.Time
	status    string // value of the nodestatus attribute, "" for none
	binData   []byte // content of uploads/<blob id>, nil for no upload file
	nodeAttrs map[string][]byte
}

func newStuckFixture(t *testing.T, o fixtureOpts) *stuckFixture {
	t.Helper()
	root := t.TempDir()
	spaceRoot := SpacePath(root)
	nodePath := filepath.Join(spaceRoot, "nodes", lookup.Pathify(testNodeID, 4, 2))
	require.NoError(t, os.MkdirAll(filepath.Dir(nodePath), 0o700))
	require.NoError(t, os.WriteFile(nodePath, nil, 0o600))

	sha := sha1.Sum(testContent)
	md := md5.Sum(testContent)
	ad := adler32.New()
	_, _ = ad.Write(testContent)
	attrs := map[string][]byte{
		prefixes.NameAttr:                   []byte("received.json"),
		prefixes.IDAttr:                     []byte(testNodeID),
		prefixes.BlobIDAttr:                 []byte(testBlobID),
		prefixes.BlobsizeAttr:               []byte(strconv.Itoa(len(testContent))),
		prefixes.MTimeAttr:                  []byte(o.mtime.UTC().Format(time.RFC3339Nano)),
		prefixes.ChecksumPrefix + "sha1":    sha[:],
		prefixes.ChecksumPrefix + "md5":     md[:],
		prefixes.ChecksumPrefix + "adler32": ad.Sum(nil),
	}
	if o.status != "" {
		attrs[prefixes.StatusPrefix] = []byte(o.status)
	}
	for k, v := range o.nodeAttrs {
		attrs[k] = v
	}
	b, err := msgpack.Marshal(attrs)
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(nodePath+".mpk", b, 0o600))

	binPath := filepath.Join(root, "uploads", testBlobID)
	if o.binData != nil {
		require.NoError(t, os.MkdirAll(filepath.Dir(binPath), 0o700))
		require.NoError(t, os.WriteFile(binPath, o.binData, 0o600))
		require.NoError(t, os.WriteFile(binPath+".info", []byte("{}"), 0o600))
	}

	return &stuckFixture{
		root:     root,
		nodePath: nodePath,
		blobPath: filepath.Join(spaceRoot, "blobs", lookup.Pathify(testBlobID, 4, 2)),
		binPath:  binPath,
		backend:  metadata.NewMessagePackBackend(root, cache.Config{Store: "memory", Database: t.Name()}),
	}
}

func (f *stuckFixture) run(t *testing.T, dryRun bool) []Result {
	t.Helper()
	res, err := Restore(context.Background(), Options{
		MetadataRoot: f.root,
		Filename:     "received.json",
		MinAge:       time.Hour,
		DryRun:       dryRun,
		Backend:      f.backend,
	})
	require.NoError(t, err)
	return res
}

func (f *stuckFixture) status(t *testing.T) string {
	t.Helper()
	v, err := f.backend.Get(context.Background(), f.nodePath, prefixes.StatusPrefix)
	if err != nil {
		return ""
	}
	return string(v)
}

func TestRestoreRestoresBlobAndClearsMarker(t *testing.T) {
	f := newStuckFixture(t, fixtureOpts{
		mtime:   time.Now().Add(-48 * time.Hour),
		status:  "processing:" + testBlobID,
		binData: testContent,
	})
	// read once through the backend, so that the cache holds the marker
	require.Equal(t, "processing:"+testBlobID, f.status(t))

	res := f.run(t, false)

	require.Len(t, res, 1)
	require.Equal(t, outcomeRestored, res[0].Outcome)
	data, err := os.ReadFile(f.blobPath)
	require.NoError(t, err)
	require.Equal(t, testContent, data)
	require.False(t, exists(f.binPath), "upload file must be moved")
	require.False(t, exists(f.binPath+".info"), "upload info must be removed")
	require.Equal(t, "", f.status(t), "marker must be removed, also in the cache")
}

func TestRestoreRestoresNodeWithoutMarker(t *testing.T) {
	f := newStuckFixture(t, fixtureOpts{
		mtime:   time.Now().Add(-48 * time.Hour),
		binData: testContent,
	})

	res := f.run(t, false)

	require.Len(t, res, 1)
	require.Equal(t, outcomeRestored, res[0].Outcome)
	require.True(t, exists(f.blobPath))
}

func TestRestoreSkipsYoungNode(t *testing.T) {
	f := newStuckFixture(t, fixtureOpts{
		mtime:   time.Now().Add(-time.Minute),
		status:  "processing:" + testBlobID,
		binData: testContent,
	})

	res := f.run(t, false)

	require.Len(t, res, 1)
	require.Equal(t, outcomeTooYoung, res[0].Outcome)
	require.True(t, exists(f.binPath), "a running upload must keep its upload file")
	require.False(t, exists(f.blobPath))
	require.Equal(t, "processing:"+testBlobID, f.status(t))
}

func TestRestoreSkipsOtherUpload(t *testing.T) {
	f := newStuckFixture(t, fixtureOpts{
		mtime:   time.Now().Add(-48 * time.Hour),
		status:  "processing:11111111-2222-3333-4444-555555555555",
		binData: testContent,
	})

	res := f.run(t, false)

	require.Len(t, res, 1)
	require.Equal(t, outcomeOtherUpload, res[0].Outcome)
	require.True(t, exists(f.binPath))
	require.False(t, exists(f.blobPath))
}

func TestRestoreSkipsSizeMismatch(t *testing.T) {
	f := newStuckFixture(t, fixtureOpts{
		mtime:   time.Now().Add(-48 * time.Hour),
		status:  "processing:" + testBlobID,
		binData: testContent[:10],
	})

	res := f.run(t, false)

	require.Len(t, res, 1)
	require.Equal(t, outcomeSizeMismatch, res[0].Outcome)
	require.True(t, exists(f.binPath))
	require.False(t, exists(f.blobPath))
	require.Equal(t, "processing:"+testBlobID, f.status(t))
}

func TestRestoreSkipsChecksumMismatch(t *testing.T) {
	other := make([]byte, len(testContent))
	copy(other, testContent)
	other[0] = '['

	f := newStuckFixture(t, fixtureOpts{
		mtime:   time.Now().Add(-48 * time.Hour),
		status:  "processing:" + testBlobID,
		binData: other,
	})

	res := f.run(t, false)

	require.Len(t, res, 1)
	require.Equal(t, outcomeChecksumMismatch, res[0].Outcome)
	require.True(t, exists(f.binPath))
	require.False(t, exists(f.blobPath))
	require.Equal(t, "processing:"+testBlobID, f.status(t))
}

func TestRestoreReportsMissingUpload(t *testing.T) {
	f := newStuckFixture(t, fixtureOpts{
		mtime:  time.Now().Add(-48 * time.Hour),
		status: "processing:" + testBlobID,
	})

	res := f.run(t, false)

	require.Len(t, res, 1)
	require.Equal(t, outcomeUploadNotFound, res[0].Outcome)
	require.Equal(t, "processing:"+testBlobID, f.status(t))
}

func TestRestoreDryRunChangesNothing(t *testing.T) {
	f := newStuckFixture(t, fixtureOpts{
		mtime:   time.Now().Add(-48 * time.Hour),
		status:  "processing:" + testBlobID,
		binData: testContent,
	})

	res := f.run(t, true)

	require.Len(t, res, 1)
	require.Equal(t, outcomeWouldRestore, res[0].Outcome)
	require.True(t, exists(f.binPath))
	require.True(t, exists(f.binPath+".info"))
	require.False(t, exists(f.blobPath))
	require.Equal(t, "processing:"+testBlobID, f.status(t))
}

func TestRestoreIgnoresHealthyNode(t *testing.T) {
	f := newStuckFixture(t, fixtureOpts{
		mtime: time.Now().Add(-48 * time.Hour),
	})
	require.NoError(t, os.MkdirAll(filepath.Dir(f.blobPath), 0o700))
	require.NoError(t, os.WriteFile(f.blobPath, testContent, 0o600))

	res := f.run(t, false)

	require.Empty(t, res)
}

// failRemoveBackend is a backend whose Remove fails, for example because the
// cache store is down.
type failRemoveBackend struct {
	metadata.Backend
}

func (failRemoveBackend) Remove(context.Context, string, string, bool) error {
	return errors.New("cache store is down")
}

func (f *stuckFixture) runWith(t *testing.T, backend metadata.Backend, dryRun bool) []Result {
	t.Helper()
	res, err := Restore(context.Background(), Options{
		MetadataRoot: f.root,
		Filename:     "received.json",
		MinAge:       time.Hour,
		DryRun:       dryRun,
		Backend:      backend,
	})
	require.NoError(t, err)
	return res
}

// writeBlob writes the blob of the node, as an earlier run that moved the
// upload file.
func (f *stuckFixture) writeBlob(t *testing.T, content []byte) {
	t.Helper()
	require.NoError(t, os.MkdirAll(filepath.Dir(f.blobPath), 0o700))
	require.NoError(t, os.WriteFile(f.blobPath, content, 0o600))
}

func TestRestoreSecondRunClearsTheMarker(t *testing.T) {
	f := newStuckFixture(t, fixtureOpts{
		mtime:   time.Now().Add(-48 * time.Hour),
		status:  "processing:" + testBlobID,
		binData: testContent,
	})

	res := f.runWith(t, failRemoveBackend{f.backend}, false)
	require.Len(t, res, 1)
	require.Equal(t, outcomeError, res[0].Outcome)
	require.True(t, exists(f.blobPath), "the first run moves the blob")
	require.Equal(t, "processing:"+testBlobID, f.status(t))

	res = f.run(t, false)
	require.Len(t, res, 1)
	require.Equal(t, outcomeMarkerCleared, res[0].Outcome)
	require.Equal(t, "", f.status(t), "marker must be removed, also in the cache")
	data, err := os.ReadFile(f.blobPath)
	require.NoError(t, err)
	require.Equal(t, testContent, data)
}

func TestRestoreClearsStaleMarker(t *testing.T) {
	f := newStuckFixture(t, fixtureOpts{
		mtime:  time.Now().Add(-48 * time.Hour),
		status: "processing:" + testBlobID,
	})
	f.writeBlob(t, testContent)
	// The first run removed the upload file, but not the info file.
	require.NoError(t, os.MkdirAll(filepath.Dir(f.binPath), 0o700))
	require.NoError(t, os.WriteFile(f.binPath+".info", []byte("{}"), 0o600))
	require.Equal(t, "processing:"+testBlobID, f.status(t))

	res := f.run(t, false)

	require.Len(t, res, 1)
	require.Equal(t, outcomeMarkerCleared, res[0].Outcome)
	require.Equal(t, "", f.status(t))
	require.False(t, exists(f.binPath+".info"), "upload info must be removed")
}

func TestRestoreStaleMarkerDryRunChangesNothing(t *testing.T) {
	f := newStuckFixture(t, fixtureOpts{
		mtime:  time.Now().Add(-48 * time.Hour),
		status: "processing:" + testBlobID,
	})
	f.writeBlob(t, testContent)

	res := f.run(t, true)

	require.Len(t, res, 1)
	require.Equal(t, outcomeWouldClearMarker, res[0].Outcome)
	require.Equal(t, "processing:"+testBlobID, f.status(t))
}

func TestRestoreStaleMarkerSkipsYoungNode(t *testing.T) {
	f := newStuckFixture(t, fixtureOpts{
		mtime:  time.Now().Add(-time.Minute),
		status: "processing:" + testBlobID,
	})
	f.writeBlob(t, testContent)

	res := f.run(t, false)

	require.Len(t, res, 1)
	require.Equal(t, outcomeTooYoung, res[0].Outcome)
	require.Equal(t, "processing:"+testBlobID, f.status(t))
}

func TestRestoreStaleMarkerSkipsBlobMismatch(t *testing.T) {
	other := make([]byte, len(testContent))
	copy(other, testContent)
	other[0] = '['
	f := newStuckFixture(t, fixtureOpts{
		mtime:  time.Now().Add(-48 * time.Hour),
		status: "processing:" + testBlobID,
	})
	f.writeBlob(t, other)

	res := f.run(t, false)

	require.Len(t, res, 1)
	require.Equal(t, outcomeChecksumMismatch, res[0].Outcome)
	require.Equal(t, "processing:"+testBlobID, f.status(t))
}

func TestRestoreIgnoresBlobWithOtherMarker(t *testing.T) {
	// Another upload runs. Its marker names a different session.
	f := newStuckFixture(t, fixtureOpts{
		mtime:  time.Now().Add(-48 * time.Hour),
		status: "processing:11111111-2222-3333-4444-555555555555",
	})
	f.writeBlob(t, testContent)

	res := f.run(t, false)

	require.Empty(t, res)
	require.Equal(t, "processing:11111111-2222-3333-4444-555555555555", f.status(t))
}

func TestExit(t *testing.T) {
	cases := []struct {
		name   string
		counts map[string]int
		code   int
		text   string
	}{
		{"nothing found", map[string]int{}, 0, ""},
		{"all repaired", map[string]int{outcomeRestored: 2, outcomeMarkerCleared: 1}, 0, ""},
		{"dry run can repair all", map[string]int{outcomeWouldRestore: 1, outcomeWouldClearMarker: 1}, 0, ""},
		{"other upload", map[string]int{outcomeOtherUpload: 1}, 0, ""},
		{"no upload file", map[string]int{outcomeRestored: 1, outcomeUploadNotFound: 2}, ExitStillStuck, "use ocis shares rebuild-received"},
		{"size mismatch", map[string]int{outcomeSizeMismatch: 1}, ExitStillStuck, "does not match"},
		{"checksum mismatch", map[string]int{outcomeChecksumMismatch: 1}, ExitStillStuck, "does not match"},
		{"too young", map[string]int{outcomeTooYoung: 1}, ExitStillStuck, "Run the command again later"},
		{"one line for each cause", map[string]int{outcomeUploadNotFound: 1, outcomeTooYoung: 1}, ExitStillStuck, "2 nodes are still stuck:\n  - 1 nodes have no upload file. For received.json, use ocis shares rebuild-received.\n  - 1 nodes are younger than --min-age. Run the command again later."},
		{"error wins", map[string]int{outcomeError: 1, outcomeUploadNotFound: 1}, 1, "1 nodes failed, 1 nodes are still stuck"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			code, msg := Exit(c.counts)
			require.Equal(t, c.code, code)
			if c.code == 0 {
				require.Empty(t, msg)
				return
			}
			require.True(t, strings.Contains(msg, c.text), "message %q does not contain %q", msg, c.text)
		})
	}
}

func TestReadNodeReportsMissingBlobAndUpload(t *testing.T) {
	f := newStuckFixture(t, fixtureOpts{
		mtime:  time.Now().Add(-48 * time.Hour),
		status: "processing:" + testBlobID,
	})

	n, err := ReadNode(f.root, testNodeID)
	require.NoError(t, err)
	require.Equal(t, Node{
		Name:   "received.json",
		BlobID: testBlobID,
		Status: "processing:" + testBlobID,
	}, n)
}

func TestReadNodeReportsTheBlob(t *testing.T) {
	f := newStuckFixture(t, fixtureOpts{
		mtime:  time.Now().Add(-48 * time.Hour),
		status: "processing:" + testBlobID,
	})
	f.writeBlob(t, testContent)

	n, err := ReadNode(f.root, testNodeID)
	require.NoError(t, err)
	require.True(t, n.BlobExists)
	require.False(t, n.UploadExists)
}

func TestReadNodeReportsTheUploadFile(t *testing.T) {
	f := newStuckFixture(t, fixtureOpts{
		mtime:   time.Now().Add(-48 * time.Hour),
		status:  "processing:" + testBlobID,
		binData: testContent,
	})

	n, err := ReadNode(f.root, testNodeID)
	require.NoError(t, err)
	require.False(t, n.BlobExists)
	require.True(t, n.UploadExists)
}

func TestReadNodeChangesNothing(t *testing.T) {
	f := newStuckFixture(t, fixtureOpts{
		mtime:   time.Now().Add(-48 * time.Hour),
		status:  "processing:" + testBlobID,
		binData: testContent,
	})
	before, err := os.ReadFile(f.nodePath + mpkExtension)
	require.NoError(t, err)

	_, err = ReadNode(f.root, testNodeID)
	require.NoError(t, err)

	after, err := os.ReadFile(f.nodePath + mpkExtension)
	require.NoError(t, err)
	require.Equal(t, before, after)
	require.True(t, exists(f.binPath))
	require.False(t, exists(f.blobPath))
}

func TestReadNodeFailsForAnUnknownNode(t *testing.T) {
	f := newStuckFixture(t, fixtureOpts{mtime: time.Now().Add(-48 * time.Hour)})

	_, err := ReadNode(f.root, "11111111-2222-3333-4444-555555555555")
	require.Error(t, err)
}

func TestReadNodeRefusesAnUnsafeNodeID(t *testing.T) {
	f := newStuckFixture(t, fixtureOpts{mtime: time.Now().Add(-48 * time.Hour)})

	_, err := ReadNode(f.root, "../../../../etc/passwd")
	require.Error(t, err)
}

func TestReadNodeFailsWhenTheBlobCannotBeChecked(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root ignores the directory permissions")
	}
	f := newStuckFixture(t, fixtureOpts{
		mtime:  time.Now().Add(-48 * time.Hour),
		status: "processing:" + testBlobID,
	})
	f.writeBlob(t, testContent)
	dir := filepath.Dir(f.blobPath)
	require.NoError(t, os.Chmod(dir, 0))
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })

	_, err := ReadNode(f.root, testNodeID)
	require.Error(t, err, "a stat error that is not ErrNotExist must not count as a missing blob")
}

func exists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}
