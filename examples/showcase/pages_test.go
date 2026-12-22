package main

import (
	"bytes"
	"context"
	"encoding/json"
	"html"
	"net/http"
	"regexp"
	"strings"
	"testing"

	changelogdata "showcase/internal/changelog"
)

var (
	siteLink = regexp.MustCompile(`href="(/[^"#]*)(#[^"]*)?"`)
	metaDesc = regexp.MustCompile(`<meta name="description" content="([^"]+)">`)
)

// Every page the marketing side links to answers, carries its own description,
// and keeps the copy rules. Following links also catches a renamed docs page.
func TestMarketingPagesAndTheirLinks(t *testing.T) {
	app := docsApp(t, testOrigin)
	if err := setupIntegrations(app); err != nil {
		t.Fatal(err)
	}
	if err := app.Integrations().Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := app.Integrations().Close(context.Background()); err != nil {
			t.Error(err)
		}
	})
	pages := []string{"/", "/experiments", "/tools", "/showcase"}
	for _, e := range experiments {
		pages = append(pages, e.URL())
	}
	for _, tl := range tools {
		pages = append(pages, tl.URL())
	}
	for _, group := range [][]showcase{showcaseSites, showcaseApps, showcasePages} {
		for _, site := range group {
			pages = append(pages, site.Page())
		}
	}
	descriptions := make(map[string]string)
	bodies := make(map[string]string)
	fetch := func(path string) string {
		if body, ok := bodies[path]; ok {
			return body
		}
		w := get(t, app, path, false)
		if w.Code != http.StatusOK {
			t.Errorf("%s: status %d", path, w.Code)
		}
		bodies[path] = w.Body.String()
		return bodies[path]
	}
	for _, path := range pages {
		body := fetch(path)
		if strings.Contains(body, "—") {
			t.Errorf("%s: visible copy contains an em-dash", path)
		}
		desc := metaDesc.FindStringSubmatch(body)
		if desc == nil {
			t.Errorf("%s has no description", path)
		} else if other, dup := descriptions[desc[1]]; dup {
			t.Errorf("%s and %s share a description", path, other)
		} else {
			descriptions[desc[1]] = path
		}
		for _, link := range siteLink.FindAllStringSubmatch(body, -1) {
			target, anchor := html.UnescapeString(link[1]), link[2]
			if strings.HasPrefix(target, "/static/") {
				continue
			}
			found := fetch(target)
			if anchor != "" && !strings.Contains(found, `id="`+anchor[1:]+`"`) {
				t.Errorf("%s links %s%s, which has no such anchor", path, target, anchor)
			}
		}
	}
}

// Links shared before the experiments had pages still land on their section.
func TestHomeKeepsItsAnchors(t *testing.T) {
	body := get(t, docsApp(t, testOrigin), "/", false).Body.String()
	for _, id := range []string{"playground", "flow", "proof", "realtime", "changelog", "upload", "waitlist", "matrix", "handout"} {
		if n := strings.Count(body, `id="`+id+`"`); n != 1 {
			t.Errorf("id %q appears %d times, want 1", id, n)
		}
	}
}

func TestExperimentPagesPrintTheirSource(t *testing.T) {
	app := docsApp(t, testOrigin)
	for _, e := range experiments {
		if len(e.Code) == 0 {
			t.Errorf("%s shows no code", e.Slug)
		}
		body := html.UnescapeString(get(t, app, e.URL(), false).Body.String())
		for _, code := range e.Code {
			if !strings.Contains(body, excerpt(code.Snippet)) {
				t.Errorf("%s does not print snippet %q", e.Slug, code.Snippet)
			}
		}
	}
}

func TestLensSettings(t *testing.T) {
	app := docsApp(t, testOrigin)
	w := get(t, app, "/experiments/lens/settings?filter=signal&cell=6", true)
	if w.Code != http.StatusOK {
		t.Fatalf("status %d: %s", w.Code, w.Body.String())
	}
	var events map[string]lensSettings
	if err := json.Unmarshal([]byte(w.Header().Get("HX-Trigger")), &events); err != nil {
		t.Fatal(err)
	}
	want := lensSettings{Filter: "signal", Cell: 6, Spin: defaultLens.Spin, Tilt: defaultLens.Tilt}
	if events["lens"] != want {
		t.Errorf("event = %+v, want %+v", events["lens"], want)
	}
	if got := w.Header().Get("HX-Replace-Url"); got != want.Link() {
		t.Errorf("replace url = %q, want %q", got, want.Link())
	}
	if printed := html.UnescapeString(w.Body.String()); !strings.Contains(printed, "HX-Trigger: "+w.Header().Get("HX-Trigger")) {
		t.Error("the panel prints a header the response did not send")
	}
	if body := get(t, app, want.Link(), false).Body.String(); !strings.Contains(body, `data-filter="signal" data-cell="6"`) {
		t.Error("a shared link does not restore its settings")
	}
	for _, bad := range []string{"cell=900", "filter=sepia", "tilt=1", "spin=fast"} {
		for _, path := range []string{"/experiments/lens/settings?", "/experiments/lens?"} {
			if code := get(t, app, path+bad, false).Code; code < 400 || code >= 500 {
				t.Errorf("%s%s: status %d, want a 4xx", path, bad, code)
			}
		}
	}
}

// Every filter the lab offers passes the rule Bind enforces.
func TestLensFiltersMatchTheRule(t *testing.T) {
	app := docsApp(t, testOrigin)
	for _, f := range lensFilters {
		if w := get(t, app, "/experiments/lens/settings?filter="+f.Name, true); w.Code != http.StatusOK || !strings.Contains(html.UnescapeString(w.Body.String()), f.Note) {
			t.Errorf("filter %q: status %d", f.Name, w.Code)
		}
	}
}

func TestChangelogIsCurrent(t *testing.T) {
	entries, err := changelogdata.Build("../..")
	if err != nil {
		t.Fatal(err)
	}
	want, err := changelogdata.Encode(entries)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(want, changelogJSON) {
		t.Fatal("reference/changelog.json is stale: run `go generate ./...` in examples/showcase")
	}
	if got := "v" + entries[0].Version; got != frameworkVersion {
		t.Errorf("frameworkVersion = %s, newest changelog release is %s", frameworkVersion, got)
	}
}
