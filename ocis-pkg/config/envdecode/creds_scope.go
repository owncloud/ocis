package envdecode

import (
	"log"
	"os"
	"reflect"
	"strings"
)

// NATS JWT credentials use two fields: the path of a .creds file (<prefix>CredsFile)
// and the content of a .creds file (<prefix>Creds). Each field has its own list of
// environment variables, for example "OCIS_NATS_CREDS_FILE;GRAPH_CACHE_CREDS_FILE"
// and "OCIS_NATS_CREDS;GRAPH_CACHE_CREDS". The decoder sets each field on its own,
// so both fields can have a value from a different scope. The same applies to the
// username and the password (<prefix>AuthUsername and <prefix>AuthPassword).
//
// The more specific scope must win. Inside one scope the content wins over the file,
// and the JWT credentials win over the username and the password.
const (
	credsSuffix        = "Creds"
	credsFileSuffix    = "CredsFile"
	authUsernameSuffix = "AuthUsername"
	authPasswordSuffix = "AuthPassword"
)

// resolveCredsScope applies the scope rules to each creds pair of the struct s.
//
//   - It clears the creds content when the creds file comes from a more specific scope.
//     Example: OCIS_NATS_CREDS is set globally and GRAPH_CACHE_CREDS_FILE is set for
//     the service. Then the service uses the file.
//   - It clears the creds content and the creds file when the username and the password
//     both have a value and one of them comes from a more specific environment variable.
//     Example: OCIS_NATS_CREDS_FILE is set globally, and GRAPH_CACHE_AUTH_USERNAME and
//     GRAPH_CACHE_AUTH_PASSWORD are set for the service. Then the connection uses the
//     username and the password. The function keeps credentials from a config file or
//     a default, because these credentials have no environment scope to compare.
func resolveCredsScope(s reflect.Value) {
	t := s.Type()
	for i := 0; i < t.NumField(); i++ {
		credsField := t.Field(i)
		if !credsField.IsExported() || credsField.Type.Kind() != reflect.String || !strings.HasSuffix(credsField.Name, credsSuffix) {
			continue
		}
		prefix := strings.TrimSuffix(credsField.Name, credsSuffix)
		fileField, ok := stringField(t, prefix+credsFileSuffix)
		if !ok {
			// A "...Creds" field always has a sibling "...CredsFile" field; a missing
			// one is a naming bug, so log it instead of silently doing nothing.
			log.Printf("envdecode: %s.%s has no matching %q field; NATS creds precedence is not applied to it", t.Name(), credsField.Name, prefix+credsFileSuffix)
			continue
		}

		creds := s.FieldByIndex(credsField.Index)
		file := s.FieldByIndex(fileField.Index)
		if creds.String() != "" && file.String() != "" &&
			envScope(fileField.Tag.Get("env")) > envScope(credsField.Tag.Get("env")) {
			creds.SetString("")
		}

		credsScope := max(valueScope(creds, credsField), valueScope(file, fileField))
		if credsScope >= 0 && authScope(s, prefix) > credsScope {
			creds.SetString("")
			file.SetString("")
		}

		if creds.String() == "" && file.String() == "" {
			useSharedAuth(s, prefix)
		}
	}

	// Some NATS clients have a username and a password, but no creds fields.
	// Example: the Store struct in services/llm/pkg/config/config.go.
	for i := range t.NumField() {
		userField := t.Field(i)
		if !userField.IsExported() || userField.Type.Kind() != reflect.String || !strings.HasSuffix(userField.Name, authUsernameSuffix) {
			continue
		}
		prefix := strings.TrimSuffix(userField.Name, authUsernameSuffix)
		if _, ok := stringField(t, prefix+credsSuffix); ok {
			continue // the loop above handles this pair
		}
		useSharedAuth(s, prefix)
	}
}

// The embedded nats service requires one username and one password from all its
// clients. These variables give the same credentials to all NATS clients.
const (
	SharedAuthUsernameEnv = "OCIS_NATS_AUTH_USERNAME"
	SharedAuthPasswordEnv = "OCIS_NATS_AUTH_PASSWORD" //nolint:gosec // G101: the name of an environment variable, not a credential
)

// useSharedAuth sets the username and the password with the given prefix to the
// values of OCIS_NATS_AUTH_USERNAME and OCIS_NATS_AUTH_PASSWORD. It does this only
// when the username and the password are both empty, and when both variables have
// a value. The caller makes sure that the creds content and the creds file are
// empty. So all other NATS credentials win over the shared credentials, also the
// credentials from a config file.
func useSharedAuth(s reflect.Value, prefix string) {
	userField, ok := stringField(s.Type(), prefix+authUsernameSuffix)
	if !ok {
		return
	}
	passField, ok := stringField(s.Type(), prefix+authPasswordSuffix)
	if !ok {
		return
	}
	user := s.FieldByIndex(userField.Index)
	pass := s.FieldByIndex(passField.Index)
	if user.String() != "" || pass.String() != "" {
		return
	}
	sharedUser, sharedPass := os.Getenv(SharedAuthUsernameEnv), os.Getenv(SharedAuthPasswordEnv)
	if sharedUser == "" || sharedPass == "" {
		return
	}
	user.SetString(sharedUser)
	pass.SetString(sharedPass)
}

// authScope returns the scope of the username and the password with the given prefix.
// It returns -1 when the username or the password is empty. A username or a password
// alone cannot authenticate, so it does not replace the JWT credentials. Otherwise
// it returns the more specific scope of the two values.
func authScope(s reflect.Value, prefix string) int {
	scope := -1
	for _, suffix := range []string{authUsernameSuffix, authPasswordSuffix} {
		f, ok := stringField(s.Type(), prefix+suffix)
		if !ok {
			return -1
		}
		v := s.FieldByIndex(f.Index)
		if v.String() == "" {
			return -1
		}
		scope = max(scope, valueScope(v, f))
	}
	return scope
}

// stringField returns the field of t with the given name when it is a string field.
func stringField(t reflect.Type, name string) (reflect.StructField, bool) {
	f, ok := t.FieldByName(name)
	if !ok || f.Type.Kind() != reflect.String {
		return reflect.StructField{}, false
	}
	return f, true
}

// valueScope returns the scope of the value v of the field f. It returns -1 when v is empty.
func valueScope(v reflect.Value, f reflect.StructField) int {
	if v.String() == "" {
		return -1
	}
	return envScope(f.Tag.Get("env"))
}

// envScope returns the position of the last environment variable of the tag that is set.
// A later variable is more specific. It returns -1 when no variable is set, so a value
// from a config file or a default has the lowest scope.
func envScope(tag string) int {
	names := strings.Split(strings.Split(tag, ",")[0], ";")
	scope := -1
	for i, name := range names {
		if name == "" {
			continue
		}
		if _, set := os.LookupEnv(name); set {
			scope = i
		}
	}
	return scope
}
