package upload

import "strings"

// WholeFileChecksum returns the normalised "<algorithm> <value>" form of an
// Upload-Checksum header if, and only if, the request body carrying it covers
// the entire upload. The TUS checksum extension defines Upload-Checksum as the
// checksum of the request body, while FinishUpload verifies it against the
// whole file, so the two only agree for a single request that starts at
// offset 0 and carries all declared bytes. For any other request (a partial
// chunk, an unknown Content-Length or a deferred length) it returns false and
// the header must be ignored.
func WholeFileChecksum(header string, offset, contentLength, size int64) (string, bool) {
	if header == "" || offset != 0 || contentLength <= 0 || contentLength != size {
		return "", false
	}
	parts := strings.SplitN(header, " ", 2)
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return "", false
	}
	return strings.ToLower(parts[0]) + " " + parts[1], true
}
