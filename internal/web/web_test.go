package web_test

import (
	"bytes"
	"context"
	"image"
	_ "image/jpeg"
	"image/png"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/mkubasz/agentink/internal/web"
)

const (
	wantAssetCSP    = "default-src 'none'"
	wantStaticCache = "public, max-age=86400"
	appJSPath       = "/assets/app.js"
)

func forbiddenDOMSinks() []string {
	return []string{"innerHTML", "outerHTML", "insertAdjacentHTML", "document.write"}
}

func TestWebHandler_ServesPanelAssetsAndInjectedFonts(t *testing.T) {
	t.Parallel()

	fakeFonts := fstest.MapFS{
		"Vollkorn-Variable.ttf": {Data: []byte("fake-vollkorn-bytes")},
		"Nunito-Variable.ttf":   {Data: []byte("fake-nunito-bytes")},
	}
	h := web.New(fakeFonts)

	// Index HTML
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("GET / = %d, want 200", rec.Code)
	}

	body := rec.Body.String()
	for _, want := range []string{`name="color-scheme" content="light"`, `/assets/theme-init.js`, `/assets/styles.css`, `/assets/app.js`, `id="theme-toggle"`, `id="question-dialog"`, `id="spec-dialog"`} {
		if !strings.Contains(body, want) {
			t.Errorf("index.html missing %q", want)
		}
	}

	if strings.Index(body, `/assets/theme-init.js`) > strings.Index(body, `/assets/styles.css`) {
		t.Errorf("theme-init.js must load before styles.css to prevent FOUC")
	}

	if csp := rec.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "default-src 'self'") {
		t.Errorf("missing strict CSP header: %q", csp)
	}

	// CSS and JS assets
	for _, tc := range []struct {
		path string
		mime string
		csp  string
		cc   string
	}{
		{"/assets/styles.css", "text/css", wantAssetCSP, "no-cache"},
		{"/assets/theme-init.js", "javascript", wantAssetCSP, "no-cache"},
		{appJSPath, "javascript", wantAssetCSP, "no-cache"},
		{"/fonts/Vollkorn-Variable.ttf", "font/ttf", "", wantStaticCache},
		{"/fonts/Nunito-Variable.ttf", "font/ttf", "", wantStaticCache},
	} {
		r := httptest.NewRecorder()
		h.ServeHTTP(r, httptest.NewRequestWithContext(context.Background(), http.MethodGet, tc.path, nil))

		if r.Code != http.StatusOK || !strings.Contains(r.Header().Get("Content-Type"), tc.mime) {
			t.Errorf("GET %s = %d CT=%q, want 200 with %q", tc.path, r.Code, r.Header().Get("Content-Type"), tc.mime)
		}

		if tc.csp != "" && r.Header().Get("Content-Security-Policy") != tc.csp {
			t.Errorf("GET %s CSP=%q, want %q", tc.path, r.Header().Get("Content-Security-Policy"), tc.csp)
		}

		if r.Header().Get("Cache-Control") != tc.cc {
			t.Errorf("GET %s Cache-Control=%q, want %q", tc.path, r.Header().Get("Cache-Control"), tc.cc)
		}
	}

	// Unknown path -> 404
	r404 := httptest.NewRecorder()
	h.ServeHTTP(r404, httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/assets/nope.js", nil))

	if r404.Code != http.StatusNotFound {
		t.Fatalf("GET /assets/nope.js = %d, want 404", r404.Code)
	}
}

func assertSceneJPEG(t *testing.T, h http.Handler, assetPath string) int {
	t.Helper()

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), http.MethodGet, assetPath, nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("GET %s = %d, want 200", assetPath, rec.Code)
	}

	if ct := rec.Header().Get("Content-Type"); ct != "image/jpeg" {
		t.Errorf("GET %s Content-Type = %q, want image/jpeg", assetPath, ct)
	}

	if cc := rec.Header().Get("Cache-Control"); cc != wantStaticCache {
		t.Errorf("GET %s Cache-Control = %q, want %s", assetPath, cc, wantStaticCache)
	}

	if csp := rec.Header().Get("Content-Security-Policy"); csp != wantAssetCSP {
		t.Errorf("GET %s CSP = %q, want %s", assetPath, csp, wantAssetCSP)
	}

	cfg, format, err := image.DecodeConfig(bytes.NewReader(rec.Body.Bytes()))
	if err != nil || format != "jpeg" || cfg.Width < 800 || cfg.Height < 400 {
		t.Errorf("GET %s invalid JPEG (%dx%d format=%q err=%v)", assetPath, cfg.Width, cfg.Height, format, err)
	}

	return rec.Body.Len()
}

func hasOpaqueInteriorPixel(img image.Image) bool {
	b := img.Bounds()
	for y := b.Min.Y + b.Dy()/4; y < b.Max.Y-b.Dy()/4; y++ {
		for x := b.Min.X + b.Dx()/4; x < b.Max.X-b.Dx()/4; x++ {
			_, _, _, a := img.At(x, y).RGBA()
			if (a >> 8) > 200 {
				return true
			}
		}
	}

	return false
}

func assertSpritePNG(t *testing.T, h http.Handler, assetPath string) int {
	t.Helper()

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), http.MethodGet, assetPath, nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("GET %s = %d, want 200", assetPath, rec.Code)
	}

	if ct := rec.Header().Get("Content-Type"); ct != "image/png" {
		t.Errorf("GET %s Content-Type = %q, want image/png", assetPath, ct)
	}

	if cc := rec.Header().Get("Cache-Control"); cc != wantStaticCache {
		t.Errorf("GET %s Cache-Control = %q, want %s", assetPath, cc, wantStaticCache)
	}

	if csp := rec.Header().Get("Content-Security-Policy"); csp != wantAssetCSP {
		t.Errorf("GET %s CSP = %q, want %s", assetPath, csp, wantAssetCSP)
	}

	img, err := png.Decode(bytes.NewReader(rec.Body.Bytes()))
	if err != nil {
		t.Fatalf("GET %s png.Decode failed: %v", assetPath, err)
	}

	b := img.Bounds()
	if b.Dx() < 64 || b.Dy() < 64 {
		t.Errorf("GET %s too small: %dx%d", assetPath, b.Dx(), b.Dy())
	}

	corners := [][2]int{
		{b.Min.X, b.Min.Y},
		{b.Max.X - 1, b.Min.Y},
		{b.Min.X, b.Max.Y - 1},
		{b.Max.X - 1, b.Max.Y - 1},
	}
	for _, c := range corners {
		_, _, _, a := img.At(c[0], c[1]).RGBA()
		if (a >> 8) != 0 {
			t.Errorf("GET %s corner (%d,%d) alpha = %d, want 0 (transparent background)", assetPath, c[0], c[1], a>>8)
		}
	}

	if !hasOpaqueInteriorPixel(img) {
		t.Errorf("GET %s has no opaque interior pixels (alpha > 200)", assetPath)
	}

	return rec.Body.Len()
}

func TestWebHandler_ServesEmbeddedArtworkAndBudget(t *testing.T) {
	t.Parallel()

	h := web.New(fstest.MapFS{})

	scenes := []string{
		"/assets/img/world-map.jpg",
		"/assets/img/pixel-island-empty.jpg",
		"/assets/img/wood-planks.jpg",
		"/assets/img/scout-terrain.jpg",
	}
	sprites := []string{
		"/assets/sprites/posthouse.png",
		"/assets/sprites/watchtower.png",
		"/assets/sprites/forge.png",
		"/assets/sprites/windmill.png",
		"/assets/sprites/guildboard.png",
		"/assets/sprites/oak.png",
		"/assets/sprites/gate.png",
		"/assets/sprites/library.png",
		"/assets/sprites/garrison.png",
		"/assets/sprites/scout-character.png",
		"/assets/sprites/scout-tent.png",
	}

	var totalBytes int

	for _, p := range scenes {
		totalBytes += assertSceneJPEG(t, h, p)
	}

	for _, p := range sprites {
		totalBytes += assertSpritePNG(t, h, p)
	}

	const maxArtworkBytes = 2 * 1024 * 1024
	if totalBytes >= maxArtworkBytes {
		t.Errorf("combined embedded artwork size = %d bytes, want < %d bytes (2 MB)", totalBytes, maxArtworkBytes)
	}
}

func TestWebHandler_RejectsTraversalAndUnknownAssets(t *testing.T) {
	t.Parallel()

	h := web.New(fstest.MapFS{})

	badPaths := []string{
		"/assets/index.html",
		"/assets/img",
		"/assets/img/",
		"/assets/sprites",
		"/assets/sprites/",
		"/assets/img/%2e%2e/styles.css",
		"/assets/img/%2e%2e/index.html",
		"/assets/%2e%2e/web.go",
		"/assets/./styles.css",
		"/assets//styles.css",
		"/assets/nope.svg",
		"/assets/nope.webp",
	}

	for _, p := range badPaths {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), http.MethodGet, p, nil))

		if rec.Code != http.StatusNotFound {
			t.Errorf("GET %s = %d, want 404", p, rec.Code)
		}
	}
}

func TestWebPackage_NotImportedByCLIBinary(t *testing.T) {
	t.Parallel()

	cmd := exec.CommandContext(context.Background(), "go", "list", "-deps", "../../cmd/ink")

	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go list -deps ../../cmd/ink failed: %v\n%s", err, string(out))
	}

	deps := strings.Fields(string(out))
	if slices.Contains(deps, "github.com/mkubasz/agentink/internal/web") {
		t.Fatalf("cmd/ink must not import internal/web (embedded artwork belongs only in inkd)")
	}
}

func TestWebHandler_IndexHTMLInvariants(t *testing.T) {
	t.Parallel()

	h := web.New(fstest.MapFS{})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("GET / = %d, want 200", rec.Code)
	}

	body := rec.Body.String()

	required := []string{
		`<html lang="en">`,
		`name="color-scheme" content="light"`,
		`<script src="/assets/theme-init.js"></script>`,
		`<link rel="stylesheet" href="/assets/styles.css">`,
		`<script type="module" src="/assets/app.js"></script>`,
		`id="sse-badge"`,
		`id="nav-open-count"`,
		`id="project-filter"`,
		`id="theme-toggle"`,
		`id="refresh-btn"`,
		`id="status-banner"`,
		`id="view-world"`,
		`id="world-nodes"`,
		`id="world-directory"`,
		`id="view-village"`,
		`id="village-stage"`,
		`id="building-inspector"`,
		`id="toggle-build-btn"`,
		`id="build-palette-bar"`,
		`id="reset-layout-btn"`,
		`id="view-kanban"`,
		`id="kanban-board"`,
		`id="side-quests-strip"`,
		`id="view-inbox"`,
		`id="inbox-sections"`,
		`id="view-plans"`,
		`id="plans-list"`,
		`id="question-dialog"`,
		`id="q-expand-btn"`,
		`id="q-notes-toggle-btn"`,
		`id="q-workspace"`,
		`id="q-owner-scratch"`,
		`id="q-agent-notes"`,
		`id="spec-dialog"`,
		`id="mission-dialog"`,
		`id="m-prompt"`,
		`id="m-workflow"`,
		`id="m-model"`,
		`id="m-effort"`,
		`id="m-tags"`,
		`id="m-output"`,
		`id="m-copy-btn"`,
		`src="/assets/img/world-map.jpg"`,
	}
	for _, want := range required {
		if !strings.Contains(body, want) {
			t.Errorf("index.html missing required fragment %q", want)
		}
	}

	if strings.Index(body, `/assets/theme-init.js`) > strings.Index(body, `/assets/styles.css`) {
		t.Errorf("theme-init.js must appear before styles.css")
	}

	inlineStyleRE := regexp.MustCompile(`(?i)\sstyle\s*=`)
	if inlineStyleRE.MatchString(body) {
		t.Errorf("index.html contains forbidden inline style attribute (strict CSP violation)")
	}

	inlineEventRE := regexp.MustCompile(`(?i)\son[a-z]+\s*=`)
	if inlineEventRE.MatchString(body) {
		t.Errorf("index.html contains forbidden inline event handler attribute (strict CSP violation)")
	}

	scriptTagRE := regexp.MustCompile(`(?is)<script(?:\s[^>]*)?>(.*?)</script>`)
	for _, m := range scriptTagRE.FindAllStringSubmatch(body, -1) {
		if strings.TrimSpace(m[1]) != "" {
			t.Errorf("index.html contains forbidden inline script body (strict CSP violation): %q", m[1])
		}
	}
}

func TestWebHandler_StylesCSPSafeAndTokens(t *testing.T) {
	t.Parallel()

	h := web.New(fstest.MapFS{})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/assets/styles.css", nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("GET /assets/styles.css = %d, want 200", rec.Code)
	}

	css := rec.Body.String()

	required := []string{
		`[hidden]`,
		`display: none !important`,
		`#f8f3e6`,
		`#15180f`,
		`prefers-reduced-motion`,
		`:focus-visible`,
		`dialog.sheet-dialog[open]`,
		`overscroll-behavior: contain`,
		`.world-settlement`,
		`.world-directory`,
		`.iso-board-wrap`,
		`.settlers-hud`,
		`.settlers-overhead`,
		`.quest-board-planks`,
		`/assets/img/wood-planks.jpg`,
		`.side-quests-strip`,
		`.mission-output`,
		`.question-workspace`,
		`.question-brief-pane`,
		`.question-side-pane`,
		`.question-notes-panel`,
		`.notes-lined`,
	}
	for _, want := range required {
		if !strings.Contains(css, want) {
			t.Errorf("styles.css missing required token/rule %q", want)
		}
	}

	extURLRE := regexp.MustCompile(`(?i)https?://`)
	if extURLRE.MatchString(css) {
		t.Errorf("styles.css must not reference external http(s):// URLs")
	}

	assetURLRE := regexp.MustCompile(`url\(["']?(/assets/[^)"']+)["']?\)`)

	matches := assetURLRE.FindAllStringSubmatch(css, -1)
	if len(matches) == 0 {
		t.Errorf("styles.css should reference embedded /assets/ artwork")
	}

	for _, m := range matches {
		assetPath := m[1]
		r := httptest.NewRecorder()
		h.ServeHTTP(r, httptest.NewRequestWithContext(context.Background(), http.MethodGet, assetPath, nil))

		if r.Code != http.StatusOK {
			t.Errorf("styles.css references %s which returned %d, want 200", assetPath, r.Code)
		}
	}
}

func appModules() []string {
	return []string{
		appJSPath,
		"/assets/app/workflow-metrics.js",
		"/assets/app/inbox.js",
		"/assets/app/world-map.js",
		"/assets/app/village.js",
		"/assets/app/mission-dialog.js",
		"/assets/app/kanban-plans.js",
		"/assets/app/question-dialog.js",
		"/assets/app/spec-dialog.js",
		"/assets/app/spec-checks.js",
		"/assets/app/orders.js",
		"/assets/app/orders-improve.js",
		"/assets/app/orders-improve-map.js",
		"/assets/settings/improve.js",
		"/assets/app/mission-review.js",
		"/assets/app/mission-waiting.js",
	}
}

// getJavaScriptAsset fetches p and fails the test unless it is served as JavaScript with status 200.
func getJavaScriptAsset(t *testing.T, h http.Handler, p string) *httptest.ResponseRecorder {
	t.Helper()

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), http.MethodGet, p, nil))

	if rec.Code != http.StatusOK || !strings.Contains(rec.Header().Get("Content-Type"), "javascript") {
		t.Fatalf("GET %s = %d CT=%q, want 200 javascript", p, rec.Code, rec.Header().Get("Content-Type"))
	}

	return rec
}

func loadAppBundleJS(t *testing.T, h http.Handler) string {
	t.Helper()

	var b strings.Builder

	for _, p := range appModules() {
		rec := getJavaScriptAsset(t, h, p)

		if csp := rec.Header().Get("Content-Security-Policy"); csp != wantAssetCSP {
			t.Errorf("GET %s CSP = %q, want %q", p, csp, wantAssetCSP)
		}

		b.WriteString(rec.Body.String())
		b.WriteByte('\n')
	}

	return b.String()
}

func TestWebHandler_AppJSSafetyInvariants(t *testing.T) {
	t.Parallel()

	h := web.New(fstest.MapFS{})
	js := loadAppBundleJS(t, h)

	forbidden := append(forbiddenDOMSinks(), ".cssText")
	for _, bad := range forbidden {
		if strings.Contains(js, bad) {
			t.Errorf("app modules contain forbidden DOM/CSP sink %q", bad)
		}
	}

	setAttrStyleRE := regexp.MustCompile(`setAttribute\(\s*['"]style['"]`)
	if setAttrStyleRE.MatchString(js) {
		t.Errorf("app modules must not call setAttribute('style', ...) under strict CSP")
	}

	stringStylePropRE := regexp.MustCompile(`\bstyle\s*:\s*['"` + "`" + `]`)
	if stringStylePropRE.MatchString(js) {
		t.Errorf("app modules must not pass string style attributes; use CSSOM style objects only")
	}

	required := []string{
		"DEFAULT_WORKFLOW",
		"worldSpecs",
		"worldPendingInbox",
		"shellQuote",
		"Object.assign(node.style",
		"VILLAGE_LAYOUT_PREFIX",
		"QUESTION_EXPANDED_KEY",
		"QUESTION_NOTE_PREFIX",
		"renderQuestionAgentNotes",
		"/assets/img/pixel-island-empty.jpg",
		"garrison",
	}
	for _, want := range required {
		if !strings.Contains(js, want) {
			t.Errorf("app modules missing required INK-6 architecture piece %q", want)
		}
	}

	// Every static /assets/{img,sprites}/... path referenced in app modules must resolve 200.
	assetRefRE := regexp.MustCompile(`/assets/(?:img|sprites)/[a-z0-9._-]+\.(?:png|jpg|jpeg)`)

	refs := assetRefRE.FindAllString(js, -1)
	if len(refs) == 0 {
		t.Errorf("app modules should reference embedded /assets/img or /assets/sprites paths")
	}

	for _, assetPath := range refs {
		r := httptest.NewRecorder()
		h.ServeHTTP(r, httptest.NewRequestWithContext(context.Background(), http.MethodGet, assetPath, nil))

		if r.Code != http.StatusOK {
			t.Errorf("app modules reference %s which returned %d, want 200", assetPath, r.Code)
		}
	}
}

func TestWebHandler_INK4UIInvariants(t *testing.T) {
	t.Parallel()

	h := web.New(fstest.MapFS{})

	getBody := func(p string) string {
		t.Helper()

		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), http.MethodGet, p, nil))

		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s = %d, want 200", p, rec.Code)
		}

		return rec.Body.String()
	}

	html := getBody("/")
	for _, want := range []string{
		`id="m-profile"`,
		`id="m-launch-banner"`,
		`id="m-skills-preview"`,
		`id="m-launch-btn"`,
		`id="m-missions-list"`,
		`id="q-round-bar"`,
		`id="q-round-prev-btn"`,
		`id="q-round-next-btn"`,
		`id="q-round-summary-btn"`,
		`id="q-round-summary"`,
		`id="q-dirty-warning"`,
	} {
		if !strings.Contains(html, want) {
			t.Errorf("index.html missing INK-4 element %q", want)
		}
	}

	js := loadAppBundleJS(t, h)
	for _, want := range []string{
		"workflowsByProject",
		"scheduleRefresh",
		"/missions/preview",
		"/v1/questions/confirm-batch",
		"ROUND_DRAFTS_KEY",
		"village-agent-avatars",
		"syncQuestionDirtyGuard",
		"renderRoundSummaryPanel",
	} {
		if !strings.Contains(js, want) {
			t.Errorf("app modules missing INK-4 symbol %q", want)
		}
	}
}

func TestDesignDoc_SplitsEinkAndBrowserPanelRules(t *testing.T) {
	t.Parallel()

	raw, err := os.ReadFile(filepath.Join("..", "..", "DESIGN.md"))
	if err != nil {
		t.Fatalf("read DESIGN.md: %v", err)
	}

	doc := string(raw)

	for _, want := range []string{
		"## Browser Panel Rules (`internal/web/`)",
		"## Typst Page Implementation (`internal/pages/domain/templates/`)",
		"internal/pages/",
		"World Map",
		"Project Village",
		"Quest Board",
		"Garrison",
		"CSSOM",
		"#f8f3e6",
		"#15180f",
	} {
		if !strings.Contains(doc, want) {
			t.Errorf("DESIGN.md missing required surface-split clause %q", want)
		}
	}
}

func TestWebHandler_ScoutAndPixiJSInvariants(t *testing.T) {
	t.Parallel()

	h := web.New(fstest.MapFS{})

	getBody := func(p string) string {
		t.Helper()

		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), http.MethodGet, p, nil))

		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s = %d, want 200", p, rec.Code)
		}

		return rec.Body.String()
	}

	html := getBody("/")
	for _, want := range []string{
		`data-view="scout"`,
		`id="view-scout"`,
		`id="scout-pixi-stage"`,
		`id="scout-sandbox-panel"`,
		`id="scout-new-dialog"`,
		`id="scout-equipment-dialog"`,
		`id="scout-preview-dialog"`,
		`id="sc-topic"`,
		`id="sc-sandbox-enabled"`,
		`id="sc-marimo-port"`,
		`id="sc-autostart"`,
	} {
		if !strings.Contains(html, want) {
			t.Errorf("index.html missing Scout element %q", want)
		}
	}

	for _, asset := range []string{
		"/assets/scout.js",
		"/assets/scout/plan-report.js",
		"/assets/scout/dialogs.js",
		"/assets/scout/sidebar-panels.js",
		"/assets/scout-map.js",
		"/assets/vendor/pixi.min.js",
	} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), http.MethodGet, asset, nil))

		if rec.Code != http.StatusOK || !strings.Contains(rec.Header().Get("Content-Type"), "javascript") {
			t.Errorf("GET %s = %d CT=%q, want 200 javascript", asset, rec.Code, rec.Header().Get("Content-Type"))
		}
	}

	for _, mod := range []string{
		"/assets/scout.js",
		"/assets/scout/plan-report.js",
		"/assets/scout/dialogs.js",
		"/assets/scout/sidebar-panels.js",
		"/assets/scout-map.js",
	} {
		js := getBody(mod)
		for _, bad := range append(forbiddenDOMSinks(), ".cssText") {
			if strings.Contains(js, bad) {
				t.Errorf("%s contains forbidden DOM/CSP sink %q", mod, bad)
			}
		}
	}
}

func TestWebHandler_ScoutDisclosuresAndMarkdownTables(t *testing.T) {
	t.Parallel()

	h := web.New(fstest.MapFS{})

	getBody := func(p string) string {
		t.Helper()

		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), http.MethodGet, p, nil))

		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s = %d, want 200", p, rec.Code)
		}

		return rec.Body.String()
	}

	scoutJS := getBody("/assets/scout.js") + "\n" + getBody("/assets/scout/plan-report.js")
	for _, want := range []string{
		"SCOUT_PLAN_COLLAPSED_KEY",
		"SCOUT_REPORT_COLLAPSED_KEY",
		"renderSandboxPanel",
		"scout-wp-details",
		"until-found",
	} {
		if !strings.Contains(scoutJS, want) {
			t.Errorf("scout.js missing expected Scout feature %q", want)
		}
	}

	mdJS := getBody("/assets/markdown.js")
	for _, want := range []string{"parseMarkdownTableRow", "md-table-wrap", "md-task-item"} {
		if !strings.Contains(mdJS, want) {
			t.Errorf("markdown.js missing upgraded Markdown feature %q", want)
		}
	}
}

func panelJS(t *testing.T) string {
	t.Helper()

	rec := httptest.NewRecorder()
	web.New(fstest.MapFS{}).ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), http.MethodGet, appJSPath, nil))

	return rec.Body.String()
}

// jsFunc returns the source of one function from a JS module (top-level or 2-space indented).
func jsFunc(t *testing.T, js, name string) string {
	t.Helper()

	start := strings.Index(js, "function "+name+"(")
	if start < 0 {
		t.Fatalf("JS bundle has no function %s", name)
	}

	closeToken := "\n}\n"
	if start >= 2 && js[start-2:start] == "  " {
		closeToken = "\n  }\n"
	}

	body := js[start:]
	if end := strings.Index(body, closeToken); end > 0 {
		body = body[:end]
	}

	return body
}

// G14 (Must not 7, R11): a waiting mission is an Inbox entry with Focus and
// no Withdraw, shown once inbox_at passes, timed by one timer.
func TestWaitingInboxRow(t *testing.T) {
	t.Parallel()

	js := loadAppBundleJS(t, web.New(fstest.MapFS{}))

	row := jsFunc(t, js, "renderWaitingMissions")
	if strings.Contains(strings.ToLower(row), "withdraw") || !strings.Contains(row, "focusMission") {
		t.Error("a waiting mission has Focus and no Withdraw")
	}

	if !strings.Contains(jsFunc(t, js, "isWaitingMission"), "inbox_at") || !strings.Contains(jsFunc(t, js, "renderInbox"), "renderWaitingMissions()") {
		t.Error("the Inbox shows missions whose inbox_at has passed")
	}

	if timer := jsFunc(t, js, "scheduleInboxTimer"); strings.Count(timer, "setTimeout(") != 1 || !strings.Contains(timer, "clearTimeout(") {
		t.Error("one timer, re-armed on the nearest inbox_at")
	}
}

// G13 (Must not 6, R12): MissionStateChanged patches the missions alone and
// never reloads the whole panel; activity records never reach the main stream.
func TestActivityDoesNotTriggerRefreshAll(t *testing.T) {
	t.Parallel()

	js := panelJS(t)

	if !strings.Contains(js, "addEventListener('MissionStateChanged', refreshMissions)") {
		t.Error("MissionStateChanged is handled by refreshMissions")
	}

	if fn := jsFunc(t, js, "refreshMissions"); strings.Contains(fn, "refreshAll") || strings.Contains(fn, "scheduleRefresh") {
		t.Error("refreshMissions must not reload the whole panel")
	}

	if strings.Contains(jsFunc(t, js, "wireSSE"), "'MissionStateChanged',\n") {
		t.Error("MissionStateChanged must not be in the full-refresh list")
	}
}

// R12 (D4): the timeline module is served and wired: its own stream, opened
// with the dialog and closed with it, and "Delete history".
func TestMissionTimelineWired(t *testing.T) {
	t.Parallel()

	h := web.New(fstest.MapFS{})

	get := func(p string) string {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), http.MethodGet, p, nil))

		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s = %d", p, rec.Code)
		}

		return rec.Body.String()
	}

	tl := get("/assets/mission-timeline.js")
	for _, want := range []string{"/activity/stream", "new EventSource(", "closeStream()", "method: 'DELETE'", "showModal()", "hub_stopped", "Hub was down for", "Possible gap", "permissionQuickActions", "waitKeys", "payload: { key: k.key }"} {
		if !strings.Contains(tl, want) {
			t.Errorf("mission-timeline.js missing %q", want)
		}
	}

	for _, bad := range forbiddenDOMSinks() {
		if strings.Contains(tl, bad) {
			t.Errorf("mission-timeline.js uses %s", bad)
		}
	}

	if !strings.Contains(get(appJSPath), "from '/assets/mission-timeline.js'") || !strings.Contains(get("/"), `id="timeline-dialog"`) {
		t.Error("the panel loads the timeline and has its dialog")
	}
}

// G6b (DP6 B, D0b): the expedition panel opens the expedition's timeline
// through the shared timeline module, once the expedition has been launched.
func TestScoutPanelLoadsMissionTimeline(t *testing.T) {
	t.Parallel()

	h := web.New(fstest.MapFS{})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/assets/scout.js", nil))
	scout := rec.Body.String()

	for _, want := range []string{"openTimeline", "openTimeline(exp.id"} {
		if !strings.Contains(scout, want) {
			t.Errorf("scout.js missing %q", want)
		}
	}

	if !strings.Contains(panelJS(t), "openTimeline: (id, heading, metaText) => missionTimeline.open(") {
		t.Error("app.js hands the timeline to the scout controller")
	}
}

// R14: a rescan the hub's spec poller made refreshes the board.
func TestBoardRefreshesOnSpecsRescanned(t *testing.T) {
	t.Parallel()

	rec := httptest.NewRecorder()
	web.New(fstest.MapFS{}).ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), http.MethodGet, appJSPath, nil))

	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "'SpecsRescanned',") {
		t.Fatalf("app.js does not refresh on SpecsRescanned (%d)", rec.Code)
	}
}

func TestWebHandler_MissionsViewAndGlobalDispatchInvariants(t *testing.T) {
	t.Parallel()

	h := web.New(fstest.MapFS{})

	getBody := func(p string) string {
		t.Helper()

		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), http.MethodGet, p, nil))

		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s = %d, want 200", p, rec.Code)
		}

		return rec.Body.String()
	}

	html := getBody("/")
	for _, want := range []string{
		`data-view="missions"`,
		`id="nav-missions-count"`,
		`id="view-missions"`,
		`id="missions-feed"`,
		`id="missions-detail-card"`,
		`id="mtl-list"`,
		`id="mtl-state"`,
		`id="mtl-live"`,
		`id="mission-activity-tools"`,
		`id="m-project"`,
		`id="m-cwd"`,
		`data-missions-kind="scout"`,
	} {
		if !strings.Contains(html, want) {
			t.Errorf("index.html missing Missions view element %q", want)
		}
	}

	missionsJS := getBody("/assets/missions.js")
	for _, bad := range append(forbiddenDOMSinks(), ".cssText") {
		if strings.Contains(missionsJS, bad) {
			t.Errorf("missions.js contains forbidden DOM/CSP sink %q", bad)
		}
	}

	for _, want := range []string{"createTimelineView", "createMissionsController", "normalizeMission", "normalizeExpedition", "setVisible"} {
		if !strings.Contains(missionsJS, want) {
			t.Errorf("missions.js missing expected symbol %q", want)
		}
	}

	appJS := loadAppBundleJS(t, h)
	for _, want := range []string{
		"from '/assets/missions.js'",
		"createMissionsController",
		"'/v1/missions/preview'",
		"'/v1/missions'",
		"case 'missions':",
	} {
		if !strings.Contains(appJS, want) {
			t.Errorf("app modules missing Missions integration %q", want)
		}
	}
}

func TestWebHandler_ChatComposersInMissionsInboxAndTimelineModal(t *testing.T) {
	t.Parallel()

	h := web.New(fstest.MapFS{})

	getBody := func(p string) string {
		t.Helper()

		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), http.MethodGet, p, nil))

		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s = %d, want 200", p, rec.Code)
		}

		return rec.Body.String()
	}

	html := getBody("/")
	for _, want := range []string{
		`id="missions-chat-form"`,
		`id="missions-chat-input"`,
		`id="missions-chat-send"`,
		`id="tl-chat-form"`,
		`id="tl-chat-input"`,
		`id="tl-chat-send"`,
	} {
		if !strings.Contains(html, want) {
			t.Errorf("index.html missing chat element %q", want)
		}
	}

	css := getBody("/assets/styles.css")
	for _, want := range []string{".mission-chat-input", "field-sizing: content", ".inbox-waiting-chat"} {
		if !strings.Contains(css, want) {
			t.Errorf("styles.css missing chat style %q", want)
		}
	}

	for _, asset := range []string{"/assets/mission-timeline.js", "/assets/missions.js", appJSPath, "/assets/scout.js"} {
		body := getBody(asset)
		for _, bad := range append(forbiddenDOMSinks(), ".cssText") {
			if strings.Contains(body, bad) {
				t.Errorf("%s contains forbidden DOM/CSP sink %q", asset, bad)
			}
		}
	}

	tlJS := getBody("/assets/mission-timeline.js")
	for _, want := range []string{"bindImeSafeEnterSubmit", "event.isComposing", "event.keyCode === 229", "Agent reply"} {
		if !strings.Contains(tlJS, want) {
			t.Errorf("mission-timeline.js missing %q", want)
		}
	}

	appJS := loadAppBundleJS(t, h)
	for _, want := range []string{"/input", "inbox-waiting-chat", "submitInboxMissionReply", "replaceInboxContent", "Open in Missions"} {
		if !strings.Contains(appJS, want) {
			t.Errorf("app modules missing Inbox chat symbol %q", want)
		}
	}
}

func TestWebHandler_WorldMapAddCityDialogAndCLIGenerator(t *testing.T) {
	t.Parallel()

	h := web.New(fstest.MapFS{})

	getBody := func(p string) string {
		t.Helper()

		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), http.MethodGet, p, nil))

		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s = %d, want 200", p, rec.Code)
		}

		return rec.Body.String()
	}

	html := getBody("/")
	for _, want := range []string{
		`id="world-add-city-btn"`,
		`id="world-empty-add-city-btn"`,
		`id="add-city-dialog"`,
		`closedby="any"`,
		`id="ac-form"`,
		`id="ac-name"`,
		`id="ac-path"`,
		`id="ac-slug"`,
		`id="ac-type"`,
		`id="ac-orchestrator"`,
		`id="ac-specs-dir"`,
		`id="ac-output"`,
		`id="ac-copy-btn"`,
	} {
		if !strings.Contains(html, want) {
			t.Errorf("index.html missing Add City element %q", want)
		}
	}

	css := getBody("/assets/styles.css")
	for _, want := range []string{".world-add-pin", ".world-add-plus", ".world-add-pin.is-corner", ".world-header-right"} {
		if !strings.Contains(css, want) {
			t.Errorf("styles.css missing Add City style %q", want)
		}
	}

	appJS := loadAppBundleJS(t, h)
	for _, want := range []string{"world-map-add-city-pin", "buildAddCityCommand", "openAddCityDialog", "copyAddCityCommand", "slugifyCityName", "'ink', 'project', 'add'"} {
		if !strings.Contains(appJS, want) {
			t.Errorf("app modules missing Add City symbol %q", want)
		}
	}
}

func TestWebHandler_RichMarkdownJSONViewerCodeMirrorAndAttachments(t *testing.T) {
	t.Parallel()

	h := web.New(fstest.MapFS{})

	getBody := func(p string) string {
		t.Helper()

		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), http.MethodGet, p, nil))

		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s = %d, want 200", p, rec.Code)
		}

		if csp := rec.Header().Get("Content-Security-Policy"); strings.HasPrefix(p, "/assets/") && csp != wantAssetCSP {
			t.Errorf("GET %s CSP = %q, want %q", p, csp, wantAssetCSP)
		}

		return rec.Body.String()
	}

	html := getBody("/")
	for _, want := range []string{
		`id="code-review-dialog"`,
		`id="cr-editor-host"`,
		`id="cr-mode-unified"`,
		`id="cr-mode-split"`,
		`id="cr-send-review-btn"`,
		`id="missions-chat-attach-file"`,
		`id="missions-chat-attach-path"`,
		`id="missions-chat-chips"`,
		`id="missions-chat-picker"`,
		`id="tl-chat-attach-file"`,
		`id="tl-chat-attach-path"`,
		`id="m-attach-file-btn"`,
		`id="m-attach-path-btn"`,
	} {
		if !strings.Contains(html, want) {
			t.Errorf("index.html missing rich viewer/attachment element %q", want)
		}
	}

	firstPartyModules := []string{
		"/assets/markdown.js",
		"/assets/json-viewer.js",
		"/assets/code-review.js",
		"/assets/mission-changes.js",
		"/assets/app/mission-review.js",
		"/assets/app/mission-waiting.js",
		"/assets/attachments.js",
	}

	assertFirstPartyModulesCSPSafe(t, getBody, firstPartyModules)

	cmBundle := getBody("/assets/vendor/codemirror.min.js")
	if len(cmBundle) < 100_000 {
		t.Errorf("codemirror.min.js unexpectedly small (%d bytes)", len(cmBundle))
	}

	css := getBody("/assets/styles.css")
	for _, want := range []string{".jv-root", ".md-file-link", ".sheet-code-review", ".attach-chips", ".path-picker-panel"} {
		if !strings.Contains(css, want) {
			t.Errorf("styles.css missing rich viewer/attachment rule %q", want)
		}
	}
}

func assertFirstPartyModulesCSPSafe(t *testing.T, getBody func(string) string, modules []string) {
	t.Helper()

	setAttrStyleRE := regexp.MustCompile(`setAttribute\(\s*['"]style['"]`)
	stringStylePropRE := regexp.MustCompile(`\bstyle\s*:\s*['"` + "`" + `]`)

	for _, mod := range modules {
		body := getBody(mod)
		for _, bad := range append(forbiddenDOMSinks(), ".cssText") {
			if strings.Contains(body, bad) {
				t.Errorf("%s contains forbidden DOM/CSP sink %q", mod, bad)
			}
		}

		if setAttrStyleRE.MatchString(body) {
			t.Errorf("%s must not call setAttribute('style', ...)", mod)
		}

		if stringStylePropRE.MatchString(body) {
			t.Errorf("%s must not pass string style attributes", mod)
		}
	}
}

func assertContainsEvery(t *testing.T, label, haystack string, wants []string) {
	t.Helper()

	for _, want := range wants {
		if !strings.Contains(haystack, want) {
			t.Errorf("%s missing %q", label, want)
		}
	}
}

func TestWebHandler_ScoutMarimoWorkbenchCodeMirrorAndLoopbackIframe(t *testing.T) {
	t.Parallel()

	h := web.New(fstest.MapFS{})

	indexRec := httptest.NewRecorder()
	h.ServeHTTP(indexRec, httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/", nil))

	if indexRec.Code != http.StatusOK {
		t.Fatalf("GET / = %d, want 200", indexRec.Code)
	}

	assertContainsEvery(t, "index CSP", indexRec.Header().Get("Content-Security-Policy"), []string{
		"default-src 'self'",
		"script-src 'self'",
		"style-src 'self'",
		"frame-src 'self' http://127.0.0.1:* http://localhost:*",
		"frame-ancestors 'none'",
	})
	assertContainsEvery(t, "index.html", indexRec.Body.String(), []string{
		`id="cr-save-file-btn"`,
		`id="scout-marimo-dialog"`,
		`id="scout-marimo-dialog-host"`,
		`id="scout-marimo-dialog-ext"`,
	})

	var modJSBuilder strings.Builder

	for _, p := range []string{"/assets/scout-marimo.js", "/assets/scout/marimo-api.js"} {
		rec := getJavaScriptAsset(t, h, p)

		if assetCSP := rec.Header().Get("Content-Security-Policy"); assetCSP != wantAssetCSP {
			t.Errorf("%s CSP = %q, want %q", p, assetCSP, wantAssetCSP)
		}

		modJSBuilder.WriteString(rec.Body.String())
		modJSBuilder.WriteByte('\n')
	}

	modJS := modJSBuilder.String()
	for _, bad := range append(forbiddenDOMSinks(), ".cssText") {
		if strings.Contains(modJS, bad) {
			t.Errorf("scout-marimo.js contains forbidden DOM/CSP sink %q", bad)
		}
	}

	setAttrStyleRE := regexp.MustCompile(`setAttribute\(\s*['"]style['"]`)
	if setAttrStyleRE.MatchString(modJS) {
		t.Errorf("scout-marimo.js must not call setAttribute('style', ...)")
	}

	assertContainsEvery(t, "scout-marimo.js", modJS, []string{
		"createScoutMarimoWorkbench",
		"moveBefore",
		"focusgroup",
		"isLoopbackMarimoURL",
		"/sandbox/start",
		"/sandbox/stop",
		"/sandbox/file",
		"notebooks/research_lab.py",
	})

	cssRec := httptest.NewRecorder()
	h.ServeHTTP(cssRec, httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/assets/styles.css", nil))

	assertContainsEvery(t, "styles.css", cssRec.Body.String(), []string{
		".scout-marimo-workbench",
		`.scout-marimo-tab[aria-selected="true"]::after`,
		".scout-marimo-cm-host",
		".scout-marimo-iframe",
		".sheet-marimo-modal",
	})
}

func TestWebHandler_StewardAndProfileInvariants(t *testing.T) {
	t.Parallel()

	h := web.New(fstest.MapFS{})

	indexRec := httptest.NewRecorder()
	h.ServeHTTP(indexRec, httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/", nil))

	if indexRec.Code != http.StatusOK {
		t.Fatalf("GET / = %d, want 200", indexRec.Code)
	}

	assertContainsEvery(t, "index.html", indexRec.Body.String(), []string{
		`id="profile-btn"`,
		`data-view="settings"`,
		`id="view-settings"`,
		`id="settings-rail"`,
		`id="settings-pane"`,
		`id="settings-status"`,
		`id="settings-search-input"`,
		`id="settings-body-steward"`,
		`id="settings-body-providers"`,
		`id="settings-body-hub"`,
		`id="steward-fab"`,
		`Estate Steward`,
		`id="steward-sheet"`,
		`popover="manual"`,
		`id="steward-messages"`,
		`id="steward-form"`,
	})

	if strings.Contains(indexRec.Body.String(), "Zarządca Włości") {
		t.Errorf("index.html should default to English name Estate Steward instead of Zarządca Włości")
	}

	modules := []string{
		"/assets/ui-primitives.js",
		"/assets/steward-agent.js",
		"/assets/steward-tools.js",
		"/assets/steward.js",
		"/assets/steward/i18n.js",
		"/assets/steward/chat-sheet.js",
		"/assets/steward/profile-dialog.js",
		"/assets/steward/viz-modal.js",
	}

	setAttrStyleRE := regexp.MustCompile(`setAttribute\(\s*['"]style['"]`)

	for _, mod := range modules {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), http.MethodGet, mod, nil))

		if rec.Code != http.StatusOK || !strings.Contains(rec.Header().Get("Content-Type"), "javascript") {
			t.Fatalf("GET %s = %d CT=%q, want 200 javascript", mod, rec.Code, rec.Header().Get("Content-Type"))
		}

		if assetCSP := rec.Header().Get("Content-Security-Policy"); assetCSP != wantAssetCSP {
			t.Errorf("%s CSP = %q, want %q", mod, assetCSP, wantAssetCSP)
		}

		js := rec.Body.String()
		for _, bad := range append(forbiddenDOMSinks(), ".cssText") {
			if strings.Contains(js, bad) {
				t.Errorf("%s contains forbidden DOM/CSP sink %q", mod, bad)
			}
		}

		if setAttrStyleRE.MatchString(js) {
			t.Errorf("%s must not call setAttribute('style', ...)", mod)
		}
	}

	assertStewardModuleContents(t, h)
}

// assertStewardModuleContents checks the texts and rules the Steward's modules and styles must carry.
func assertStewardModuleContents(t *testing.T, h http.Handler) {
	t.Helper()

	cssRec := httptest.NewRecorder()
	h.ServeHTTP(cssRec, httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/assets/styles.css", nil))

	toolsRec := httptest.NewRecorder()
	h.ServeHTTP(toolsRec, httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/assets/steward-tools.js", nil))
	assertContainsEvery(t, "steward-tools.js", toolsRec.Body.String(), []string{
		"analyze_decisions",
		"query_decisions_sql",
		"/v1/decisions/analytics",
		"/v1/decisions/query",
		"buildStewardSystemPrompt",
	})

	stewardRec := httptest.NewRecorder()
	h.ServeHTTP(stewardRec, httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/assets/steward.js", nil))
	stewardJS := stewardRec.Body.String()

	stewardI18nRec := httptest.NewRecorder()
	h.ServeHTTP(stewardI18nRec, httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/assets/steward/i18n.js", nil))

	stewardProfileRec := httptest.NewRecorder()
	h.ServeHTTP(stewardProfileRec, httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/assets/steward/profile-dialog.js", nil))

	stewardChatRec := httptest.NewRecorder()
	h.ServeHTTP(stewardChatRec, httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/assets/steward/chat-sheet.js", nil))

	stewardCombined := stewardJS + "\n" + stewardI18nRec.Body.String() + "\n" + stewardProfileRec.Body.String() + "\n" + stewardChatRec.Body.String()
	assertContainsEvery(t, "steward modules", stewardCombined, []string{
		"appendRenderedMarkdown",
		"STEWARD_I18N",
		"prof-st-lang",
		"buildStewardSystemPrompt",
		"Estate Steward",
	})

	if strings.Contains(stewardCombined, "appendChild(host.renderMarkdown(") {
		t.Errorf("steward modules must not pass renderMarkdown() Node[] array directly to appendChild")
	}

	assertContainsEvery(t, "styles.css", cssRec.Body.String(), []string{
		".shad-card",
		".shad-badge",
		".shad-collapsible",
		".shad-segmented",
		".shad-alert",
		".steward-fab",
		".steward-sheet",
		"transition-behavior: allow-discrete",
		"@starting-style",
	})
}

func TestWebHandler_INK10KnowledgeAndMissionResumeInvariants(t *testing.T) {
	t.Parallel()

	h := web.New(fstest.MapFS{})
	get := func(p string) string {
		t.Helper()

		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), http.MethodGet, p, nil))

		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s = %d, want 200", p, rec.Code)
		}

		return rec.Body.String()
	}

	html := get("/")
	for _, want := range []string{
		`data-view="knowledge"`,
		`id="view-knowledge"`,
		`id="kb-tablist"`,
		`id="kb-panel-graph"`,
		`id="kb-panel-report"`,
		`id="kb-graph-scope"`,
		`id="kb-graph-target"`,
		`id="kb-graph-source"`,
		`id="kb-rep-scope"`,
		`id="kb-rep-target"`,
		`id="kb-rep-source"`,
		`id="kb-cluster-strip"`,
		`id="kb-saved-reports"`,
		`id="kb-rep-provider"`,
		`id="kb-rep-llm" name="use_llm" checked`,
		`id="missions-resume-panel"`,
		`id="mtl-search"`,
		`id="mtl-match-count"`,
	} {
		if !strings.Contains(html, want) {
			t.Errorf("index.html missing INK-10 element %q", want)
		}
	}

	kbJS := get("/assets/knowledge.js")
	for _, want := range []string{
		`'Content-Type': 'application/json'`,
		`function setChildren(`,
		`/v1/knowledge/reports`,
		`scope_kind:`,
		`mission_id:`,
		`scout_id:`,
		`plan_id:`,
		`spec_id:`,
		`source_filter:`,
	} {
		if !strings.Contains(kbJS, want) {
			t.Errorf("knowledge.js missing expected guard %q", want)
		}
	}

	for _, mod := range []string{"/assets/knowledge.js", "/assets/knowledge/graph-view.js", "/assets/knowledge/report-view.js", "/assets/mermaid-svg.js", "/assets/missions.js", "/assets/mission-timeline.js"} {
		js := get(mod)
		for _, bad := range append(forbiddenDOMSinks(), ".cssText") {
			if strings.Contains(js, bad) {
				t.Errorf("%s contains forbidden DOM/CSP sink %q", mod, bad)
			}
		}
	}
}

func TestWebHandler_AgyPermissionApprovalInInboxInvariants(t *testing.T) {
	t.Parallel()

	h := web.New(fstest.MapFS{})
	get := func(p string) string {
		t.Helper()

		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), http.MethodGet, p, nil))

		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s = %d, want 200", p, rec.Code)
		}

		return rec.Body.String()
	}

	// The agy menu labels live in its profile (domain.DefaultProfilesCatalog);
	// the timeline renders whatever keys the mission view carries.
	tl := get("/assets/mission-timeline.js")
	if !strings.Contains(tl, "k.label || k.key") {
		t.Error("mission-timeline.js does not render the profile's wait keys")
	}

	appJS := loadAppBundleJS(t, h)
	for _, want := range []string{"inbox-perm-box", "inbox-perm-cmd", "inbox-perm-actions", "ms.activity_detail", "ms.wait_keys"} {
		if !strings.Contains(appJS, want) {
			t.Errorf("app modules missing Inbox permission approval element %q", want)
		}
	}
}

func TestWebHandler_ServesCoreModulesAndDiskOverride(t *testing.T) {
	t.Parallel()

	// Embedded handler serves nested /assets/core/*.js with strict CSP and zero forbidden DOM sinks.
	embedded := web.New(fstest.MapFS{})

	for _, asset := range []string{"/assets/core/dom.js", "/assets/core/store.js", "/assets/core/http.js", "/assets/core/hub-errors.js", "/assets/core/format.js", "/assets/core/plain-text.js", "/assets/core/realtime.js"} {
		assertCoreModuleServed(t, embedded, asset)
	}

	// SharedWorker script gets worker-scoped CSP allowing connect-src 'self' for EventSource('/v1/events').
	workerRec := httptest.NewRecorder()
	embedded.ServeHTTP(workerRec, httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/assets/core/sse-worker.js", nil))

	if workerRec.Code != http.StatusOK {
		t.Fatalf("GET /assets/core/sse-worker.js = %d, want 200", workerRec.Code)
	}

	if csp := workerRec.Header().Get("Content-Security-Policy"); csp != "default-src 'none'; connect-src 'self'; script-src 'self'" {
		t.Errorf("GET /assets/core/sse-worker.js CSP = %q, want worker CSP", csp)
	}

	// Inbox SSE events use lightweight refreshInbox instead of full panel refreshAll.
	js := panelJS(t)
	if fn := jsFunc(t, js, "refreshInbox"); strings.Contains(fn, "refreshAll") || strings.Contains(fn, "scheduleRefresh") {
		t.Error("refreshInbox must not trigger full-panel refreshAll/scheduleRefresh")
	}

	assertDiskOverrideServesLiveAssets(t)
}

func assertCoreModuleServed(t *testing.T, embedded http.Handler, asset string) {
	t.Helper()

	rec := httptest.NewRecorder()
	embedded.ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), http.MethodGet, asset, nil))

	if rec.Code != http.StatusOK {
		t.Fatalf("GET %s = %d, want 200", asset, rec.Code)
	}

	if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "javascript") {
		t.Errorf("GET %s Content-Type = %q, want javascript", asset, ct)
	}

	if csp := rec.Header().Get("Content-Security-Policy"); csp != wantAssetCSP {
		t.Errorf("GET %s CSP = %q, want %q", asset, csp, wantAssetCSP)
	}

	body := rec.Body.String()
	for _, bad := range forbiddenDOMSinks() {
		if strings.Contains(body, bad) {
			t.Errorf("%s uses forbidden DOM sink %s", asset, bad)
		}
	}
}

// assertDiskOverrideServesLiveAssets checks that NewWithAssets serves live-updated
// assets from an injected fs.FS (e.g. os.DirFS for dev mode).
func assertDiskOverrideServesLiveAssets(t *testing.T) {
	t.Helper()

	customFS := fstest.MapFS{
		"index.html":   {Data: []byte("<!doctype html><title>Live Dev</title>")},
		"core/live.js": {Data: []byte("export const live = true;\n")},
	}
	diskHandler := web.NewWithAssets(customFS, fstest.MapFS{})

	idxRec := httptest.NewRecorder()
	diskHandler.ServeHTTP(idxRec, httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/", nil))

	if idxRec.Code != http.StatusOK || !strings.Contains(idxRec.Body.String(), "Live Dev") {
		t.Fatalf("GET / from custom fs = %d %q, want 200 with Live Dev", idxRec.Code, idxRec.Body.String())
	}

	jsRec := httptest.NewRecorder()
	diskHandler.ServeHTTP(jsRec, httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/assets/core/live.js", nil))

	if jsRec.Code != http.StatusOK || !strings.Contains(jsRec.Body.String(), "live = true") {
		t.Fatalf("GET /assets/core/live.js = %d %q, want 200", jsRec.Code, jsRec.Body.String())
	}
}

func TestWebHandler_UXSimplificationQuickGuideAndStewardEffortInvariants(t *testing.T) {
	t.Parallel()

	h := web.New(fstest.MapFS{})
	get := func(p string) string {
		t.Helper()

		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), http.MethodGet, p, nil))

		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s = %d, want 200", p, rec.Code)
		}

		return rec.Body.String()
	}

	assertContainsEvery(t, "index.html", get("/"), []string{
		`id="guide-btn"`,
		`id="guide-dialog"`,
		`id="kanban-new-spec-btn"`,
		`id="kanban-empty-hint"`,
		`id="m-advanced-details"`,
		`id="m-cwd-field"`,
		`id="m-cwd-override"`,
		`id="m-workflow-hint"`,
		`id="kb-auto-enrich-toggle"`,
		`class="kb-options-disclosure"`,
		`class="kb-sql-disclosure"`,
	})

	assertContainsEvery(t, "steward/chat-sheet.js", get("/assets/steward/chat-sheet.js"), []string{
		"steward-quick-effort",
		"selectedEffort",
	})

	assertContainsEvery(t, "missions.js", get("/assets/missions.js"), []string{
		"setChildren",
	})

	assertContainsEvery(t, "knowledge.js", get("/assets/knowledge.js"), []string{
		"knowledge_auto_enrich",
		"kb-auto-enrich-toggle",
	})

	assertContainsEvery(t, "styles.css", get("/assets/styles.css"), []string{
		".mission-prompt-textarea",
		".kb-auto-toggle",
		".guide-grid",
		"::details-content",
	})
}

func TestWebHandler_PanelRedesignClarifyModeAndLiveResumeInvariants(t *testing.T) {
	t.Parallel()

	h := web.New(fstest.MapFS{})
	get := func(p string) string {
		t.Helper()

		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), http.MethodGet, p, nil))

		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s = %d, want 200", p, rec.Code)
		}

		return rec.Body.String()
	}

	html := get("/")
	assertContainsEvery(t, "index.html", html, []string{
		`class="main-nav rpg-rail"`,
		`id="cmd-palette-dialog"`,
		`id="world-chronicle"`,
		`id="kanban-display-menu"`,
		`id="kanban-collapsed-dock"`,
		`id="kanban-peek"`,
		`id="missions-panel-toggle"`,
		`id="mtl-dsl-chips"`,
		`data-view="orders"`,
		`id="view-orders"`,
		`id="q-ask-steward-btn"`,
		`id="steward-context-tray"`,
		`id="steward-viz-dialog"`,
		`id="steward-resize-handle"`,
	})

	// Bug Fix #1: answered/withdrawn questions invalidate Session Resume live without manual refresh.
	appJS := get(appJSPath)
	if fn := jsFunc(t, appJS, "refreshInbox"); !strings.Contains(fn, "invalidateResume") {
		t.Errorf("refreshInbox must invalidate Missions Session Resume so answered questions update live")
	}

	if fn := jsFunc(t, appJS, "refreshMissions"); !strings.Contains(fn, "invalidateResume") {
		t.Errorf("refreshMissions must invalidate Missions Session Resume on mission state updates")
	}

	missionsJS := get("/assets/missions.js")
	assertContainsEvery(t, "missions.js", missionsJS, []string{
		"statusFilter: 'active'",
		"parseMissionSearchDSL",
		"optimisticMarkAnswered",
		"optimisticWithdraw",
	})

	// Bug Fix #2: options are never silently pre-checked; explicit clarification mode never sends fields.choice.
	qJS := get("/assets/app/question-dialog.js")
	if strings.Contains(qJS, "Boolean(opt.recommended)") {
		t.Errorf("question-dialog.js must not auto-check recommended radio option by default")
	}

	assertContainsEvery(t, "question-dialog.js", qJS, []string{
		"CLARIFY_CHOICE_VALUE",
		"q-clear-choice-btn",
		"q-clarify-hint",
		"[CLARIFICATION NEEDED",
		"onQuestionsAnswered",
	})

	// New modules are served cleanly with strict CSP and zero forbidden sinks.
	for _, mod := range []string{"/assets/app/orders.js", "/assets/steward/viz-modal.js"} {
		body := get(mod)
		for _, bad := range append(forbiddenDOMSinks(), ".cssText") {
			if strings.Contains(body, bad) {
				t.Errorf("%s contains forbidden DOM/CSP sink %q", mod, bad)
			}
		}
	}

	// Regression checks for Reviewer/QA findings: CSS specificity, nowrap rail, docked sheet, focus-visible.
	css := get("/assets/styles.css")
	assertContainsEvery(t, "styles.css", css, []string{
		"dialog.sheet-dialog.sheet-viz-studio",
		"dialog.sheet-dialog.cmd-palette-dialog",
		"flex-wrap: nowrap;",
		"inset-inline-end: 0;",
		".iso-building.is-selected:not(:focus-visible)",
		".missions-workspace.is-runs-collapsed,",
	})
}

func isAllowedNonCDNURL(relPath, rawURL string) bool {
	u := strings.ToLower(strings.TrimRight(rawURL, ".,;:)"))
	if u == "http://www.w3.org/2000/svg" {
		return true
	}

	for _, prefix := range []string{"http://127.0.0.1", "http://localhost", "https://agentink.local"} {
		if strings.HasPrefix(u, prefix) {
			return true
		}
	}

	// BYOK HTTP API provider placeholder example in Profile dialog input.
	return relPath == "steward/profile-dialog.js" && u == "https://openrouter.ai/api/v1"
}

func assertAssetFileStrictCSP(t *testing.T, relPath, body string) {
	t.Helper()

	for _, bad := range append(forbiddenDOMSinks(), ".cssText") {
		if strings.Contains(body, bad) {
			t.Errorf("assets/%s contains forbidden DOM/CSP sink %q", relPath, bad)
		}
	}

	setAttrStyleRE := regexp.MustCompile(`setAttribute\(\s*['"]style['"]`)
	if setAttrStyleRE.MatchString(body) {
		t.Errorf("assets/%s must not call setAttribute('style', ...) under strict CSP", relPath)
	}

	if strings.HasSuffix(relPath, ".js") {
		stringStylePropRE := regexp.MustCompile(`\bstyle\s*:\s*['"` + "`" + `]`)
		if stringStylePropRE.MatchString(body) {
			t.Errorf("assets/%s must not pass string style attributes; use CSSOM style objects only", relPath)
		}
	}

	if relPath == "index.html" {
		inlineStyleRE := regexp.MustCompile(`(?i)\sstyle\s*=`)
		if inlineStyleRE.MatchString(body) {
			t.Errorf("assets/index.html contains forbidden inline style= attribute")
		}

		inlineEventRE := regexp.MustCompile(`(?i)\son[a-z]+\s*=`)
		if inlineEventRE.MatchString(body) {
			t.Errorf("assets/index.html contains forbidden inline on*= event handler")
		}
	}

	urlRE := regexp.MustCompile(`(?i)https?://[^\s'"<>` + "`" + `)\]}]+`)
	for _, rawURL := range urlRE.FindAllString(body, -1) {
		if !isAllowedNonCDNURL(relPath, rawURL) {
			t.Errorf("assets/%s contains forbidden external URL %q", relPath, rawURL)
		}
	}
}

func extractHTMLBlock(t *testing.T, html, openNeedle, closeTag string) string {
	t.Helper()

	start := strings.Index(html, openNeedle)
	if start < 0 {
		t.Fatalf("index.html missing block starting with %q", openNeedle)
	}

	rest := html[start:]

	end := strings.Index(rest, closeTag)
	if end < 0 {
		t.Fatalf("index.html missing closing tag %q after %q", closeTag, openNeedle)
	}

	return rest[:end+len(closeTag)]
}

func assertINK11ShellAndAreaViews(t *testing.T, html, css, appJS string) {
	t.Helper()

	// All 6 .area-views subview bars and all 9 .explain-btn toggles exist in index.html.
	assertContainsEvery(t, "index.html", html, []string{
		`class="area-views" id="missions-area-views"`,
		`data-m-status="active"`,
		`data-m-status="waiting"`,
		`data-m-status="all"`,
		`data-m-status="ended"`,
		`class="area-views" id="inbox-area-views"`,
		`data-inbox-tab="open"`,
		`data-inbox-tab="answered"`,
		`data-inbox-tab="all"`,
		`class="area-views" id="orders-area-views"`,
		`data-orders-tab="library"`,
		`data-orders-tab="improve"`,
		`data-orders-tab="golden"`,
		`class="area-views" id="scout-area-views"`,
		`data-scout-tab="plan"`,
		`data-scout-tab="report"`,
		`data-scout-tab="sandbox"`,
		`data-scout-tab="journal"`,
		`id="kb-tablist" class="kb-tablist area-views"`,
		`data-kb-tab="graph"`,
		`data-kb-tab="report"`,
		`class="area-views" id="plans-area-views"`,
		`data-plan-tab="overview"`,
		`data-plan-tab="specs"`,
		`data-plan-tab="updates"`,
		`data-plan-tab="timeline"`,
		`data-explain="exp-world"`,
		`data-explain="exp-village"`,
		`data-explain="exp-kanban"`,
		`data-explain="exp-missions"`,
		`data-explain="exp-inbox"`,
		`data-explain="exp-plans"`,
		`data-explain="exp-scout"`,
		`data-explain="kb-mode-desc"`,
		`data-explain="exp-orders"`,
	})

	// The language switcher lives exclusively in the Settings view (never in .top-bar), and the
	// old Options popover and Profile dialog are gone (INK-41, ADR 0026).
	topBarHTML := extractHTMLBlock(t, html, `<header class="top-bar">`, `</header>`)
	settingsHTML := extractHTMLBlock(t, html, `<section id="view-settings"`, `</section>

    <!-- VIEW 6`)

	assertContainsEvery(t, "#view-settings", settingsHTML, []string{
		`id="prof-st-lang"`,
		`data-panel-lang="en"`,
		`data-panel-lang="pl"`,
		`id="theme-toggle"`,
		`data-density="compact"`,
		`id="zoom-slider"`,
	})

	for _, forbidden := range []string{"prof-st-lang", "data-panel-lang", "theme-toggle", "data-density"} {
		if strings.Contains(topBarHTML, forbidden) {
			t.Errorf(".top-bar must not contain %q (it belongs only in #view-settings)", forbidden)
		}
	}

	for _, gone := range []string{`id="page-options-menu"`, `id="profile-dialog"`, `id="profile-tabs"`} {
		if strings.Contains(html, gone) {
			t.Errorf("index.html must not contain %q any more", gone)
		}
	}

	// .village-workspace stacks below the map when Estate Steward is open (.is-steward-open).
	stewardVillageRuleRE := regexp.MustCompile(`(?s)\.app-workspace\.is-steward-open\s+\.village-workspace[^{]*body\.is-steward-open\s+\.village-workspace[^{]*\{[^}]*grid-template-columns:\s*minmax\(0,\s*1fr\)`)
	if !stewardVillageRuleRE.MatchString(css) {
		t.Errorf("styles.css must stack .village-workspace to 1 column (minmax(0, 1fr)) when .is-steward-open is active")
	}

	// Routing, .explain-btn toggles, guarded 1-9 shortcuts, and Esc priority in app.js.
	assertContainsEvery(t, "app.js", appJS, []string{
		".explain-btn[data-explain]",
		"[contenteditable], .cm-editor",
		"dialog[open]",
		"stewardController?.isOpen?.()",
		"stewardController.closeSheet()",
		"addEventListener('hashchange'",
	})
}

type walkedAssets struct {
	checkedJS   int
	checkedHTML int
	indexHTML   string
	stylesCSS   string
	appJS       string
}

func inspectWalkedAsset(t *testing.T, assetsFS fs.FS, rel string, out *walkedAssets) error {
	t.Helper()

	isJS := strings.HasSuffix(rel, ".js")
	isIndex := rel == "index.html"
	isStyles := rel == "styles.css" || (strings.HasPrefix(rel, "styles/") && strings.HasSuffix(rel, ".css"))

	if !isJS && !isIndex && !isStyles {
		return nil
	}

	raw, err := fs.ReadFile(assetsFS, rel)
	if err != nil {
		return err
	}

	body := string(raw)

	switch {
	case isIndex:
		out.checkedHTML++
		out.indexHTML = body
		assertAssetFileStrictCSP(t, rel, body)
	case isStyles:
		out.stylesCSS += "\n" + body
	case isJS:
		out.checkedJS++
		if rel == "app.js" {
			out.appJS = body
		}

		assertAssetFileStrictCSP(t, rel, body)
	}

	return nil
}

func TestWebHandler_INK11StrictCSPWalkAndAreaViewsInvariants(t *testing.T) {
	t.Parallel()

	assetsFS := os.DirFS("assets")

	var out walkedAssets

	walkErr := fs.WalkDir(assetsFS, ".", func(rel string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}

		if d.IsDir() {
			if d.Name() == "vendor" {
				return fs.SkipDir
			}

			return nil
		}

		return inspectWalkedAsset(t, assetsFS, rel, &out)
	})
	if walkErr != nil {
		t.Fatalf("walk internal/web/assets: %v", walkErr)
	}

	if out.checkedHTML != 1 {
		t.Fatalf("checkedHTML = %d, want 1", out.checkedHTML)
	}

	if out.checkedJS < 20 {
		t.Fatalf("checkedJS = %d, want >= 20 non-vendor JS files walked", out.checkedJS)
	}

	assertINK11ShellAndAreaViews(t, out.indexHTML, out.stylesCSS, out.appJS)
}

func TestWebHandler_MissionsSubagentAndShellTelemetryInvariants(t *testing.T) {
	t.Parallel()

	h := web.New(fstest.MapFS{})

	getBody := func(p string) string {
		t.Helper()

		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), http.MethodGet, p, nil))

		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s = %d, want 200", p, rec.Code)
		}

		return rec.Body.String()
	}

	missionsJS := getBody("/assets/missions.js")
	for _, want := range []string{
		"has_subagents",
		"subagent_count",
		"has_shells",
		"shell_count",
		"missions-runtime-strip",
		"mission-feed-runtime",
		"pill-subagent",
		"pill-shell",
	} {
		if !strings.Contains(missionsJS, want) {
			t.Errorf("missions.js missing subagent/shell telemetry feature %q", want)
		}
	}

	for _, bad := range append(forbiddenDOMSinks(), ".cssText") {
		if strings.Contains(missionsJS, bad) {
			t.Errorf("missions.js contains forbidden DOM/CSP sink %q", bad)
		}
	}

	timelineJS := getBody("/assets/mission-timeline.js")
	for _, want := range []string{"subagent_start", "subagent_stop", "r.subagent_id"} {
		if !strings.Contains(timelineJS, want) {
			t.Errorf("mission-timeline.js missing subagent feature %q", want)
		}
	}

	appJS := getBody(appJSPath)
	if !strings.Contains(appJS, "addEventListener('MissionRuntimeUpdated', refreshMissions)") {
		t.Error("app.js must handle MissionRuntimeUpdated via targeted refreshMissions")
	}

	css := getBody("/assets/styles.css")
	for _, want := range []string{".pill-subagent", ".pill-shell", ".missions-runtime-strip", ".mission-feed-runtime"} {
		if !strings.Contains(css, want) {
			t.Errorf("styles.css missing subagent/shell telemetry rule %q", want)
		}
	}
}

func TestINK12_PanelParityAndGuardrails(t *testing.T) {
	t.Parallel()

	h := web.New(fstest.MapFS{})
	get := func(p string) string {
		t.Helper()

		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), http.MethodGet, p, nil))

		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s = %d, want 200", p, rec.Code)
		}

		return rec.Body.String()
	}

	html := get("/")
	css := get("/assets/styles.css")
	i18nJS := get("/assets/steward/i18n.js")
	ordersJS := get("/assets/app/orders.js")
	toolsJS := get("/assets/steward-tools.js")
	appJS := panelJS(t)

	// 1. Quest Board horizontal collapsed dock sits above .quest-board-workspace and uses flex-direction: row.
	dockIdx := strings.Index(html, `id="kanban-collapsed-dock"`)
	if dockIdx < 0 {
		t.Fatalf("index.html missing #kanban-collapsed-dock")
	}

	wsIdx := strings.Index(html, `class="quest-board-workspace"`)
	if wsIdx < 0 {
		t.Fatalf("index.html missing .quest-board-workspace")
	}

	if dockIdx >= wsIdx {
		t.Errorf("#kanban-collapsed-dock (idx=%d) must appear before .quest-board-workspace (idx=%d)", dockIdx, wsIdx)
	}

	dockRuleRE := regexp.MustCompile(`(?s)\.kanban-collapsed-dock\s*\{[^}]*flex-direction:\s*row\s*;`)
	if !dockRuleRE.MatchString(css) {
		t.Errorf("styles.css must define .kanban-collapsed-dock with flex-direction: row")
	}

	// 2. Orders Local badge and legacy collapse localStorage persistence are completely removed.
	if strings.Contains(html, `id="orders-local-badge"`) {
		t.Errorf("index.html must not contain #orders-local-badge")
	}

	if strings.Contains(i18nJS, "localBadge") {
		t.Errorf("steward/i18n.js must not contain localBadge / localBadgeTitle keys")
	}

	if strings.Contains(ordersJS, "agentink-orders-collapsed:v1") {
		t.Errorf("app/orders.js must not persist collapse state under agentink-orders-collapsed:v1")
	}

	// 3. Base Plans create dialog and all required form controls exist in index.html.
	assertContainsEvery(t, "index.html", html, []string{
		`id="plan-create-dialog"`,
		`id="plan-create-dialog-title"`,
		`id="plan-create-form"`,
		`id="plan-create-empty-notice"`,
		`id="plan-create-project"`,
		`id="plan-create-title"`,
		`id="plan-create-id"`,
		`id="plan-create-health"`,
		`id="plan-create-summary"`,
		`id="plan-create-error"`,
		`id="plan-create-cancel-btn"`,
		`id="plan-create-submit-btn"`,
	})

	assertContainsEvery(t, "steward/i18n.js", i18nJS, []string{
		"planCreateTitle",
		"planCreateSubmit",
		"planHealthAuto",
		"planHealthOnTrack",
		"planHealthAtRisk",
		"planHealthOffTrack",
		"planHealthConflict",
		"planCreateNoProjects",
		"planCreateBadSlug",
		"planCreateExists",
		"planCreateForbidden",
	})

	// 4. Spotlight tool is declared & read-only; app.js wires host.spotlight & OrdersUpdated; orders.js uses /v1/orders.
	if !strings.Contains(toolsJS, "name: 'spotlight_in_panel'") {
		t.Errorf("steward-tools.js must declare spotlight_in_panel tool")
	}

	writeSetRE := regexp.MustCompile(`(?s)const WRITE_TOOL_NAMES = new Set\(\[(.*?)\]\)`)
	if m := writeSetRE.FindStringSubmatch(toolsJS); len(m) != 2 {
		t.Errorf("steward-tools.js missing WRITE_TOOL_NAMES set")
	} else if strings.Contains(m[1], "spotlight_in_panel") {
		t.Errorf("spotlight_in_panel must NOT be in WRITE_TOOL_NAMES")
	}

	assertContainsEvery(t, "app.js", appJS, []string{
		"spotlight:",
		"'OrdersUpdated'",
		"ordersController.load()",
		"selectProjectFilter,",
		"switchView,",
	})

	if !strings.Contains(ordersJS, "/v1/orders") {
		t.Errorf("app/orders.js must call /v1/orders backend API")
	}
}

func TestWebHandler_INK14VillageProceduralAndEdoInvariants(t *testing.T) {
	t.Parallel()

	h := web.New(fstest.MapFS{})

	fetchText := func(p string) string {
		t.Helper()

		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), http.MethodGet, p, nil))

		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s = %d, want 200", p, rec.Code)
		}

		return rec.Body.String()
	}

	indexHTML := fetchText("/")
	stylesCSS := fetchText("/assets/styles.css")
	rulesJS := fetchText("/assets/app/village-rules.js")
	rendererJS := fetchText("/assets/app/village-renderer.js")
	edoJS := fetchText("/assets/app/village-edo-sprites.js")
	villageJS := fetchText("/assets/app/village.js")

	for name, src := range map[string]string{
		"village-rules.js":       rulesJS,
		"village-renderer.js":    rendererJS,
		"village-edo-sprites.js": edoJS,
		"village.js":             villageJS,
	} {
		for _, sink := range forbiddenDOMSinks() {
			if strings.Contains(src, sink) {
				t.Errorf("%s contains forbidden DOM sink %q", name, sink)
			}
		}
	}

	assertContainsEvery(t, "index.html", indexHTML, []string{
		`id="village-theme-select"`,
		`data-village-theme-btn="forest"`,
		`data-village-theme-btn="edo"`,
	})

	assertContainsEvery(t, "styles.css", stylesCSS, []string{
		".iso-terrain-canvas",
		".village-zoom-controls",
		".iso-tile.is-blocked",
		`data-grid-size="14"`,
	})

	assertContainsEvery(t, "village-rules.js", rulesJS, []string{
		"gridSizeForBuildingCount",
		"validateBuildingPlacement",
		"expandLayoutIfNeeded",
		"resolveLabelCollisions",
	})

	assertContainsEvery(t, "village-edo-sprites.js", edoJS, []string{
		"Hikyaku Tea House",
		"Yagura Pagoda",
		"Katana Forge",
		"Tenshu Keep",
		"getEdoBuildingSpriteUrl",
		"/assets/sprites/edo/garrison.webp",
	})

	assertContainsEvery(t, "village-renderer.js", rendererJS, []string{
		"../vendor/pixi.min.js",
		"createPixiVillageStage",
		"./worlds.js",
		"propSpec",
		"textureUrls",
	})

	// Ground and prop textures now come from the world packs (ADR 0029).
	assertContainsEvery(t, "world manifests", worldManifestsJoined(t, h), []string{
		"/assets/tiles/forest/grass.webp",
		"/assets/tiles/edo/bridge.webp",
		"/assets/worlds/rome/tiles/plaza.webp",
	})

	assertVillageWebPAssetsServed(t, h)
}

// assertVillageWebPAssetsServed verifies all 28 modular isometric tiles & Edo building
// WebP assets serve 200 image/webp within the size budget.
func assertVillageWebPAssetsServed(t *testing.T, h http.Handler) {
	t.Helper()

	webpAssets := []string{
		"/assets/tiles/forest/grass.webp",
		"/assets/tiles/forest/grass-alt.webp",
		"/assets/tiles/forest/plaza.webp",
		"/assets/tiles/forest/dirt.webp",
		"/assets/tiles/forest/water.webp",
		"/assets/tiles/forest/bridge.webp",
		"/assets/tiles/forest/pine.webp",
		"/assets/tiles/forest/oak.webp",
		"/assets/tiles/forest/bush.webp",
		"/assets/tiles/forest/rock.webp",
		"/assets/tiles/edo/grass.webp",
		"/assets/tiles/edo/garden.webp",
		"/assets/tiles/edo/plaza.webp",
		"/assets/tiles/edo/dirt.webp",
		"/assets/tiles/edo/water.webp",
		"/assets/tiles/edo/bridge.webp",
		"/assets/tiles/edo/sakura.webp",
		"/assets/tiles/edo/bamboo.webp",
		"/assets/tiles/edo/torii.webp",
		"/assets/sprites/edo/posthouse.webp",
		"/assets/sprites/edo/guildboard.webp",
		"/assets/sprites/edo/watchtower.webp",
		"/assets/sprites/edo/windmill.webp",
		"/assets/sprites/edo/forge.webp",
		"/assets/sprites/edo/gate.webp",
		"/assets/sprites/edo/oak.webp",
		"/assets/sprites/edo/garrison.webp",
		"/assets/sprites/edo/library.webp",
	}

	var webpBytes int

	for _, assetPath := range webpAssets {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), http.MethodGet, assetPath, nil))

		if rec.Code != http.StatusOK {
			t.Errorf("GET %s = %d, want 200", assetPath, rec.Code)
		}

		if ct := rec.Header().Get("Content-Type"); ct != "image/webp" {
			t.Errorf("GET %s Content-Type = %q, want image/webp", assetPath, ct)
		}

		webpBytes += rec.Body.Len()
	}

	if webpBytes >= 1024*1024 {
		t.Errorf("new modular WebP tile + Edo sprite pack = %d bytes, want < 1 MB", webpBytes)
	}
}

func TestWebHandler_INK23ZenModeInvariants(t *testing.T) {
	t.Parallel()

	h := web.New(fstest.MapFS{})

	get := func(p string) string {
		t.Helper()

		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), http.MethodGet, p, nil))

		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s = %d, want 200", p, rec.Code)
		}

		return rec.Body.String()
	}

	html := get("/")
	css := get("/assets/styles.css")
	zenStateJS := get("/assets/app/zen-state.js")
	zenControllerJS := get("/assets/app/zen-controller.js")
	sseWorkerJS := get("/assets/core/sse-worker.js")
	realtimeJS := get("/assets/core/realtime.js")
	appJS := panelJS(t)

	// 1. Entry toggle in .top-bar and Zen workspace container inside #main-content.
	topBarHTML := extractHTMLBlock(t, html, `<header class="top-bar">`, `</header>`)
	assertContainsEvery(t, ".top-bar", topBarHTML, []string{
		`id="zen-toggle-btn"`,
		`data-i18n="zenMode"`,
	})

	viewZenHTML := extractHTMLBlock(t, html, `<section id="view-zen"`, `</section>`)
	assertContainsEvery(t, "#view-zen", viewZenHTML, []string{
		`id="view-zen"`,
		`class="zen-shell"`,
		`hidden`,
	})

	// Zero PL/EN language switcher inside #view-zen or zen-controller.js (belongs only in #view-settings).
	for _, forbidden := range []string{"profile-lang-bar", "data-panel-lang"} {
		if strings.Contains(viewZenHTML, forbidden) {
			t.Errorf("#view-zen must not contain %q (language switcher belongs only in #view-settings)", forbidden)
		}

		if strings.Contains(zenControllerJS, forbidden) {
			t.Errorf("app/zen-controller.js must not render %q (language switcher belongs only in #view-settings)", forbidden)
		}
	}

	// 2. Merged /assets/styles.css includes 10-zen.css rules and selectors.
	assertContainsEvery(t, "styles.css", css, []string{
		".zen-topbar",
		".zen-timeline-list",
		".zen-stage-strip",
		"body.is-zen-mode",
	})

	// 3. Zen modules serve 200 and expose required exports & DOM IDs with zero CSP sinks.
	assertContainsEvery(t, "app/zen-state.js", zenStateJS, []string{
		"ZEN_MODE_STORAGE_KEY",
		"classifyZenTabState",
		"extractCapturedCommands",
		"syncPinnedFinishedTabs",
		"stepNeovimChord",
	})

	assertContainsEvery(t, "app/zen-controller.js", zenControllerJS, []string{
		"createZenController",
		"zen-timeline-list",
		"zen-stage-strip",
		"zen-topbar",
		"ZEN_DECISION_IDS",
	})

	for name, src := range map[string]string{
		"app/zen-state.js":      zenStateJS,
		"app/zen-controller.js": zenControllerJS,
	} {
		for _, bad := range append(forbiddenDOMSinks(), ".cssText") {
			if strings.Contains(src, bad) {
				t.Errorf("%s contains forbidden DOM/CSP sink %q", name, bad)
			}
		}
	}

	// 4. OrdersUpdated is registered in both SharedWorker and direct realtime SSE clients.
	assertContainsEvery(t, "core/sse-worker.js", sseWorkerJS, []string{"'OrdersUpdated'"})
	assertContainsEvery(t, "core/realtime.js", realtimeJS, []string{"'OrdersUpdated'"})

	// 5. Shell wiring in app.js connects Zen Mode without breaking Steward or duplicating streams.
	assertContainsEvery(t, "app.js", appJS, []string{
		"createZenController",
		"enterZenMode",
		"exitZenMode",
		"ZEN_MODE_STORAGE_KEY",
		"zenController.insertIntoChat",
		"zenController.handleEscape",
		"zenController.isInPermissionContext",
		"activeZenMission",
	})
}

func TestWebHandler_INK41SettingsViewInvariants(t *testing.T) {
	t.Parallel()

	h := web.New(fstest.MapFS{})
	get := func(path string) string {
		t.Helper()

		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), http.MethodGet, path, nil))

		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s = %d, want 200", path, rec.Code)
		}

		return rec.Body.String()
	}

	assertContainsEvery(t, "styles.css", get("/assets/styles.css"), []string{
		".settings-layout.is-narrow",
		".settings-rail",
		"flex: 0 0 216px",
		"max-width: 980px",
		"flex: 0 0 340px",
	})
	assertContainsEvery(t, "app.js", get("/assets/app.js"), []string{
		"createSettingsView",
		"'settings'",
		"parseSettingsHash",
	})
	assertContainsEvery(t, "settings registry", get("/assets/settings/registry.js"), []string{
		"SETTINGS_SECTIONS",
		"filterSections",
		"currentSectionId",
	})

	for _, path := range []string{"/assets/app/settings.js", "/assets/settings/registry.js"} {
		js := get(path)
		for _, bad := range append(forbiddenDOMSinks(), ".cssText") {
			if strings.Contains(js, bad) {
				t.Errorf("%s contains forbidden DOM/CSP sink %q", path, bad)
			}
		}
	}
}

func worldManifestsJoined(t *testing.T, h http.Handler) string {
	t.Helper()

	var b strings.Builder

	for _, id := range []string{"forest", "edo", "rome"} {
		req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/assets/worlds/"+id+"/world.json", nil)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("world manifest %s: status %d", id, rec.Code)
		}

		b.Write(rec.Body.Bytes())
	}

	return b.String()
}
