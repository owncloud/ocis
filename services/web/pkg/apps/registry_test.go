package apps_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/owncloud/ocis/v2/ocis-pkg/log"
	"github.com/owncloud/ocis/v2/services/web/pkg/apps"
)

func writeApp(t *testing.T, dir, id string, files map[string]string) {
	t.Helper()
	if files == nil {
		files = map[string]string{}
	}
	if _, ok := files["manifest.json"]; !ok {
		files["manifest.json"] = `{"entrypoint":"` + id + `.js"}`
	}
	if _, ok := files[id+".js"]; !ok {
		files[id+".js"] = "export default {}"
	}
	for name, content := range files {
		p := filepath.Join(dir, id, name)
		require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o755))
		require.NoError(t, os.WriteFile(p, []byte(content), 0o644))
	}
}

func newRegistry(dir string) *apps.Registry {
	return apps.NewRegistry(log.NopLogger(), dir, nil, "/assets/apps", os.DirFS(dir))
}

func ids(r *apps.Registry) []string {
	var out []string
	for _, a := range r.ExternalApps() {
		out = append(out, a.ID)
	}
	return out
}

func TestRegistry_ListsAppsFromDisk(t *testing.T) {
	dir := t.TempDir()
	writeApp(t, dir, "foo", nil)

	r := newRegistry(dir)
	got := r.ExternalApps()
	require.Len(t, got, 1)
	require.Equal(t, "foo", got[0].ID)
	require.Equal(t, "/assets/apps/foo/foo.js", got[0].Path)
}

func TestRegistry_ReloadsOnDirMtimeChange(t *testing.T) {
	dir := t.TempDir()
	writeApp(t, dir, "foo", nil)

	a, b := newRegistry(dir), newRegistry(dir)
	require.Equal(t, []string{"foo"}, ids(a))
	require.Equal(t, []string{"foo"}, ids(b))

	before, err := os.Stat(dir)
	require.NoError(t, err)
	staging := t.TempDir()
	writeApp(t, staging, "bar", nil)
	require.NoError(t, os.Rename(filepath.Join(staging, "bar"), filepath.Join(dir, "bar")))
	// filesystems with coarse timestamps may not change the mtime for the rename, set a distinct one
	later := before.ModTime().Add(time.Second)
	require.NoError(t, os.Chtimes(dir, later, later))

	require.Equal(t, []string{"bar", "foo"}, ids(a))
	require.Equal(t, []string{"bar", "foo"}, ids(b))
}

func TestRegistry_NoRescanWithoutChange(t *testing.T) {
	dir := t.TempDir()
	writeApp(t, dir, "foo", nil)

	r := newRegistry(dir)
	r.ExternalApps()
	r.ExternalApps()
	require.Equal(t, 1, r.Scans())

	r.Invalidate()
	r.ExternalApps()
	require.Equal(t, 2, r.Scans())
}

func TestRegistry_EntrypointHasVersionQuery(t *testing.T) {
	dir := t.TempDir()
	writeApp(t, dir, "foo", map[string]string{".installed.json": `{"id":"foo","version":"1.2.0"}`})

	got := newRegistry(dir).ExternalApps()
	require.Len(t, got, 1)
	require.True(t, strings.HasSuffix(got[0].Path, "foo.js?v=1.2.0"), got[0].Path)
}

func TestRegistry_SkipsDotDirs(t *testing.T) {
	dir := t.TempDir()
	writeApp(t, dir, "foo", nil)
	writeApp(t, dir, ".tmp-bar-123", map[string]string{"manifest.json": `{"entrypoint":"x.js"}`, "x.js": ""})

	require.Equal(t, []string{"foo"}, ids(newRegistry(dir)))
}

func TestRegistry_EntrypointFallsBackToInstallTime(t *testing.T) {
	dir := t.TempDir()
	writeApp(t, dir, "foo", map[string]string{".installed.json": `{"id":"foo","installedAt":"2026-12-15T10:00:00Z"}`})

	got := newRegistry(dir).ExternalApps()
	require.Len(t, got, 1)
	require.True(t, strings.HasSuffix(got[0].Path, "foo.js?v=1797328800"), got[0].Path)
}

func TestRegistry_RescansAfterMaxAge(t *testing.T) {
	dir := t.TempDir()
	writeApp(t, dir, "foo", nil)

	now := time.Now()
	r := newRegistry(dir)
	r.SetNow(func() time.Time { return now })

	r.ExternalApps()
	r.ExternalApps()
	require.Equal(t, 1, r.Scans())

	// the mtime of the folder is not reliable on every filesystem (nfs attribute caching, docker bind mounts)
	now = now.Add(apps.MaxScanAge + time.Second)
	r.ExternalApps()
	require.Equal(t, 2, r.Scans())
}
