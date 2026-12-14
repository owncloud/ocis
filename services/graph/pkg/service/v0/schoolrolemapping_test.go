package svc

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseSchoolRoleMapping(t *testing.T) {
	tests := []struct {
		name    string
		pairs   []string
		wantLen int
		wantErr bool
	}{
		{name: "empty", pairs: nil, wantLen: 0},
		{name: "valid teacher and student mapping", pairs: []string{"lehrer:teacher", "schueler:student"}, wantLen: 2},
		{name: "invalid pair syntax", pairs: []string{"lehrer"}, wantErr: true},
		{name: "role other than teacher or student", pairs: []string{"lehrer:admin"}, wantErr: true},
		{name: "role capitalization matters", pairs: []string{"lehrer:Teacher"}, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mappings, err := parseSchoolRoleMapping(tt.pairs)
			if tt.wantErr {
				assert.Error(t, err)
				return
			}
			assert.NoError(t, err)
			assert.Len(t, mappings, tt.wantLen)
		})
	}
}

// newTestTranslationPath creates a translation directory structure matching what
// l10n_pkg.Translate expects when given a custom translationPath (ocis-pkg/l10n's
// NewTranslatorFromCommonConfig roots the filesystem directly at translationPath, with no extra
// "locale" subfolder, unlike the embedded catalogue under services/graph/pkg/l10n/locale): a
// <path>/<lang>/LC_MESSAGES/graph.po file, the layout and domain file name used throughout
// services/graph/pkg/l10n/locale/<lang>/LC_MESSAGES/graph.po.
func newTestTranslationPath(t *testing.T, lang string, msgid, msgstr string) string {
	t.Helper()
	dir := t.TempDir()
	messagesDir := filepath.Join(dir, lang, "LC_MESSAGES")
	require.NoError(t, os.MkdirAll(messagesDir, 0o755))
	po := "msgid \"\"\nmsgstr \"\"\n\"Content-Type: text/plain; charset=UTF-8\\n\"\n\nmsgid \"" + msgid + "\"\nmsgstr \"" + msgstr + "\"\n"
	require.NoError(t, os.WriteFile(filepath.Join(messagesDir, "graph.po"), []byte(po), 0o644))
	return dir
}

func TestTranslateSchoolRole(t *testing.T) {
	t.Run("German default language and German caller locale translates the source label", func(t *testing.T) {
		translationPath := newTestTranslationPath(t, "de", "Teacher", "Lehrer")

		got := translateSchoolRole(schoolRoleTeacher, "de", "de", translationPath)
		assert.Equal(t, "Lehrer", got)
	})

	t.Run("empty locale falls back to the default language", func(t *testing.T) {
		translationPath := newTestTranslationPath(t, "de", "Teacher", "Lehrer")

		got := translateSchoolRole(schoolRoleTeacher, "", "de", translationPath)
		assert.Equal(t, "Lehrer", got)
	})

	t.Run("en locale returns the English source label", func(t *testing.T) {
		translationPath := newTestTranslationPath(t, "de", "Teacher", "Lehrer")

		got := translateSchoolRole(schoolRoleTeacher, "en", "de", translationPath)
		assert.Equal(t, "Teacher", got)
	})
}

func TestResolveSchoolRole(t *testing.T) {
	mustMapping := func(pairs ...string) []schoolRoleMapping {
		m, err := parseSchoolRoleMapping(pairs)
		if err != nil {
			t.Fatalf("invalid test mapping: %v", err)
		}
		return m
	}

	tests := []struct {
		name      string
		mapping   []schoolRoleMapping
		userClass []string
		want      schoolRole
	}{
		{
			name:      "exact match",
			mapping:   mustMapping("lehrer:teacher", "schueler:student"),
			userClass: []string{"lehrer"},
			want:      schoolRoleTeacher,
		},
		{
			name:      "regex match",
			mapping:   mustMapping("lehr.*:teacher"),
			userClass: []string{"lehrerin"},
			want:      schoolRoleTeacher,
		},
		{
			name: "first-match-wins ordering",
			// both entries match "schueler" (the second one exactly); the first entry in
			// configured order decides, regardless of userClass order.
			mapping:   mustMapping("sch.*:teacher", "schueler:student"),
			userClass: []string{"schueler"},
			want:      schoolRoleTeacher,
		},
		{
			name: "mapping order wins even when userClass order contradicts it",
			// userClass lists "lehrer" before "schueler", but the mapping order puts the
			// "schueler" entry first, so student wins, not teacher.
			mapping:   mustMapping("schueler:student", "lehrer:teacher"),
			userClass: []string{"lehrer", "schueler"},
			want:      schoolRoleStudent,
		},
		{
			name:      "unmapped values are ignored",
			mapping:   mustMapping("lehrer:teacher"),
			userClass: []string{"hausmeister", "lehrer"},
			want:      schoolRoleTeacher,
		},
		{
			name:      "no entry matches",
			mapping:   mustMapping("lehrer:teacher"),
			userClass: []string{"hausmeister"},
			want:      "",
		},
		{
			name:      "empty mapping",
			mapping:   nil,
			userClass: []string{"lehrer"},
			want:      "",
		},
		{
			name:      "no userClass values",
			mapping:   mustMapping("lehrer:teacher"),
			userClass: nil,
			want:      "",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, resolveSchoolRole(tt.mapping, tt.userClass))
		})
	}
}
