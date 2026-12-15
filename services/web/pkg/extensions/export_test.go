package extensions

// SetMaxUnpackedBytes overrides the unpacked size limit for tests.
func (i *Installer) SetMaxUnpackedBytes(n int64)  { i.maxUnpackedBytes = n }
func (m *Marketplace) SetMaxArchiveBytes(n int64) { m.maxArchiveBytes = n }

// ArchiveError exports archiveError for tests.
var ArchiveError = archiveError
