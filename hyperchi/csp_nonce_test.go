package hyperchi

import (
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"testing/fstest"
)

var nonceInHeader = regexp.MustCompile(`'nonce-([^']+)'`)

// nonceApp is a production app behind Middleware.Security with one route that
// renders the nonce from the template and from the Context.
func nonceApp(t *testing.T, policy string, withSecurity bool) *HyperChi {
	t.Helper()
	app := productionTestApp(t)
	app.Config.Security.CSPPolicy = policy
	if err := app.LoadTemplatesFS(fstest.MapFS{
		"t/page.tmpl": {Data: []byte(`{{define "page"}}<script nonce="{{.cspNonce}}">go()</script>{{end}}`)},
	}, "t/*.tmpl"); err != nil {
		t.Fatal(err)
	}
	if withSecurity {
		app.Use(app.Middleware.Security())
	}
	app.Get("/", func(c *Context) error {
		c.Response().Header().Set("X-Context-Nonce", c.CSPNonce())
		return c.Fragment("page", nil)
	})
	return app
}

func headerNonce(t *testing.T, w *httptest.ResponseRecorder) string {
	t.Helper()
	m := nonceInHeader.FindStringSubmatch(w.Header().Get("Content-Security-Policy"))
	if m == nil {
		t.Fatalf("CSP %q carries no nonce", w.Header().Get("Content-Security-Policy"))
	}
	return m[1]
}

func TestSecurityNonceReachesHeaderTemplateAndContext(t *testing.T) {
	app := nonceApp(t, "", true)
	seen := map[string]bool{}
	for range 3 {
		w := serve(app, httptest.NewRequest(http.MethodGet, "/", nil))
		nonce := headerNonce(t, w)
		if len(nonce) < 22 {
			t.Errorf("nonce %q is shorter than 128 bits of base64", nonce)
		}
		if !strings.Contains(w.Body.String(), `<script nonce="`+nonce+`">`) {
			t.Errorf("body %q does not carry the header nonce %q", w.Body.String(), nonce)
		}
		if got := w.Header().Get("X-Context-Nonce"); got != nonce {
			t.Errorf("c.CSPNonce() = %q, header nonce %q", got, nonce)
		}
		if seen[nonce] {
			t.Errorf("nonce %q repeated across responses", nonce)
		}
		seen[nonce] = true
	}
}

func TestSecurityNonceFillsCustomPolicyPlaceholder(t *testing.T) {
	app := nonceApp(t, "default-src 'self'; script-src 'self' 'nonce-{nonce}'", true)
	w := serve(app, httptest.NewRequest(http.MethodGet, "/", nil))
	csp := w.Header().Get("Content-Security-Policy")
	if strings.Contains(csp, "{nonce}") {
		t.Fatalf("placeholder left in CSP %q", csp)
	}
	if nonce := headerNonce(t, w); !strings.Contains(w.Body.String(), `nonce="`+nonce+`"`) {
		t.Errorf("body %q does not carry the policy nonce %q", w.Body.String(), nonce)
	}
}

func TestSecurityCustomPolicyWithoutPlaceholderIsSentAsWritten(t *testing.T) {
	const policy = "default-src 'self'"
	app := nonceApp(t, policy, true)
	w := serve(app, httptest.NewRequest(http.MethodGet, "/", nil))
	if got := w.Header().Get("Content-Security-Policy"); got != policy {
		t.Errorf("CSP %q, want %q", got, policy)
	}
}

// Request parameters merge into template data, so the nonce key is always set
// from the request context: a visitor cannot choose it.
func TestCSPNonceIgnoresARequestParameter(t *testing.T) {
	for _, withSecurity := range []bool{true, false} {
		app := nonceApp(t, "", withSecurity)
		w := serve(app, httptest.NewRequest(http.MethodGet, "/?cspNonce=chosen", nil))
		if strings.Contains(w.Body.String(), "chosen") {
			t.Errorf("security=%v: query parameter reached the nonce: %q", withSecurity, w.Body.String())
		}
		if !withSecurity && !strings.Contains(w.Body.String(), `<script nonce="">`) {
			t.Errorf("without Security the nonce should be empty, body %q", w.Body.String())
		}
	}
}

func TestSecurityNonceRendersInDevelopmentWithoutCSP(t *testing.T) {
	app := nonceApp(t, "", true)
	app.Config.Server.Environment = "development" // Security reads it per request
	w := serve(app, httptest.NewRequest(http.MethodGet, "/", nil))
	if csp := w.Header().Get("Content-Security-Policy"); csp != "" {
		t.Fatalf("development sent CSP %q", csp)
	}
	if strings.Contains(w.Body.String(), `nonce=""`) {
		t.Errorf("development rendered an empty nonce: %q", w.Body.String())
	}
}
