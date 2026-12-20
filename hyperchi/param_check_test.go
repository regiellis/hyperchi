package hyperchi

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// TestParamUnknownKeyFailsInDevelopment: a handler asking for a parameter its
// route does not declare used to get "" silently. In development the request
// now fails with the pattern and the parameters it has.
func TestParamUnknownKeyFailsInDevelopment(t *testing.T) {
	app := New()
	app.Get("/users/{id}", func(c *Context) error {
		return c.Text("user " + c.Param("uid"))
	})
	app.Group("/orgs/{org}", func(r *HyperChi) {
		r.Get("/teams/{team}", func(c *Context) error {
			return c.Text(c.Param("org") + "/" + c.Param("team"))
		})
	})

	req := httptest.NewRequest(http.MethodGet, "/users/7", nil)
	req.Header.Set("Accept", "application/json")
	w := serve(app, req)
	if w.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, body %q", w.Code, w.Body.String())
	}
	if strings.Contains(w.Body.String(), "user ") {
		t.Fatalf("handler kept running after the bad Param: %q", w.Body.String())
	}

	// Parameters from an enclosing group count.
	w = serve(app, httptest.NewRequest(http.MethodGet, "/orgs/acme/teams/core", nil))
	if w.Code != http.StatusOK || w.Body.String() != "acme/core" {
		t.Fatalf("group params: %d %q", w.Code, w.Body.String())
	}
}

func TestMissingParamErrorNamesPatternAndKeys(t *testing.T) {
	err := &missingParamError{pattern: "/users/{id}", key: "uid", keys: []string{"id"}}
	want := `hyperchi: Param("uid"): route "/users/{id}" has parameters id`
	if err.Error() != want {
		t.Fatalf("Error() = %q, want %q", err.Error(), want)
	}
}

// TestParamUnknownKeyIsEmptyInProduction keeps chi's behavior outside
// development, and for Contexts built outside a route.
func TestParamUnknownKeyIsEmptyInProduction(t *testing.T) {
	app := New()
	app.Config.Server.Environment = "production"
	app.Get("/users/{id}", func(c *Context) error {
		return c.Text("[" + c.Param("uid") + "]")
	})
	w := serve(app, httptest.NewRequest(http.MethodGet, "/users/7", nil))
	if w.Code != http.StatusOK || w.Body.String() != "[]" {
		t.Fatalf("production: %d %q", w.Code, w.Body.String())
	}

	dev := New()
	c := dev.NewContext(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/", nil))
	if got := c.Param("anything"); got != "" {
		t.Fatalf("unrouted Param = %q", got)
	}
}
