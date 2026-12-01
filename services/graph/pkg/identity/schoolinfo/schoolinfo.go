// Package schoolinfo holds the SchoolInfo type used by identity.Backend.GetSchoolInfo.
//
// It lives in its own leaf package, instead of directly in package identity, so that the
// mockery-generated identity.Backend mock (package identity/mocks) can reference the type
// without importing package identity itself. Package identity's own internal (package identity)
// test files import identity/mocks for the LDAP client mock; if identity/mocks imported identity
// back, that would be an import cycle disallowed for internal test files. identity.SchoolInfo is
// a type alias for schoolinfo.SchoolInfo, so callers outside this package never see the
// difference.
package schoolinfo

// SchoolInfo holds a user's raw userClass directory attribute together with their resolved home
// school.
type SchoolInfo struct {
	// UserClass holds the raw userClass attribute values for the user.
	UserClass []string
	// HomeSchool holds the resolved instance name of the user's home school, or the empty string
	// if it could not be determined.
	HomeSchool string
}
