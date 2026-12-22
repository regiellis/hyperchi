package main

import (
	"html"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/regiellis/hyperchi/hyperchi"
	"github.com/regiellis/hyperchi/hyperchi/config"
)

func testApp(t *testing.T) *hyperchi.HyperChi {
	t.Helper()
	return testAppIn(t, "production")
}

func testAppIn(t *testing.T, environment string) *hyperchi.HyperChi {
	t.Helper()
	cfg := config.Default()
	cfg.Server.Environment = environment
	app, err := newApp(cfg)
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

func request(app *hyperchi.HyperChi, target string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, target, nil))
	return rec
}

// Crawl rendered pages so bad template names, broken navigation, missing
// detail records, and missing embedded assets fail together in one check.
func TestPublicSite(t *testing.T) {
	// Development turns a missing template key into an error, so it is crawled too.
	for _, environment := range []string{"production", "development"} {
		t.Run(environment, func(t *testing.T) { crawl(t, testAppIn(t, environment), environment == "production") })
	}
}

func crawl(t *testing.T, app *hyperchi.HyperChi, wantCSP bool) {
	t.Helper()
	links := regexp.MustCompile(`(href|src)="([^"#]+)"`)
	queue := []string{"/"}
	seen := map[string]bool{}
	for len(queue) > 0 {
		path := queue[0]
		queue = queue[1:]
		if seen[path] {
			continue
		}
		seen[path] = true
		rec := request(app, path)
		if rec.Code != http.StatusOK {
			t.Errorf("%s returned %d: %.300s", path, rec.Code, rec.Body.String())
			continue
		}
		if !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/html") {
			continue
		}
		body := rec.Body.String()
		if strings.Contains(body, "ZgotmplZ") {
			t.Errorf("%s contains an invalid template URL", path)
		}
		if wantCSP && !strings.Contains(rec.Header().Get("Content-Security-Policy"), "script-src 'self' 'unsafe-eval'") {
			t.Errorf("%s does not enforce the local-script policy", path)
		}
		for _, match := range links.FindAllStringSubmatch(body, -1) {
			link := html.UnescapeString(match[2])
			if strings.HasPrefix(link, "/") && !strings.HasPrefix(link, "//") {
				queue = append(queue, link)
			} else if strings.HasPrefix(link, "http") && match[1] == "src" {
				t.Errorf("%s depends on external URL %s", path, link)
			}
		}
	}
	for _, path := range []string{"/jobs/senior-aerodynamics-engineer", "/departments/engineering", "/team", "/journal/from-simulation-to-circuit", "/jobs/race-mechanic", "/early-careers", "/system", "/privacy", "/terms"} {
		if !seen[path] {
			t.Errorf("%s is not reachable through site navigation", path)
		}
	}
	t.Logf("crawled %d pages and assets", len(seen))
}

// Every photograph a page can show needs its own description.
func TestImagesHaveAltText(t *testing.T) {
	names := []string{}
	for _, j := range jobs {
		names = append(names, j.Image)
	}
	for _, d := range departments {
		names = append(names, d.Image)
	}
	for _, p := range pages {
		if p.Image != "" {
			names = append(names, p.Image)
		}
	}
	for _, name := range names {
		if imageAlt[name] == "" {
			t.Errorf("%s has no alt text", name)
		}
	}
}

func TestSearchAndMissingPages(t *testing.T) {
	app := testApp(t)
	tests := []struct {
		name, path, want string
		status           int
	}{
		{"search matches", "/search?q=AERODYNAMICS", "Senior Aerodynamics Engineer", http.StatusOK},
		{"search trims spaces", "/search?q=%20%20mechanic%20", "Race Mechanic", http.StatusOK},
		{"empty search", "/search?q=%20", "Try “engineering”", http.StatusOK},
		{"no search matches", "/search?q=xyzzynotfound", "No matches for", http.StatusOK},
		{"search escapes markup", "/search?q=" + url.QueryEscape(`<script>alert(1)</script>`), "&lt;script&gt;", http.StatusOK},

		{"missing page", "/not-a-page", "This grid box is empty", http.StatusNotFound},
		{"missing entry", "/projects/not-a-project", "This grid box is empty", http.StatusNotFound},
		{"hidden asset", "/static/.env", "", http.StatusNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := request(app, tt.path)
			if rec.Code != tt.status || !strings.Contains(rec.Body.String(), tt.want) {
				t.Fatalf("%s: status %d, expected %d and text %q", tt.path, rec.Code, tt.status, tt.want)
			}
			if strings.Contains(rec.Body.String(), "<script>") {
				t.Fatal("unescaped script in response")
			}
		})
	}
}
