package hyperchi

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"
)

// The custom provider retains its existing KVStore API. Only the operations
// this fixture exercises are implemented, using two independent SQL handles.
type sqliteSessionFixture struct {
	KVStore
	db *sql.DB
}

func (s sqliteSessionFixture) Get(key string) ([]byte, error) {
	var value []byte
	err := s.db.QueryRow("SELECT value FROM kv WHERE key = ?", key).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrKeyNotFound
	}
	return value, err
}

func (s sqliteSessionFixture) Set(key string, value []byte) error {
	_, err := s.db.Exec("INSERT OR REPLACE INTO kv (key, value) VALUES (?, ?)", key, value)
	return err
}

func (s sqliteSessionFixture) Delete(key string) error {
	_, err := s.db.Exec("DELETE FROM kv WHERE key = ?", key)
	return err
}

func TestCustomKVSessionTransactionAcrossConnections(t *testing.T) {
	dsn := filepath.Join(t.TempDir(), "kv.db") + "?_pragma=busy_timeout(5000)"
	connect := func() (*KVSessionStore, sqliteSessionFixture) {
		t.Helper()
		db, err := sql.Open("sqlite", dsn)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := db.Close(); err != nil {
				t.Error(err)
			}
		})
		if _, err := db.Exec("CREATE TABLE IF NOT EXISTS kv (key TEXT PRIMARY KEY, value BLOB NOT NULL)"); err != nil {
			t.Fatal(err)
		}
		kv := sqliteSessionFixture{db: db}
		registry := NewKVRegistry()
		if err := registry.Register("custom", kv); err != nil {
			t.Fatal(err)
		}
		sessions, err := NewKVSessionStore(registry, KVSessionConfig{
			Backend: "custom",
			ReplaceSession: func(oldKey, key string, value []byte, expiresAt time.Time) error {
				if !expiresAt.IsZero() {
					t.Error("plain KVStore received a storage TTL")
				}
				res, err := db.Exec("UPDATE kv SET key = ?, value = ? WHERE key = ?", key, value, oldKey)
				if err != nil {
					return err
				}
				n, err := res.RowsAffected()
				if err == nil && n == 0 {
					return ErrKeyNotFound
				}
				return err
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		return sessions, kv
	}
	a, raw := connect()
	b, _ := connect()
	// Begin with a record produced by the original session format.
	legacy, err := json.Marshal(KVSession{ID: "legacy", Data: map[string]any{"user": "Ada"}, ExpiresAt: time.Now().Add(time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	if err := raw.Set("session:legacy", legacy); err != nil {
		t.Fatal(err)
	}
	load := func(s *KVSessionStore, id string) *KVSession {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.AddCookie(&http.Cookie{Name: "session_id", Value: id})
		current, err := s.GetSession(req)
		if err != nil {
			t.Fatal(err)
		}
		return current
	}

	left, right := load(a, "legacy"), load(b, "legacy")
	if left.GetString("user") != "Ada" || right.ID != "legacy" {
		t.Fatal("migration lost legacy session")
	}
	stale := load(a, "legacy")
	results := make(chan error, 2)
	go func() { results <- left.Regenerate() }()
	go func() { results <- right.Regenerate() }()
	var successes, revoked int
	for range 2 {
		err := <-results
		switch {
		case err == nil:
			successes++
		case errors.Is(err, ErrKeyNotFound):
			revoked++
		default:
			t.Fatal(err)
		}
	}
	if successes != 1 || revoked != 1 {
		t.Fatalf("rotations successful=%d revoked=%d", successes, revoked)
	}
	stale.Set("theme", "dark")
	if err := stale.Save(); !errors.Is(err, ErrKeyNotFound) {
		t.Fatalf("stale save = %v", err)
	}
	winner := left
	if winner.ID == "legacy" {
		winner = right
	}
	pending := load(b, winner.ID)
	if pending.GetString("user") != "Ada" {
		t.Fatal("rotation lost session data")
	}
	if err := winner.Destroy(); err != nil {
		t.Fatal(err)
	}
	if err := pending.Regenerate(); !errors.Is(err, ErrKeyNotFound) {
		t.Fatalf("rotation after logout = %v", err)
	}

	fresh, err := b.NewSession()
	if err != nil {
		t.Fatal(err)
	}
	if err := fresh.Save(); err != nil {
		t.Fatal(err)
	}
	fresh.Set("language", "fr")
	if err := fresh.Save(); err != nil {
		t.Fatal(err)
	}
	if got := load(a, fresh.ID).GetString("language"); got != "fr" {
		t.Fatalf("fresh session value = %q", got)
	}
}

func TestCustomSessionTransactionKeepsBackendTTL(t *testing.T) {
	backend := NewMemoryAdvancedStore()
	t.Cleanup(func() {
		if err := backend.Close(); err != nil {
			t.Error(err)
		}
	})
	wrapped := struct{ AdvancedKVStore }{backend}
	registry := NewKVRegistry()
	if err := registry.Register("sessions", wrapped); err != nil {
		t.Fatal(err)
	}
	sessions, err := NewKVSessionStore(registry, KVSessionConfig{
		Backend: "sessions", MaxAge: time.Hour, ReplaceSession: backend.ReplaceSession,
	})
	if err != nil {
		t.Fatal(err)
	}
	session, err := sessions.NewSession()
	if err != nil {
		t.Fatal(err)
	}
	if err := session.Save(); err != nil {
		t.Fatal(err)
	}
	if err := session.Regenerate(); err != nil {
		t.Fatal(err)
	}
	ttl, err := wrapped.GetTTL("session:" + session.ID)
	if err != nil || ttl < 59*time.Minute || ttl > time.Hour {
		t.Fatalf("rotated TTL = %s, %v", ttl, err)
	}
}
