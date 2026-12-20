// Package studio is the HyperChi Studio server: a development-only design
// tool that sits in front of a running app. It shows the app on a canvas,
// edits the project's plain CSS files and design tokens in place, and runs a
// coding agent (Claude Code or Codex, through their command lines) with the
// same tools and a design guide.
//
// The editor inspects a script-disabled copy of the app. Interactive app
// pages run on a separate loopback origin with no Studio API.
package studio

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io/fs"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/regiellis/hyperchi/cmd/hyperchi/internal/studio/cssfile"
)

//go:embed ui
var uiFS embed.FS

// Options configures a studio server.
type Options struct {
	Dir       string // project directory
	AppURL    string // the running app, such as http://127.0.0.1:8080
	Host      string // loopback editor address
	Share     bool   // enable the separate LAN snapshot listener
	Port      int    // first port to try; the next free one is used
	Agent     string // default agent: "claude" or "codex"
	Model     string // model passed to the agent; "" leaves the agent's default
	UseAPIKey bool   // let the agent bill ANTHROPIC_API_KEY / OPENAI_API_KEY
	Logf      func(format string, args ...any)
}

// Server is one studio session.
type Server struct {
	opts       Options
	project    *Project
	app        *url.URL
	token      string
	mcpToken   string
	liveOrigin string
	preview    *previewShare
	addr       string // host:port the agent's MCP client dials (loopback)
	chrome     string // headless browser for screenshots and layout checks, or ""
	hub        *hub
	runs       *runner

	seenMu sync.Mutex
	seen   map[string]string // the watcher's last view of the files

	tmpOnce sync.Once
	tmpDir  string
	tmpErr  error

	mu     sync.Mutex
	canvas Canvas
}

// Canvas is what the studio's browser tab last reported: the page on the
// canvas and the selected element. The agent reads it through get_context.
type Canvas struct {
	URL       string     `json:"url"`
	Width     int        `json:"width"`
	Theme     string     `json:"theme"`
	Selection *Selection `json:"selection,omitempty"`
}

// Selection is the element selected on the canvas.
type Selection struct {
	Path    string         `json:"path"` // a CSS selector that finds it
	Tag     string         `json:"tag"`
	ID      string         `json:"id,omitempty"`
	Classes []string       `json:"classes,omitempty"`
	Text    string         `json:"text,omitempty"`
	HTML    string         `json:"html,omitempty"`
	Source  string         `json:"source,omitempty"` // "file:line" from the element's data-hc-src stamp
	Box     map[string]int `json:"box,omitempty"`
	Rules   []MatchedRule  `json:"rules,omitempty"`
}

// MatchedRule is a style rule the browser says applies to the selection.
type MatchedRule struct {
	Href     string   `json:"href"`
	Selector string   `json:"selector"`
	Context  []string `json:"context,omitempty"`
	Nth      int      `json:"nth"`
	File     string   `json:"file,omitempty"`
	Line     int      `json:"line,omitempty"`
}

// New prepares a studio for the project in opts.Dir.
func New(opts Options) (*Server, error) {
	if opts.Host == "" || opts.Host == "localhost" {
		opts.Host = "127.0.0.1"
	}
	if ip := net.ParseIP(opts.Host); ip == nil || !ip.IsLoopback() {
		return nil, errors.New("studio: the editor needs a loopback --host; use --share for LAN previews")
	}
	app, err := url.Parse(opts.AppURL)
	if err != nil || app.Host == "" || (app.Scheme != "http" && app.Scheme != "https") || app.User != nil {
		return nil, fmt.Errorf("studio: --app %q is not a URL like http://127.0.0.1:8080", opts.AppURL)
	}
	if opts.Logf == nil {
		opts.Logf = func(string, ...any) {}
	}
	project, err := OpenProject(opts.Dir)
	if err != nil {
		return nil, err
	}
	s := &Server{
		opts: opts, project: project, app: app,
		token: rand.Text(), mcpToken: rand.Text(), hub: newHub(),
		canvas: Canvas{URL: "/", Width: 1280},
	}
	for _, name := range []string{"google-chrome", "chromium", "chromium-browser", "chrome"} {
		if p, err := exec.LookPath(name); err == nil {
			s.chrome = p
			break
		}
	}
	s.runs = newRunner(s)
	return s, nil
}

// Serve listens on the first free port from opts.Port and blocks until ctx
// ends. ready is called with the URLs to open once the listener is up.
func (s *Server) Serve(ctx context.Context, ready func(urls []string)) (serveErr error) {
	defer func() { serveErr = errors.Join(serveErr, s.project.Close()) }()
	var ln net.Listener
	var err error
	port := s.opts.Port
	for range 50 {
		ln, err = net.Listen("tcp", net.JoinHostPort(s.opts.Host, fmt.Sprint(port)))
		if err == nil {
			break
		}
		port++
	}
	if err != nil {
		return fmt.Errorf("studio: no free port from %d: %w", s.opts.Port, err)
	}
	defer func() { _ = ln.Close() }()
	s.addr = ln.Addr().String()
	live, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return fmt.Errorf("studio live preview: %w", err)
	}
	defer func() { _ = live.Close() }()
	// Cookies have no port boundary. localhost is distinct from the editor's
	// numeric loopback host, including when the editor is bound to ::1.
	liveHost := net.JoinHostPort("localhost", fmt.Sprint(live.Addr().(*net.TCPAddr).Port))
	s.liveOrigin = "http://" + liveHost
	type endpoint struct {
		listener net.Listener
		handler  http.Handler
	}
	endpoints := []endpoint{{ln, s.handler()}, {live, s.liveHandler(liveHost)}}
	if s.opts.Share {
		if s.chrome == "" {
			return errors.New("studio: --share needs Chrome or Chromium to render snapshots")
		}
		preview, listener, err := newPreviewShare()
		if err != nil {
			return err
		}
		s.preview = preview
		endpoints = append(endpoints, endpoint{listener, preview})
	}
	run, cancel := context.WithCancel(ctx)
	defer cancel()
	var workers sync.WaitGroup
	workers.Go(func() { s.watch(run) })
	results := make(chan error, len(endpoints))
	servers := make([]*http.Server, 0, len(endpoints))
	for _, ep := range endpoints {
		srv := &http.Server{
			Handler:           ep.handler,
			BaseContext:       func(net.Listener) context.Context { return run },
			ReadHeaderTimeout: 5 * time.Second,
			ReadTimeout:       30 * time.Second,
			IdleTimeout:       30 * time.Second,
			MaxHeaderBytes:    32 << 10,
		}
		if s.preview != nil && ep.handler == s.preview {
			srv.WriteTimeout = 20 * time.Second
		}
		servers = append(servers, srv)
		workers.Go(func() { results <- srv.Serve(ep.listener) })
	}
	ready([]string{"http://" + s.addr + "/__studio/?token=" + s.token})
	select {
	case <-ctx.Done():
	case err = <-results:
	}
	// Cancel active probes, proxies and SSE readers before draining HTTP.
	// An in-flight chat request may still be starting its runner, so stop it
	// after all request handlers return and before removing its work directory.
	cancel()
	for _, srv := range servers {
		_ = srv.Shutdown(context.Background())
	}
	workers.Wait()
	s.runs.stop()
	if s.tmpDir != "" {
		if cleanup := os.RemoveAll(s.tmpDir); cleanup != nil {
			s.opts.Logf("studio: remove %s: %v", s.tmpDir, cleanup)
		}
	}
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

const cookieName = "hyperchi_studio"

func (s *Server) handler() http.Handler {
	mux := http.NewServeMux()
	static, err := fs.Sub(uiFS, "ui")
	if err != nil {
		panic(err) // the embedded tree always has ui/
	}
	files := http.StripPrefix("/__studio/", http.FileServerFS(static))

	mux.HandleFunc("GET /__studio/{$}", s.page(files))
	mux.Handle("GET /__studio/probe.html", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// This static harness requires no editor session and does not issue one.
		w.Header().Set("Content-Security-Policy", "default-src 'self'; frame-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; frame-ancestors 'none'; base-uri 'none'")
		w.Header().Set("Referrer-Policy", "no-referrer")
		noStore(files).ServeHTTP(w, r)
	}))
	mux.HandleFunc("GET /__studio/live.html", http.NotFound)
	mux.HandleFunc("GET /__studio/live.js", http.NotFound)
	mux.Handle("GET /__studio/", noStore(files))
	mux.HandleFunc("GET /__studio/api/state", s.auth(s.handleState))
	mux.HandleFunc("POST /__studio/api/canvas", s.auth(s.handleCanvas))
	mux.HandleFunc("POST /__studio/api/inspect", s.auth(s.handleInspect))
	mux.HandleFunc("POST /__studio/api/tokens", s.auth(s.handleSetTokens))
	mux.HandleFunc("POST /__studio/api/styles", s.auth(s.handleSetStyles))
	mux.HandleFunc("POST /__studio/api/text", s.auth(s.handleSetText))
	mux.HandleFunc("POST /__studio/api/own-style", s.auth(s.handleOwnStyle))
	mux.HandleFunc("POST /__studio/api/structure", s.auth(s.handleStructure))
	mux.HandleFunc("POST /__studio/api/undo", s.auth(s.handleUndo))
	mux.HandleFunc("POST /__studio/api/chat", s.auth(s.handleChat))
	mux.HandleFunc("POST /__studio/api/stop", s.auth(s.handleStop))
	mux.HandleFunc("GET /__studio/api/events", s.auth(s.hub.serve))
	mux.HandleFunc("POST /__studio/api/share", s.auth(s.handleShare))
	mux.HandleFunc("POST /__studio/mcp", func(w http.ResponseWriter, r *http.Request) {
		token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !ok || (!s.tokenOK(token) && subtle.ConstantTimeCompare([]byte(token), []byte(s.mcpToken)) != 1) {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "missing or wrong MCP bearer token"})
			return
		}
		s.handleMCP(w, r)
	})
	mux.HandleFunc("/__studio/", http.NotFound)
	mux.Handle("/", s.proxy(false))
	guarded := http.NewCrossOriginProtection().Handler(mux)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.addr != "" && r.Host != s.addr {
			http.Error(w, "unknown editor host", http.StatusForbidden)
			return
		}
		if r.Header.Get("Service-Worker") != "" {
			http.Error(w, "service workers are disabled on the editor", http.StatusForbidden)
			return
		}
		guarded.ServeHTTP(w, r)
	})
}

// page serves a studio HTML page. A request carrying ?token= trades it for
// the session cookie and is redirected to the clean URL, so the token does
// not stay in the address bar or the history.
func (s *Server) page(files http.Handler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Frame-Options", "DENY")
		if t := r.URL.Query().Get("token"); t != "" {
			if !s.tokenOK(t) {
				http.Error(w, "studio: wrong token; use the URL the studio printed", http.StatusForbidden)
				return
			}
			http.SetCookie(w, &http.Cookie{
				Name: cookieName, Value: s.token, Path: "/__studio/",
				HttpOnly: true, SameSite: http.SameSiteStrictMode,
			})
			q := r.URL.Query()
			q.Del("token")
			clean := *r.URL
			clean.RawQuery = q.Encode()
			http.Redirect(w, r, clean.String(), http.StatusSeeOther)
			return
		}
		if !s.authorized(r) {
			http.Error(w, "studio: open the URL the studio printed when it started (it carries the session token)", http.StatusForbidden)
			return
		}
		noStore(files).ServeHTTP(w, r)
	}
}

func noStore(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		h.ServeHTTP(w, r)
	})
}

func (s *Server) tokenOK(t string) bool {
	return subtle.ConstantTimeCompare([]byte(t), []byte(s.token)) == 1
}

// authorized accepts the session cookie (the browser tab) or a bearer token
// (a local editor API client).
func (s *Server) authorized(r *http.Request) bool {
	if c, err := r.Cookie(cookieName); err == nil && s.tokenOK(c.Value) {
		return true
	}
	if t, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer "); ok && s.tokenOK(t) {
		return true
	}
	return false
}

// auth requires the editor credential, and browser writes must originate
// at the numeric editor origin.
func (s *Server) auth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !s.authorized(r) {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "missing or wrong studio token"})
			return
		}
		if origin := r.Header.Get("Origin"); origin != "" && r.Method != http.MethodGet {
			u, err := url.Parse(origin)
			if err != nil || u.Scheme != "http" || u.Host != r.Host {
				writeJSON(w, http.StatusForbidden, map[string]string{"error": "cross-origin request refused"})
				return
			}
		}
		next(w, r)
	}
}

// proxy serves the script-disabled inspection copy or the isolated live app.
func (s *Server) proxy(live bool) http.Handler {
	rp := &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.SetURL(s.app)
			pr.Out.Host = pr.In.Host
			pr.SetXForwarded()
			cookies := pr.Out.Cookies()
			pr.Out.Header.Del("Cookie")
			for _, cookie := range cookies {
				if cookie.Name != cookieName {
					pr.Out.AddCookie(cookie)
				}
			}
			auth := pr.Out.Header.Get("Authorization")
			if auth == "Bearer "+s.token || auth == "Bearer "+s.mcpToken {
				pr.Out.Header.Del("Authorization")
			}
		},
		ModifyResponse: func(res *http.Response) error {
			res.Header.Del("X-Frame-Options")
			res.Header.Del("Clear-Site-Data")
			res.Header.Set("Referrer-Policy", "no-referrer")
			res.Header.Set("X-Content-Type-Options", "nosniff")
			res.Header.Set("Cache-Control", "no-store")
			if live {
				allowLiveFraming(res.Header, "http://"+s.addr)
			} else {
				res.Header.Set("Content-Security-Policy", "sandbox allow-same-origin; script-src 'none'; worker-src 'none'; object-src 'none'; frame-src 'none'; base-uri 'self'; form-action 'none'; frame-ancestors 'self'")
			}
			// Reserve the editor cookie even if an app sets a cookie with the same name.
			values := res.Header.Values("Set-Cookie")
			res.Header.Del("Set-Cookie")
			for _, value := range values {
				if c, err := http.ParseSetCookie(value); err == nil && c.Name != cookieName {
					res.Header.Add("Set-Cookie", value)
				}
			}
			return nil
		},
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusBadGateway)
			_, werr := fmt.Fprintf(w, `<!doctype html><meta charset="utf-8"><body style="font:16px system-ui;padding:3rem;color:#444">
<h1 style="font-size:1.25rem">The app is not answering at %s</h1>
<p>Start it (<code>task dev</code>) and reload this frame, or run the studio with <code>--app</code> pointing at it.</p>`, html.EscapeString(s.app.String()))
			if werr != nil {
				s.opts.Logf("studio: proxy error page: %v (after %v)", werr, err)
			}
		},
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !live && (r.Method != "GET" && r.Method != "HEAD" || r.Header.Get("Upgrade") != "") {
			http.Error(w, "inspection is read-only", http.StatusMethodNotAllowed)
			return
		}
		rp.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		// The client went away; there is no one left to tell.
		return
	}
}

func readJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 32<<20)
	if err := json.NewDecoder(r.Body).Decode(v); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "unreadable JSON body: " + err.Error()})
		return false
	}
	return true
}

// SheetInfo is one stylesheet with its tokens, for the panel and the agent.
type SheetInfo struct {
	File   string          `json:"file"`
	Rules  int             `json:"rules"`
	Tokens []cssfile.Token `json:"tokens"`
}

// State is what the studio page loads at start and after every change.
type State struct {
	Project    string      `json:"project"`
	Root       string      `json:"root"`
	App        string      `json:"app"`
	Sheets     []SheetInfo `json:"sheets"`
	Agent      string      `json:"agent"`
	Agents     []AgentInfo `json:"agents"`
	Themes     []Theme     `json:"themes"`
	Screenshot bool        `json:"screenshot"` // a headless browser was found
	LiveOrigin string      `json:"liveOrigin"`
	Sharing    bool        `json:"sharing"`
	DesignDoc  bool        `json:"designDoc"`
}

func (s *Server) state() (State, error) {
	files, err := s.project.Stylesheets()
	if err != nil {
		return State{}, err
	}
	st := State{
		Project: lastElem(s.project.Root), Root: s.project.Root, App: s.app.String(),
		Agent: s.opts.Agent, Agents: s.runs.agents(), Screenshot: s.chrome != "",
		DesignDoc: s.project.DesignDoc() != "", Sharing: s.preview != nil, LiveOrigin: s.liveOrigin,
	}
	for _, file := range files {
		sheet, err := s.project.Sheet(file)
		if err != nil {
			return State{}, err
		}
		tokens := sheet.Tokens()
		if tokens == nil {
			tokens = []cssfile.Token{}
		}
		st.Sheets = append(st.Sheets, SheetInfo{File: file, Rules: len(sheet.Rules), Tokens: tokens})
	}
	st.Themes = themes(st.Sheets)
	if st.Themes == nil {
		st.Themes = []Theme{}
	}
	return st, nil
}

func lastElem(p string) string {
	p = strings.TrimRight(p, string(os.PathSeparator))
	if i := strings.LastIndexByte(p, os.PathSeparator); i >= 0 {
		return p[i+1:]
	}
	return p
}

func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	st, err := s.state()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (s *Server) handleCanvas(w http.ResponseWriter, r *http.Request) {
	var c Canvas
	if !readJSON(w, r, &c) {
		return
	}
	if !validAppPath(c.URL) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "use a path in the app"})
		return
	}
	s.mu.Lock()
	s.canvas = c
	s.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) currentCanvas() Canvas {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.canvas
}

// writeResult is the answer to every write: what changed and what was
// measured afterwards.
type writeResult struct {
	Files  []string `json:"files"`
	Issues []Issue  `json:"issues"`
}

func (s *Server) handleSetTokens(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Edits []TokenEdit `json:"edits"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	files, issues, err := s.project.SetTokens(body.Edits)
	s.finishWrite(w, files, issues, err)
}

func (s *Server) handleSetStyles(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Edits []StyleEdit `json:"edits"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	files, issues, err := s.project.SetStyles(body.Edits)
	s.finishWrite(w, files, issues, err)
}

// handleSetText writes text edited on the canvas into its template. The page
// already shows the new text, so the tabs are told not to reload: the app
// renders it itself once it reloads its templates.
func (s *Server) handleSetText(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Source string `json:"source"`
		Tag    string `json:"tag"`
		Old    string `json:"old"`
		Text   string `json:"text"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	src, err := s.project.SetText(body.Source, body.Tag, body.Old, body.Text)
	if err != nil {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]string{"error": err.Error()})
		return
	}
	now := s.snapshot()
	s.seenMu.Lock()
	s.seen = now
	s.seenMu.Unlock()
	s.hub.send("changed", map[string]any{"files": []string{src.File}, "quiet": true})
	writeJSON(w, http.StatusOK, map[string]any{"file": src.File, "line": src.Line})
}

// handleOwnStyle gives the selected layer a class of its own and a rule to
// go with it.
func (s *Server) handleOwnStyle(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Source  string   `json:"source"`
		Tag     string   `json:"tag"`
		Classes []string `json:"classes"`
		Name    string   `json:"name"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	files, err := s.project.OwnStyle(body.Source, body.Tag, body.Classes, strings.TrimSpace(body.Name))
	s.finishWrite(w, files, nil, err)
}

// handleStructure moves, copies, removes, inserts, or names a layer in its
// template.
func (s *Server) handleStructure(w http.ResponseWriter, r *http.Request) {
	var edit StructureEdit
	if !readJSON(w, r, &edit) {
		return
	}
	file, err := s.project.EditStructure(edit)
	if err != nil {
		s.finishWrite(w, nil, nil, err)
		return
	}
	s.finishWrite(w, []string{file}, nil, nil)
}

func (s *Server) handleUndo(w http.ResponseWriter, r *http.Request) {
	files, err := s.project.Undo()
	var conflict *undoConflict
	if errors.As(err, &conflict) {
		writeJSON(w, http.StatusConflict, map[string]any{"error": err.Error(), "changes": conflict.Changes})
		return
	}
	s.finishWrite(w, files, nil, err)
}

func (s *Server) finishWrite(w http.ResponseWriter, files []string, issues []Issue, err error) {
	if err != nil {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]string{"error": err.Error()})
		return
	}
	s.changed(files)
	if issues == nil {
		issues = []Issue{}
	}
	writeJSON(w, http.StatusOK, writeResult{Files: files, Issues: issues})
}

// changed tells every open studio tab that the studio rewrote files, and
// shows the watcher the new files so it does not report them a second time.
func (s *Server) changed(files []string) {
	if len(files) == 0 {
		return
	}
	now := s.snapshot()
	s.seenMu.Lock()
	s.seen = now
	s.seenMu.Unlock()
	s.hub.send("changed", map[string]any{"files": files})
}

// inspectedRule is a matched rule as the file has it, declarations in order.
type inspectedRule struct {
	File         string          `json:"file,omitempty"`
	Line         int             `json:"line,omitempty"`
	Selector     string          `json:"selector"`
	Declarations []inspectedDecl `json:"declarations"`
}

type inspectedDecl struct {
	Prop      string `json:"prop"`
	Value     string `json:"value"`
	Important bool   `json:"important,omitempty"`
}

// handleInspect answers the inspector: for each rule the browser matched,
// the declarations as written in the file, and the template lines the
// element comes from.
func (s *Server) handleInspect(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Selection Selection `json:"selection"`
	}
	if !readJSON(w, r, &body) {
		return
	}
	rules := make([]inspectedRule, 0, len(body.Selection.Rules))
	for _, m := range body.Selection.Rules {
		out := inspectedRule{Selector: m.Selector, Declarations: []inspectedDecl{}}
		if file, err := s.project.SheetFile(pathOf(m.Href)); err == nil {
			if sheet, err := s.project.Sheet(file); err == nil {
				if idx := sheet.Find(m.Selector, m.Context, m.Nth); idx >= 0 {
					rule := sheet.Rules[idx]
					out.File, out.Line, out.Selector = file, rule.Line, rule.Selector
					for _, d := range rule.Decls {
						out.Declarations = append(out.Declarations, inspectedDecl{d.Prop, d.Value, d.Important})
					}
				}
			}
		}
		rules = append(rules, out)
	}
	described := s.describeSelection(&body.Selection)
	writeJSON(w, http.StatusOK, map[string]any{"rules": rules, "templates": described["templates"], "source": described["source"]})
}
