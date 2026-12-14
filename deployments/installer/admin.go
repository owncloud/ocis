package main

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// oCIS takes the admin password (IDM_ADMIN_PASSWORD) only when it creates
// its user database on the very first start, and Keycloak only when it
// imports the realm. After that, changing ADMIN_PASSWORD has no effect, so
// the installer must not show a password that was never used. It records
// a hash of the password used at that first start in the data folder, next
// to the accounts it belongs to: a new .env or a data folder from an earlier
// installation can then be told apart.

const adminMarkerFile = ".ocis-installer-admin"

// minAdminPassword is the shortest admin password a user may choose.
const minAdminPassword = 8

// checkAdminPassword validates a password the user chose.
func checkAdminPassword(pw string) error {
	if len([]rune(pw)) < minAdminPassword {
		return errors.New("the admin password needs at least 8 characters")
	}
	if strings.TrimSpace(pw) != pw {
		return errors.New("the admin password must not start or end with a space")
	}
	return nil
}

// adminAccountExists reports whether oCIS (or Keycloak) already created the
// admin account in dataRoot, so its password is fixed.
func adminAccountExists(dataRoot string, s *Settings) bool {
	if fileExists(filepath.Join(dataRoot, "ocis-data", "idm", "ocis.boltdb")) {
		return true
	}
	if s.Keycloak {
		if entries, err := os.ReadDir(filepath.Join(dataRoot, "keycloak-postgres")); err == nil && len(entries) > 0 {
			return true
		}
	}
	return false
}

func adminPasswordHash(pw string) string {
	sum := sha256.Sum256([]byte("ocis-installer-admin:" + pw))
	return hex.EncodeToString(sum[:])
}

// adminPasswordKnown reports whether s.AdminPassword is the password the
// admin account has. Called right before oCIS starts: without an account
// yet, the password about to be used is recorded. setupComplete marks an
// installation that started successfully with this .env before the
// installer kept a record.
func adminPasswordKnown(dataRoot string, s *Settings, setupComplete bool) bool {
	marker := filepath.Join(dataRoot, adminMarkerFile)
	want := adminPasswordHash(s.AdminPassword)
	record := func() {
		if err := os.MkdirAll(dataRoot, 0o750); err == nil {
			_ = os.WriteFile(marker, []byte(want+"\n"), 0o600)
		}
	}
	if !adminAccountExists(dataRoot, s) {
		record()
		return true
	}
	b, err := os.ReadFile(marker)
	if err != nil {
		if setupComplete {
			record()
			return true
		}
		return false // accounts from another installation
	}
	return strings.TrimSpace(string(b)) == want
}

const adminPasswordUnknownNote = "This data folder already has an admin account from an earlier installation, so the password in .env (ADMIN_PASSWORD) is not the admin password. Log in with the password of that installation; if it is lost, reset it (see \"Lost the admin password\" in the README)."
