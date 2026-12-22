package hyperchi

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/regiellis/hyperchi/hyperchi/config"
)

func TestStampSource(t *testing.T) {
	cases := []struct{ name, src, want string }{
		{"plain tag", `<p>hi</p>`, `<p data-hc-src="f.tmpl:1">hi</p>`},
		{"attributes kept", `<a class="btn" href="/x">go</a>`, `<a data-hc-src="f.tmpl:1" class="btn" href="/x">go</a>`},
		{"line numbers", "{{define \"x\"}}\n<div>\n  <span>a</span>\n</div>\n{{end}}",
			"{{define \"x\"}}\n<div data-hc-src=\"f.tmpl:2\">\n  <span data-hc-src=\"f.tmpl:3\">a</span>\n</div>\n{{end}}"},
		{"void and self-closing", `<br><img src="a.png"/>`, `<br data-hc-src="f.tmpl:1"><img data-hc-src="f.tmpl:1" src="a.png"/>`},
		{"action is not markup", `{{if lt .n 3}}<b>x</b>{{end}}{{ "<i>" }}{{/* <u> }} */}}`,
			`{{if lt .n 3}}<b data-hc-src="f.tmpl:1">x</b>{{end}}{{ "<i>" }}{{/* <u> }} */}}`},
		{"raw string in an action", "{{`<em>}}`}}<p>x</p>", "{{`<em>}}`}}<p data-hc-src=\"f.tmpl:1\">x</p>"},
		{"less-than in an attribute", `<div hc-show="n <max && a>b"><i>x</i></div>`,
			`<div data-hc-src="f.tmpl:1" hc-show="n <max && a>b"><i data-hc-src="f.tmpl:1">x</i></div>`},
		{"quote inside an action inside an attribute", `<a class="{{if eq .a "x"}}on{{end}}" title="<b>">t</a>`,
			`<a data-hc-src="f.tmpl:1" class="{{if eq .a "x"}}on{{end}}" title="<b>">t</a>`},
		{"comment", `<!-- <p>no</p> --><p>yes</p>`, `<!-- <p>no</p> --><p data-hc-src="f.tmpl:1">yes</p>`},
		{"metadata is left alone", `<html><head><meta charset="utf-8"><title>a <b></title><link rel="x"></head><body>`,
			`<html><head><meta charset="utf-8"><title>a <b></title><link rel="x"></head><body data-hc-src="f.tmpl:1">`},
		{"script and style bodies", `<script>if (a<b) x("<p>")</script><style>a>b{}</style><p>x</p>`,
			`<script>if (a<b) x("<p>")</script><style>a>b{}</style><p data-hc-src="f.tmpl:1">x</p>`},
		{"svg is stamped once", `<svg viewBox="0 0 1 1"><path d="M0 0"/></svg><p>x</p>`,
			`<svg data-hc-src="f.tmpl:1" viewBox="0 0 1 1"><path d="M0 0"/></svg><p data-hc-src="f.tmpl:1">x</p>`},
		{"textarea body", `<textarea><p>raw</p></textarea>`, `<textarea data-hc-src="f.tmpl:1"><p>raw</p></textarea>`},
		{"tag name from an action", `<h{{.level}}>x</h{{.level}}>`, `<h{{.level}}>x</h{{.level}}>`},
		{"closing tags and doctype", `<!DOCTYPE html></div>a < b`, `<!DOCTYPE html></div>a < b`},
		{"multi-line tag keeps its first line", "<a\n  href=\"/\"\n>x</a>\n<p>y</p>", "<a data-hc-src=\"f.tmpl:1\"\n  href=\"/\"\n>x</a>\n<p data-hc-src=\"f.tmpl:4\">y</p>"},
		{"unterminated input", `<div class="x`, `<div data-hc-src="f.tmpl:1" class="x`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := stampSource("f.tmpl", c.src)
			if got != c.want {
				t.Errorf("stampSource:\n got %s\nwant %s", got, c.want)
			}
			if strings.Count(got, "\n") != strings.Count(c.src, "\n") {
				t.Error("stamping changed the line count")
			}
		})
	}
}

func stampApp(t *testing.T, cfg *config.Config) *HyperChi {
	t.Helper()
	cfg.Database.Disabled = true
	app, err := NewWithConfigE(cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := app.Close(); err != nil {
			t.Error(err)
		}
	})
	return app
}

const stampPage = "{{define \"page\"}}\n<main class=\"wrap\">\n  <h1>{{.title}}</h1>\n</main>\n{{end}}\n"

func renderStampPage(t *testing.T, app *HyperChi) string {
	t.Helper()
	app.Get("/", func(c *Context) error { return c.Fragment("page", H{"title": "Hello"}) })
	rec := httptest.NewRecorder()
	app.Router().ServeHTTP(rec, httptest.NewRequest("GET", "/", nil))
	if rec.Code != 200 {
		t.Fatalf("status %d: %s", rec.Code, rec.Body)
	}
	return rec.Body.String()
}

// Stamps are opt-in and never reach production: an element says where it
// came from only when the configuration asks and the app is in development.
func TestSourceStampsAreDevelopmentOnlyAndOptIn(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "pages"), 0o755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "pages", "page.tmpl")
	if err := os.WriteFile(file, []byte(stampPage), 0o644); err != nil {
		t.Fatal(err)
	}
	load := func(cfg *config.Config) string {
		app := stampApp(t, cfg)
		if err := app.LoadTemplates(filepath.Join(dir, "**", "*.tmpl")); err != nil {
			t.Fatal(err)
		}
		return renderStampPage(t, app)
	}

	if body := load(config.Default()); strings.Contains(body, SourceAttr) {
		t.Errorf("stamps without opting in: %s", body)
	}
	on := config.Default()
	on.Development.SourceStamps = true
	body := load(on)
	want := `<main ` + SourceAttr + `="` + filepath.ToSlash(file) + `:2" class="wrap">`
	if !strings.Contains(body, want) || !strings.Contains(body, `:3">Hello</h1>`) {
		t.Errorf("stamped page lacks %s:\n%s", want, body)
	}
	prod := config.Production()
	prod.Development.SourceStamps = true
	if body := load(prod); strings.Contains(body, SourceAttr) {
		t.Errorf("production rendered stamps: %s", body)
	}
}

func TestFromEnvReadsTheStudioSwitch(t *testing.T) {
	t.Setenv("HYPERCHI_STUDIO", "1")
	if !config.FromEnv().Development.SourceStamps {
		t.Error("HYPERCHI_STUDIO=1 did not turn source stamps on")
	}
	t.Setenv("ENVIRONMENT", "production")
	if config.FromEnv().Development.SourceStamps {
		t.Error("production kept source stamps on")
	}
}

// The scaffold's templates are the first thing the studio is pointed at: they
// must still parse and render with stamps on every element.
func TestScaffoldTemplatesRenderWithStamps(t *testing.T) {
	root := filepath.Join("..", "cmd", "hyperchi", "_scaffold")
	cfg := config.Default()
	cfg.Development.SourceStamps = true
	app := stampApp(t, cfg)
	if err := app.StaticWithOptions("/static/*", filepath.Join(root, "static"), StaticOptions{Development: true}); err != nil {
		t.Fatal(err)
	}
	if err := app.LoadTemplates(filepath.Join(root, "templates", "**", "*.tmpl")); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"index", "docs-directives", "docs-htmx", "docs-deploy", "docs-view-transitions"} {
		html, err := app.RenderToString(name, H{"current": "htmx"})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		out := string(html)
		if strings.Count(out, SourceAttr+`="../cmd/hyperchi/_scaffold/templates/`) < 10 {
			t.Errorf("%s rendered few stamps:\n%.400s", name, out)
		}
		// A code sample shows escaped markup; a stamp inside one would mean
		// the stamper took sample text for a tag.
		if strings.Contains(out, "&lt;div "+SourceAttr) || strings.Contains(out, "&lt;button "+SourceAttr) {
			t.Errorf("%s: a stamp landed inside an escaped code sample", name)
		}
	}
}
