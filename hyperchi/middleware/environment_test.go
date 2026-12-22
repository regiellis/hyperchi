package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestStandaloneProductionEnvironment(t *testing.T) {
	t.Setenv("ENVIRONMENT", "production")
	t.Setenv("GO_ENV", "dev")
	t.Setenv("CORS_ORIGINS", "")
	w := httptest.NewRecorder()
	CORS()(Security()(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))).ServeHTTP(w, httptest.NewRequest("GET", "/", nil))
	if w.Header().Get("Content-Security-Policy") == "" || w.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Fatal("standalone middleware ignored production settings")
	}
	t.Setenv("ENVIRONMENT", "")
	t.Setenv("GO_ENV", "")
	t.Setenv("PRODUCTION", "true")
	if IsDevelopment() {
		t.Fatal("PRODUCTION=true did not select production")
	}
}
