package hyperchi

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"sort"
	"sync"
)

// typedNames remembers the value type each session key and event name was
// declared with, so a second declaration of one name with another type, the
// mistake a bare string cannot catch, panics at startup.
type typedNames struct {
	mu    sync.Mutex
	kind  string
	types map[string]reflect.Type
}

var (
	sessionKeyNames = &typedNames{kind: "session key", types: map[string]reflect.Type{}}
	eventNames      = &typedNames{kind: "event", types: map[string]reflect.Type{}}
)

func (n *typedNames) declare(name string, t reflect.Type) {
	if name == "" {
		panic(fmt.Sprintf("hyperchi: empty %s name", n.kind))
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	if prev, ok := n.types[name]; ok && prev != t {
		panic(fmt.Sprintf("hyperchi: %s %q declared as %s and as %s", n.kind, name, prev, t))
	}
	n.types[name] = t
}

func (n *typedNames) declared(name string) bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	_, ok := n.types[name]
	return ok
}

func (n *typedNames) names() []string {
	n.mu.Lock()
	defer n.mu.Unlock()
	out := make([]string, 0, len(n.types))
	for name := range n.types {
		out = append(out, name)
	}
	sort.Strings(out)
	return out
}

// ErrNoSession is returned by SessionKey methods when the request has no
// session: the app needs UseSessions and SessionMiddleware.
var ErrNoSession = errors.New("hyperchi: no session on this request; install UseSessions and SessionMiddleware")

// SessionKey is a session value with one name and one type, declared once:
//
//	var cartKey = hyperchi.NewSessionKey[[]CartItem]("cart")
//
//	cart, err := cartKey.Get(c.Session())
//	err = cartKey.Set(c.Session(), append(cart, item))
//
// A misspelled name is then a compile error at the variable, and a value of
// the wrong type cannot be stored.
type SessionKey[T any] struct{ name string }

// NewSessionKey declares a session key. Declaring the same name with two
// types panics; declare keys as package variables so that happens at startup.
func NewSessionKey[T any](name string) SessionKey[T] {
	sessionKeyNames.declare(name, reflect.TypeFor[T]())
	return SessionKey[T]{name: name}
}

// Name returns the key's name in the session.
func (k SessionKey[T]) Name() string { return k.name }

// Get returns the value, or T's zero value when the session does not hold
// the key. A value loaded from the store comes back from JSON and is
// converted to T; one that does not convert is an error naming the key.
func (k SessionKey[T]) Get(s *KVSession) (T, error) {
	var zero T
	if s == nil {
		return zero, ErrNoSession
	}
	raw, ok := s.Data[k.name]
	if !ok || raw == nil {
		return zero, nil
	}
	if v, ok := raw.(T); ok {
		return v, nil
	}
	b, err := json.Marshal(raw)
	if err != nil {
		return zero, fmt.Errorf("hyperchi: session key %q: re-encode %T: %w", k.name, raw, err)
	}
	var v T
	if err := json.Unmarshal(b, &v); err != nil {
		return zero, fmt.Errorf("hyperchi: session key %q holds %T, not %T: %w", k.name, raw, v, err)
	}
	return v, nil
}

// Has reports whether the session holds the key.
func (k SessionKey[T]) Has(s *KVSession) bool {
	return s != nil && s.Has(k.name)
}

// Set stores v. Sessions are saved as JSON, so a value that cannot be
// encoded is an error here rather than when the session is saved.
func (k SessionKey[T]) Set(s *KVSession, v T) error {
	if s == nil {
		return ErrNoSession
	}
	if _, err := json.Marshal(v); err != nil {
		return fmt.Errorf("hyperchi: session key %q: %T cannot be stored: %w", k.name, v, err)
	}
	s.Set(k.name, v)
	return nil
}

// Delete removes the key from the session.
func (k SessionKey[T]) Delete(s *KVSession) error {
	if s == nil {
		return ErrNoSession
	}
	s.Delete(k.name)
	return nil
}

// Event is a client event fired through HX-Trigger, declared once with the
// type of its detail:
//
//	var itemSaved = hyperchi.NewEvent[ItemSummary]("item-saved")
//
//	return itemSaved.Fire(c.HX(), summary).Fragment("row", item)
//
// Templates name it with the event function, which fails in development for
// a name no Go code declared: hx-trigger="{{event "item-saved"}} from:body".
type Event[T any] struct{ name string }

// NewEvent declares an event. Declaring the same name with two detail types
// panics; declare events as package variables so that happens at startup.
func NewEvent[T any](name string) Event[T] {
	eventNames.declare(name, reflect.TypeFor[T]())
	return Event[T]{name: name}
}

// Name returns the event's name.
func (e Event[T]) Name() string { return e.name }

// Fire triggers the event after the swap with detail, and returns h for
// chaining a response.
func (e Event[T]) Fire(h *HX, detail T) *HX {
	return h.Trigger(e.name, detail)
}

// Signal is an event without a detail.
//
//	var listChanged = hyperchi.NewSignal("list-changed")
//
//	return listChanged.Fire(c.HX()).NoContent()
type Signal struct{ name string }

// NewSignal declares an event without a detail. A name declared as an Event
// and as a Signal panics.
func NewSignal(name string) Signal {
	eventNames.declare(name, nil)
	return Signal{name: name}
}

// Name returns the signal's name.
func (s Signal) Name() string { return s.name }

// Fire triggers the signal after the swap, and returns h for chaining.
func (s Signal) Fire(h *HX) *HX {
	return h.Trigger(s.name)
}

// eventTemplateFunc is the event template function: it returns name, and in
// development fails the render when no NewEvent or NewSignal declared it.
func (g *HyperChi) eventTemplateFunc(name string) (string, error) {
	if g.isDevelopment() && !eventNames.declared(name) {
		return "", fmt.Errorf("hyperchi: event %q is not declared with NewEvent or NewSignal (declared: %v)", name, eventNames.names())
	}
	return name, nil
}
