// Package extensions installs and uninstalls web extensions in the apps folder.
package extensions

import (
	"archive/zip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/owncloud/ocis/v2/ocis-pkg/log"
	"github.com/owncloud/ocis/v2/services/web/pkg/apps"
	"github.com/owncloud/ocis/v2/services/web/pkg/config"
)

const (
	// MaxArchiveBytes is the maximum size of an extension archive.
	MaxArchiveBytes int64 = 50 << 20
	// MaxEntries is the maximum number of entries in an extension archive.
	MaxEntries = 1000
	// MaxUnpackedBytes is the maximum total unpacked size of an extension archive.
	MaxUnpackedBytes int64 = 200 << 20

	manifestFile = "manifest.json"
	configFile   = "config.json"
	maxIDLength  = 64

	tmpPrefix   = ".tmp-"
	trashPrefix = ".trash-"

	// StaleFolderAge is the age after which temporary and trash folders are removed,
	// younger ones may belong to an install running on another replica.
	StaleFolderAge = time.Hour
)

var (
	idPattern            = regexp.MustCompile(`^[a-z0-9-]+$`)
	marketplaceIDPattern = regexp.MustCompile(`^[a-z0-9-]+(\.[a-z0-9-]+)*$`)
)

const maxMarketplaceIDLength = 255

// Source describes where an extension was installed from.
type Source string

const (
	// SourceMarketplace marks extensions installed from a marketplace.
	SourceMarketplace Source = "marketplace"
	// SourceUpload marks extensions installed from an uploaded archive.
	SourceUpload Source = "upload"
)

// Marker is the content of the marker file of an installed extension.
type Marker struct {
	ID            string    `json:"id"`
	MarketplaceID string    `json:"marketplaceId,omitempty"`
	Version       string    `json:"version"`
	Source        Source    `json:"source"`
	InstalledAt   time.Time `json:"installedAt"`
	InstalledBy   string    `json:"installedBy"`
}

// ValidateID checks that the id is a valid extension id.
func ValidateID(id string) error {
	if len(id) == 0 || len(id) > maxIDLength || !idPattern.MatchString(id) {
		return ErrInvalidID
	}
	return nil
}

// InstallID returns the id an extension is installed under for a marketplace id.
// Marketplace ids are reverse-DNS like "com.github.owncloud.web-extensions.draw-io",
// apps are installed under the last segment ("draw-io"), the same name the extension uses as folder.
func InstallID(marketplaceID string) (string, error) {
	if len(marketplaceID) > maxMarketplaceIDLength || !marketplaceIDPattern.MatchString(marketplaceID) {
		return "", ErrInvalidID
	}
	id := marketplaceID[strings.LastIndex(marketplaceID, ".")+1:]
	if err := ValidateID(id); err != nil {
		return "", err
	}
	return id, nil
}

var nonIDChars = regexp.MustCompile(`[^a-z0-9-]+`)

// IDFromFilename derives an extension id from an archive file name like "Vim_Nav 1.0.zip" ("vim-nav-1-0").
// It returns an empty string if the name contains nothing usable.
func IDFromFilename(filename string) string {
	name := strings.ToLower(path.Base(strings.ReplaceAll(filename, `\`, "/")))
	name = strings.TrimSuffix(name, ".zip")
	name = strings.Trim(nonIDChars.ReplaceAllString(name, "-"), "-")
	if len(name) > maxIDLength {
		name = strings.TrimRight(name[:maxIDLength], "-")
	}
	if ValidateID(name) != nil {
		return ""
	}
	return name
}

// Installer installs extension archives into the apps folder.
type Installer struct {
	appsPath         string
	reserved         func(id string) bool
	logger           log.Logger
	maxEntries       int
	maxUnpackedBytes int64

	mu    sync.Mutex
	locks map[string]*idLock
}

// idLock serializes operations on one id, refs counts the holder and waiters so it can be removed when unused.
type idLock struct {
	sync.Mutex
	refs int
}

// NewInstaller creates an Installer for the given apps folder,
// reserved reports ids that must never be installed or uninstalled.
func NewInstaller(appsPath string, reserved func(id string) bool, logger log.Logger) *Installer {
	if reserved == nil {
		reserved = func(string) bool { return false }
	}
	return &Installer{
		appsPath:         appsPath,
		reserved:         reserved,
		logger:           logger,
		maxEntries:       MaxEntries,
		maxUnpackedBytes: MaxUnpackedBytes,
		locks:            map[string]*idLock{},
	}
}

func (i *Installer) lock(id string) func() {
	i.mu.Lock()
	l, ok := i.locks[id]
	if !ok {
		l = &idLock{}
		i.locks[id] = l
	}
	l.refs++
	i.mu.Unlock()

	l.Lock()
	return func() {
		l.Unlock()
		i.mu.Lock()
		if l.refs--; l.refs == 0 {
			delete(i.locks, id)
		}
		i.mu.Unlock()
	}
}

// StagingDir returns the folder archives are buffered in, the apps folder,
// so Cleanup also removes archives left behind by an interrupted install.
func (i *Installer) StagingDir() string { return i.appsPath }

// Available reports if an extension can be installed under id, Install checks it again while holding the lock.
func (i *Installer) Available(id string) error {
	if err := ValidateID(id); err != nil {
		return err
	}
	if i.reserved(id) {
		return ErrReservedID
	}
	if _, err := os.Lstat(filepath.Join(i.appsPath, id)); err == nil {
		return ErrAlreadyInstalled
	}
	return nil
}

// genericFolders are build output folders, they don't name the extension they contain.
var genericFolders = map[string]bool{"dist": true, "build": true, "out": true}

// Install unpacks the archive into the apps folder and returns the id of the installed extension.
// An empty id falls back to the single top-level folder of the archive, then to fallbackID.
func (i *Installer) Install(zr *zip.Reader, id, fallbackID string, m Marker) (string, error) {
	files, prefix, folderID, err := i.analyze(zr)
	if err != nil {
		return "", err
	}

	switch {
	case id != "":
	case folderID != "" && (fallbackID == "" || (ValidateID(folderID) == nil && !genericFolders[folderID])):
		id = folderID
	default:
		id = fallbackID
	}
	if id == "" {
		return "", ErrIDRequired
	}
	if err := ValidateID(id); err != nil {
		return "", err
	}
	if i.reserved(id) {
		return "", ErrReservedID
	}

	unlock := i.lock(id)
	defer unlock()

	target := filepath.Join(i.appsPath, id)
	if _, err := os.Lstat(target); err == nil {
		return "", ErrAlreadyInstalled
	}

	if err := os.MkdirAll(i.appsPath, 0o755); err != nil {
		return "", err
	}
	tmp, err := os.MkdirTemp(i.appsPath, tmpPrefix+id+"-")
	if err != nil {
		return "", err
	}
	// MkdirTemp creates the folder for the owner only, apps placed by the administrator are readable by everyone
	if err := os.Chmod(tmp, 0o755); err != nil {
		_ = os.RemoveAll(tmp)
		return "", err
	}
	success := false
	defer func() {
		if !success {
			_ = os.RemoveAll(tmp)
		}
	}()

	if err := i.extract(files, prefix, tmp); err != nil {
		return "", err
	}
	if err := validateManifest(tmp); err != nil {
		return "", err
	}

	m.ID = id
	b, err := json.Marshal(m)
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(filepath.Join(tmp, apps.MarkerFile), b, 0o644); err != nil {
		return "", err
	}

	if err := os.Rename(tmp, target); err != nil {
		if _, statErr := os.Lstat(target); statErr == nil {
			return "", ErrAlreadyInstalled
		}
		return "", err
	}
	success = true
	i.removeLeftovers()

	return id, nil
}

// entryName returns the name of an archive entry with forward slashes,
// Compress-Archive of PowerShell 5.1 writes windows separators.
func entryName(f *zip.File) string {
	return strings.ReplaceAll(f.Name, `\`, "/")
}

// isDir reports if the entry is a folder, Mode only detects folders written with forward slashes.
func isDir(f *zip.File) bool {
	return f.Mode().IsDir() || strings.HasSuffix(entryName(f), "/")
}

// analyze validates all entry names and finds the folder that holds the manifest.
func (i *Installer) analyze(zr *zip.Reader) (files []*zip.File, prefix string, folderID string, err error) {
	topLevel := map[string]struct{}{}
	hasRootManifest := false
	var declared uint64

	for _, f := range zr.File {
		name := entryName(f)
		if strings.HasPrefix(name, "__MACOSX/") || path.Base(name) == ".DS_Store" {
			continue
		}
		if name == "" || strings.HasPrefix(name, "/") {
			return nil, "", "", ErrInvalidArchive
		}
		clean := path.Clean(name)
		if !filepath.IsLocal(clean) || clean != strings.TrimSuffix(name, "/") {
			return nil, "", "", ErrInvalidArchive
		}

		mode := f.Mode()
		if !isDir(f) && !mode.IsRegular() {
			return nil, "", "", ErrInvalidArchive
		}

		declared += f.UncompressedSize64
		if declared > uint64(i.maxUnpackedBytes) {
			return nil, "", "", ErrTooLarge
		}

		if clean == manifestFile {
			hasRootManifest = true
		}
		top, _, _ := strings.Cut(clean, "/")
		topLevel[top] = struct{}{}
		files = append(files, f)
	}

	// macOS metadata is not part of the extension, it doesn't count against the limit
	if len(files) > i.maxEntries {
		return nil, "", "", ErrTooLarge
	}

	if hasRootManifest {
		return files, "", "", nil
	}

	if len(topLevel) == 1 {
		for top := range topLevel {
			for _, f := range files {
				if path.Clean(entryName(f)) == top+"/"+manifestFile {
					return files, top + "/", top, nil
				}
			}
		}
	}

	return nil, "", "", ErrInvalidArchive
}

func (i *Installer) extract(files []*zip.File, prefix, dst string) error {
	remaining := i.maxUnpackedBytes

	for _, f := range files {
		clean := path.Clean(entryName(f))
		// the entry of the top-level folder itself, files with the same name are extracted
		if prefix != "" && clean == strings.TrimSuffix(prefix, "/") {
			continue
		}
		rel := strings.TrimPrefix(clean, prefix)
		if rel == "" || rel == "." {
			continue
		}
		// the marker is always written by the server, entries in a folder of the same name would block it
		if top, _, _ := strings.Cut(rel, "/"); strings.EqualFold(top, apps.MarkerFile) {
			continue
		}

		target := filepath.Join(dst, filepath.FromSlash(rel))
		if isDir(f) {
			if err := os.MkdirAll(target, 0o755); err != nil {
				return archiveError(err)
			}
			continue
		}

		if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
			return archiveError(err)
		}
		n, err := extractFile(f, target, remaining)
		if err != nil {
			return err
		}
		remaining -= n
	}

	return nil
}

// archiveError reports conflicting names in the archive as an invalid archive,
// other errors like a full or read-only apps folder are problems of the server.
func archiveError(err error) error {
	if errors.Is(err, fs.ErrExist) || errors.Is(err, syscall.ENOTDIR) || errors.Is(err, syscall.EISDIR) {
		return errors.Join(ErrInvalidArchive, err)
	}
	return err
}

// createFile creates the files of an extension, tests replace it to simulate write errors.
var createFile = func(name string) (io.WriteCloser, error) {
	return os.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
}

func extractFile(f *zip.File, target string, remaining int64) (int64, error) {
	rc, err := f.Open()
	if err != nil {
		return 0, errors.Join(ErrInvalidArchive, err)
	}
	defer rc.Close()

	out, err := createFile(target)
	if err != nil {
		return 0, archiveError(err)
	}

	// do not trust the declared size, limit what is actually written
	// corrupt entries are invalid archives, write errors like a full apps folder are problems of the server
	n, err := io.Copy(out, io.LimitReader(sourceReader{rc, ErrInvalidArchive}, remaining+1))
	if err != nil {
		_ = out.Close()
		return n, err
	}
	if n > remaining {
		_ = out.Close()
		return n, ErrTooLarge
	}
	// full or quota-limited volumes may only report the failed write when the file is closed
	return n, out.Close()
}

func validateManifest(dir string) error {
	b, err := os.ReadFile(filepath.Join(dir, manifestFile))
	if err != nil {
		return ErrInvalidArchive
	}

	var manifest struct {
		Entrypoint string `json:"entrypoint"`
	}
	if err := json.Unmarshal(b, &manifest); err != nil || manifest.Entrypoint == "" {
		return ErrInvalidArchive
	}

	entrypoint := path.Clean(manifest.Entrypoint)
	if !filepath.IsLocal(entrypoint) {
		return ErrInvalidArchive
	}
	info, err := os.Stat(filepath.Join(dir, filepath.FromSlash(entrypoint)))
	if err != nil || !info.Mode().IsRegular() {
		return ErrInvalidArchive
	}

	// apps with an invalid local config are skipped when the apps are loaded
	if b, err := os.ReadFile(filepath.Join(dir, configFile)); err == nil {
		var c config.App
		if json.Unmarshal(b, &c) != nil {
			return ErrInvalidArchive
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return ErrInvalidArchive
	}

	return nil
}

// Uninstall removes an extension that was installed by the web service.
func (i *Installer) Uninstall(id string) error {
	if err := ValidateID(id); err != nil {
		return err
	}
	if i.reserved(id) {
		return ErrNotManaged
	}

	unlock := i.lock(id)
	defer unlock()

	target := filepath.Join(i.appsPath, id)
	if _, err := os.Lstat(target); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return ErrNotFound
		}
		return err
	}
	m, err := readMarker(target)
	if err != nil {
		// another instance may have removed it in the meantime
		if _, statErr := os.Lstat(target); errors.Is(statErr, fs.ErrNotExist) {
			return ErrNotFound
		}
		return ErrNotManaged
	}
	if m.ID != id {
		return ErrNotManaged
	}

	trash := filepath.Join(i.appsPath, fmt.Sprintf("%s%s-%d", trashPrefix, id, time.Now().UnixNano()))
	if err := os.Rename(target, trash); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return ErrNotFound
		}
		return err
	}

	// a renamed folder keeps the modification time of the install, Cleanup has to see it as new
	now := time.Now()
	_ = os.Chtimes(trash, now, now)
	// the extension is uninstalled, Cleanup removes what is left of the trash folder
	if err := os.RemoveAll(trash); err != nil {
		i.logger.Warn().Err(err).Str("id", id).Str("path", trash).Msg("could not remove the files of the uninstalled extension")
	}
	i.removeLeftovers()
	return nil
}

// removeLeftovers removes stale folders after an operation, so they don't pile up between restarts.
func (i *Installer) removeLeftovers() {
	if err := i.Cleanup(StaleFolderAge); err != nil {
		i.logger.Warn().Err(err).Msg("failed to remove leftovers of interrupted extension installs")
	}
}

// Cleanup removes temporary and trash folders older than maxAge, they are left behind by interrupted installs and uninstalls.
// Younger folders are kept, they may belong to an install running on another instance.
func (i *Installer) Cleanup(maxAge time.Duration) error {
	entries, err := os.ReadDir(i.appsPath)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return err
	}

	var errs []error
	for _, e := range entries {
		if !strings.HasPrefix(e.Name(), tmpPrefix) && !strings.HasPrefix(e.Name(), trashPrefix) {
			continue
		}
		info, err := e.Info()
		if err != nil || time.Since(info.ModTime()) < maxAge {
			continue
		}
		if err := os.RemoveAll(filepath.Join(i.appsPath, e.Name())); err != nil {
			errs = append(errs, err)
		}
	}

	return errors.Join(errs...)
}

// List returns the markers of all extensions installed by the web service.
func (i *Installer) List() ([]Marker, error) {
	entries, err := os.ReadDir(i.appsPath)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return []Marker{}, nil
		}
		return nil, err
	}

	markers := []Marker{}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".") || !e.IsDir() {
			continue
		}
		m, err := readMarker(filepath.Join(i.appsPath, e.Name()))
		if err != nil || m.ID != e.Name() {
			continue
		}
		markers = append(markers, m)
	}

	slices.SortFunc(markers, func(a, b Marker) int { return strings.Compare(a.ID, b.ID) })

	return markers, nil
}

func readMarker(dir string) (Marker, error) {
	b, err := os.ReadFile(filepath.Join(dir, apps.MarkerFile))
	if err != nil {
		return Marker{}, err
	}
	var m Marker
	if err := json.Unmarshal(b, &m); err != nil {
		return Marker{}, err
	}
	return m, nil
}
