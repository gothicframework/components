package gothicComponents

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

func renderCSSModule(t *testing.T, ctx context.Context, name string) (string, error) {
	t.Helper()
	var buf bytes.Buffer
	err := CSSModule(name).Render(ctx, &buf)
	return buf.String(), err
}

func TestCSSModuleRendersHashedLink(t *testing.T) {
	SetCSSModuleManifest(map[string]string{
		"pages/home.css": "/public/css/pages/home.css?v=0123456789abcdef",
	})
	defer SetCSSModuleManifest(nil)

	html, err := renderCSSModule(t, context.Background(), "pages/home.css")
	if err != nil {
		t.Fatalf("rendering CSSModule: %v", err)
	}
	for _, want := range []string{
		`rel="stylesheet"`,
		`href="/public/css/pages/home.css?v=0123456789abcdef"`,
		`data-gothic-css-module="pages/home.css"`,
	} {
		if !strings.Contains(html, want) {
			t.Errorf("rendered link missing %s:\n%s", want, html)
		}
	}
}

func TestCSSModuleAcceptsDotSlashPrefix(t *testing.T) {
	SetCSSModuleManifest(map[string]string{
		"pages/home.css": "/public/css/pages/home.css?v=abc",
	})
	defer SetCSSModuleManifest(nil)

	html, err := renderCSSModule(t, context.Background(), "./pages/home.css")
	if err != nil {
		t.Fatalf("rendering CSSModule: %v", err)
	}
	if !strings.Contains(html, `data-gothic-css-module="pages/home.css"`) {
		t.Errorf("normalized name missing:\n%s", html)
	}
}

func TestCSSModuleEscapesManifestValues(t *testing.T) {
	SetCSSModuleManifest(map[string]string{
		`pages/x.css`: `"><script>alert(1)</script>`,
	})
	defer SetCSSModuleManifest(nil)

	html, err := renderCSSModule(t, context.Background(), "pages/x.css")
	if err != nil {
		t.Fatalf("rendering CSSModule: %v", err)
	}
	if strings.Contains(html, "<script>") {
		t.Errorf("manifest URL must be HTML-escaped:\n%s", html)
	}
	if !strings.Contains(html, `&lt;script&gt;`) {
		t.Errorf("expected escaped value in href:\n%s", html)
	}
}

func TestCSSModuleUnknownNameFailsLoudly(t *testing.T) {
	SetCSSModuleManifest(map[string]string{
		"pages/home.css": "/public/css/pages/home.css?v=abc",
	})
	defer SetCSSModuleManifest(nil)

	_, err := renderCSSModule(t, context.Background(), "pages/missing.css")
	if err == nil {
		t.Fatalf("expected an error for an unknown module")
	}
	if !strings.Contains(err.Error(), "pages/missing.css") || !strings.Contains(err.Error(), "pages/home.css") {
		t.Errorf("error should name the missing module and list available ones: %v", err)
	}
}

func TestCSSModuleDedupesWithinOneRequest(t *testing.T) {
	SetCSSModuleManifest(map[string]string{
		"components/badge.css": "/public/css/components/badge.css?v=111",
		"pages/home.css":       "/public/css/pages/home.css?v=222",
	})
	defer SetCSSModuleManifest(nil)

	ctx := WithCSSModuleTracker(context.Background())

	first, err := renderCSSModule(t, ctx, "components/badge.css")
	if err != nil || first == "" {
		t.Fatalf("first render should emit the link: %q err=%v", first, err)
	}
	second, err := renderCSSModule(t, ctx, "./components/badge.css")
	if err != nil {
		t.Fatalf("second render error: %v", err)
	}
	if second != "" {
		t.Errorf("duplicate module in the same request should render nothing, got %q", second)
	}
	other, err := renderCSSModule(t, ctx, "pages/home.css")
	if err != nil || !strings.Contains(other, "pages/home.css") {
		t.Errorf("a different module must still render: %q err=%v", other, err)
	}
	// A fresh request has a fresh tracker.
	fresh, err := renderCSSModule(t, WithCSSModuleTracker(context.Background()), "components/badge.css")
	if err != nil || fresh == "" {
		t.Errorf("new request must render the module again: %q err=%v", fresh, err)
	}
}

func TestCSSClassResolvesComposedAndExtras(t *testing.T) {
	SetCSSClassManifest(map[string]map[string]string{
		"pages/scoped.module.css": {
			"title": "scoped_title__abc scoped_gradientText__def",
			"card":  "scoped_card__123",
		},
	})
	defer SetCSSClassManifest(nil)

	got, err := LookupCSSClass("pages/scoped.module.css", "title", "w-full", "")
	if err != nil {
		t.Fatalf("LookupCSSClass: %v", err)
	}
	if want := "scoped_title__abc scoped_gradientText__def w-full"; got != want {
		t.Errorf("LookupCSSClass = %q, want %q", got, want)
	}
	if got := CSSClass("pages/scoped.module.css", "card"); got != "scoped_card__123" {
		t.Errorf("CSSClass card = %q", got)
	}

	if _, err := LookupCSSClass("pages/scoped.module.css", "missing"); err == nil ||
		!strings.Contains(err.Error(), "missing") || !strings.Contains(err.Error(), "card") {
		t.Errorf("unknown class error should name the class and list available ones: %v", err)
	}
	if _, err := LookupCSSClass("pages/plain.css", "x"); err == nil ||
		!strings.Contains(err.Error(), "scoped modules") {
		t.Errorf("unknown scoped module error should explain scoping scope: %v", err)
	}
	defer func() {
		if recover() == nil {
			t.Errorf("CSSClass should panic on an unknown class")
		}
	}()
	_ = CSSClass("pages/scoped.module.css", "missing")
}
