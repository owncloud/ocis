package email

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"

	"golang.org/x/net/html"
	"gopkg.in/yaml.v3"

	"github.com/owncloud/ocis/v2/services/notifications/pkg/channels"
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

	t.Run("is the only image mailed from img/", func(t *testing.T) {
		// every png, jpeg and gif in img/ is mailed inline with every message;
		// readImages is the service's own selection, so test exactly that.
		attached, err := readImages(brandedDir(t))
		if err != nil {
			t.Fatal(err)
		}
		if len(attached) != 1 || len(attached[brandedLogoName]) == 0 {
			names := make([]string, 0, len(attached))
			for n := range attached {
				names = append(names, n)
			}
			t.Errorf("only %q may be attached, service would attach %v", brandedLogoName, names)
		}
		// no other visible file either: stray files are clutter in a read-only mount.
		// Dotfiles such as a Finder .DS_Store are never attached and are ignored.
		entries, err := os.ReadDir(filepath.Join(brandedDir(t), "templates", "html", "img"))
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range entries {
			if e.Name() != brandedLogoName && !strings.HasPrefix(e.Name(), ".") {
				t.Errorf("unexpected file %q in img/", e.Name())
			}
		}
	})
}

// brandPalette is the complete set of colours the template may use.
var brandPalette = map[string]bool{
	"#041E42": true, // navy
	"#E56F35": true, // orange
	"#4E85C8": true, // bright blue
	"#FFFFFF": true, // white
	"#55606C": true, // gray
	"#F4F6F9": true, // light background
	"#E2E6ED": true, // border
	"#2E3640": true, // dark label
}

const brandFontStack = "'Source Sans 3','Source Sans Pro',-apple-system,'Segoe UI',Roboto,Helvetica,Arial,sans-serif"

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

func TestBrandedBudgets(t *testing.T) {
	tests := []struct {
		file string
		max  int
	}{
		{"templates/html/email.html.tmpl", maxHTMLTemplateBytes},
		{"templates/text/email.text.tmpl", maxTextTemplateBytes},
	}
	for _, tc := range tests {
		t.Run(tc.file, func(t *testing.T) {
			if got := len(readBranded(t, tc.file)); got > tc.max {
				t.Errorf("%s is %d bytes, budget is %d", tc.file, got, tc.max)
			}
		})
	}
}

var templateField = regexp.MustCompile(`\{\{-?\s*(?:if\s+)?\.(\w+)\s*-?\}\}`)

func TestBrandedStructure(t *testing.T) {
	htmlTpl := string(readBranded(t, "templates/html/email.html.tmpl"))
	textTpl := string(readBranded(t, "templates/text/email.text.tmpl"))

	mustContain := []struct{ name, s string }{
		{"doctype", "<!DOCTYPE html>"},
		{"charset", `<meta charset="utf-8">`},
		{"viewport", `name="viewport"`},
		{"presentation tables", `role="presentation"`},
		{"greeting", "{{ .Greeting }}"},
		{"body", "{{ .MessageBody }}"},
		{"call to action", "{{ .CallToAction }}"},
		{"logo cid with alt and width", `<img src="` + brandedLogoCID + `" alt="ownCloud - a Kiteworks Company" width="180"`},
		{"tagline", brandTagline},
		{"font stack", brandFontStack},
	}
	for _, c := range mustContain {
		t.Run("html has "+c.name, func(t *testing.T) {
			if !strings.Contains(htmlTpl, c.s) {
				t.Errorf("html template lacks %q", c.s)
			}
		})
	}

	mustNotContain := []string{"<div", "display:flex", "display:grid", "position:", "float:", "<span", "<footer", "<p>"}
	for _, s := range mustNotContain {
		t.Run("html has no "+s, func(t *testing.T) {
			if strings.Contains(htmlTpl, s) {
				t.Errorf("html template must be table based, found %q", s)
			}
		})
	}

	t.Run("text has tagline", func(t *testing.T) {
		if !strings.Contains(textTpl, brandTagline) {
			t.Errorf("text template lacks tagline")
		}
	})

	for name, tpl := range map[string]string{"html": htmlTpl, "text": textTpl} {
		t.Run(name+" uses only the three documented fields", func(t *testing.T) {
			allowed := map[string]bool{"Greeting": true, "MessageBody": true, "CallToAction": true}
			found := map[string]bool{}
			for _, m := range templateField.FindAllStringSubmatch(tpl, -1) {
				if !allowed[m[1]] {
					t.Errorf("%s template uses undocumented field .%s", name, m[1])
				}
				found[m[1]] = true
			}
			for f := range allowed {
				if !found[f] {
					t.Errorf("%s template never uses .%s", name, f)
				}
			}
		})
	}

	t.Run("html has a single style rule for the call to action", func(t *testing.T) {
		blocks := regexp.MustCompile(`(?s)<style>(.*?)</style>`).FindAllStringSubmatch(htmlTpl, -1)
		if len(blocks) != 1 {
			t.Fatalf("want exactly one <style> block, got %d", len(blocks))
		}
		if !regexp.MustCompile(`^\s*\.cta a\s*\{[^{}]*\}\s*$`).MatchString(blocks[0][1]) {
			t.Errorf("style block must hold exactly the .cta a rule, got %q", blocks[0][1])
		}
	})
}

var (
	hexColor     = regexp.MustCompile(`#[0-9a-fA-F]{3,8}\b`)
	namedColor   = regexp.MustCompile(`(?i)\b(black|rgb|rgba|hsl|hsla|red|green|blue|gray|grey|navy|orange)\b`)
	fontSizeDecl = regexp.MustCompile(`(?i)font-size\s*:\s*([0-9.]+)\s*([a-z%]*)`)
)

func TestBrandedPalette(t *testing.T) {
	htmlTpl := string(readBranded(t, "templates/html/email.html.tmpl"))

	t.Run("only brand colours", func(t *testing.T) {
		found := hexColor.FindAllString(htmlTpl, -1)
		if len(found) == 0 {
			t.Fatal("no colours declared")
		}
		for _, c := range found {
			if !brandPalette[strings.ToUpper(c)] {
				t.Errorf("colour %s is not in the brand palette", c)
			}
		}
	})

	t.Run("no pure black and no non-hex colours", func(t *testing.T) {
		if m := namedColor.FindString(htmlTpl); m != "" {
			t.Errorf("colour keyword/function %q not allowed, use brand hex values", m)
		}
	})

	t.Run("font sizes are px and at least 14", func(t *testing.T) {
		sizes := fontSizeDecl.FindAllStringSubmatch(htmlTpl, -1)
		if len(sizes) == 0 {
			t.Fatal("no font sizes declared")
		}
		for _, m := range sizes {
			v, _ := strconv.ParseFloat(m[1], 64)
			if m[2] != "px" || v < 14 {
				t.Errorf("font-size %s%s violates the 14px minimum", m[1], m[2])
			}
		}
	})
}

// channelLuminance implements the WCAG 2.x relative luminance channel formula.
func channelLuminance(c uint8) float64 {
	v := float64(c) / 255
	if v <= 0.03928 {
		return v / 12.92
	}
	return math.Pow((v+0.055)/1.055, 2.4)
}

func luminance(hexColor string) float64 {
	n, _ := strconv.ParseUint(strings.TrimPrefix(hexColor, "#"), 16, 32)
	return 0.2126*channelLuminance(uint8(n>>16)) + 0.7152*channelLuminance(uint8(n>>8)) + 0.0722*channelLuminance(uint8(n))
}

func contrast(fg, bg string) float64 {
	a, b := luminance(fg), luminance(bg)
	if a < b {
		a, b = b, a
	}
	return (a + 0.05) / (b + 0.05)
}

func TestContrastHelper(t *testing.T) {
	// Expected values were computed independently with the WCAG 2.x formula.
	// They differ from the ratios printed in the brand guide (which lists 16.1,
	// 13.5 and 4.6): white on bright blue is only 3.81:1, so blue must never
	// carry normal-size text.
	tests := []struct {
		fg, bg string
		want   float64
	}{
		{"#FFFFFF", "#041E42", 16.54},
		{"#041E42", "#F4F6F9", 15.28},
		{"#FFFFFF", "#E56F35", 3.15},
		{"#55606C", "#FFFFFF", 6.41},
		{"#4E85C8", "#FFFFFF", 3.81},
	}
	for _, tc := range tests {
		if got := contrast(tc.fg, tc.bg); math.Abs(got-tc.want) > 0.01 {
			t.Errorf("contrast(%s,%s) = %.2f, want %.2f", tc.fg, tc.bg, got, tc.want)
		}
	}
}

var styleDecl = regexp.MustCompile(`([a-z-]+)\s*:\s*([^;]+)`)

func inlineStyle(n *html.Node) map[string]string {
	out := map[string]string{}
	for _, a := range n.Attr {
		if a.Key != "style" {
			continue
		}
		for _, m := range styleDecl.FindAllStringSubmatch(a.Val, -1) {
			out[strings.ToLower(m[1])] = strings.TrimSpace(m[2])
		}
	}
	return out
}

func hasClass(n *html.Node, class string) bool {
	for _, a := range n.Attr {
		if a.Key == "class" {
			for _, c := range strings.Fields(a.Val) {
				if c == class {
					return true
				}
			}
		}
	}
	return false
}

// TestBrandedContrast renders a real message and checks WCAG AA (4.5:1) for the
// colour pair that actually applies to every visible text node, including the
// link inside the call-to-action which is styled by the <style> rule.
func TestBrandedContrast(t *testing.T) {
	for name, render := range brandedRenderers() {
		for _, locale := range []string{"en", "de"} {
			t.Run(name+"/"+locale, func(t *testing.T) {
				assertContrast(t, render(t, locale, sampleVars()))
			})
		}
	}
}

func assertContrast(t *testing.T, msg *channels.Message) {
	t.Helper()
	doc, err := html.Parse(strings.NewReader(msg.HTMLBody))
	if err != nil {
		t.Fatal(err)
	}
	rule := regexp.MustCompile(`\.cta a\s*\{([^}]*)\}`).FindStringSubmatch(msg.HTMLBody)
	if rule == nil {
		t.Fatal("rendered html has no .cta a rule")
	}
	ctaLink := map[string]string{}
	for _, m := range styleDecl.FindAllStringSubmatch(rule[1], -1) {
		ctaLink[strings.ToLower(m[1])] = strings.TrimSpace(m[2])
	}

	checked := 0
	var walk func(n *html.Node, fg, bg string, inCTA bool)
	walk = func(n *html.Node, fg, bg string, inCTA bool) {
		if n.Type == html.ElementNode {
			switch n.Data {
			case "head", "style", "script", "title":
				return
			}
			st := inlineStyle(n)
			if v, ok := st["color"]; ok {
				fg = strings.ToUpper(v)
			}
			if v, ok := st["background-color"]; ok {
				bg = strings.ToUpper(v)
			}
			if hasClass(n, "cta") {
				inCTA = true
			}
			if n.Data == "a" && inCTA {
				if v, ok := ctaLink["color"]; ok {
					fg = strings.ToUpper(v)
				}
			}
		}
		if n.Type == html.TextNode && strings.TrimSpace(n.Data) != "" {
			checked++
			if fg == "" {
				t.Errorf("text %q has no explicit colour", strings.TrimSpace(n.Data))
			} else if bg == "" {
				t.Errorf("text %q has no explicit background", strings.TrimSpace(n.Data))
			} else if c := contrast(fg, bg); c < 4.5 {
				t.Errorf("text %q: %s on %s is %.2f:1, need 4.5:1", strings.TrimSpace(n.Data), fg, bg, c)
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c, fg, bg, inCTA)
		}
	}
	walk(doc, "", "", false)
	// greeting, body and tagline at minimum; mails without a call to action have no more
	if checked < 3 {
		t.Errorf("only %d text nodes checked, the walk did not reach the visible text", checked)
	}
}

var (
	forbiddenInTemplate = []string{
		"http:", "https:", "//", "url(", "@import", "<link", "<script", "<form", "<iframe", "<object",
		"<embed", "<base", "<input", "<button", "javascript:", "http-equiv", "href=", "<svg", "<video", "<audio",
	}
	eventHandler = regexp.MustCompile(`(?i)\son[a-z]+\s*=`)
	srcAttr      = regexp.MustCompile(`(?i)\ssrc\s*=\s*"([^"]*)"`)
	hiddenTricks = regexp.MustCompile(`(?i)(display\s*:\s*none|visibility\s*:\s*hidden|opacity\s*:\s*0(\.0+)?\b|font-size\s*:\s*0\b|mso-hide|max-height\s*:\s*0|max-width\s*:\s*0|color\s*:\s*transparent|text-indent\s*:\s*-|\bhidden\b|width\s*:\s*0\b|height\s*:\s*0\b)`)
)

func TestBrandedNoExternalResources(t *testing.T) {
	for _, file := range []string{"templates/html/email.html.tmpl", "templates/text/email.text.tmpl"} {
		body := string(readBranded(t, file))
		lower := strings.ToLower(body)
		for _, bad := range forbiddenInTemplate {
			t.Run(file+" has no "+bad, func(t *testing.T) {
				if strings.Contains(lower, bad) {
					t.Errorf("%s must not contain %q (remote URL, link or active content)", file, bad)
				}
			})
		}
		t.Run(file+" has no event handlers", func(t *testing.T) {
			if m := eventHandler.FindString(body); m != "" {
				t.Errorf("event handler attribute %q found", m)
			}
		})
		t.Run(file+" only references the inline logo", func(t *testing.T) {
			for _, m := range srcAttr.FindAllStringSubmatch(body, -1) {
				if m[1] != brandedLogoCID {
					t.Errorf("src %q is not the inline logo", m[1])
				}
			}
		})
	}
}

// TestBrandedLayoutRobustness pins layout choices that were checked against a
// live Mailpit render at desktop and phone width and against Mailpit's
// caniemail based HTML check.
//
//   - The card is fluid (width:100%) with max-width as the cap: a fixed
//     width:600px does not shrink on phones and cuts the mail off.
//   - Long unbroken names must wrap. word-wrap and word-break are inherited,
//     so they are declared once on the card table; overflow-wrap is left out
//     because only a small minority of clients support it and the pair above
//     wraps identically. Fewer declarations of weakly supported properties
//     also score better in Mailpit's check (95% instead of 90%).
//
// Outlook desktop ignores max-width and may stretch the card; that is accepted
// and listed in the docs.
func TestBrandedLayoutRobustness(t *testing.T) {
	body := string(readBranded(t, "templates/html/email.html.tmpl"))

	t.Run("card is fluid with a max-width cap", func(t *testing.T) {
		if !strings.Contains(body, `width="600"`) || !strings.Contains(body, "width:100%;max-width:600px") {
			t.Error(`card table needs width="600" and style width:100%;max-width:600px`)
		}
		if regexp.MustCompile(`(^|[^-])width:600px`).MatchString(body) {
			t.Error("a fixed width:600px overflows on phones")
		}
	})

	t.Run("long words wrap through one inherited declaration on the card table", func(t *testing.T) {
		card := regexp.MustCompile(`<table[^>]*width="600"[^>]*>`).FindString(body)
		if card == "" {
			t.Fatal("card table not found")
		}
		if !strings.Contains(card, "word-wrap:break-word") || !strings.Contains(card, "word-break:break-word") {
			t.Errorf("card table lacks word-wrap:break-word and word-break:break-word: %s", card)
		}
		if n := strings.Count(body, "word-break"); n != 1 {
			t.Errorf("word-break is declared %d times, want once on the card table (it is inherited)", n)
		}
		if strings.Contains(body, "overflow-wrap") {
			t.Error("overflow-wrap is weakly supported and redundant next to word-wrap and word-break")
		}
	})
}

func TestBrandedNothingHidden(t *testing.T) {
	body := string(readBranded(t, "templates/html/email.html.tmpl"))
	if m := hiddenTricks.FindString(body); m != "" {
		t.Errorf("hidden or zero-size content trick %q found; everything must be visible", m)
	}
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

// brandedRenderers lists every message the notifications service can send.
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

var unresolvedPlaceholder = regexp.MustCompile(`\{[A-Z][A-Za-z]+\}|<no value>|\{\{`)

func TestBrandedEveryMessageInEveryLocale(t *testing.T) {
	locales := brandedLocales(t)
	if len(locales) < 20 {
		t.Fatalf("expected the shipped locales to be discovered, got %v", locales)
	}
	for name, render := range brandedRenderers() {
		for _, locale := range locales {
			t.Run(name+"/"+locale, func(t *testing.T) {
				msg := render(t, locale, sampleVars())
				if strings.TrimSpace(msg.Subject) == "" {
					t.Error("empty subject")
				}
				for part, body := range map[string]string{"html": msg.HTMLBody, "text": msg.TextBody} {
					if m := unresolvedPlaceholder.FindString(body); m != "" {
						t.Errorf("%s body has unresolved placeholder %q", part, m)
					}
					if !strings.Contains(body, brandTagline) {
						t.Errorf("%s body lacks the tagline", part)
					}
				}
				if !strings.Contains(msg.HTMLBody, `src="`+brandedLogoCID+`"`) {
					t.Error("html body does not reference the inline logo")
				}
				if len(msg.AttachInline) != 1 || len(msg.AttachInline[brandedLogoName]) == 0 {
					t.Errorf("want exactly the logo attached, got %d attachments", len(msg.AttachInline))
				}
				if len(msg.HTMLBody) > 4*maxHTMLTemplateBytes {
					t.Errorf("rendered html is %d bytes", len(msg.HTMLBody))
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
		{"CRLF header injection", "x\r\nBcc: evil@example.test\r\n\r\n<b>y</b>", ""},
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
				if got, max := len(msg.HTMLBody), len(baseline.HTMLBody)+12*len(h.value); got > max {
					t.Errorf("rendered html grew to %d bytes, limit %d", got, max)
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

func exampleDir(t *testing.T) string {
	t.Helper()
	return filepath.Dir(filepath.Dir(filepath.Dir(brandedDir(t))))
}

func TestBrandedComposeOverlay(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join(exampleDir(t), "notifications_branded_template.yml"))
	if err != nil {
		t.Fatalf("overlay missing: %v", err)
	}
	var overlay struct {
		Services map[string]struct {
			Environment map[string]string `yaml:"environment"`
			Volumes     []string          `yaml:"volumes"`
		} `yaml:"services"`
	}
	if err := yaml.Unmarshal(raw, &overlay); err != nil {
		t.Fatalf("overlay is not valid yaml: %v", err)
	}

	t.Run("only touches the ocis service", func(t *testing.T) {
		if len(overlay.Services) != 1 {
			t.Fatalf("want exactly the ocis service, got %d services", len(overlay.Services))
		}
		if _, ok := overlay.Services["ocis"]; !ok {
			t.Fatal("overlay does not configure the ocis service")
		}
	})

	oc := overlay.Services["ocis"]

	t.Run("points the notifications service at the mounted folder", func(t *testing.T) {
		if len(oc.Environment) != 1 {
			t.Errorf("want exactly one environment variable, got %v", oc.Environment)
		}
		if got := oc.Environment["NOTIFICATIONS_EMAIL_TEMPLATE_PATH"]; got != "/etc/ocis-notifications" {
			t.Errorf("NOTIFICATIONS_EMAIL_TEMPLATE_PATH = %q", got)
		}
	})

	t.Run("does not nest the mount inside the /etc/ocis config bind mount", func(t *testing.T) {
		// Docker can fail to create nested mountpoints inside a freshly created
		// host directory (see ocis-data-init in ocis.yml), so mount elsewhere.
		for _, v := range oc.Volumes {
			parts := strings.Split(v, ":")
			if len(parts) < 2 {
				t.Errorf("volume %q is not a host:container mapping", v)
				continue
			}
			target := parts[1]
			if target == "/etc/ocis" || strings.HasPrefix(target, "/etc/ocis/") {
				t.Errorf("mount target %q is nested inside /etc/ocis", target)
			}
		}
	})

	t.Run("mounts the template folder read-only", func(t *testing.T) {
		want := "./config/ocis/notifications:/etc/ocis-notifications:ro"
		if len(oc.Volumes) != 1 || oc.Volumes[0] != want {
			t.Errorf("volumes = %v, want [%s]", oc.Volumes, want)
		}
		src := filepath.Join(exampleDir(t), "config", "ocis", "notifications", "templates", "html", "email.html.tmpl")
		if _, err := os.Stat(src); err != nil {
			t.Errorf("mount source is missing the html template: %v", err)
		}
	})

	t.Run("is opt-in through .env", func(t *testing.T) {
		env, err := os.ReadFile(filepath.Join(exampleDir(t), ".env"))
		if err != nil {
			t.Fatal(err)
		}
		lines := strings.Split(string(env), "\n")
		var enabled, compose bool
		for _, l := range lines {
			if strings.HasPrefix(l, "BRANDED_EMAIL=") {
				enabled = true
			}
			if strings.HasPrefix(l, "COMPOSE_FILE=") && strings.Contains(l, "${BRANDED_EMAIL:-}") {
				compose = true
			}
		}
		if enabled {
			t.Error("BRANDED_EMAIL must be commented out by default")
		}
		if !strings.Contains(string(env), "#BRANDED_EMAIL=:notifications_branded_template.yml") {
			t.Error(".env lacks the commented #BRANDED_EMAIL=:notifications_branded_template.yml hint")
		}
		if !compose {
			t.Error("COMPOSE_FILE does not include ${BRANDED_EMAIL:-}")
		}
	})
}
