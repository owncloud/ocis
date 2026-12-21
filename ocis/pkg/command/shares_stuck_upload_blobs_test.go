package command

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

	ssdefaults "github.com/owncloud/ocis/v2/services/storage-system/pkg/config/defaults"
	"github.com/owncloud/reva/v2/pkg/storage/cache"
	"github.com/owncloud/reva/v2/pkg/storage/utils/decomposedfs/lookup"
	"github.com/owncloud/reva/v2/pkg/storage/utils/decomposedfs/metadata"
	"github.com/owncloud/reva/v2/pkg/storage/utils/decomposedfs/metadata/prefixes"
	"github.com/shamaton/msgpack/v2"
	"github.com/test-go/testify/require"
	"github.com/urfave/cli/v2"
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
	spaceRoot := filepath.Join(root, "spaces", lookup.Pathify(jsoncs3MetadataSpace, 1, 2))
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

func (f *stuckFixture) run(t *testing.T, dryRun bool) []stuckUploadResult {
	t.Helper()
	res, err := restoreStuckUploadBlobs(context.Background(), stuckUploadOptions{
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

func exists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

func TestRestoreStuckUploadBlobsRestoresBlobAndClearsMarker(t *testing.T) {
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

func TestRestoreStuckUploadBlobsRestoresNodeWithoutMarker(t *testing.T) {
	f := newStuckFixture(t, fixtureOpts{
		mtime:   time.Now().Add(-48 * time.Hour),
		binData: testContent,
	})

	res := f.run(t, false)

	require.Len(t, res, 1)
	require.Equal(t, outcomeRestored, res[0].Outcome)
	require.True(t, exists(f.blobPath))
}

func TestRestoreStuckUploadBlobsSkipsYoungNode(t *testing.T) {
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

func TestRestoreStuckUploadBlobsSkipsOtherUpload(t *testing.T) {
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

func TestRestoreStuckUploadBlobsSkipsSizeMismatch(t *testing.T) {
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

func TestRestoreStuckUploadBlobsSkipsChecksumMismatch(t *testing.T) {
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

func TestRestoreStuckUploadBlobsReportsMissingUpload(t *testing.T) {
	f := newStuckFixture(t, fixtureOpts{
		mtime:  time.Now().Add(-48 * time.Hour),
		status: "processing:" + testBlobID,
	})

	res := f.run(t, false)

	require.Len(t, res, 1)
	require.Equal(t, outcomeUploadNotFound, res[0].Outcome)
	require.Equal(t, "processing:"+testBlobID, f.status(t))
}

func TestRestoreStuckUploadBlobsDryRunChangesNothing(t *testing.T) {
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

func TestRestoreStuckUploadBlobsIgnoresHealthyNode(t *testing.T) {
	f := newStuckFixture(t, fixtureOpts{
		mtime: time.Now().Add(-48 * time.Hour),
	})
	require.NoError(t, os.MkdirAll(filepath.Dir(f.blobPath), 0o700))
	require.NoError(t, os.WriteFile(f.blobPath, testContent, 0o600))

	res := f.run(t, false)

	require.Empty(t, res)
}

func TestCheckStorageSystemConfigRejectsOtherRoot(t *testing.T) {
	cfg := ssdefaults.DefaultConfig()
	cfg.Drivers.OCIS.Root = "/var/lib/ocis/storage/metadata"

	_, err := checkStorageSystemConfig(cfg, "/tmp/other/storage/metadata")

	require.Error(t, err)
}

func TestCheckStorageSystemConfigWarnsForMemoryStore(t *testing.T) {
	cfg := ssdefaults.DefaultConfig()
	cfg.Drivers.OCIS.Root = "/var/lib/ocis/storage/metadata/"
	cfg.FileMetadataCache.Store = "memory"

	warning, err := checkStorageSystemConfig(cfg, "/var/lib/ocis/storage/metadata")

	require.NoError(t, err)
	require.NotEmpty(t, warning)
	require.NotNil(t, storageSystemBackend(cfg, "/var/lib/ocis/storage/metadata"))
}

func TestCheckStorageSystemConfigSharedStoreHasNoWarning(t *testing.T) {
	cfg := ssdefaults.DefaultConfig()
	cfg.Drivers.OCIS.Root = "/var/lib/ocis/storage/metadata"
	cfg.FileMetadataCache.Store = "noop"

	warning, err := checkStorageSystemConfig(cfg, "/var/lib/ocis/storage/metadata")

	require.NoError(t, err)
	require.Empty(t, warning)
}

// failRemoveBackend is a backend whose Remove fails, for example because the
// cache store is down.
type failRemoveBackend struct {
	metadata.Backend
}

func (failRemoveBackend) Remove(context.Context, string, string, bool) error {
	return errors.New("cache store is down")
}

func (f *stuckFixture) runWith(t *testing.T, backend metadata.Backend, dryRun bool) []stuckUploadResult {
	t.Helper()
	res, err := restoreStuckUploadBlobs(context.Background(), stuckUploadOptions{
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

func TestRestoreStuckUploadBlobsSecondRunClearsTheMarker(t *testing.T) {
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

func TestRestoreStuckUploadBlobsClearsStaleMarker(t *testing.T) {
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

func TestRestoreStuckUploadBlobsStaleMarkerDryRunChangesNothing(t *testing.T) {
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

func TestRestoreStuckUploadBlobsStaleMarkerSkipsYoungNode(t *testing.T) {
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

func TestRestoreStuckUploadBlobsStaleMarkerSkipsBlobMismatch(t *testing.T) {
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

func TestRestoreStuckUploadBlobsIgnoresBlobWithOtherMarker(t *testing.T) {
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

func TestStuckUploadExit(t *testing.T) {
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
		{"no upload file", map[string]int{outcomeRestored: 1, outcomeUploadNotFound: 2}, exitStillStuck, "use ocis shares rebuild-received"},
		{"size mismatch", map[string]int{outcomeSizeMismatch: 1}, exitStillStuck, "does not match"},
		{"checksum mismatch", map[string]int{outcomeChecksumMismatch: 1}, exitStillStuck, "does not match"},
		{"too young", map[string]int{outcomeTooYoung: 1}, exitStillStuck, "Run the command again later"},
		{"one line for each cause", map[string]int{outcomeUploadNotFound: 1, outcomeTooYoung: 1}, exitStillStuck, "2 nodes are still stuck:\n  - 1 nodes have no upload file. For received.json, use ocis shares rebuild-received.\n  - 1 nodes are younger than --min-age. Run the command again later."},
		{"error wins", map[string]int{outcomeError: 1, outcomeUploadNotFound: 1}, 1, "1 nodes failed, 1 nodes are still stuck"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := stuckUploadExit(c.counts)
			if c.code == 0 {
				require.NoError(t, err)
				return
			}
			var ec cli.ExitCoder
			require.True(t, errors.As(err, &ec), "error %v has no exit code", err)
			require.Equal(t, c.code, ec.ExitCode())
			require.True(t, strings.Contains(err.Error(), c.text), "message %q does not contain %q", err.Error(), c.text)
		})
	}
}
