package hyperchi

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type cartItem struct {
	SKU string `json:"sku"`
	Qty int    `json:"qty"`
}

func TestSessionKeyRoundTrip(t *testing.T) {
	key := NewSessionKey[[]cartItem]("test-cart")
	s := &KVSession{Data: map[string]any{}}

	got, err := key.Get(s)
	if err != nil || got != nil || key.Has(s) {
		t.Fatalf("empty session: %v, %v, has=%v", got, err, key.Has(s))
	}
	if err := key.Set(s, []cartItem{{SKU: "a", Qty: 2}}); err != nil {
		t.Fatal(err)
	}
	got, err = key.Get(s)
	if err != nil || len(got) != 1 || got[0].Qty != 2 {
		t.Fatalf("same-request Get = %+v, %v", got, err)
	}

	// A session loaded from the store holds JSON-decoded values.
	s.Data["test-cart"] = []any{map[string]any{"sku": "b", "qty": float64(3)}}
	got, err = key.Get(s)
	if err != nil || len(got) != 1 || got[0].SKU != "b" || got[0].Qty != 3 {
		t.Fatalf("stored Get = %+v, %v", got, err)
	}

	s.Data["test-cart"] = "not a cart"
	if _, err := key.Get(s); err == nil || !strings.Contains(err.Error(), `"test-cart"`) {
		t.Fatalf("wrong stored type: %v", err)
	}

	if err := key.Delete(s); err != nil || key.Has(s) {
		t.Fatalf("Delete: %v", err)
	}
}

func TestSessionKeyNeedsASession(t *testing.T) {
	key := NewSessionKey[int]("test-count")
	if _, err := key.Get(nil); !errors.Is(err, ErrNoSession) {
		t.Fatalf("Get(nil) = %v", err)
	}
	if err := key.Set(nil, 1); !errors.Is(err, ErrNoSession) {
		t.Fatalf("Set(nil) = %v", err)
	}
	if err := key.Delete(nil); !errors.Is(err, ErrNoSession) {
		t.Fatalf("Delete(nil) = %v", err)
	}
}

func TestSessionKeyRejectsUnencodableValues(t *testing.T) {
	key := NewSessionKey[chan int]("test-chan")
	s := &KVSession{Data: map[string]any{}}
	if err := key.Set(s, make(chan int)); err == nil || key.Has(s) {
		t.Fatalf("Set(chan) = %v", err)
	}
}

func TestTypedNameDeclaredTwiceWithAnotherTypePanics(t *testing.T) {
	NewSessionKey[string]("test-dup")
	NewSessionKey[string]("test-dup") // same type: fine
	defer func() {
		if recover() == nil {
			t.Fatal("redeclaring a session key with another type did not panic")
		}
	}()
	NewSessionKey[int]("test-dup")
}

func TestEventAndSignalNameCollisionPanics(t *testing.T) {
	NewEvent[cartItem]("test-collide")
	defer func() {
		if recover() == nil {
			t.Fatal("a signal reusing an event name did not panic")
		}
	}()
	NewSignal("test-collide")
}

func TestEventFireSetsHXTrigger(t *testing.T) {
	saved := NewEvent[cartItem]("test-saved")
	changed := NewSignal("test-changed")
	app := New()
	app.Get("/", func(c *Context) error {
		return saved.Fire(changed.Fire(c.HX()), cartItem{SKU: "a", Qty: 1}).NoContent()
	})
	w := serve(app, httptest.NewRequest(http.MethodGet, "/", nil))
	got := w.Header().Get("HX-Trigger")
	if !strings.Contains(got, `"test-saved":{"sku":"a","qty":1}`) || !strings.Contains(got, `"test-changed"`) {
		t.Fatalf("HX-Trigger = %q", got)
	}
	if saved.Name() != "test-saved" || changed.Name() != "test-changed" {
		t.Fatal("Name")
	}
}

// TestEventTemplateFunc: templates name events through the event function,
// which fails in development for an undeclared name.
func TestEventTemplateFunc(t *testing.T) {
	NewSignal("test-refresh")
	dir := t.TempDir()
	body := `{{define "ok"}}<div hx-trigger="{{event "test-refresh"}} from:body"></div>{{end}}` +
		`{{define "typo"}}<div hx-trigger="{{event "test-refrsh"}} from:body"></div>{{end}}`
	if err := os.WriteFile(filepath.Join(dir, "e.tmpl"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	app := New()
	if err := app.LoadTemplates(filepath.Join(dir, "*.tmpl")); err != nil {
		t.Fatal(err)
	}
	got, err := app.renderFragment(nil, "ok", nil)
	if err != nil || !strings.Contains(got, `hx-trigger="test-refresh from:body"`) {
		t.Fatalf("ok = %q, %v", got, err)
	}
	if _, err := app.renderFragment(nil, "typo", nil); err == nil || !strings.Contains(err.Error(), "test-refrsh") {
		t.Fatalf("typo in development: %v", err)
	}
	app.Config.Server.Environment = "production"
	if got, err := app.renderFragment(nil, "typo", nil); err != nil || !strings.Contains(got, "test-refrsh") {
		t.Fatalf("typo in production = %q, %v", got, err)
	}
}
