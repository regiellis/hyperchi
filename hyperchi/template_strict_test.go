package hyperchi

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
)

func writeFiles(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, body := range files {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func strictApp(t *testing.T, env string, allowMissing bool, files map[string]string) *HyperChi {
	t.Helper()
	app := New()
	app.Config.Server.Environment = env
	app.Config.Development.AllowMissingKeys = allowMissing
	dir := t.TempDir()
	writeFiles(t, dir, files)
	if err := app.LoadTemplates(filepath.Join(dir, "*.tmpl")); err != nil {
		t.Fatal(err)
	}
	return app
}

// TestMissingTemplateKeyFailsInDevelopment: {{.Titel}} for .Title rendered
// nothing. In development it now fails and names the key; AllowMissingKeys
// and production keep the empty render.
func TestMissingTemplateKeyFailsInDevelopment(t *testing.T) {
	files := map[string]string{"page.tmpl": `{{define "page"}}<h1>{{.Titel}}</h1>{{end}}`}
	cases := []struct {
		name         string
		env          string
		allowMissing bool
		wantErr      bool
	}{
		{"development", "development", false, true},
		{"development allowing missing keys", "development", true, false},
		{"production", "production", false, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			app := strictApp(t, tc.env, tc.allowMissing, files)
			got, err := app.renderFragment(nil, "page", H{"Title": "Hello"})
			if tc.wantErr {
				if err == nil || !strings.Contains(err.Error(), `"Titel"`) {
					t.Fatalf("render = %q, %v; want the missing key named", got, err)
				}
				return
			}
			if err != nil || got != "<h1></h1>" {
				t.Fatalf("render = %q, %v", got, err)
			}
		})
	}
}

// TestFrameworkKeysAreAlwaysPresent: templates may read the keys the
// framework provides even when a request has no value for them, and a query
// parameter of the same name cannot stand in for one.
func TestFrameworkKeysAreAlwaysPresent(t *testing.T) {
	app := strictApp(t, "development", false, map[string]string{
		"keys.tmpl": `{{define "keys"}}csrf=[{{.csrfToken}}] nonce=[{{.cspNonce}}] flashes={{len .flashes}} data={{len .Data}}{{end}}`,
	})
	app.Get("/", func(c *Context) error { return c.Fragment("keys", nil) })
	w := serve(app, httptest.NewRequest(http.MethodGet, "/?csrfToken=forged&flashes=x", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("status %d: %s", w.Code, w.Body.String())
	}
	if got := w.Body.String(); got != "csrf=[] nonce=[] flashes=0 data=0" {
		t.Fatalf("body = %q", got)
	}
}

// TestOptionalKeysReadWithGet: the documented way to read a key that may be
// absent under missingkey=error.
func TestOptionalKeysReadWithGet(t *testing.T) {
	app := strictApp(t, "development", false, map[string]string{
		"search.tmpl": `{{define "search"}}<input value="{{get . "q"}}">{{if has . "results"}}R{{end}}{{end}}`,
	})
	got, err := app.renderFragment(nil, "search", H{})
	if err != nil || got != `<input value="">` {
		t.Fatalf("render = %q, %v", got, err)
	}
}

// TestUndefinedTemplateCallFailsAtLoad: html/template reports
// {{template "x"}} with no x only when the call executes; loading now does.
func TestUndefinedTemplateCallFailsAtLoad(t *testing.T) {
	files := map[string]string{
		"ok.tmpl":   `{{define "ok"}}{{block "inner" .}}default{{end}}{{template "ok-part" .}}{{end}}{{define "ok-part"}}x{{end}}`,
		"page.tmpl": `{{define "page"}}{{if .a}}{{range .b}}{{with .c}}{{else}}{{template "sidebarr" .}}{{end}}{{end}}{{end}}{{end}}`,
	}
	dir := t.TempDir()
	writeFiles(t, dir, files)

	err := New().LoadTemplates(filepath.Join(dir, "*.tmpl"))
	if err == nil || !strings.Contains(err.Error(), `"page" calls undefined template "sidebarr"`) {
		t.Fatalf("LoadTemplates err = %v", err)
	}

	fsys := fstest.MapFS{}
	for name, body := range files {
		fsys["t/"+name] = &fstest.MapFile{Data: []byte(body)}
	}
	if err := New().LoadTemplatesFS(fsys, "t/*.tmpl"); err == nil {
		t.Fatal("LoadTemplatesFS accepted an undefined template call")
	}

	delete(files, "page.tmpl")
	clean := t.TempDir()
	writeFiles(t, clean, files)
	if err := New().LoadTemplates(filepath.Join(clean, "*.tmpl")); err != nil {
		t.Fatalf("block and defined calls: %v", err)
	}
}

const refsMain = `package main

func routes(c ctx, room rm, slug string) {
	c.View("page", nil)
	c.View("pgae", nil)
	c.Fragment("card", nil)
	c.Layout("base")
	c.Layout("none")
	c.Layout("admin")
	c.HX().Retarget("#x").Page("page", nil)
	room.Swap("#list", "beforeend", "row", nil)
	room.Swap("#list", "beforeend", "roww", nil)
	c.View("docs-"+slug, nil)
}
`

// TestCheckTemplateRefsFindsUnloadedNames: template names written as
// literals in Go source are checked against the loaded set; names built at
// run time, tests, and nested modules are not read.
func TestCheckTemplateRefsFindsUnloadedNames(t *testing.T) {
	app := strictApp(t, "development", false, map[string]string{
		"all.tmpl": `{{define "page"}}p{{end}}{{define "card"}}c{{end}}{{define "row"}}r{{end}}{{define "layout-base"}}{{.content}}{{end}}`,
	})
	src := t.TempDir()
	writeFiles(t, src, map[string]string{
		"main.go":              refsMain,
		"main_test.go":         "package main\nfunc x(c ctx) { c.View(\"only-in-test\", nil) }\n",
		"sub/go.mod":           "module sub\n",
		"sub/other.go":         "package sub\nfunc y(c ctx) { c.View(\"other-module\", nil) }\n",
		"vendor/v/v.go":        "package v\nfunc z(c ctx) { c.View(\"vendored\", nil) }\n",
		"internal/handlers.go": "package handlers\nfunc h(c ctx) { c.Fragment(\"card\", nil) }\n",
	})

	refs, err := FindTemplateRefs(src)
	if err != nil {
		t.Fatal(err)
	}
	if len(refs) != 10 {
		t.Fatalf("found %d refs, want 10: %+v", len(refs), refs)
	}

	err = app.CheckTemplateRefs(src)
	if err == nil {
		t.Fatal("CheckTemplateRefs found nothing")
	}
	msg := err.Error()
	for _, want := range []string{
		`main.go:5:9: View("pgae"): no template named "pgae"`,
		`Layout("admin"): no template named "layout-admin"`,
		`Swap("roww")`,
	} {
		if !strings.Contains(msg, want) {
			t.Errorf("error lacks %q:\n%s", want, msg)
		}
	}
	for _, unwanted := range []string{`"page"`, `"none"`, `"layout-base"`, "only-in-test", "other-module", "vendored", "docs-"} {
		if strings.Contains(strings.SplitN(msg, "\n", 2)[1], unwanted) {
			t.Errorf("error reports %s:\n%s", unwanted, msg)
		}
	}
}

// TestServeChecksTemplateRefsInDevelopment covers the startup hook and its
// switches.
func TestServeChecksTemplateRefsInDevelopment(t *testing.T) {
	src := t.TempDir()
	writeFiles(t, src, map[string]string{"main.go": refsMain})
	files := map[string]string{"all.tmpl": `{{define "page"}}p{{end}}`}

	dev := strictApp(t, "development", false, files)
	t.Chdir(src)
	if err := dev.checkTemplateRefsOnServe(); err == nil || !strings.Contains(err.Error(), "SkipTemplateRefCheck") {
		t.Fatalf("development: %v", err)
	}
	dev.Config.Development.SkipTemplateRefCheck = true
	if err := dev.checkTemplateRefsOnServe(); err != nil {
		t.Fatalf("skipped: %v", err)
	}
	if err := strictApp(t, "production", false, files).checkTemplateRefsOnServe(); err != nil {
		t.Fatalf("production: %v", err)
	}
	if err := New().checkTemplateRefsOnServe(); err != nil {
		t.Fatalf("no templates loaded: %v", err)
	}
}

// TestProductionAfterLoadingRelaxesMissingKeys: the missing-key option is set
// when templates load, so switching to production afterwards (Production,
// Configure().Env) must re-apply it, or production would fail renders that
// it renders empty.
func TestProductionAfterLoadingRelaxesMissingKeys(t *testing.T) {
	app := strictApp(t, "development", false, map[string]string{
		"page.tmpl": `{{define "page"}}[{{.missing}}]{{end}}`,
	})
	if _, err := app.renderFragment(nil, "page", H{}); err == nil {
		t.Fatal("development rendered a missing key")
	}
	app.Production()
	if got, err := app.renderFragment(nil, "page", H{}); err != nil || got != "[]" {
		t.Fatalf("after Production: %q, %v", got, err)
	}
	app.Configure().Env("development")
	if _, err := app.renderFragment(nil, "page", H{}); err == nil {
		t.Fatal("back in development, a missing key rendered")
	}
}

// TestTemplateRefsReadOnlyTheRunningProgram: a module may hold several
// programs with separate template sets; package main files outside the
// program's own directory are not read.
func TestTemplateRefsReadOnlyTheRunningProgram(t *testing.T) {
	root := t.TempDir()
	writeFiles(t, root, map[string]string{
		"go.mod":            "module multi\n",
		"cmd/web/main.go":   "package main\nfunc a(c ctx) { c.View(\"web-page\", nil) }\n",
		"cmd/admin/main.go": "package main\nfunc b(c ctx) { c.View(\"admin-page\", nil) }\n",
		"internal/h/h.go":   "package h\nfunc d(c ctx) { c.Fragment(\"shared\", nil) }\n",
	})
	refs, err := findTemplateRefs(root, filepath.Join(root, "cmd", "web"))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, r := range refs {
		names = append(names, r.Name)
	}
	if got := strings.Join(names, ","); got != "web-page,shared" {
		t.Fatalf("names = %q, want web-page,shared", got)
	}
	if got := moduleRoot(filepath.Join(root, "cmd", "web")); got != root {
		t.Fatalf("moduleRoot = %q, want %q", got, root)
	}
	if got := moduleRoot(t.TempDir()); got == "" {
		t.Fatal("moduleRoot without go.mod returned empty")
	}
}
