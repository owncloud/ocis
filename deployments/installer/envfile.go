package main

import (
	"bytes"
	"strings"
)

// EnvFile is a docker compose .env file that keeps comments, ordering and
// keys it does not know about, so users can safely edit it by hand.
type EnvFile struct {
	lines []string
}

// ParseEnv reads the contents of a .env file.
func ParseEnv(data []byte) *EnvFile {
	text := strings.ReplaceAll(string(data), "\r\n", "\n")
	text = strings.TrimSuffix(text, "\n")
	e := &EnvFile{}
	if text != "" {
		e.lines = strings.Split(text, "\n")
	}
	return e
}

func splitEnvLine(line string) (key, raw string, ok bool) {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" || strings.HasPrefix(trimmed, "#") {
		return "", "", false
	}
	trimmed = strings.TrimPrefix(trimmed, "export ")
	k, v, found := strings.Cut(trimmed, "=")
	if !found {
		return "", "", false
	}
	return strings.TrimSpace(k), strings.TrimSpace(v), true
}

func unquoteEnv(raw string) string {
	if len(raw) >= 2 && raw[0] == '\'' {
		if end := strings.LastIndex(raw, "'"); end > 0 {
			return strings.ReplaceAll(raw[1:end], `\'`, `'`)
		}
	}
	if len(raw) >= 2 && raw[0] == '"' {
		if end := strings.LastIndex(raw, `"`); end > 0 {
			r := strings.NewReplacer(`\"`, `"`, `\\`, `\`, `\$`, `$`, `\n`, "\n")
			return r.Replace(raw[1:end])
		}
	}
	// unquoted: strip inline comments
	if i := strings.Index(raw, " #"); i >= 0 {
		raw = raw[:i]
	}
	return strings.TrimSpace(raw)
}

func quoteEnv(v string) string {
	safe := true
	for _, r := range v {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("._-@:/+,", r)) {
			safe = false
			break
		}
	}
	if safe {
		return v
	}
	// double quotes with every special character escaped: docker compose
	// cannot read a single-quoted value that ends in a backslash
	return `"` + envEscaper.Replace(v) + `"`
}

var envEscaper = strings.NewReplacer(`\`, `\\`, `"`, `\"`, `$`, `\$`, "\n", `\n`)

// Get returns the value of key and whether it is set.
func (e *EnvFile) Get(key string) (string, bool) {
	for _, l := range e.lines {
		if k, raw, ok := splitEnvLine(l); ok && k == key {
			return unquoteEnv(raw), true
		}
	}
	return "", false
}

// Set updates key in place, or appends it with an explanatory comment.
func (e *EnvFile) Set(key, value, comment string) {
	line := key + "=" + quoteEnv(value)
	for i, l := range e.lines {
		if k, _, ok := splitEnvLine(l); ok && k == key {
			e.lines[i] = line
			return
		}
	}
	if comment != "" {
		if len(e.lines) > 0 && strings.TrimSpace(e.lines[len(e.lines)-1]) != "" {
			e.lines = append(e.lines, "")
		}
		for _, c := range strings.Split(comment, "\n") {
			e.lines = append(e.lines, "# "+c)
		}
	}
	e.lines = append(e.lines, line)
}

// Bytes renders the file.
func (e *EnvFile) Bytes() []byte {
	var b bytes.Buffer
	for _, l := range e.lines {
		b.WriteString(l)
		b.WriteByte('\n')
	}
	return b.Bytes()
}
