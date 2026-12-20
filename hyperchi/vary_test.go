package hyperchi

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// varies reports whether the response's Vary header lists name.
func varies(w *httptest.ResponseRecorder, name string) bool {
	for _, value := range w.Result().Header.Values("Vary") {
		for _, token := range strings.Split(value, ",") {
			if strings.EqualFold(strings.TrimSpace(token), name) {
				return true
			}
		}
	}
	return false
}

// c.View answers one URL with a page or a fragment depending on htmx request
// headers, so a shared cache must key on every header it reads. HX-Request
// alone is not enough: a boosted request and a partial one both send it.
func TestViewVariesOnTheHeadersItNegotiates(t *testing.T) {
	app := newTemplateApp(t, false)
	app.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Vary", "Origin") // as the CORS middleware does
			next.ServeHTTP(w, r)
		})
	})
	app.Get("/", func(c *Context) error { return c.View("page", H{"msg": "hi"}) })

	for name, req := range map[string]*http.Request{
		"browser": httptest.NewRequest(http.MethodGet, "/", nil),
		"htmx":    htmxReq(http.MethodGet, "/"),
	} {
		w := serve(app, req)
		for _, header := range []string{"Origin", "HX-Request", "HX-Request-Type", "HX-Boosted", "HX-History-Restore-Request"} {
			if !varies(w, header) {
				t.Errorf("%s: Vary %q lacks %s", name, w.Result().Header.Values("Vary"), header)
			}
		}
	}
}

// Page and Fragment render the same thing for every request, so they leave
// caches free to share one entry.
func TestPageAndFragmentDoNotVaryOnHTMX(t *testing.T) {
	app := newTemplateApp(t, false)
	app.Get("/page", func(c *Context) error { return c.Page("page", H{"msg": "hi"}) })
	app.Get("/fragment", func(c *Context) error { return c.Fragment("page", H{"msg": "hi"}) })
	for _, path := range []string{"/page", "/fragment"} {
		if w := serve(app, htmxReq(http.MethodGet, path)); varies(w, "HX-Request") {
			t.Errorf("%s: Vary %q, want no HX-Request", path, w.Result().Header.Values("Vary"))
		}
	}
}

func TestRedirectVariesOnHXRequest(t *testing.T) {
	app := newTemplateApp(t, false)
	app.Get("/go", func(c *Context) error { return c.Redirect("/done") })
	for name, req := range map[string]*http.Request{
		"browser": httptest.NewRequest(http.MethodGet, "/go", nil),
		"htmx":    htmxReq(http.MethodGet, "/go"),
	} {
		if w := serve(app, req); !varies(w, "HX-Request") {
			t.Errorf("%s: Vary %q lacks HX-Request", name, w.Result().Header.Values("Vary"))
		}
	}
}

// The error pipeline picks JSON, an htmx fragment, or a page from Accept and
// HX-Request.
func TestErrorResponsesVaryOnAcceptAndHXRequest(t *testing.T) {
	app := newTemplateApp(t, true)
	app.Get("/missing", func(c *Context) error { return NotFound("gone") })
	json := httptest.NewRequest(http.MethodGet, "/missing", nil)
	json.Header.Set("Accept", "application/json")
	for name, req := range map[string]*http.Request{
		"browser": httptest.NewRequest(http.MethodGet, "/missing", nil),
		"htmx":    htmxReq(http.MethodGet, "/missing"),
		"json":    json,
	} {
		w := serve(app, req)
		if w.Code != http.StatusNotFound {
			t.Fatalf("%s: status %d", name, w.Code)
		}
		for _, header := range []string{"Accept", "HX-Request"} {
			if !varies(w, header) {
				t.Errorf("%s: Vary %q lacks %s", name, w.Result().Header.Values("Vary"), header)
			}
		}
	}
}

// Compression adds Accept-Encoding; the htmx tokens must survive beside it.
func TestViewVaryMergesWithCompression(t *testing.T) {
	app := newTemplateApp(t, false)
	app.Use(app.Middleware.Compress())
	app.Get("/", func(c *Context) error { return c.View("page", H{"msg": strings.Repeat("x", 4096)}) })
	req := htmxReq(http.MethodGet, "/")
	req.Header.Set("Accept-Encoding", "gzip")
	w := serve(app, req)
	for _, header := range []string{"Accept-Encoding", "HX-Request", "HX-Request-Type"} {
		if !varies(w, header) {
			t.Errorf("Vary %q lacks %s", w.Result().Header.Values("Vary"), header)
		}
	}
}

// HX-Vary was an invented header no cache reads; the real Vary replaces it.
func TestHTMXMiddlewareSendsNoHXVary(t *testing.T) {
	app := newTemplateApp(t, false)
	app.Use(app.Middleware.HTMX())
	app.Get("/", func(c *Context) error { return c.View("page", nil) })
	if w := serve(app, htmxReq(http.MethodGet, "/")); w.Header().Get("HX-Vary") != "" {
		t.Errorf("HX-Vary = %q, want none", w.Header().Get("HX-Vary"))
	}
}

// NoCache makes htmx responses uncacheable and leaves the rest cacheable, so a
// cache holding the browser's copy must not hand it to an htmx request.
func TestNoCacheVariesOnHXRequest(t *testing.T) {
	app := newTemplateApp(t, false)
	app.Use(app.Middleware.NoCache())
	app.Get("/", func(c *Context) error { return c.Text("ok") })
	for name, req := range map[string]*http.Request{
		"browser": httptest.NewRequest(http.MethodGet, "/", nil),
		"htmx":    htmxReq(http.MethodGet, "/"),
	} {
		if w := serve(app, req); !varies(w, "HX-Request") {
			t.Errorf("%s: Vary %q lacks HX-Request", name, w.Result().Header.Values("Vary"))
		}
	}
}

// A handler that branches on a Context reader gets the matching Vary without
// remembering to add it; one that reads nothing adds nothing.
func TestContextReadersDeclareVary(t *testing.T) {
	cases := map[string]struct {
		read func(c *Context)
		want []string
	}{
		"IsHTMX":     {func(c *Context) { c.IsHTMX() }, []string{"HX-Request"}},
		"WantsJSON":  {func(c *Context) { c.WantsJSON() }, []string{"Accept"}},
		"Target":     {func(c *Context) { c.HX().Target() }, []string{"HX-Target"}},
		"Source":     {func(c *Context) { c.HX().Source() }, []string{"HX-Source"}},
		"CurrentURL": {func(c *Context) { c.HX().CurrentURL() }, []string{"HX-Current-URL"}},
		"Boosted":    {func(c *Context) { c.HX().Boosted() }, []string{"HX-Boosted"}},
		"nothing":    {func(*Context) {}, nil},
	}
	for name, tc := range cases {
		app := newTemplateApp(t, false)
		app.Get("/", func(c *Context) error {
			tc.read(c)
			return c.Text("ok")
		})
		w := serve(app, htmxReq(http.MethodGet, "/"))
		for _, header := range tc.want {
			if !varies(w, header) {
				t.Errorf("%s: Vary %q lacks %s", name, w.Result().Header.Values("Vary"), header)
			}
		}
		if tc.want == nil && len(w.Result().Header.Values("Vary")) != 0 {
			t.Errorf("%s: Vary %q, want none", name, w.Result().Header.Values("Vary"))
		}
	}
}
