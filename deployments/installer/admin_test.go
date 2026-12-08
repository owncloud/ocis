package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCheckAdminPassword(t *testing.T) {
	for pw, ok := range map[string]bool{"": false, "short": false, "long enough": true, " leading-space": false, "trailing-space ": false, "ünïcödé!": true} {
		if err := checkAdminPassword(pw); (err == nil) != ok {
			t.Errorf("%q: got %v", pw, err)
		}
	}
}

// createAccount makes the data folder look like oCIS created its admin account
func createAccount(t *testing.T, root string) {
	t.Helper()
	db := filepath.Join(root, "ocis-data", "idm", "ocis.boltdb")
	if err := os.MkdirAll(filepath.Dir(db), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(db, nil, 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestAdminPasswordKnown(t *testing.T) {
	s := DefaultSettings()
	s.AdminPassword = "first-password"

	t.Run("new data folder records the password", func(t *testing.T) {
		root := filepath.Join(t.TempDir(), "data")
		if !adminPasswordKnown(root, &s, false) {
			t.Fatal("new installation: password not known")
		}
		createAccount(t, root) // oCIS started
		if !adminPasswordKnown(root, &s, true) {
			t.Error("same password: not known")
		}
		other := s
		other.AdminPassword = "new-env-password"
		if adminPasswordKnown(root, &other, true) {
			t.Error("password of a new .env is shown although oCIS keeps the old one")
		}
	})
	t.Run("data from an earlier installation", func(t *testing.T) {
		root := t.TempDir()
		createAccount(t, root)
		if adminPasswordKnown(root, &s, false) {
			t.Error("password shown for an account the installer did not create")
		}
	})
	t.Run("installation from before the record", func(t *testing.T) {
		root := t.TempDir()
		createAccount(t, root)
		if !adminPasswordKnown(root, &s, true) {
			t.Fatal("completed installation without record: password not known")
		}
		if _, err := os.Stat(filepath.Join(root, adminMarkerFile)); err != nil {
			t.Errorf("no record written: %v", err)
		}
	})
	t.Run("keycloak account", func(t *testing.T) {
		root := t.TempDir()
		kc := s
		kc.Keycloak = true
		if err := os.MkdirAll(filepath.Join(root, "keycloak-postgres", "pgdata"), 0o750); err != nil {
			t.Fatal(err)
		}
		if !adminAccountExists(root, &kc) {
			t.Error("Keycloak database not recognized")
		}
		if adminAccountExists(root, &s) {
			t.Error("Keycloak database counted without Keycloak")
		}
	})
}

func TestWebAdminPassword(t *testing.T) {
	inst := &Installation{Dir: t.TempDir(), Env: ParseEnv(nil), Settings: DefaultSettings()}
	w := NewWebWizard(inst, inst.Settings, ApplyOptions{}, func(string, ...any) {})
	f := formFromSettings(&inst.Settings)
	if f.AdminPassword != "" {
		t.Fatal("form contains the admin password")
	}
	f.Domain = "cloud.example.com"
	f.AdminPassword = "my-own-password"
	s := f.apply(w.getBase())
	if s.AdminPassword != "my-own-password" {
		t.Fatalf("chosen password not used: %q", s.AdminPassword)
	}
	if err := w.checkAdminPassword(f, &s); err != nil {
		t.Errorf("valid password rejected: %v", err)
	}
	f.AdminPassword = "short"
	if err := w.checkAdminPassword(f, &s); err == nil {
		t.Error("short password accepted")
	}
	f.AdminPassword = "my-own-password"
	createAccount(t, resolveDataDir(inst.Dir, &s))
	if err := w.checkAdminPassword(f, &s); err == nil {
		t.Error("password accepted although oCIS already has the account")
	}
	f.AdminPassword = ""
	if err := w.checkAdminPassword(f, &s); err != nil {
		t.Errorf("empty password (generate) rejected: %v", err)
	}
}

func TestTerminalAdminPassword(t *testing.T) {
	inst := &Installation{Dir: t.TempDir(), Env: ParseEnv(nil), Settings: DefaultSettings()}
	var out strings.Builder
	p := NewPrompter(context.Background(), strings.NewReader("short\nchosen-pass1\ntypo-pass1\nchosen-pass1\nchosen-pass1\n"), &out)
	s := inst.Settings
	if err := askAdminPassword(p, inst, &s); err != nil {
		t.Fatal(err)
	}
	if s.AdminPassword != "chosen-pass1" {
		t.Errorf("got %q\n%s", s.AdminPassword, out.String())
	}
	if !strings.Contains(out.String(), "at least 8") || !strings.Contains(out.String(), "differ") {
		t.Errorf("missing hints:\n%s", out.String())
	}
	s = inst.Settings
	p = NewPrompter(context.Background(), strings.NewReader("\n"), &out)
	if err := askAdminPassword(p, inst, &s); err != nil || s.AdminPassword != "" {
		t.Errorf("Enter must leave it to the generator: %q %v", s.AdminPassword, err)
	}
}
