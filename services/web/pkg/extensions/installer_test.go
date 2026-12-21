package extensions_test

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/require"

	"github.com/owncloud/ocis/v2/ocis-pkg/log"
	"github.com/owncloud/ocis/v2/services/web/pkg/extensions"
)

type zipEntry struct {
	name    string
	content string
	mode    os.FileMode
}

func buildZip(t *testing.T, entries ...zipEntry) *zip.Reader {
	t.Helper()
	buf := &bytes.Buffer{}
	zw := zip.NewWriter(buf)
	for _, e := range entries {
		h := &zip.FileHeader{Name: e.name, Method: zip.Deflate}
		if e.mode != 0 {
			h.SetMode(e.mode)
		}
		w, err := zw.CreateHeader(h)
		require.NoError(t, err)
		_, err = w.Write([]byte(e.content))
		require.NoError(t, err)
	}
	require.NoError(t, zw.Close())
	zr, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	require.NoError(t, err)
	return zr
}

func appEntries(prefix string) []zipEntry {
	return []zipEntry{
		{name: prefix + "manifest.json", content: `{"entrypoint":"js/app.js"}`},
		{name: prefix + "js/app.js", content: "export default {}"},
	}
}

func newInstaller(t *testing.T, reserved ...string) (*extensions.Installer, string) {
	t.Helper()
	dir := t.TempDir()
	return extensions.NewInstaller(dir, func(id string) bool {
		for _, r := range reserved {
			if r == id {
				return true
			}
		}
		return false
	}, log.NopLogger()), dir
}

func marker() extensions.Marker {
	return extensions.Marker{Version: "1.0.0", Source: extensions.SourceUpload, InstalledAt: time.Now(), InstalledBy: "admin"}
}

func readMarker(t *testing.T, dir, id string) extensions.Marker {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, id, ".installed.json"))
	require.NoError(t, err)
	var m extensions.Marker
	require.NoError(t, json.Unmarshal(b, &m))
	return m
}

func dirEntries(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

func TestInstall_TopLevelFolder(t *testing.T) {
	inst, dir := newInstaller(t)

	id, err := inst.Install(buildZip(t, appEntries("vim-nav/")...), "", "", marker())
	require.NoError(t, err)
	require.Equal(t, "vim-nav", id)
	require.FileExists(t, filepath.Join(dir, "vim-nav", "manifest.json"))
	require.FileExists(t, filepath.Join(dir, "vim-nav", "js", "app.js"))
	require.Equal(t, "vim-nav", readMarker(t, dir, "vim-nav").ID)

	// a given id wins over the folder name, the folder is stripped
	id, err = inst.Install(buildZip(t, appEntries("dist/")...), "my-ext", "", marker())
	require.NoError(t, err)
	require.Equal(t, "my-ext", id)
	require.FileExists(t, filepath.Join(dir, "my-ext", "manifest.json"))
}

func TestInstall_IgnoresMacOSMetadata(t *testing.T) {
	inst, dir := newInstaller(t)
	entries := append(appEntries("foo/"),
		zipEntry{name: "__MACOSX/foo/._manifest.json", content: "x"},
		zipEntry{name: "foo/.DS_Store", content: "x"},
	)
	id, err := inst.Install(buildZip(t, entries...), "", "", marker())
	require.NoError(t, err)
	require.Equal(t, "foo", id)
	require.NoFileExists(t, filepath.Join(dir, "foo", ".DS_Store"))
}

func TestInstall_FlatZipWithID(t *testing.T) {
	inst, dir := newInstaller(t)
	id, err := inst.Install(buildZip(t, appEntries("")...), "flat", "", marker())
	require.NoError(t, err)
	require.Equal(t, "flat", id)
	require.FileExists(t, filepath.Join(dir, "flat", "js", "app.js"))
}

func TestInstall_FlatZipWithoutID(t *testing.T) {
	inst, _ := newInstaller(t)
	_, err := inst.Install(buildZip(t, appEntries("")...), "", "", marker())
	require.ErrorIs(t, err, extensions.ErrIDRequired)
}

func TestInstall_ZipSlip(t *testing.T) {
	inst, dir := newInstaller(t)
	entries := append(appEntries("foo/"), zipEntry{name: "foo/../../evil.js", content: "x"})
	_, err := inst.Install(buildZip(t, entries...), "", "", marker())
	require.ErrorIs(t, err, extensions.ErrInvalidArchive)
	require.NoFileExists(t, filepath.Join(filepath.Dir(dir), "evil.js"))

	_, err = inst.Install(buildZip(t, append(appEntries(""), zipEntry{name: "/abs.js", content: "x"})...), "foo", "", marker())
	require.ErrorIs(t, err, extensions.ErrInvalidArchive)
}

func TestInstall_Symlink(t *testing.T) {
	inst, _ := newInstaller(t)
	entries := append(appEntries("foo/"), zipEntry{name: "foo/link", content: "/etc/passwd", mode: os.ModeSymlink | 0o777})
	_, err := inst.Install(buildZip(t, entries...), "", "", marker())
	require.ErrorIs(t, err, extensions.ErrInvalidArchive)
}

func TestInstall_TooManyEntries(t *testing.T) {
	inst, _ := newInstaller(t)
	entries := appEntries("foo/")
	for i := 0; len(entries) <= 1000; i++ {
		entries = append(entries, zipEntry{name: fmt.Sprintf("foo/f%d", i)})
	}
	_, err := inst.Install(buildZip(t, entries...), "", "", marker())
	require.ErrorIs(t, err, extensions.ErrTooLarge)
}

func TestInstall_TooLargeUnpacked(t *testing.T) {
	inst, _ := newInstaller(t)
	inst.SetMaxUnpackedBytes(1 << 20)
	big := strings.Repeat("a", 1<<20+1)
	entries := append(appEntries("foo/"), zipEntry{name: "foo/big.bin", content: big})
	_, err := inst.Install(buildZip(t, entries...), "", "", marker())
	require.ErrorIs(t, err, extensions.ErrTooLarge)
}

func TestInstall_MissingEntrypoint(t *testing.T) {
	inst, _ := newInstaller(t)
	_, err := inst.Install(buildZip(t, zipEntry{name: "foo/manifest.json", content: `{"entrypoint":"app.js"}`}), "", "", marker())
	require.ErrorIs(t, err, extensions.ErrInvalidArchive)

	_, err = inst.Install(buildZip(t, zipEntry{name: "foo/manifest.json", content: `not json`}, zipEntry{name: "foo/app.js"}), "", "", marker())
	require.ErrorIs(t, err, extensions.ErrInvalidArchive)

	_, err = inst.Install(buildZip(t, zipEntry{name: "foo/manifest.json", content: `{"entrypoint":"../app.js"}`}), "", "", marker())
	require.ErrorIs(t, err, extensions.ErrInvalidArchive)

	// no manifest at all
	_, err = inst.Install(buildZip(t, zipEntry{name: "foo/app.js"}), "", "", marker())
	require.ErrorIs(t, err, extensions.ErrInvalidArchive)
}

func TestInstall_InvalidID(t *testing.T) {
	inst, _ := newInstaller(t)
	for _, id := range []string{"Foo_1", ".hidden", "a/b", strings.Repeat("a", 65)} {
		_, err := inst.Install(buildZip(t, appEntries("")...), id, "", marker())
		require.ErrorIs(t, err, extensions.ErrInvalidID, id)
	}
	_, err := inst.Install(buildZip(t, appEntries("Bad_Folder/")...), "", "", marker())
	require.ErrorIs(t, err, extensions.ErrInvalidID)
}

func TestInstall_ReservedID(t *testing.T) {
	inst, _ := newInstaller(t, "files")
	_, err := inst.Install(buildZip(t, appEntries("files/")...), "", "", marker())
	require.ErrorIs(t, err, extensions.ErrReservedID)
}

func TestInstall_AlreadyInstalled(t *testing.T) {
	inst, _ := newInstaller(t)
	_, err := inst.Install(buildZip(t, appEntries("foo/")...), "", "", marker())
	require.NoError(t, err)
	_, err = inst.Install(buildZip(t, appEntries("foo/")...), "", "", marker())
	require.ErrorIs(t, err, extensions.ErrAlreadyInstalled)
}

func TestInstall_MarkerOverridesZipCopy(t *testing.T) {
	inst, dir := newInstaller(t)
	entries := append(appEntries("foo/"), zipEntry{name: "foo/.installed.json", content: `{"id":"foo","source":"marketplace","version":"9.9.9"}`})
	_, err := inst.Install(buildZip(t, entries...), "", "", marker())
	require.NoError(t, err)

	m := readMarker(t, dir, "foo")
	require.Equal(t, extensions.SourceUpload, m.Source)
	require.Equal(t, "1.0.0", m.Version)
	require.Equal(t, "admin", m.InstalledBy)
}

func TestInstall_NoTempLeftOnFailure(t *testing.T) {
	inst, dir := newInstaller(t)
	_, err := inst.Install(buildZip(t, zipEntry{name: "foo/manifest.json", content: `{"entrypoint":"app.js"}`}), "", "", marker())
	require.Error(t, err)
	require.Empty(t, dirEntries(t, dir))
}

func TestUninstall_RemovesManaged(t *testing.T) {
	inst, dir := newInstaller(t)
	_, err := inst.Install(buildZip(t, appEntries("foo/")...), "", "", marker())
	require.NoError(t, err)

	list, err := inst.List()
	require.NoError(t, err)
	require.Len(t, list, 1)
	require.Equal(t, "foo", list[0].ID)

	require.NoError(t, inst.Uninstall("foo"))
	require.Empty(t, dirEntries(t, dir))

	list, err = inst.List()
	require.NoError(t, err)
	require.Empty(t, list)
}

func TestUninstall_RefusesUnmanaged(t *testing.T) {
	inst, dir := newInstaller(t)
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "operator-app"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "operator-app", "manifest.json"), []byte(`{"entrypoint":"a.js"}`), 0o644))

	require.ErrorIs(t, inst.Uninstall("operator-app"), extensions.ErrNotManaged)
	require.DirExists(t, filepath.Join(dir, "operator-app"))

	list, err := inst.List()
	require.NoError(t, err)
	require.Empty(t, list)
}

func TestUninstall_NotFound(t *testing.T) {
	inst, _ := newInstaller(t)
	require.ErrorIs(t, inst.Uninstall("nope"), extensions.ErrNotFound)
	require.ErrorIs(t, inst.Uninstall("../etc"), extensions.ErrInvalidID)
}

func TestInstallID(t *testing.T) {
	for in, want := range map[string]string{
		"com.github.owncloud.web-extensions.draw-io": "draw-io",
		"unzip":   "unzip",
		"a.b-c.d": "d",
	} {
		got, err := extensions.InstallID(in)
		require.NoError(t, err, in)
		require.Equal(t, want, got, in)
	}
	for _, in := range []string{"", "com.example.", ".x", "a..b", "A.b", "a/b"} {
		_, err := extensions.InstallID(in)
		require.ErrorIs(t, err, extensions.ErrInvalidID, in)
	}
}

func TestIDFromFilename(t *testing.T) {
	for in, want := range map[string]string{
		"vim-nav.zip":            "vim-nav",
		"Vim_Nav 1.0.zip":        "vim-nav-1-0",
		`C:\fakepath\my-ext.zip`: "my-ext",
		"../../etc/x.zip":        "x",
		"___.zip":                "",
		"":                       "",
		strings.Repeat("a", 70):  strings.Repeat("a", 64),
	} {
		require.Equal(t, want, extensions.IDFromFilename(in), in)
	}
}

func TestUninstall_SucceedsWhenCleanupFails(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("permissions are not enforced for root")
	}
	dir := t.TempDir()
	logs := &bytes.Buffer{}
	// the global level is raised by an imported package
	level := zerolog.GlobalLevel()
	zerolog.SetGlobalLevel(zerolog.WarnLevel)
	t.Cleanup(func() { zerolog.SetGlobalLevel(level) })
	inst := extensions.NewInstaller(dir, nil, log.Logger{Logger: zerolog.New(logs)})
	_, err := inst.Install(buildZip(t, appEntries("foo/")...), "", "", marker())
	require.NoError(t, err)
	require.NoError(t, os.Chmod(filepath.Join(dir, "foo", "js"), 0o555))
	t.Cleanup(func() {
		leftovers, _ := filepath.Glob(filepath.Join(dir, ".trash-*", "js"))
		for _, p := range leftovers {
			_ = os.Chmod(p, 0o755)
		}
	})

	require.NoError(t, inst.Uninstall("foo"))
	require.NoDirExists(t, filepath.Join(dir, "foo"))
	require.Contains(t, logs.String(), "could not remove the files of the uninstalled extension")
	require.ErrorIs(t, inst.Uninstall("foo"), extensions.ErrNotFound)
}

func TestInstallAndUninstall_RemoveStaleLeftovers(t *testing.T) {
	inst, dir := newInstaller(t)
	stale := func(name string) {
		old := time.Now().Add(-2 * extensions.StaleFolderAge)
		require.NoError(t, os.MkdirAll(filepath.Join(dir, name, "js"), 0o755))
		require.NoError(t, os.Chtimes(filepath.Join(dir, name), old, old))
	}

	stale(".tmp-bar-1")
	_, err := inst.Install(buildZip(t, appEntries("foo/")...), "", "", marker())
	require.NoError(t, err)
	require.ElementsMatch(t, []string{"foo"}, dirEntries(t, dir))

	stale(".trash-baz-1")
	require.NoError(t, inst.Uninstall("foo"))
	require.Empty(t, dirEntries(t, dir))
}

func TestUninstall_ConcurrentOnSharedFolder(t *testing.T) {
	a, dir := newInstaller(t)
	b := extensions.NewInstaller(dir, nil, log.NopLogger())
	for n := 0; n < 100; n++ {
		_, err := a.Install(buildZip(t, appEntries("foo/")...), "", "", marker())
		require.NoError(t, err)

		var wg sync.WaitGroup
		errs := make([]error, 2)
		for k, inst := range []*extensions.Installer{a, b} {
			wg.Add(1)
			go func() {
				defer wg.Done()
				errs[k] = inst.Uninstall("foo")
			}()
		}
		wg.Wait()

		succeeded := 0
		for _, err := range errs {
			if err == nil {
				succeeded++
				continue
			}
			require.ErrorIs(t, err, extensions.ErrNotFound)
		}
		require.Equal(t, 1, succeeded)
		require.NoDirExists(t, filepath.Join(dir, "foo"))
	}
}

func TestUninstall_RefusesCopiedMarker(t *testing.T) {
	inst, dir := newInstaller(t)
	_, err := inst.Install(buildZip(t, appEntries("foo/")...), "", "", marker())
	require.NoError(t, err)

	// an administrator copied the folder of an installed extension
	b, err := os.ReadFile(filepath.Join(dir, "foo", ".installed.json"))
	require.NoError(t, err)
	require.NoError(t, os.MkdirAll(filepath.Join(dir, "bar"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "bar", ".installed.json"), b, 0o644))

	require.ErrorIs(t, inst.Uninstall("bar"), extensions.ErrNotManaged)
	require.DirExists(t, filepath.Join(dir, "bar"))

	list, err := inst.List()
	require.NoError(t, err)
	require.Len(t, list, 1)
	require.Equal(t, "foo", list[0].ID)
}

func TestInstall_FileAndFolderWithSameName(t *testing.T) {
	inst, dir := newInstaller(t)
	entries := append(appEntries("foo/"), zipEntry{name: "foo/a", content: "x"}, zipEntry{name: "foo/a/b", content: "y"})
	_, err := inst.Install(buildZip(t, entries...), "", "", marker())
	require.ErrorIs(t, err, extensions.ErrInvalidArchive)
	require.Empty(t, dirEntries(t, dir))
}

func TestInstall_InvalidLocalConfig(t *testing.T) {
	inst, dir := newInstaller(t)
	entries := append(appEntries("foo/"), zipEntry{name: "foo/config.json", content: "{not json"})
	_, err := inst.Install(buildZip(t, entries...), "", "", marker())
	require.ErrorIs(t, err, extensions.ErrInvalidArchive)
	require.Empty(t, dirEntries(t, dir))
}

func TestInstall_ValidLocalConfig(t *testing.T) {
	inst, _ := newInstaller(t)
	entries := append(appEntries("foo/"), zipEntry{name: "foo/config.json", content: `{"config":{"a":1}}`})
	_, err := inst.Install(buildZip(t, entries...), "", "", marker())
	require.NoError(t, err)
}

func TestCleanup_RemovesStaleLeftovers(t *testing.T) {
	inst, dir := newInstaller(t)
	_, err := inst.Install(buildZip(t, appEntries("foo/")...), "", "", marker())
	require.NoError(t, err)

	old := time.Now().Add(-2 * time.Hour)
	for _, name := range []string{".tmp-bar-123", ".trash-baz-456", ".tmp-running-789", ".keep"} {
		require.NoError(t, os.MkdirAll(filepath.Join(dir, name, "js"), 0o755))
		if name != ".tmp-running-789" {
			require.NoError(t, os.Chtimes(filepath.Join(dir, name), old, old))
		}
	}

	require.NoError(t, inst.Cleanup(time.Hour))
	require.ElementsMatch(t, []string{".keep", ".tmp-running-789", "foo"}, dirEntries(t, dir))
}

func TestCleanup_MissingAppsFolder(t *testing.T) {
	inst := extensions.NewInstaller(filepath.Join(t.TempDir(), "missing"), nil, log.NopLogger())
	require.NoError(t, inst.Cleanup(time.Hour))
}

func TestInstall_LocalConfigWithWrongTypes(t *testing.T) {
	inst, dir := newInstaller(t)
	entries := append(appEntries("foo/"), zipEntry{name: "foo/config.json", content: `{"disabled":"no"}`})
	_, err := inst.Install(buildZip(t, entries...), "", "", marker())
	require.ErrorIs(t, err, extensions.ErrInvalidArchive)
	require.Empty(t, dirEntries(t, dir))
}

func TestInstall_FolderIsReadableByOthers(t *testing.T) {
	inst, dir := newInstaller(t)
	_, err := inst.Install(buildZip(t, appEntries("foo/")...), "", "", marker())
	require.NoError(t, err)
	info, err := os.Stat(filepath.Join(dir, "foo"))
	require.NoError(t, err)
	require.Equal(t, os.FileMode(0o755), info.Mode().Perm())
}

func TestArchiveError(t *testing.T) {
	// conflicting names in the archive
	for _, err := range []error{fs.ErrExist, syscall.ENOTDIR, syscall.EISDIR} {
		require.ErrorIs(t, extensions.ArchiveError(&fs.PathError{Op: "mkdir", Path: "x", Err: err}), extensions.ErrInvalidArchive, err)
	}
	// problems of the server
	for _, err := range []error{syscall.ENOSPC, syscall.EACCES, syscall.EROFS} {
		require.NotErrorIs(t, extensions.ArchiveError(&fs.PathError{Op: "mkdir", Path: "x", Err: err}), extensions.ErrInvalidArchive, err)
	}
}

func TestCleanup_KeepsFreshTrashOfOldInstall(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("permissions are not enforced for root")
	}
	inst, dir := newInstaller(t)
	_, err := inst.Install(buildZip(t, appEntries("foo/")...), "", "", marker())
	require.NoError(t, err)
	old := time.Now().Add(-48 * time.Hour)
	// nothing in the trash folder can be removed right away, its modification time stays old
	require.NoError(t, os.Chmod(filepath.Join(dir, "foo"), 0o555))
	require.NoError(t, os.Chtimes(filepath.Join(dir, "foo"), old, old))
	t.Cleanup(func() {
		leftovers, _ := filepath.Glob(filepath.Join(dir, ".trash-*"))
		for _, p := range leftovers {
			_ = os.Chmod(p, 0o755)
		}
	})
	require.NoError(t, inst.Uninstall("foo"))

	require.NoError(t, inst.Cleanup(time.Hour))
	trash, err := filepath.Glob(filepath.Join(dir, ".trash-foo-*"))
	require.NoError(t, err)
	require.Len(t, trash, 1)
}

func TestInstall_FileAndFolderEntryWithSameName(t *testing.T) {
	inst, dir := newInstaller(t)
	entries := append(appEntries("foo/"), zipEntry{name: "foo/a", content: "x"}, zipEntry{name: "foo/a/", mode: os.ModeDir | 0o755})
	_, err := inst.Install(buildZip(t, entries...), "", "", marker())
	require.ErrorIs(t, err, extensions.ErrInvalidArchive)
	require.Empty(t, dirEntries(t, dir))
}

func TestInstall_FallbackID(t *testing.T) {
	inst, _ := newInstaller(t)

	id, err := inst.Install(buildZip(t, appEntries("Draw IO/")...), "", "draw-io", marker())
	require.NoError(t, err)
	require.Equal(t, "draw-io", id, "unusable folder name")

	id, err = inst.Install(buildZip(t, appEntries("")...), "", "flat", marker())
	require.NoError(t, err)
	require.Equal(t, "flat", id, "flat archive")

	_, err = inst.Install(buildZip(t, appEntries("Draw IO/")...), "", "", marker())
	require.ErrorIs(t, err, extensions.ErrInvalidID)
}

type failingCloseFile struct{ *os.File }

func (f failingCloseFile) Close() error {
	_ = f.File.Close()
	return syscall.ENOSPC
}

func TestInstall_FailsWhenClosingAFileFails(t *testing.T) {
	restore := extensions.SetCreateFile(func(name string) (io.WriteCloser, error) {
		f, err := os.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
		if err != nil {
			return nil, err
		}
		return failingCloseFile{f}, nil
	})
	defer restore()

	inst, dir := newInstaller(t)
	_, err := inst.Install(buildZip(t, appEntries("")...), "foo", "", marker())
	require.ErrorIs(t, err, syscall.ENOSPC)
	require.NotErrorIs(t, err, extensions.ErrInvalidArchive)
	require.NoDirExists(t, filepath.Join(dir, "foo"))
}

func TestInstall_GenericFolderNameFallsBackToFileName(t *testing.T) {
	for _, folder := range []string{"dist", "build", "out"} {
		inst, _ := newInstaller(t)
		id, err := inst.Install(buildZip(t, appEntries(folder+"/")...), "", "my-ext", marker())
		require.NoError(t, err, folder)
		require.Equal(t, "my-ext", id, folder)
	}
}

func TestInstall_BackslashSeparators(t *testing.T) {
	// Compress-Archive of PowerShell 5.1 writes windows separators
	inst, dir := newInstaller(t)
	id, err := inst.Install(buildZip(t,
		zipEntry{name: `foo\manifest.json`, content: `{"entrypoint":"js/app.js"}`},
		zipEntry{name: `foo\js\app.js`, content: "export default {}"},
	), "", "", marker())
	require.NoError(t, err)
	require.Equal(t, "foo", id)
	require.FileExists(t, filepath.Join(dir, "foo", "js", "app.js"))

	// they are still checked for traversal
	for _, name := range []string{`..\evil.js`, `foo\..\..\evil.js`, `\evil.js`} {
		inst, _ := newInstaller(t)
		_, err := inst.Install(buildZip(t, append(appEntries(""), zipEntry{name: name, content: "x"})...), "", "flat", marker())
		require.ErrorIs(t, err, extensions.ErrInvalidArchive, name)
	}
}

func TestInstaller_ReleasesLocks(t *testing.T) {
	inst, _ := newInstaller(t)
	for n := range 100 {
		require.ErrorIs(t, inst.Uninstall(fmt.Sprintf("missing-%d", n)), extensions.ErrNotFound)
	}
	_, err := inst.Install(buildZip(t, appEntries("foo/")...), "", "", marker())
	require.NoError(t, err)
	require.NoError(t, inst.Uninstall("foo"))
	require.Equal(t, 0, inst.Locks())
}

func TestReadArchive_StagesInAppsFolder(t *testing.T) {
	inst, dir := newInstaller(t)

	zr, cleanup, err := extensions.ReadArchive(bytes.NewReader(zipBytes(t)), inst.StagingDir(), extensions.MaxArchiveBytes)
	require.NoError(t, err)
	require.NotEmpty(t, zr.File)
	entries := dirEntries(t, dir)
	require.Len(t, entries, 1)
	require.True(t, strings.HasPrefix(entries[0], ".tmp-"), entries[0])

	// a killed install leaves the archive behind, Cleanup removes it once it's stale
	old := time.Now().Add(-2 * time.Hour)
	require.NoError(t, os.Chtimes(filepath.Join(dir, entries[0]), old, old))
	require.NoError(t, inst.Cleanup(time.Hour))
	require.Empty(t, dirEntries(t, dir))
	cleanup()
}

type failingWriteFile struct{ f *os.File }

func (w failingWriteFile) Write([]byte) (int, error) { return 0, syscall.ENOSPC }
func (w failingWriteFile) Close() error              { return w.f.Close() }

func TestInstall_WriteErrorsAreNotInvalidArchives(t *testing.T) {
	defer extensions.SetCreateFile(func(name string) (io.WriteCloser, error) {
		f, err := os.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
		if err != nil {
			return nil, err
		}
		return failingWriteFile{f}, nil
	})()

	inst, dir := newInstaller(t)
	_, err := inst.Install(buildZip(t, appEntries("")...), "foo", "", marker())
	require.ErrorIs(t, err, syscall.ENOSPC)
	require.NotErrorIs(t, err, extensions.ErrInvalidArchive)
	require.NoDirExists(t, filepath.Join(dir, "foo"))
}

func TestInstall_BackslashFolderEntries(t *testing.T) {
	inst, dir := newInstaller(t)
	_, err := inst.Install(buildZip(t,
		zipEntry{name: `foo\`},
		zipEntry{name: `foo\manifest.json`, content: `{"entrypoint":"js/app.js"}`},
		zipEntry{name: `foo\js\`},
		zipEntry{name: `foo\js\app.js`, content: "export default {}"},
	), "", "", marker())
	require.NoError(t, err)
	require.FileExists(t, filepath.Join(dir, "foo", "js", "app.js"))
}

func TestInstall_KeepsFilesNamedLikeTheTopLevelFolder(t *testing.T) {
	inst, dir := newInstaller(t)
	_, err := inst.Install(buildZip(t, append(appEntries("foo/"), zipEntry{name: "foo/foo", content: "x"})...), "", "", marker())
	require.NoError(t, err)
	require.FileExists(t, filepath.Join(dir, "foo", "foo"))
}

func TestInstall_EntryLimitIgnoresMacOSMetadata(t *testing.T) {
	inst, _ := newInstaller(t)
	inst.SetMaxEntries(2)
	_, err := inst.Install(buildZip(t, append(appEntries("foo/"),
		zipEntry{name: "__MACOSX/foo/._manifest.json", content: "x"},
		zipEntry{name: "foo/.DS_Store", content: "x"},
	)...), "", "", marker())
	require.NoError(t, err)

	inst, _ = newInstaller(t)
	inst.SetMaxEntries(1)
	_, err = inst.Install(buildZip(t, appEntries("foo/")...), "", "", marker())
	require.ErrorIs(t, err, extensions.ErrTooLarge)
}

func TestInstall_IgnoresFoldersNamedLikeTheMarker(t *testing.T) {
	inst, dir := newInstaller(t)
	_, err := inst.Install(buildZip(t, append(appEntries("foo/"), zipEntry{name: "foo/.installed.json/x", content: "x"})...), "", "", marker())
	require.NoError(t, err)
	require.Equal(t, "foo", readMarker(t, dir, "foo").ID)
}
