package svc

import (
	"fmt"
	"slices"

	"github.com/owncloud/ocis/v2/ocis-pkg/l10n"
	"github.com/owncloud/ocis/v2/ocis-pkg/rolemapping"
	l10n_pkg "github.com/owncloud/ocis/v2/services/graph/pkg/l10n"
)

// schoolRole is a resolved school role: "teacher" or "student", the only values a
// GRAPH_USER_SEARCH_SCHOOL_ROLE_MAPPING pair may map to. The zero value, "", means no resolved
// school role.
type schoolRole string

const (
	schoolRoleTeacher schoolRole = "teacher"
	schoolRoleStudent schoolRole = "student"
)

// schoolRoleLabels maps every valid schoolRole to its English source label, both marked with
// l10n.Template so they're picked up for translation. German wording ("Lehrer"/"Schüler") is
// supplied through Transifex as a follow-up, not hand-coded here.
var schoolRoleLabels = map[schoolRole]string{
	schoolRoleTeacher: l10n.Template("Teacher"),
	schoolRoleStudent: l10n.Template("Student"),
}

// schoolRoleMapping maps a value to the school role ("teacher" or "student") a user with a
// matching userClass gets, see GRAPH_USER_SEARCH_SCHOOL_ROLE_MAPPING.
type schoolRoleMapping struct {
	value      rolemapping.Matcher
	schoolRole schoolRole
}

// parseSchoolRoleMapping parses the pairs of GRAPH_USER_SEARCH_SCHOOL_ROLE_MAPPING and compiles
// their values once, like parseGuestRoleMapping. The school role of every pair must be "teacher"
// or "student"; anything else is a configuration error.
func parseSchoolRoleMapping(pairs []string) ([]schoolRoleMapping, error) {
	mappings := make([]schoolRoleMapping, 0, len(pairs))
	for _, pair := range pairs {
		value, roleValue, err := rolemapping.ParsePair(pair)
		if err != nil {
			return nil, err
		}
		role := schoolRole(roleValue)
		if _, ok := schoolRoleLabels[role]; !ok {
			return nil, fmt.Errorf("invalid school role mapping '%s', the school role must be '%s' or '%s'", pair, schoolRoleTeacher, schoolRoleStudent)
		}
		mappings = append(mappings, schoolRoleMapping{value: rolemapping.NewMatcher(value), schoolRole: role})
	}
	return mappings, nil
}

// resolveSchoolRole returns the school role ("teacher" or "student") of the first mapping entry
// that matches any of the user's userClass values, evaluating the mapping in configured order. A
// userClass value matching no entry is ignored. It returns "" (no role) if no entry matches, or if
// the mapping is empty.
func resolveSchoolRole(mappings []schoolRoleMapping, userClass []string) schoolRole {
	for _, m := range mappings {
		if slices.ContainsFunc(userClass, m.value.Matches) {
			return m.schoolRole
		}
	}
	return ""
}

// translateSchoolRole returns the locale-specific label for a resolved school role
// ("teacher"/"student"), translated via the graph service's Transifex domain using the given
// default language and translation path (the same OCIS_DEFAULT_LANGUAGE/GRAPH_TRANSLATION_PATH
// values the neighbouring GetRoleDefinitions/space-template translation calls use, see
// g.config.Spaces.DefaultLanguage/TranslationPath). It returns "" for any role with no label,
// including the empty string (no resolved role).
//
// The label is always run through Translate, even when the caller's locale matches
// defaultLanguage: defaultLanguage is only the fallback Translate uses when the requested locale
// has no catalogue, not an indication that the source string is already in that language (the
// source strings are always English).
func translateSchoolRole(role schoolRole, locale, defaultLanguage, translationPath string) string {
	label, ok := schoolRoleLabels[role]
	if !ok {
		return ""
	}
	if defaultLanguage == "" {
		defaultLanguage = "en"
	}
	if locale == "" {
		locale = defaultLanguage
	}
	return l10n_pkg.Translate(label, locale, defaultLanguage, translationPath)
}
