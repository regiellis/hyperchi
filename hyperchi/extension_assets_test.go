package hyperchi

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// EnableExtensionAssets serves each embedded htmx 4 extension script whole, as
// JavaScript, under /hyperchi/js/. A stub or a missing file would leave the
// matching hx-* helpers doing nothing in the browser.
func TestExtensionAssetsServeTheEmbeddedScripts(t *testing.T) {
	app := newTemplateApp(t, false)
	app.Extensions().EnableExtensionAssets()
	for file, registers := range map[string]string{
		"hx-sse.js":     "registerExtension('sse'",
		"hx-ws.js":      "registerExtension('ws'",
		"hx-pending.js": "registerExtension('hx-pending'",
	} {
		w := serve(app, httptest.NewRequest(http.MethodGet, "/hyperchi/js/"+file, nil))
		if w.Code != http.StatusOK {
			t.Errorf("%s: status %d", file, w.Code)
			continue
		}
		if ct := w.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/javascript") {
			t.Errorf("%s: Content-Type %q", file, ct)
		}
		if body := w.Body.String(); body != string(loadScriptAsset(file)) || !strings.Contains(body, registers) {
			t.Errorf("%s: served %d bytes, not the embedded extension (want %s)", file, len(body), registers)
		}
	}
}
