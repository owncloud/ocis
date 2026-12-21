package extensions

import (
	"io"
	"net/http"
	"os"
)

// SetMaxUnpackedBytes overrides the unpacked size limit for tests.
func (i *Installer) SetMaxUnpackedBytes(n int64)  { i.maxUnpackedBytes = n }
func (m *Marketplace) SetMaxArchiveBytes(n int64) { m.maxArchiveBytes = n }

// ArchiveError exports archiveError for tests.
var ArchiveError = archiveError

// SetCreateFile replaces the function that creates extension files and returns a function restoring it.
func SetCreateFile(fn func(name string) (io.WriteCloser, error)) func() {
	orig := createFile
	createFile = fn
	return func() { createFile = orig }
}

// MarketplaceVersionFromIndex returns a version with the given download url as if it was listed in the index at indexURL.
func MarketplaceVersionFromIndex(indexURL, downloadURL string) MarketplaceVersion {
	return MarketplaceVersion{URL: downloadURL, indexURL: indexURL}
}

// IsPublic exports isPublic for tests.
var IsPublic = isPublic

// SetCreateTempFile replaces the function that creates the archive buffer and returns a function restoring it.
func SetCreateTempFile(fn func(dir, pattern string) (*os.File, error)) func() {
	orig := createTempFile
	createTempFile = fn
	return func() { createTempFile = orig }
}

// Locks returns the number of per-id locks the installer holds.
func (i *Installer) Locks() int {
	i.mu.Lock()
	defer i.mu.Unlock()
	return len(i.locks)
}

// HostPort exports hostPort for tests.
var HostPort = hostPort

// Client returns the http client of the marketplace.
func (m *Marketplace) Client() *http.Client { return m.client }

// SetMaxEntries overrides the entry limit for tests.
func (i *Installer) SetMaxEntries(n int) { i.maxEntries = n }
