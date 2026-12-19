package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// fakeExtensionsCheck replaces the GitHub lookups of the extensions check.
func fakeExtensionsCheck(t *testing.T, relErr error, src func(version string) ([]byte, error)) *[]string {
	t.Helper()
	var asked []string
	oldRel, oldSrc := fetchReleases, fetchExtensionsSource
	fetchReleases = func(context.Context) ([]release, error) { return testReleases, relErr }
	fetchExtensionsSource = func(_ context.Context, v string) ([]byte, error) {
		asked = append(asked, v)
		return src(v)
	}
	t.Cleanup(func() { fetchReleases, fetchExtensionsSource = oldRel, oldSrc })
	return &asked
}

func withExtensions(v string) ([]byte, error) {
	return []byte(`InstallEnabled bool ` + "`" + `env:"WEB_EXTENSIONS_INSTALL_ENABLED"` + "`"), nil
}

func withoutExtensions(string) ([]byte, error) {
	return []byte(`AppsPath string ` + "`" + `env:"WEB_ASSET_APPS_PATH"` + "`"), nil
}

func TestExtensionsEnv(t *testing.T) {
	for _, on := range []bool{false, true} {
		s := DefaultSettings()
		s.Extensions = on
		var compose string
		for _, svc := range BuildStack(&s, "ocis").Services {
			if svc.Name == "ocis" {
				for _, kv := range svc.Env {
					if kv.K == extensionsEnvKey {
						compose = kv.V
					}
				}
			}
		}
		s.Runtime = RuntimeBinary
		var binary string
		for _, kv := range binaryEnv(&s, pathsFor(t.TempDir(), &s)) {
			if kv.K == extensionsEnvKey {
				binary = kv.V
			}
		}
		want := ""
		if on {
			want = "true"
		}
		if compose != want || binary != want {
			t.Errorf("extensions %v: docker %q, binary %q, want %q", on, compose, binary, want)
		}
	}
}

func TestExtensionsSettingRoundTrip(t *testing.T) {
	s := DefaultSettings()
	s.Extensions = true
	e := ParseEnv(nil)
	s.SaveTo(e)
	got, err := LoadSettings(e)
	if err != nil || !got.Extensions {
		t.Errorf("EXTENSIONS lost: %v %v", got.Extensions, err)
	}
	f := formFromSettings(&s)
	if !f.Extensions || !f.apply(DefaultSettings(), false).Extensions {
		t.Error("the web form loses the extensions setting")
	}
	f.Extensions = false
	if f.apply(s, true).Extensions {
		t.Error("the web form cannot switch extensions off")
	}
}

func TestStableExtensionsSupport(t *testing.T) {
	cases := []struct {
		name, installed  string
		relErr           error
		src              func(string) ([]byte, error)
		support, version string
		askedFor         string
	}{
		{"supported", "", nil, withExtensions, SupportYes, "8.2.4", "8.2.4"},
		{"not supported", "", nil, withoutExtensions, SupportNo, "8.2.4", "8.2.4"},
		// stable stays on the installed major version
		{"installed major", "7.3.0", nil, withoutExtensions, SupportNo, "7.3.1", "7.3.1"},
		{"no releases", "", errors.New("offline"), withExtensions, SupportUnknown, "", ""},
		{"source missing", "", nil, func(string) ([]byte, error) { return nil, errors.New("HTTP 404") }, SupportUnknown, "8.2.4", "8.2.4"},
		// newer than any stable release: no stable version, apply explains it
		{"no stable version", "9.0.0+be71fb46", nil, withExtensions, SupportSkip, "", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			asked := fakeExtensionsCheck(t, c.relErr, c.src)
			inst := &Installation{Env: ParseEnv(nil)}
			ds := DefaultSettings()
			support, version := inst.stableExtensionsSupport(context.Background(), installState{installed: c.installed}, &ds)
			if support != c.support || version != c.version {
				t.Errorf("got %q %q, want %q %q", support, version, c.support, c.version)
			}
			if got := strings.Join(*asked, ","); got != c.askedFor {
				t.Errorf("checked the source of %q, want %q", got, c.askedFor)
			}
		})
	}
}

func TestExtensionsNote(t *testing.T) {
	const latest = " LATEST"
	for _, support := range []string{SupportYes, SupportSkip} {
		if n := extensionsNote(support, "8.2.4", latest); n != "" {
			t.Errorf("%q: no note expected, got %q", support, n)
		}
	}
	// 'update' stays on the major version: no promise that it brings them
	if n := extensionsNote(SupportNo, "8.2.4", latest); !strings.Contains(n, "8.2.4") || !strings.HasSuffix(n, latest) || strings.Contains(n, "after an update") || !strings.Contains(n, "same major version") {
		t.Errorf("not supported: %q", n)
	}
	if n := extensionsNote(SupportUnknown, "", latest); !strings.Contains(n, "could not check") || !strings.HasSuffix(n, latest) {
		t.Errorf("unknown: %q", n)
	}
}

// runTerminalWizard answers the questions after the features with defaults
// (Enter) and returns the output.
func runTerminalWizard(t *testing.T, s *Settings, basic bool, answers string) string {
	t.Helper()
	inst := &Installation{Dir: t.TempDir(), Env: ParseEnv(nil), Settings: *s}
	var out strings.Builder
	p := NewPrompter(context.Background(), strings.NewReader(answers+strings.Repeat("\n", 30)), &out)
	if err := askMailAndRest(p, inst, s, basic); err != nil {
		t.Fatalf("%v\n%s", err, out.String())
	}
	return out.String()
}

func TestTerminalExtensions(t *testing.T) {
	asked := fakeExtensionsCheck(t, nil, withoutExtensions)

	s := DefaultSettings()
	out := runTerminalWizard(t, &s, false, "y\n")
	if !s.Extensions {
		t.Fatalf("extensions not switched on:\n%s", out)
	}
	note := strings.Index(out, "does not include App Store extensions")
	if note < 0 || note > strings.Index(out, "Which oCIS version?") {
		t.Errorf("the note must come before the version choice:\n%s", out)
	}

	// without Docker only stable is possible
	s = DefaultSettings()
	s.Runtime = RuntimeBinary
	out = runTerminalWizard(t, &s, true, "y\n")
	if !strings.Contains(out, "does not include App Store extensions") || strings.Contains(out, "Choose 'latest'") {
		t.Errorf("without Docker:\n%s", out)
	}

	// no check and no note when extensions are off
	*asked = nil
	s = DefaultSettings()
	out = runTerminalWizard(t, &s, false, "n\n")
	if s.Extensions || len(*asked) > 0 || strings.Contains(out, "App Store extensions") {
		t.Errorf("extensions off: checked %v\n%s", *asked, out)
	}
}

func TestWebExtensionsSupportIsCheckedOnce(t *testing.T) {
	asked := fakeExtensionsCheck(t, nil, withExtensions)
	inst := &Installation{Dir: t.TempDir(), Env: ParseEnv(nil), Settings: DefaultSettings()}
	w := NewWebWizard(inst, inst.Settings, ApplyOptions{}, func(string, ...any) {})
	h := w.Handler()
	for range 2 {
		req := httptest.NewRequest(http.MethodGet, "/api/extensions", nil)
		req.AddCookie(&http.Cookie{Name: cookieName, Value: w.token})
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"support":"yes"`) || !strings.Contains(rec.Body.String(), `"version":"8.2.4"`) {
			t.Fatalf("got %d %s", rec.Code, rec.Body.String())
		}
	}
	if len(*asked) != 1 {
		t.Errorf("checked %d times", len(*asked))
	}
}

func srcWithKeyFor(versions ...string) func(string) ([]byte, error) {
	return func(v string) ([]byte, error) {
		for _, w := range versions {
			if v == w {
				return withExtensions(v)
			}
		}
		return withoutExtensions(v)
	}
}

// wizardNote runs the questions from the extensions on, switching them on.
func wizardNote(t *testing.T, ctx context.Context, inst *Installation) string {
	t.Helper()
	s := inst.Settings
	var out strings.Builder
	p := NewPrompter(ctx, strings.NewReader("y\n"+strings.Repeat("\n", 30)), &out)
	_ = askMailAndRest(p, inst, &s, false) // a cancelled context ends it early
	return out.String()
}

func existingInstall(t *testing.T, installed string, edit func(*Settings)) *Installation {
	t.Helper()
	s := DefaultSettings()
	edit(&s)
	return &Installation{Dir: t.TempDir(), Existing: true, Env: ParseEnv([]byte(installedKey + "=" + installed + "\n")), Settings: s}
}

// the check looks at the version that runs after this run, not the newest one
func TestExtensionsCheckUsesRunningVersion(t *testing.T) {
	// pinned to 8.2.3 (apply keeps it until 'update'), 8.2.4 has extensions
	asked := fakeExtensionsCheck(t, nil, srcWithKeyFor("8.2.4"))
	inst := existingInstall(t, "8.2.3", func(s *Settings) { s.OcisTag = "8.2.3" })
	if out := wizardNote(t, context.Background(), inst); !strings.Contains(out, "stable oCIS 8.2.3 does not include") {
		t.Errorf("pinned 8.2.3, checked %v:\n%s", *asked, out)
	}
	// without Docker the binary's version counts
	*asked = nil
	inst = existingInstall(t, "8.2.4", func(s *Settings) { s.Runtime, s.OcisVersion = RuntimeBinary, "8.2.4" })
	s := inst.Settings
	if support, v := inst.stableExtensionsSupport(context.Background(), inst.state(), &s); support != SupportYes || v != "8.2.4" {
		t.Errorf("binary 8.2.4: %q %q", support, v)
	}
	// a custom image is managed by hand: nothing to tell about stable
	*asked = nil
	inst = existingInstall(t, "", func(s *Settings) { s.OcisImage, s.OcisTag = "registry.example.com/my-ocis", "dev" })
	if out := wizardNote(t, context.Background(), inst); strings.Contains(out, "Note:") || len(*asked) > 0 {
		t.Errorf("custom image, checked %v:\n%s", *asked, out)
	}
	// a development build runs: stable is no option, apply explains why
	inst = existingInstall(t, "9.0.0+be71fb46", func(s *Settings) { s.Channel, s.OcisImage = ChannelLatest, rollingImage })
	if out := wizardNote(t, context.Background(), inst); strings.Contains(out, "Note:") {
		t.Errorf("development build:\n%s", out)
	}
	// 'update' never leaves 8.x, even when a newer major has extensions
	fetchReleases = func(context.Context) ([]release, error) {
		return append([]release{{"10.0.0", false}}, testReleases...), nil
	}
	fetchExtensionsSource = func(_ context.Context, v string) ([]byte, error) { return srcWithKeyFor("10.0.0")(v) }
	inst = existingInstall(t, "8.2.4", func(s *Settings) {})
	if out := wizardNote(t, context.Background(), inst); !strings.Contains(out, "stable oCIS 8.2.4 does not include") || strings.Contains(out, "after an update") {
		t.Errorf("newer major only:\n%s", out)
	}
}

func TestExtensionsCheckCancelled(t *testing.T) {
	fakeExtensionsCheck(t, nil, withExtensions)
	ctx, cancel := context.WithCancel(context.Background())
	fetchReleases = func(context.Context) ([]release, error) { cancel(); return nil, ctx.Err() } // Ctrl+C during the lookup
	inst := &Installation{Dir: t.TempDir(), Env: ParseEnv(nil), Settings: DefaultSettings()}
	if out := wizardNote(t, ctx, inst); strings.Contains(out, "could not check") {
		t.Errorf("cancelled, shown as a network problem:\n%s", out)
	}
}

func TestExtensionsYesNote(t *testing.T) {
	fakeExtensionsCheck(t, nil, withoutExtensions)
	var out strings.Builder
	if err := run(context.Background(), []string{"--dir", t.TempDir(), "--yes", "--no-start", "--skip-checks", "--extensions", "--domain", "ocis.example.lan"}, strings.NewReader(""), &out); err != nil {
		t.Fatal(err)
	}
	o := out.String()
	if !strings.Contains(o, extensionsCheckMsg) || !strings.Contains(o, "does not include") || !strings.Contains(o, "--channel latest") || strings.Contains(o, "below") {
		t.Errorf("--yes has no version question:\n%s", o)
	}
}

func TestReleasesFetchedOncePerRun(t *testing.T) {
	calls := 0
	fakeExtensionsCheck(t, nil, withoutExtensions)
	fetchReleases = func(context.Context) ([]release, error) { calls++; return testReleases, nil }
	inst := &Installation{Dir: t.TempDir(), Env: ParseEnv(nil), Settings: DefaultSettings()}
	out := wizardNote(t, context.Background(), inst)
	if !strings.Contains(out, extensionsCheckMsg) {
		t.Errorf("no message while checking:\n%s", out)
	}
	s := DefaultSettings()
	if err := inst.resolveVersion(context.Background(), &s, DefaultSettings(), func(string, ...any) {}, false); err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Errorf("release list fetched %d times", calls)
	}
}

func TestExtensionsCSP(t *testing.T) {
	s := DefaultSettings()
	if strings.Contains(RenderCSP(&s), "embed.diagrams.net") {
		t.Error("draw.io allowed without extensions")
	}
	s.Extensions = true
	if !strings.Contains(RenderCSP(&s), "  frame-src:\n    - \"'self'\"\n    - \"blob:\"\n    - \"https://embed.diagrams.net/\"\n") {
		t.Errorf("frame-src misses embed.diagrams.net:\n%s", RenderCSP(&s))
	}
}

// the wizard runs again after "Change the settings?" with the earlier answers
func TestExtensionsNoteAfterChoosingLatestBefore(t *testing.T) {
	fakeExtensionsCheck(t, nil, withoutExtensions)
	inst := &Installation{Dir: t.TempDir(), Env: ParseEnv(nil), Settings: DefaultSettings()}
	s := DefaultSettings()
	s.Channel, s.Extensions = ChannelLatest, true // from the first pass
	var out strings.Builder
	// extensions yes, no mail, no edit link, then back to stable
	p := NewPrompter(context.Background(), strings.NewReader("y\n\n\n1\n"+strings.Repeat("\n", 30)), &out)
	_ = askMailAndRest(p, inst, &s, false)
	if s.Channel != ChannelStable || !strings.Contains(out.String(), "does not include") {
		t.Errorf("channel %s, no note:\n%s", s.Channel, out.String())
	}
}

// a finished install changes the wizard's settings while the check runs
func TestWebExtensionsCheckDuringInstall(t *testing.T) {
	fakeExtensionsCheck(t, nil, withExtensions)
	inst := &Installation{Dir: t.TempDir(), Env: ParseEnv(nil), Settings: DefaultSettings()}
	w := NewWebWizard(inst, inst.Settings, ApplyOptions{}, func(string, ...any) {})
	h := w.Handler()
	var wg sync.WaitGroup
	wg.Add(1)
	go func() { // like the end of a successful install
		defer wg.Done()
		w.mu.Lock()
		w.base, w.existing = DefaultSettings(), true
		w.mu.Unlock()
	}()
	req := httptest.NewRequest(http.MethodGet, "/api/extensions", nil)
	req.AddCookie(&http.Cookie{Name: cookieName, Value: w.token})
	h.ServeHTTP(httptest.NewRecorder(), req)
	wg.Wait()
}
