package apps

import (
	"encoding/json"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/owncloud/ocis/v2/ocis-pkg/log"
	"github.com/owncloud/ocis/v2/services/web/pkg/config"
)

// MaxScanAge is the maximum age of a scan, the modification time of the apps folder
// is not reliable on every filesystem (nfs attribute caching, docker bind mounts).
const MaxScanAge = 30 * time.Second

// MarkerFile is the name of the file that marks an app as installed by the web service.
const MarkerFile = ".installed.json"

// Registry provides the list of external apps and rescans the apps folder
// whenever its modification time changes.
type Registry struct {
	logger     log.Logger
	appsPath   string
	cfg        map[string]config.App
	entrypoint string
	fSystems   []fs.FS

	mu        sync.RWMutex
	now       func() time.Time
	loaded    bool
	mtime     time.Time
	scannedAt time.Time
	apps      []config.ExternalApp
	scans     int
}

// NewRegistry creates a new Registry. appsPath is the folder that is watched for changes,
// fSystems are the filesystems the apps are loaded from (last one wins on conflicts).
func NewRegistry(logger log.Logger, appsPath string, cfg map[string]config.App, entrypoint string, fSystems ...fs.FS) *Registry {
	return &Registry{
		logger:     logger,
		appsPath:   appsPath,
		cfg:        cfg,
		entrypoint: entrypoint,
		fSystems:   fSystems,
		now:        time.Now,
	}
}

// ExternalApps returns the current list of external apps.
func (r *Registry) ExternalApps() []config.ExternalApp {
	mtime := r.dirMtime()

	r.mu.RLock()
	if r.fresh(mtime) {
		defer r.mu.RUnlock()
		return slices.Clone(r.apps)
	}
	r.mu.RUnlock()

	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.fresh(mtime) {
		r.apps = r.scan()
		r.mtime = mtime
		r.scannedAt = r.now()
		r.loaded = true
	}

	return slices.Clone(r.apps)
}

// fresh reports whether the cached list can be used, the caller must hold the lock.
func (r *Registry) fresh(mtime time.Time) bool {
	return r.loaded && r.mtime.Equal(mtime) && r.now().Sub(r.scannedAt) < MaxScanAge
}

// Invalidate forces a rescan on the next call of ExternalApps.
func (r *Registry) Invalidate() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.loaded = false
}

func (r *Registry) dirMtime() time.Time {
	if r.appsPath == "" {
		return time.Time{}
	}
	info, err := os.Stat(r.appsPath)
	if err != nil {
		return time.Time{}
	}
	return info.ModTime()
}

func (r *Registry) scan() []config.ExternalApp {
	r.scans++

	applications := List(r.logger, r.cfg, r.fSystems...)
	externalApps := make([]config.ExternalApp, 0, len(applications))
	for _, application := range applications {
		externalApp := application.ToExternal(r.entrypoint)
		if v := r.installedVersion(application.ID); v != "" {
			externalApp.Path += "?v=" + url.QueryEscape(v)
		}
		externalApps = append(externalApps, externalApp)
	}

	slices.SortFunc(externalApps, func(a, b config.ExternalApp) int {
		return strings.Compare(a.ID, b.ID)
	})

	return externalApps
}

func (r *Registry) installedVersion(id string) string {
	if r.appsPath == "" {
		return ""
	}
	b, err := os.ReadFile(filepath.Join(r.appsPath, id, MarkerFile))
	if err != nil {
		return ""
	}
	var marker struct {
		Version     string    `json:"version"`
		InstalledAt time.Time `json:"installedAt"`
	}
	if err := json.Unmarshal(b, &marker); err != nil {
		return ""
	}
	if marker.Version != "" {
		return marker.Version
	}
	// uploads have no version, the installation time still busts the browser cache on reinstall
	if !marker.InstalledAt.IsZero() {
		return strconv.FormatInt(marker.InstalledAt.Unix(), 10)
	}
	return ""
}
