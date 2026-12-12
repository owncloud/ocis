package email

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"

	"golang.org/x/net/html"

	"github.com/owncloud/ocis/v2/services/notifications/pkg/channels"
)

// These tests render the branded example template set shipped in
// deployments/examples/ocis_full and check behaviour, not styling.

const (
	brandedLogoName = "owncloud-logo.png"
	brandedLogoCID  = "cid:" + brandedLogoName
	brandTagline    = "ownCloud - a Kiteworks Company. Open Source. Original. Yours."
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

func sampleVars() map[string]string {
	return map[string]string{
		"ShareSharer":     "Alice Example",
		"ShareFolder":     "Quarterly Report",
		"ShareGrantee":    "Bob Example",
		"ShareLink":       "https://ocis.example.test/f/abc123",
		"SpaceName":       "Research & Development",
		"SpaceGrantee":    "Bob Example",
		"SpaceSharer":     "Alice Example",
		"ExpiredAt":       "2026-12-10 10:00:00",
		"ShareSharerMail": "alice@example.test",
		"ProviderDomain":  "provider.example.test",
		"Token":           "tok-123",
		"DisplayName":     "Bob Example",
	}
}

func renderBranded(t *testing.T, mt MessageTemplate, locale string, vars map[string]string) *channels.Message {
	t.Helper()
	msg, err := RenderEmailTemplate(mt, locale, "en", brandedDir(t), "", vars)
	if err != nil {
		t.Fatalf("render (%s): %v", locale, err)
	}
	return msg
}

func normalizeSpace(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

// visibleText returns the text a reader sees in the HTML body, in order.
func visibleText(t *testing.T, htmlBody string) string {
	t.Helper()
	doc, err := html.Parse(strings.NewReader(htmlBody))
	if err != nil {
		t.Fatal(err)
	}
	var parts []string
	var walk func(n *html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode {
			switch n.Data {
			case "head", "style", "script", "title":
				return
			}
		}
		if n.Type == html.TextNode {
			parts = append(parts, n.Data)
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(doc)
	return normalizeSpace(strings.Join(parts, " "))
}

func TestBrandedTextParity(t *testing.T) {
	tests := []struct {
		name string
		mt   MessageTemplate
	}{
		{"share created, with call to action", ShareCreated},
		{"share expired, multi paragraph", ShareExpired},
		{"space shared", SharedSpace},
		{"science mesh, multi line with details", ScienceMeshInviteTokenGenerated},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			assertParity(t, renderBranded(t, tc.mt, "en", sampleVars()))
		})
	}
	for name, render := range brandedRenderers() {
		t.Run(name+"/de", func(t *testing.T) {
			assertParity(t, render(t, "de", sampleVars()))
		})
	}
}

// assertParity checks that the text and HTML parts say the same thing.
func assertParity(t *testing.T, msg *channels.Message) {
	t.Helper()
	text := strings.ReplaceAll(msg.TextBody, "\n--\n", "\n")
	text = normalizeSpace(strings.ReplaceAll(text, brandTagline, ""))
	page := normalizeSpace(strings.ReplaceAll(visibleText(t, msg.HTMLBody), brandTagline, ""))
	if text != page {
		t.Errorf("text and html parts differ\n text: %q\n html: %q", text, page)
	}
	if !strings.Contains(msg.TextBody, brandTagline) || !strings.Contains(visibleText(t, msg.HTMLBody), brandTagline) {
		t.Errorf("tagline must be in both parts")
	}
}

type renderFunc func(t *testing.T, locale string, vars map[string]string) *channels.Message

// brandedRenderers lists the messages the notifications service can send.
// TestBrandedRenderersCoverTemplates fails when templates.go declares one
// that is missing here.
func brandedRenderers() map[string]renderFunc {
	single := func(mt MessageTemplate) renderFunc {
		return func(t *testing.T, locale string, vars map[string]string) *channels.Message {
			return renderBranded(t, mt, locale, vars)
		}
	}
	return map[string]renderFunc{
		"ShareCreated":                    single(ShareCreated),
		"ShareExpired":                    single(ShareExpired),
		"ShareRemoved":                    single(ShareRemoved),
		"SharedSpace":                     single(SharedSpace),
		"UnsharedSpace":                   single(UnsharedSpace),
		"MembershipExpired":               single(MembershipExpired),
		"ScienceMeshInviteTokenGenerated": single(ScienceMeshInviteTokenGenerated),
		"ScienceMeshInviteTokenGeneratedWithoutShareLink": single(ScienceMeshInviteTokenGeneratedWithoutShareLink),
		"Grouped": func(t *testing.T, locale string, vars map[string]string) *channels.Message {
			mts := []MessageTemplate{ShareCreated, SharedSpace, ShareExpired}
			mtsVars := []map[string]string{vars, vars, vars}
			msg, err := RenderGroupedEmailTemplate(Grouped, vars, locale, "en", brandedDir(t), "", mts, mtsVars)
			if err != nil {
				t.Fatalf("render grouped (%s): %v", locale, err)
			}
			return msg
		},
	}
}

// brandedLocales returns every shipped locale plus English and an unknown one,
// which must fall back to English.
func brandedLocales(t *testing.T) []string {
	t.Helper()
	entries, err := _translationFS.ReadDir("l10n/locale")
	if err != nil {
		t.Fatal(err)
	}
	locales := []string{"en", "xx"}
	for _, e := range entries {
		if e.IsDir() {
			locales = append(locales, e.Name())
		}
	}
	return locales
}

// TestBrandedRenderersCoverTemplates keeps brandedRenderers in step with
// templates.go: every message template declared there must be rendered.
func TestBrandedRenderersCoverTemplates(t *testing.T) {
	file, err := parser.ParseFile(token.NewFileSet(), "templates.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	renderers := brandedRenderers()
	found := 0
	for _, decl := range file.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if !ok {
			continue
		}
		for _, spec := range gen.Specs {
			vs, ok := spec.(*ast.ValueSpec)
			if !ok {
				continue
			}
			for i, v := range vs.Values {
				lit, ok := v.(*ast.CompositeLit)
				if !ok {
					continue
				}
				if id, ok := lit.Type.(*ast.Ident); ok && (id.Name == "MessageTemplate" || id.Name == "GroupedMessageTemplate") {
					found++
					if _, ok := renderers[vs.Names[i].Name]; !ok {
						t.Errorf("%s is declared in templates.go but not rendered by brandedRenderers", vs.Names[i].Name)
					}
				}
			}
		}
	}
	if found == 0 {
		t.Fatal("found no message templates in templates.go")
	}
}

var unresolvedPlaceholder = regexp.MustCompile(`\{[A-Z][A-Za-z]+\}|<no value>|\{\{`)

func TestBrandedEveryMessageInEveryLocale(t *testing.T) {
	for name, render := range brandedRenderers() {
		for _, locale := range brandedLocales(t) {
			t.Run(name+"/"+locale, func(t *testing.T) {
				msg := render(t, locale, sampleVars())
				if strings.TrimSpace(msg.Subject) == "" {
					t.Error("empty subject")
				}
				for part, body := range map[string]string{"html": msg.HTMLBody, "text": msg.TextBody} {
					if m := unresolvedPlaceholder.FindString(body); m != "" {
						t.Errorf("%s body has unresolved placeholder %q", part, m)
					}
				}
				if !strings.Contains(msg.HTMLBody, `src="`+brandedLogoCID+`"`) {
					t.Error("html body does not reference the inline logo")
				}
				if len(msg.AttachInline) != 1 || len(msg.AttachInline[brandedLogoName]) == 0 {
					t.Errorf("want exactly the logo attached inline, got %d attachments", len(msg.AttachInline))
				}
			})
		}
	}
}

// fingerprint describes the element structure of an HTML document: tag names
// and attribute names in document order, ignoring text and attribute values.
// Attribute-less <br> elements are skipped: grouped mails convert newlines to
// <br> after the values are substituted (composer.go newlineToBr), so a newline
// inside a user value legitimately yields a bare, inert line break.
func fingerprint(t *testing.T, htmlBody string) string {
	t.Helper()
	doc, err := html.Parse(strings.NewReader(htmlBody))
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	var walk func(n *html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode {
			keys := make([]string, 0, len(n.Attr))
			for _, a := range n.Attr {
				keys = append(keys, a.Key)
			}
			sort.Strings(keys)
			if n.Data != "br" || len(keys) > 0 {
				out = append(out, n.Data+"["+strings.Join(keys, ",")+"]")
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(doc)
	return strings.Join(out, " ")
}

var activeElements = map[string]bool{
	"script": true, "iframe": true, "object": true, "embed": true, "form": true,
	"input": true, "button": true, "link": true, "base": true,
	"svg": true, "video": true, "audio": true,
}

func TestBrandedHostileInput(t *testing.T) {
	link := sampleVars()["ShareLink"]
	hostile := []struct {
		name  string
		value string
		// shown is what must appear verbatim in the visible text, if anything
		shown string
	}{
		{"script tag", `<script>alert(1)</script>`, `<script>alert(1)</script>`},
		{"attribute breakout", `"><img src=x onerror=alert(1)>`, `"><img src=x onerror=alert(1)>`},
		{"style breakout", `</td></tr></table><style>*{display:none}</style>`, `</td></tr></table><style>*{display:none}</style>`},
		{"line breaks in values", "x\r\nBcc: evil@example.test\r\n\r\n<b>y</b>", ""},
		{"template syntax", `{{ .Greeting }}{{ template "x" }}`, `{{ .Greeting }}{{ template "x" }}`},
		{"placeholder syntax", `{ShareLink}{SpaceName}`, `{ShareLink}{SpaceName}`},
		{"bidi override", "\u202ereversed\u202c", ""},
		{"entities", `&lt;b&gt;&amp;`, `&lt;b&gt;&amp;`},
		{"very long", strings.Repeat("A", 100_000), strings.Repeat("A", 100_000)},
		{"very long unbroken unicode", strings.Repeat("\u00e4", 50_000), strings.Repeat("\u00e4", 50_000)},
	}
	userFields := []string{"ShareSharer", "ShareFolder", "ShareGrantee", "SpaceName", "SpaceGrantee", "SpaceSharer", "DisplayName", "ShareSharerMail"}

	for name, render := range brandedRenderers() {
		baseline := render(t, "en", sampleVars())
		baseFingerprint := fingerprint(t, baseline.HTMLBody)
		for _, h := range hostile {
			t.Run(name+"/"+h.name, func(t *testing.T) {
				vars := sampleVars()
				for _, f := range userFields {
					vars[f] = h.value
				}
				msg := render(t, "en", vars)

				if got := fingerprint(t, msg.HTMLBody); got != baseFingerprint {
					t.Errorf("hostile value changed the document structure\n got:  %s\n want: %s", truncate(got, 400), truncate(baseFingerprint, 400))
				}
				doc, _ := html.Parse(strings.NewReader(msg.HTMLBody))
				var walk func(n *html.Node)
				walk = func(n *html.Node) {
					if n.Type == html.ElementNode {
						if activeElements[n.Data] {
							t.Errorf("active element <%s> present", n.Data)
						}
						for _, a := range n.Attr {
							switch {
							case strings.HasPrefix(strings.ToLower(a.Key), "on"):
								t.Errorf("event handler attribute %s on <%s>", a.Key, n.Data)
							case n.Data == "img" && a.Key == "src" && a.Val != brandedLogoCID:
								t.Errorf("img src %q is not the inline logo", a.Val)
							case n.Data == "a" && a.Key == "href" && a.Val != link:
								t.Errorf("href %q is not the share link", a.Val)
							}
						}
					}
					for c := n.FirstChild; c != nil; c = c.NextSibling {
						walk(c)
					}
				}
				walk(doc)

				if h.shown != "" && !strings.Contains(visibleText(t, msg.HTMLBody), h.shown) {
					t.Errorf("hostile value must be displayed verbatim as inert text, visible text: %q", truncate(visibleText(t, msg.HTMLBody), 300))
				}
			})
		}
	}
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}
