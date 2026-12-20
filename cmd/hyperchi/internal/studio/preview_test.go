package studio

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestPairingLifecycle(t *testing.T) {
	p := &previewShare{host: "preview.test", ticket: "fixture-ticket", image: []byte("PNG fixture"), expires: time.Now().Add(time.Minute)}
	request := func(path string, cookie *http.Cookie) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", "https://preview.test"+path, nil)
		if cookie != nil {
			r.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		p.ServeHTTP(w, r)
		return w
	}
	if w := request("/", nil); w.Code != 403 {
		t.Fatalf("before pairing: %d", w.Code)
	}
	w := request("/pair?code=fixture-ticket", nil)
	if w.Code != 303 || w.Header().Get("Location") != "/" {
		t.Fatalf("pairing: %d", w.Code)
	}
	cookies := w.Result().Cookies()
	if len(cookies) != 1 || !cookies[0].Secure || !cookies[0].HttpOnly {
		t.Fatal("missing secure pairing cookie")
	}
	if w := request("/pair?code=fixture-ticket", nil); w.Code != 403 {
		t.Fatal("ticket was reusable")
	}
	if w := request("/", cookies[0]); w.Code != 200 || w.Header().Get("Content-Type") != "image/png" || w.Body.String() != "PNG fixture" {
		t.Fatal("paired device could not view snapshot")
	}
	if w := request("/__studio/api/state", cookies[0]); w.Code != 404 {
		t.Fatal("preview has editor routes")
	}
	p.expires = time.Now().Add(-time.Second)
	if w := request("/", cookies[0]); w.Code != 410 {
		t.Fatal("expired session remained valid")
	}
}

func TestUndoDetectsExternalEditAcrossBatch(t *testing.T) {
	s, _ := newTestServer(t)
	css, tmpl := "static/css/app.css", "templates/pages/index.tmpl"
	before, err := os.ReadFile(filepath.Join(s.project.Root, tmpl))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.project.commit(map[string][]byte{css: []byte(testCSS), tmpl: before}, map[string][]byte{css: []byte("a{}"), tmpl: []byte("<p>Studio</p>")}); err != nil {
		t.Fatal(err)
	}
	writeProjectFixture(t, s.project.Root, tmpl, "<p>Editor</p>")
	_, err = s.project.Undo()
	conflict, ok := err.(*undoConflict)
	if !ok || conflict.Changes[tmpl] == "" {
		t.Fatalf("want diff, got %v", err)
	}
	if got := readCSS(t, s); got != "a{}" {
		t.Fatal("another file was restored during conflict")
	}
	writeProjectFixture(t, s.project.Root, tmpl, "<p>Studio</p>")
	if _, err := s.project.Undo(); err != nil {
		t.Fatal(err)
	}
	if got := readCSS(t, s); got != testCSS {
		t.Fatal("unmodified batch could not be undone")
	}
}

func writeProjectFixture(t *testing.T, dir, name, data string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
}
