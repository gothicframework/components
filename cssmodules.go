package gothicComponents

import (
	"context"
	"fmt"
	"html"
	"io"
	"sort"
	"strings"
	"sync"

	"github.com/a-h/templ"
)

// cssModules is the runtime registry fed by the generated css_modules_gen.go
// init(): urls maps a module name (path relative to src/css) to its built,
// content-hashed public URL; classes maps a scoped *.module.css module to its
// exported local class -> scoped class(es) mapping.
var cssModules = struct {
	sync.RWMutex
	urls    map[string]string
	classes map[string]map[string]string
}{}

// SetCSSModuleManifest replaces the module URL manifest consumed by CSSModule
// and CSSClass. Called from the generated css_modules_gen.go init().
func SetCSSModuleManifest(urls map[string]string) {
	copied := make(map[string]string, len(urls))
	for name, url := range urls {
		copied[normalizeCSSModuleName(name)] = url
	}
	cssModules.Lock()
	cssModules.urls = copied
	cssModules.Unlock()
}

// SetCSSClassManifest replaces the scoped-class manifest consumed by CSSClass.
// Called from the generated css_modules_gen.go init() for *.module.css files.
func SetCSSClassManifest(classes map[string]map[string]string) {
	copied := make(map[string]map[string]string, len(classes))
	for module, entries := range classes {
		inner := make(map[string]string, len(entries))
		for local, scoped := range entries {
			inner[local] = scoped
		}
		copied[normalizeCSSModuleName(module)] = inner
	}
	cssModules.Lock()
	cssModules.classes = copied
	cssModules.Unlock()
}

// CSSModuleHref resolves the content-hashed stylesheet URL for a CSS module.
// An unknown name returns an error so a typo fails the render loudly instead
// of silently dropping the stylesheet.
func CSSModuleHref(name string) (string, error) {
	key := normalizeCSSModuleName(name)
	cssModules.RLock()
	url, ok := cssModules.urls[key]
	cssModules.RUnlock()
	if ok {
		return url, nil
	}
	cssModules.RLock()
	available := make([]string, 0, len(cssModules.urls))
	for k := range cssModules.urls {
		available = append(available, k)
	}
	cssModules.RUnlock()
	return "", fmt.Errorf("gothic css module %q not found under src/css (available: %s); run `gothic css`", name, listOrNone(available))
}

// LookupCSSClass resolves a local class name from a scoped *.module.css
// stylesheet to its built class string (including composed classes), appending
// any extra class names (for example Tailwind utilities).
func LookupCSSClass(module, class string, extra ...string) (string, error) {
	key := normalizeCSSModuleName(module)
	cssModules.RLock()
	entries := cssModules.classes[key]
	value, ok := entries[class]
	cssModules.RUnlock()
	if !ok {
		cssModules.RLock()
		availableClasses := make([]string, 0, len(entries))
		for local := range entries {
			availableClasses = append(availableClasses, local)
		}
		availableModules := make([]string, 0, len(cssModules.classes))
		for mod := range cssModules.classes {
			availableModules = append(availableModules, mod)
		}
		cssModules.RUnlock()
		known := len(entries) > 0
		if !known {
			return "", fmt.Errorf("gothic scoped class module %q not found (scoped modules: %s)", module, listOrNone(availableModules))
		}
		return "", fmt.Errorf("gothic css class %q not found in %q (available: %s)", class, module, listOrNone(availableClasses))
	}
	parts := make([]string, 0, 1+len(extra))
	parts = append(parts, value)
	for _, e := range extra {
		if trimmed := strings.TrimSpace(e); trimmed != "" {
			parts = append(parts, trimmed)
		}
	}
	return strings.Join(parts, " "), nil
}

// CSSClass is the templ-facing form of LookupCSSClass returning a single
// string so it can sit directly in a class attribute:
//
//	class={ gothicComponents.CSSClass("pages/home.module.css", "hero", "w-full") }
//
// Literal CSSClass("module", "class") calls are validated by the gothic css
// build stage, so typos fail the build with file:line. A missing lookup at
// render time (for example a dynamically built name) panics with the same
// descriptive message instead of silently dropping styles.
func CSSClass(module, class string, extra ...string) string {
	value, err := LookupCSSClass(module, class, extra...)
	if err != nil {
		panic(err)
	}
	return value
}

// cssModuleTracker records which CSS modules were already rendered during one
// request, so repeated copies of a component render a single <link>.
type cssModuleTracker struct {
	mu   sync.Mutex
	seen map[string]struct{}
}

type cssModuleTrackerKey struct{}

// WithCSSModuleTracker returns a context carrying a per-request record of the
// CSS modules already rendered. middlewares.Middleware installs it on every
// page request; when present, CSSModule renders at most one <link
// rel="stylesheet"> per module per response even if several components (or
// several copies of the same component) ask for it.
func WithCSSModuleTracker(ctx context.Context) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, cssModuleTrackerKey{}, &cssModuleTracker{seen: map[string]struct{}{}})
}

func (t *cssModuleTracker) mark(name string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	if _, ok := t.seen[name]; ok {
		return false
	}
	t.seen[name] = struct{}{}
	return true
}

// CSSModule renders the stylesheet <link> for one CSS module from src/css (for
// example "pages/home.css"). Place it in a layout, a page, or a component: the
// URL carries the built file's content hash, so the browser and the CDN cache
// it immutably until the CSS changes. When the request carries a tracker
// (installed by middlewares.Middleware), a module already emitted earlier in
// the same response is skipped, so a component rendered N times still loads
// its stylesheet once. The global Tailwind stylesheet stays in Styles().
func CSSModule(name string) templ.Component {
	return templ.ComponentFunc(func(ctx context.Context, w io.Writer) error {
		key := normalizeCSSModuleName(name)
		href, err := CSSModuleHref(key)
		if err != nil {
			return err
		}
		if ctx != nil {
			if tracker, ok := ctx.Value(cssModuleTrackerKey{}).(*cssModuleTracker); ok && tracker != nil {
				if !tracker.mark(key) {
					return nil
				}
			}
		}
		_, err = fmt.Fprintf(w, `<link rel="stylesheet" href="%s" data-gothic-css-module="%s">`,
			html.EscapeString(href), html.EscapeString(key))
		return err
	})
}

func normalizeCSSModuleName(name string) string {
	name = strings.TrimSpace(name)
	name = strings.TrimPrefix(name, "./")
	name = strings.TrimPrefix(name, "/")
	return name
}

func listOrNone(items []string) string {
	if len(items) == 0 {
		return "none"
	}
	sort.Strings(items)
	return strings.Join(items, ", ")
}
