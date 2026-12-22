package main

import (
	"html"
	"net/http"
	"strings"
	"testing"
)

func TestShowcaseListsEveryEntry(t *testing.T) {
	app := docsApp(t, testOrigin)
	w := get(t, app, "/showcase", false)
	if w.Code != http.StatusOK {
		t.Fatalf("status %d: %s", w.Code, w.Body.String())
	}
	body := html.UnescapeString(w.Body.String())
	for _, group := range [][]showcase{showcaseSites, showcaseApps, showcasePages} {
		for _, site := range group {
			for _, want := range []string{`href="` + site.Page() + `"`, site.Name, site.Summary} {
				if !strings.Contains(body, want) {
					t.Errorf("%s: page is missing %q", site.Name, want)
				}
			}
		}
	}
	if !strings.Contains(body, `<a href="/showcase" aria-current="page">Showcase</a>`) {
		t.Error("nav does not mark Showcase as the current page")
	}
}

func TestShowcasePagesLinkOut(t *testing.T) {
	app := docsApp(t, testOrigin)
	for _, group := range [][]showcase{showcaseSites, showcaseApps, showcasePages} {
		for _, site := range group {
			if site.URL == "" && site.Live == "" && site.Source == "" {
				t.Errorf("%s has nowhere to go", site.Name)
			}
			w := get(t, app, site.Page(), false)
			if w.Code != http.StatusOK {
				t.Errorf("%s: status %d", site.Page(), w.Code)
			}
			body := html.UnescapeString(w.Body.String())
			for _, want := range []string{site.URL, site.Live, site.Source} {
				if want != "" && !strings.Contains(body, `href="`+want+`"`) {
					t.Errorf("%s does not link %s", site.Page(), want)
				}
			}
		}
	}
}
