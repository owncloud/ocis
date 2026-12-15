package extensions

import "errors"

var (
	// ErrInvalidID is returned when the extension id does not match the allowed pattern.
	ErrInvalidID = errors.New("invalid_id")
	// ErrReservedID is returned when the extension id belongs to a built-in or configured app.
	ErrReservedID = errors.New("reserved_id")
	// ErrIDRequired is returned when the id can't be derived from the archive and none was given.
	ErrIDRequired = errors.New("id_required")
	// ErrAlreadyInstalled is returned when an app with the same id already exists.
	ErrAlreadyInstalled = errors.New("already_installed")
	// ErrInvalidArchive is returned when the archive is malformed, unsafe, or not a valid extension.
	ErrInvalidArchive = errors.New("invalid_archive")
	// ErrTooLarge is returned when the archive exceeds one of the size limits.
	ErrTooLarge = errors.New("too_large")
	// ErrNotManaged is returned when an app was not installed by the web service and can't be uninstalled.
	ErrNotManaged = errors.New("not_managed")
	// ErrNotFound is returned when the extension does not exist.
	ErrNotFound = errors.New("not_found")
	// ErrDisabled is returned when managing extensions is disabled by the configuration.
	ErrDisabled = errors.New("disabled")
	// ErrUnknownExtension is returned when the extension or version is not listed in any marketplace.
	ErrUnknownExtension = errors.New("unknown_extension")
	// ErrIncompatibleVersion is returned when the extension requires a newer oCIS version.
	ErrIncompatibleVersion = errors.New("incompatible_version")
	// ErrDownloadFailed is returned when the extension can't be downloaded from the marketplace.
	ErrDownloadFailed = errors.New("download_failed")
	// ErrReadFailed is returned when reading an archive from its source fails.
	ErrReadFailed = errors.New("read_failed")
)
