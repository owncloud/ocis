package email

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

const (
	brandedLogoName = "owncloud-logo.png"
	brandedLogoCID  = "cid:" + brandedLogoName
	// logoSHA256 pins the exact bytes of the shipped logo. Regenerating the
	// logo is a deliberate act that must update this value.
	logoSHA256 = "5ab15fcb0adef5c262b81f5203d03b85a082422039dbbfa1478ea9a62be30ce0"

	maxHTMLTemplateBytes = 6 * 1024
	maxTextTemplateBytes = 512
	maxLogoBytes         = 5 * 1024

	brandTagline = "ownCloud - a Kiteworks Company. Open Source. Original. Yours."
)

// brandedDir returns the absolute path of the shipped example template base
// folder, i.e. the value an operator sets NOTIFICATIONS_EMAIL_TEMPLATE_PATH to.
func brandedDir(t *testing.T) string {
	t.Helper()
	dir, err := filepath.Abs(filepath.Join("..", "..", "..", "..", "deployments", "examples", "ocis_full", "config", "ocis", "notifications"))
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

func readBranded(t *testing.T, rel string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(brandedDir(t), filepath.FromSlash(rel)))
	if err != nil {
		t.Fatalf("shipped template file missing: %v", err)
	}
	return b
}

func TestBrandedLogo(t *testing.T) {
	logo := readBranded(t, "templates/html/img/"+brandedLogoName)

	t.Run("is a PNG that decodes", func(t *testing.T) {
		if !bytes.HasPrefix(logo, []byte("\x89PNG\r\n\x1a\n")) {
			t.Fatalf("missing PNG signature, got % x", logo[:min(8, len(logo))])
		}
		img, err := png.Decode(bytes.NewReader(logo))
		if err != nil {
			t.Fatalf("decode: %v", err)
		}
		// displayed at 180px wide; 2x for high-density screens
		if got := img.Bounds().Dx(); got != 360 {
			t.Errorf("width = %d, want 360", got)
		}
	})

	t.Run("fits the byte budget", func(t *testing.T) {
		if len(logo) > maxLogoBytes {
			t.Errorf("logo is %d bytes, budget is %d", len(logo), maxLogoBytes)
		}
	})

	t.Run("carries no metadata chunks", func(t *testing.T) {
		banned := map[string]bool{"tEXt": true, "iTXt": true, "zTXt": true, "eXIf": true, "tIME": true}
		for off := 8; off+8 <= len(logo); {
			n := int(binary.BigEndian.Uint32(logo[off : off+4]))
			name := string(logo[off+4 : off+8])
			if banned[name] {
				t.Errorf("logo contains metadata chunk %q", name)
			}
			off += 12 + n
		}
	})

	t.Run("matches the pinned hash", func(t *testing.T) {
		sum := sha256.Sum256(logo)
		if got := hex.EncodeToString(sum[:]); got != logoSHA256 {
			t.Errorf("logo sha256 = %s, want %s", got, logoSHA256)
		}
	})

	t.Run("is the only file in img/", func(t *testing.T) {
		// every file in img/ is mailed inline with every message
		entries, err := os.ReadDir(filepath.Join(brandedDir(t), "templates", "html", "img"))
		if err != nil {
			t.Fatal(err)
		}
		if len(entries) != 1 || entries[0].Name() != brandedLogoName {
			names := make([]string, 0, len(entries))
			for _, e := range entries {
				names = append(names, e.Name())
			}
			t.Errorf("img/ must hold exactly %q, has %v", brandedLogoName, names)
		}
	})
}
