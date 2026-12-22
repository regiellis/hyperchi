package studio

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestInspectionAndLiveOrigins(t *testing.T) {
	s, editor := newTestServer(t)
	var called int
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called++
		if r.Header.Get("Authorization") != "" {
			t.Error("editor authorization reached app")
		}
		if _, err := r.Cookie(cookieName); err == nil {
			t.Error("editor cookie reached app")
		}
		if c, err := r.Cookie("app"); err != nil || c.Value != "test" {
			t.Error("application cookie lost")
		}
		http.SetCookie(w, &http.Cookie{Name: cookieName, Value: "discard"})
		http.SetCookie(w, &http.Cookie{Name: "app", Value: "next"})
		w.Header().Set("Content-Security-Policy", "default-src 'self'")
		w.Header().Set("X-Frame-Options", "DENY")
		_, _ = io.WriteString(w, "application page")
	}))
	defer backend.Close()
	s.app, _ = url.Parse(backend.URL)
	s.addr = "127.0.0.1:8090"
	liveHost := "localhost:28090"
	live := s.liveHandler(liveHost)
	for _, tc := range []struct {
		h                  http.Handler
		host, method, path string
		status             int
		inspect            bool
	}{
		{editor, s.addr, "GET", "/page", 200, true}, {editor, s.addr, "POST", "/page", 405, false},
		{live, liveHost, "GET", "/page", 200, false}, {live, liveHost, "GET", "/__studio/api/state", 404, false},
		{live, s.addr, "GET", "/page", 403, false}, {editor, liveHost, "GET", "/page", 403, false},
		{editor, s.addr, "POST", "/__studio/unknown", 404, false},
	} {
		req := httptest.NewRequest(tc.method, "http://"+tc.host+tc.path, nil)
		req.AddCookie(&http.Cookie{Name: cookieName, Value: s.token})
		req.AddCookie(&http.Cookie{Name: "app", Value: "test"})
		req.Header.Set("Authorization", "Bearer "+s.token)
		rec := httptest.NewRecorder()
		tc.h.ServeHTTP(rec, req)
		if rec.Code != tc.status {
			t.Errorf("%s %s%s = %d, want %d", tc.method, tc.host, tc.path, rec.Code, tc.status)
		}
		if tc.status == 200 {
			csp := strings.Join(rec.Header().Values("Content-Security-Policy"), "; ")
			if !tc.inspect && !strings.Contains(csp, "default-src 'self'") {
				t.Error("live app lost its policy")
			}
			if strings.Contains(csp, "sandbox") != tc.inspect || !strings.Contains(csp, "frame-ancestors") {
				t.Errorf("unexpected app CSP %q", csp)
			}
			if got := rec.Result().Cookies(); len(got) != 1 || got[0].Name != "app" {
				t.Errorf("unexpected cookies: %d", len(got))
			}
		}
	}
	if called != 2 {
		t.Errorf("app served %d requests", called)
	}
}

func TestProbeAndMCPHaveScopedCredentials(t *testing.T) {
	s, h := newTestServer(t)
	in := pageArgs{URL: "/docs?q=1", Width: 390}
	target, err := s.probeURL(in, "check", nil)
	if err != nil || strings.Contains(target, s.token) || strings.Contains(target, s.mcpToken) {
		t.Fatal("probe URL needs no credentials")
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/__studio/probe.html", nil))
	if rec.Code != 200 || len(rec.Result().Cookies()) != 0 {
		t.Fatal("anonymous probe page has an authentication dependency")
	}
	for _, p := range []string{"/__studio/api/state", "/__studio/mcp"} {
		method := "GET"
		if strings.HasSuffix(p, "mcp") {
			method = "POST"
		}
		req := httptest.NewRequest(method, p, strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
		req.Header.Set("Authorization", "Bearer "+s.mcpToken)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		want := http.StatusForbidden
		if method == "POST" {
			want = http.StatusOK
		}
		if rec.Code != want {
			t.Errorf("%s = %d, want %d", p, rec.Code, want)
		}
	}
	cmd, err := s.runs.claudeCmd(context.Background(), "", "", "/tmp")
	if err != nil || strings.Contains(strings.Join(cmd.Args, " "), s.mcpToken) || !slices.Contains(cmd.Args, "--tools") {
		t.Fatal("Claude requires an explicit tool list and credential-free argv")
	}
}

func TestStudioShutdownDrainsWork(t *testing.T) {
	s, _ := newTestServer(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	dir, err := s.workDir()
	if err != nil {
		t.Fatal(err)
	}
	ready := make(chan string, 1)
	done := make(chan error, 1)
	go func() { done <- s.Serve(ctx, func(urls []string) { ready <- urls[0] }) }()
	select {
	case <-ready:
	case err := <-done:
		t.Fatalf("serve: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("timed out starting Studio")
	}
	if !strings.HasPrefix(s.liveOrigin, "http://localhost:") {
		t.Fatal("live app does not have a separate cookie host")
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("timed out stopping Studio")
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Fatal("Studio returned before cleaning session files")
	}
}
