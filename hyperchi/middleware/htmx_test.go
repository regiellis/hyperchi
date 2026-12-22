package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func serveThrough(mw func(http.Handler) http.Handler, htmx bool) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	if htmx {
		req.Header.Set("HX-Request", "true")
	}
	w := httptest.NewRecorder()
	mw(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })).ServeHTTP(w, req)
	return w
}

// HX-Vary was an invented header no cache reads.
func TestHTMXSendsNoHXVary(t *testing.T) {
	if got := serveThrough(HTMX(), true).Header().Get("HX-Vary"); got != "" {
		t.Errorf("HX-Vary = %q, want none", got)
	}
}

// NoCache treats htmx and browser responses differently, so both vary on
// HX-Request.
func TestNoCacheVariesOnHXRequest(t *testing.T) {
	for _, htmx := range []bool{false, true} {
		if got := serveThrough(NoCache(), htmx).Header().Get("Vary"); got != "HX-Request" {
			t.Errorf("htmx=%v: Vary = %q, want HX-Request", htmx, got)
		}
	}
}
