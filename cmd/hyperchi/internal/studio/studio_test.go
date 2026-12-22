package studio

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const testCSS = `:root {
    --ink: #0f172a;
    --accent: #059669;
    --radius-md: 0.375rem;
}

:root.dark {
    --ink: #ffffff;
}

.btn {
    padding: 0.5rem 1rem;
    color: var(--ink);
}
@media (min-width: 768px) {
    .btn { padding: 0.75rem 1.5rem; }
}
`

// newTestServer builds a studio over a throwaway project. No app is running
// behind it; these tests exercise the studio's own routes.
func newTestServer(t *testing.T) (*Server, http.Handler) {
	t.Helper()
	dir := t.TempDir()
	for file, body := range map[string]string{
		"static/css/app.css":         testCSS,
		"static/css/vendor.min.css":  "a{b:c}",
		"templates/pages/index.tmpl": "{{define \"index\"}}\n<a class=\"btn\" href=\"/x\">Go</a>\n<p style=\"color:red\">x</p>\n{{end}}\n",
		"secret.css":                 "body{}",
	} {
		full := filepath.Join(dir, filepath.FromSlash(file))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	s, err := New(Options{Dir: dir, AppURL: "http://127.0.0.1:1", Agent: "claude"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.project.Close() })
	s.chrome = "" // never start a browser from a unit test
	return s, s.handler()
}

func call(t *testing.T, h http.Handler, s *Server, method, path string, body any, headers map[string]string) (*httptest.ResponseRecorder, map[string]any) {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatal(err)
		}
	}
	req := httptest.NewRequest(method, path, &buf)
	req.Header.Set("Authorization", "Bearer "+s.token)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	out := map[string]any{}
	if strings.HasPrefix(rec.Header().Get("Content-Type"), "application/json") {
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("%s %s: unreadable JSON: %v", method, path, err)
		}
	}
	return rec, out
}

func readCSS(t *testing.T, s *Server) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(s.project.Root, "static", "css", "app.css"))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestEditorCredentialsExpireOnRestart(t *testing.T) {
	first, _ := newTestServer(t)
	second, err := New(first.opts)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = second.project.Close() })
	req := httptest.NewRequest(http.MethodGet, "/__studio/", nil)
	req.AddCookie(&http.Cookie{Name: cookieName, Value: first.token})
	rec := httptest.NewRecorder()
	second.handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden || second.tokenOK(first.token) {
		t.Fatal("a new Studio instance accepted an earlier editor credential")
	}
}

func TestOpenProjectNeedsAStylesheet(t *testing.T) {
	if _, err := OpenProject(t.TempDir()); err == nil {
		t.Fatal("a directory with no static CSS opened as a project")
	}
}

// The editor requires its session token and same-origin browser writes.
func TestAPINeedsTheTokenAndTheSameOrigin(t *testing.T) {
	s, h := newTestServer(t)
	for _, path := range []string{"/__studio/api/state", "/__studio/"} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
		if rec.Code != http.StatusForbidden {
			t.Errorf("GET %s without a token = %d", path, rec.Code)
		}
	}
	rec, _ := call(t, h, s, "POST", "/__studio/api/undo", map[string]any{}, map[string]string{"Origin": "http://evil.example"})
	if rec.Code != http.StatusForbidden {
		t.Errorf("cross-origin write = %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/__studio/?token=wrong", nil))
	if rec.Code != http.StatusForbidden {
		t.Errorf("wrong token = %d", rec.Code)
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/__studio/?token="+s.token, nil))
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/__studio/" {
		t.Fatalf("token exchange = %d to %q", rec.Code, rec.Header().Get("Location"))
	}
	cookie := rec.Result().Cookies()[0]
	if !cookie.HttpOnly || cookie.SameSite != http.SameSiteStrictMode || cookie.Path != "/__studio/" {
		t.Errorf("session cookie = %+v", cookie)
	}
}

func TestSheetFileRefusesAnythingOutsideStatic(t *testing.T) {
	s, _ := newTestServer(t)
	if got, err := s.project.SheetFile("/static/css/app.css?v=abc"); err != nil || got != "static/css/app.css" {
		t.Fatalf("SheetFile = %q, %v", got, err)
	}
	for _, bad := range []string{"/secret.css", "/static/../secret.css", "../x.css", "/static/css/vendor.min.css", "/etc/passwd", "/templates/pages/index.tmpl"} {
		if got, err := s.project.SheetFile(bad); err == nil {
			t.Errorf("SheetFile(%q) = %q, want an error", bad, got)
		}
	}
}

func TestStateListsTokensAndThemes(t *testing.T) {
	s, h := newTestServer(t)
	_, out := call(t, h, s, "GET", "/__studio/api/state", nil, nil)
	sheets := out["sheets"].([]any)
	if len(sheets) != 1 || len(sheets[0].(map[string]any)["tokens"].([]any)) != 4 {
		t.Fatalf("sheets = %v", sheets)
	}
	themes := out["themes"].([]any)
	if len(themes) != 1 || themes[0].(map[string]any)["class"] != "dark" {
		t.Fatalf("themes = %v", themes)
	}
}

func TestSetTokensEditsInPlaceAndUndoRestores(t *testing.T) {
	s, h := newTestServer(t)
	rec, out := call(t, h, s, "POST", "/__studio/api/tokens", map[string]any{"edits": []map[string]any{
		{"name": "--ink", "value": "#111827"},
		{"name": "--ink", "value": "#f9fafb", "scope": ":root.dark"},
	}}, nil)
	if rec.Code != 200 {
		t.Fatalf("status %d: %v", rec.Code, out)
	}
	want := strings.NewReplacer("--ink: #0f172a;", "--ink: #111827;", "--ink: #ffffff;", "--ink: #f9fafb;").Replace(testCSS)
	if got := readCSS(t, s); got != want {
		t.Fatalf("css:\n%s", got)
	}
	if rec, _ := call(t, h, s, "POST", "/__studio/api/undo", map[string]any{}, nil); rec.Code != 200 {
		t.Fatalf("undo = %d", rec.Code)
	}
	if got := readCSS(t, s); got != testCSS {
		t.Fatalf("undo left:\n%s", got)
	}
}

func TestSetTokensIsAllOrNothing(t *testing.T) {
	s, h := newTestServer(t)
	rec, _ := call(t, h, s, "POST", "/__studio/api/tokens", map[string]any{"edits": []map[string]any{
		{"name": "--ink", "value": "#111827"},
		{"name": "--ink", "value": "red; } body { display: none"},
	}}, nil)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status %d", rec.Code)
	}
	if got := readCSS(t, s); got != testCSS {
		t.Fatalf("a failed batch still wrote:\n%s", got)
	}
}

func TestNewColorTokenReportsTheThemeGap(t *testing.T) {
	s, _ := newTestServer(t)
	_, issues, err := s.project.SetTokens([]TokenEdit{{Name: "--surface", Value: "#ffffff"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(issues) != 1 || issues[0].Code != "theme-gap" || !strings.Contains(issues[0].Message, ":root.dark") {
		t.Fatalf("issues = %+v", issues)
	}
	if !strings.Contains(readCSS(t, s), "    --radius-md: 0.375rem;\n    --surface: #ffffff;\n}") {
		t.Fatalf("new token not added in the block's style:\n%s", readCSS(t, s))
	}
}

func TestSetStylesEditsCreatesAndMeasures(t *testing.T) {
	s, _ := newTestServer(t)
	str := func(v string) *string { return &v }
	_, issues, err := s.project.SetStyles([]StyleEdit{
		{Selector: ".btn", Context: []string{"@media (min-width:768px)"}, Declarations: []DeclEdit{{Prop: "padding", Value: str("1rem 2rem")}}},
		{Selector: ".btn", Declarations: []DeclEdit{{Prop: "color", Value: str("#ff0000")}, {Prop: "padding", Value: nil}}},
		{Selector: ".plan-card", Declarations: []DeclEdit{{Prop: "border-radius", Value: str("var(--radius-xl)")}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	css := readCSS(t, s)
	for _, want := range []string{
		"    .btn { padding: 1rem 2rem; }",
		".btn {\n    color: #ff0000;\n}",
		"\n.plan-card {\n    border-radius: var(--radius-xl);\n}\n",
	} {
		if !strings.Contains(css, want) {
			t.Errorf("missing %q in:\n%s", want, css)
		}
	}
	codes := map[string]bool{}
	for _, is := range issues {
		codes[is.Code] = true
	}
	if !codes["raw-color"] || !codes["unknown-token"] {
		t.Errorf("issues = %+v", issues)
	}
}

func rpc(t *testing.T, h http.Handler, s *Server, method string, params any) map[string]any {
	t.Helper()
	_, out := call(t, h, s, "POST", "/__studio/mcp", map[string]any{"jsonrpc": "2.0", "id": 1, "method": method, "params": params}, nil)
	if out["error"] != nil {
		t.Fatalf("%s: %v", method, out["error"])
	}
	return out["result"].(map[string]any)
}

func toolText(t *testing.T, result map[string]any) string {
	t.Helper()
	return result["content"].([]any)[0].(map[string]any)["text"].(string)
}

func TestMCPHandshakeAndToolList(t *testing.T) {
	s, h := newTestServer(t)
	init := rpc(t, h, s, "initialize", map[string]any{"protocolVersion": "2025-06-18"})
	if init["protocolVersion"] != "2025-06-18" || !strings.Contains(init["instructions"].(string), "get_context") {
		t.Fatalf("initialize = %v", init)
	}
	var names []string
	for _, tl := range rpc(t, h, s, "tools/list", nil)["tools"].([]any) {
		names = append(names, tl.(map[string]any)["name"].(string))
	}
	if got := strings.Join(names, " "); got != "get_context get_guidelines set_tokens set_styles check_layout screenshot finish" {
		t.Fatalf("tools = %s", got)
	}
	// A notification gets no body.
	req := httptest.NewRequest("POST", "/__studio/mcp", strings.NewReader(`{"jsonrpc":"2.0","method":"notifications/initialized"}`))
	req.Header.Set("Authorization", "Bearer "+s.token)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusAccepted || rec.Body.Len() != 0 {
		t.Fatalf("notification = %d %q", rec.Code, rec.Body)
	}
}

func TestGetContextDescribesTheSelection(t *testing.T) {
	s, h := newTestServer(t)
	call(t, h, s, "POST", "/__studio/api/canvas", Canvas{URL: "/", Width: 1280, Selection: &Selection{
		Path: "a", Tag: "a", Classes: []string{"btn"},
		Rules: []MatchedRule{{Href: "http://localhost:8090/static/css/app.css?v=1", Selector: ".btn", Nth: 0}},
	}}, nil)
	text := toolText(t, rpc(t, h, s, "tools/call", map[string]any{"name": "get_context", "arguments": map[string]any{"guide": true}}))
	for _, want := range []string{
		`"file": "static/css/app.css"`, `"line": 11`, `"padding": "0.5rem 1rem"`,
		`"templates/pages/index.tmpl"`, `":root.dark"`, `"classes": [`, "# Studio design guide",
		"This project has no DESIGN.md",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("get_context lacks %s", want)
		}
	}
}

// A source stamp arrives from the page, so it is checked like any other
// name from the browser before a file is read.
func TestTemplateSourceIsExactAndConfined(t *testing.T) {
	s, h := newTestServer(t)
	src, ok := s.project.TemplateSource("templates/pages/index.tmpl:2")
	if !ok || src.Line != 2 || len(src.Lines) != 5 || !strings.HasPrefix(src.Lines[1], `2: <a class="btn"`) {
		t.Fatalf("TemplateSource = %+v, %v", src, ok)
	}
	for _, bad := range []string{"", "templates/pages/index.tmpl", "templates/pages/index.tmpl:0", "templates/pages/index.tmpl:99",
		"../outside.tmpl:1", "/etc/passwd:1", "static/css/app.css:1", "secret.css:1", "templates/../secret.css:1", "templates/pages:1"} {
		if got, ok := s.project.TemplateSource(bad); ok {
			t.Errorf("TemplateSource(%q) = %+v, want refusal", bad, got)
		}
	}
	call(t, h, s, "POST", "/__studio/api/canvas", Canvas{URL: "/", Width: 1280, Selection: &Selection{
		Path: "a", Tag: "a", Classes: []string{"btn"}, Source: "templates/pages/index.tmpl:2",
	}}, nil)
	text := toolText(t, rpc(t, h, s, "tools/call", map[string]any{"name": "get_context"}))
	if !strings.Contains(text, `"source": {`) || !strings.Contains(text, `"line": 2`) || strings.Contains(text, `"templates": [`) {
		t.Errorf("get_context with a stamped selection:\n%s", text)
	}
}

func TestSetTextEditsOnlyStaticText(t *testing.T) {
	s, _ := newTestServer(t)
	tmpl := filepath.Join(s.project.Root, "templates", "pages", "index.tmpl")
	src := "{{define \"index\"}}\n<p>One <code>a</code>, <code>b &amp; c</code>, <b>bold</b> <button>Go</button></p>\n<h1>\n    Old title\n</h1>\n<h2>{{.title}}</h2>\n<a class=\"x\" title=\"a > b\" href=\"{{.url}}\">Link</a>\n{{end}}\n"
	if err := os.WriteFile(tmpl, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	stamp := func(line string) string { return "templates/pages/index.tmpl:" + line }
	read := func() string {
		data, err := os.ReadFile(tmpl)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	// The second of two <code> on one line, found by its text; the new text is escaped.
	if _, err := s.project.SetText(stamp("2"), "code", "b & c", "x < y"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(read(), "<code>a</code>, <code>x &lt; y</code>") {
		t.Fatalf("code edit: %s", read())
	}
	// <b> is not confused with <button>.
	if _, err := s.project.SetText(stamp("2"), "b", "bold", "strong"); err != nil {
		t.Fatal(err)
	}
	// Text on its own lines keeps its indentation.
	if _, err := s.project.SetText(stamp("3"), "h1", "Old title", "New  title"); err != nil {
		t.Fatal(err)
	}
	// An attribute holding ">" and an action does not end the tag early.
	if _, err := s.project.SetText(stamp("7"), "a", "Link", "Open"); err != nil {
		t.Fatal(err)
	}
	got := read()
	for _, want := range []string{"<b>strong</b> <button>Go</button>", "<h1>\n    New title\n</h1>", `href="{{.url}}">Open</a>`} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
	for _, c := range []struct{ line, tag, old, text, why string }{
		{"6", "h2", "Hello", "Bye", "template data"},
		{"2", "p", "One a, b & c, bold Go", "x", "could not find"},
		{"3", "h1", "   ", "x", "no text here"},
		{"3", "h1", "No such text", "x", "could not find"},
		{"3", "h1", "New title", "a {{.b}}", "may not contain"},
		{"99", "h1", "x", "y", "no source stamp"},
	} {
		if _, err := s.project.SetText(stamp(c.line), c.tag, c.old, c.text); err == nil || !strings.Contains(err.Error(), c.why) {
			t.Errorf("SetText(line %s <%s>) = %v, want an error about %q", c.line, c.tag, err, c.why)
		}
	}
	if read() != got {
		t.Error("a refused edit changed the file")
	}
	// One run of text between child layers, with the space before the child kept.
	if _, err := s.project.SetText(stamp("2"), "p", "One", "First"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.project.SetText(stamp("2"), "p", ",", ";"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(read(), "<p>First <code>a</code>; <code>x &lt; y</code>, <b>") {
		t.Fatalf("run edits: %s", read())
	}
	for range 2 {
		if _, err := s.project.Undo(); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.project.Undo(); err != nil || !strings.Contains(read(), `>Link</a>`) {
		t.Errorf("undo of a text edit: %v", err)
	}
}

func TestDirectRunsSeparateOwnTextFromChildren(t *testing.T) {
	src := []byte(`Hello <b>bold <i>deep</i></b> and {{.name}}!<br>after <!-- c --> end<img src="x">tail`)
	var got []string
	for _, r := range directRuns(src, 0, len(src)) {
		text := strings.TrimSpace(string(src[r.start:r.end]))
		if r.dynamic {
			text += " (dynamic)"
		}
		got = append(got, text)
	}
	want := []string{"Hello", "and {{.name}}! (dynamic)", "after", "end", "tail"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("runs = %q\nwant   %q", got, want)
	}
	nested := []byte(`<div><div>inner</div>outer</div><div>next</div>`)
	if end := elementEnd(nested, nested, 5, "div"); string(nested[end:end+6]) != "</div>" || end != 26 {
		t.Fatalf("elementEnd = %d", end)
	}
}

func TestOwnStyleAddsAClassAndARule(t *testing.T) {
	s, _ := newTestServer(t)
	tmpl := filepath.Join(s.project.Root, "templates", "pages", "index.tmpl")
	src := "<a class=\"btn\" href=\"/a\">A</a> <a class=\"btn wide\" href=\"/b\">B</a>\n<p>plain</p>\n<div class=\"{{.kind}}\">x</div>\n"
	if err := os.WriteFile(tmpl, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	stamp := func(line string) string { return "templates/pages/index.tmpl:" + line }
	// The second link on the line, told apart by its classes.
	files, err := s.project.OwnStyle(stamp("1"), "a", []string{"btn", "wide"}, "btn-hero")
	if err != nil || strings.Join(files, " ") != "static/css/app.css templates/pages/index.tmpl" {
		t.Fatalf("OwnStyle = %v, %v", files, err)
	}
	if _, err := s.project.OwnStyle(stamp("2"), "p", nil, "intro"); err != nil {
		t.Fatal(err)
	}
	// A class that already has a rule is reused, not declared twice.
	if _, err := s.project.OwnStyle(stamp("1"), "a", []string{"btn"}, "btn-hero"); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(tmpl)
	if err != nil {
		t.Fatal(err)
	}
	want := "<a class=\"btn btn-hero\" href=\"/a\">A</a> <a class=\"btn wide btn-hero\" href=\"/b\">B</a>\n<p class=\"intro\">plain</p>\n"
	if !strings.HasPrefix(string(data), want) {
		t.Fatalf("template:\n%s", data)
	}
	css := readCSS(t, s)
	if strings.Count(css, ".btn-hero {\n}") != 1 || !strings.HasSuffix(css, ".intro {\n}\n") {
		t.Fatalf("css tail:\n%s", css[len(testCSS):])
	}
	// The new empty rule takes a declaration like any other.
	value := "2rem"
	if _, _, err := s.project.SetStyles([]StyleEdit{{Selector: ".intro", Declarations: []DeclEdit{{Prop: "margin", Value: &value}}}}); err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(readCSS(t, s), ".intro {\n    margin: 2rem;\n}\n") {
		t.Fatalf("css tail:\n%s", readCSS(t, s)[len(testCSS):])
	}
	for _, c := range []struct {
		line, tag string
		classes   []string
		name, why string
	}{
		{"3", "div", []string{"card"}, "own", "built by the template"},
		{"2", "p", []string{"intro"}, "Bad Name", "lowercase words"},
		{"2", "p", []string{"intro"}, "intro", "already has"},
		{"2", "p", []string{"other"}, "x", "could not find"},
	} {
		if _, err := s.project.OwnStyle(stamp(c.line), c.tag, c.classes, c.name); err == nil || !strings.Contains(err.Error(), c.why) {
			t.Errorf("OwnStyle(%s, %v, %q) = %v, want an error about %q", c.line, c.classes, c.name, err, c.why)
		}
	}
}

func TestToolErrorsAreResultsTheAgentCanRead(t *testing.T) {
	s, h := newTestServer(t)
	res := rpc(t, h, s, "tools/call", map[string]any{"name": "set_tokens", "arguments": map[string]any{
		"edits": []map[string]any{{"name": "ink", "value": "red"}}}})
	if res["isError"] != true || !strings.Contains(toolText(t, res), "nothing was written") {
		t.Fatalf("result = %v", res)
	}
	res = rpc(t, h, s, "tools/call", map[string]any{"name": "get_guidelines", "arguments": map[string]any{"topics": []string{"tokens", "anti-patterns"}}})
	if text := toolText(t, res); !strings.Contains(text, "Roles to look for") || !strings.Contains(text, "machine-made") {
		t.Fatalf("guidelines = %.200s", text)
	}
}

func TestFinishFailsOnAnInlineScriptOrUnknownToken(t *testing.T) {
	s, h := newTestServer(t)
	text := toolText(t, rpc(t, h, s, "tools/call", map[string]any{"name": "finish"}))
	if !strings.Contains(text, `"complete": true`) || !strings.Contains(text, "inline-style") {
		t.Fatalf("clean project: %s", text)
	}
	tmpl := filepath.Join(s.project.Root, "templates", "pages", "index.tmpl")
	if err := os.WriteFile(tmpl, []byte("<script>alert(1)</script>\n<script src=\"/x.js\"></script>\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	text = toolText(t, rpc(t, h, s, "tools/call", map[string]any{"name": "finish"}))
	if !strings.Contains(text, `"complete": false`) || strings.Count(text, "inline-script") != 1 {
		t.Fatalf("with an inline script: %s", text)
	}
}

// Every guideline topic the tool advertises has its document embedded.
func TestEveryTopicHasADocument(t *testing.T) {
	for _, topic := range topics {
		if text, ok := guideline(topic); !ok || len(text) < 200 {
			t.Errorf("topic %s: %d bytes, ok=%v", topic, len(text), ok)
		}
	}
	if !strings.Contains(CoreGuide(), "get_context") {
		t.Error("the core guide does not name the first tool")
	}
}

func TestAgentEnvWithholdsAPIKeys(t *testing.T) {
	t.Setenv("ANTHROPIC_API_KEY", "sk-test")
	t.Setenv("OPENAI_API_KEY", "sk-test")
	s, _ := newTestServer(t)
	has := func(env []string, name string) bool {
		for _, kv := range env {
			if strings.HasPrefix(kv, name+"=") {
				return true
			}
		}
		return false
	}
	t.Setenv("DATABASE_URL", "fixture")
	env := s.runs.env("claude")
	if has(env, "DATABASE_URL") {
		t.Fatal("agent inherited database credentials")
	}
	if has(env, "ANTHROPIC_API_KEY") || has(env, "OPENAI_API_KEY") || !has(env, "HYPERCHI_STUDIO_TOKEN") {
		t.Fatal("default agent environment carries an API key or lacks the studio token")
	}
	s.opts.UseAPIKey = true
	if env := s.runs.env("claude"); !has(env, "ANTHROPIC_API_KEY") || has(env, "OPENAI_API_KEY") {
		t.Fatal("--use-api-key did not pass the keys through")
	}
}

func TestAgentEventsBecomeStudioEvents(t *testing.T) {
	s, _ := newTestServer(t)
	parse := func(line string) map[string]any {
		var ev map[string]any
		if err := json.Unmarshal([]byte(line), &ev); err != nil {
			t.Fatal(err)
		}
		return ev
	}
	finished := false
	if id := s.runs.handleEvent("claude", parse(`{"type":"system","subtype":"init","session_id":"abc"}`), &finished); id != "abc" {
		t.Errorf("claude session id = %q", id)
	}
	s.runs.handleEvent("claude", parse(`{"type":"result","is_error":false,"session_id":"abc","duration_ms":4200}`), &finished)
	if !finished {
		t.Error("claude result did not finish the run")
	}
	finished = false
	if id := s.runs.handleEvent("codex", parse(`{"type":"thread.started","thread_id":"t1"}`), &finished); id != "t1" {
		t.Errorf("codex thread id = %q", id)
	}
	s.runs.handleEvent("codex", parse(`{"type":"turn.completed"}`), &finished)
	if !finished {
		t.Error("codex turn.completed did not finish the run")
	}
}

func TestSaveImagesAcceptsOnlyImages(t *testing.T) {
	s, _ := newTestServer(t)
	t.Cleanup(func() {
		if s.tmpDir != "" {
			if err := os.RemoveAll(s.tmpDir); err != nil {
				t.Error(err)
			}
		}
	})
	files, err := s.runs.saveImages([]string{"data:image/png;base64,iVBORw0KGgo="})
	if err != nil || len(files) != 1 || filepath.Ext(files[0]) != ".png" {
		t.Fatalf("saveImages = %v, %v", files, err)
	}
	for _, bad := range []string{"data:text/html;base64,PGI+", "data:image/png,notbase64", "http://example.com/x.png"} {
		if _, err := s.runs.saveImages([]string{bad}); err == nil {
			t.Errorf("saveImages accepted %q", bad)
		}
	}
}

const structureTmpl = `{{define "page"}}
<section class="hero">
    <h1>Title</h1>
    <p class="lede">Lede</p>
    <div class="actions">
        <a class="btn" href="/a">A</a> <a class="btn alt" href="/b">B</a>
    </div>
    {{if .extra}}
    <p>Extra</p>
    {{end}}
    <img src="/x.png" alt="">
</section>
{{end}}
`

func structureServer(t *testing.T, body string) (*Server, func() string) {
	t.Helper()
	s, _ := newTestServer(t)
	file := filepath.Join(s.project.Root, "templates", "pages", "index.tmpl")
	if err := os.WriteFile(file, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return s, func() string {
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
}

func structEdit(op, line, tag string, classes ...string) StructureEdit {
	return StructureEdit{Op: op, Source: "templates/pages/index.tmpl:" + line, Tag: tag, Classes: classes}
}

func TestParseElementsBuildsTheTree(t *testing.T) {
	data := []byte(structureTmpl)
	elems, sound := parseElements(data)
	if !sound {
		t.Fatal("a balanced template read as unsound")
	}
	var got []string
	for _, e := range elems {
		parent := "-"
		if e.parent >= 0 {
			parent = elems[e.parent].tag
		}
		got = append(got, e.tag+"<"+parent)
	}
	if want := "section<- h1<section p<section div<section a<div a<div p<section img<section"; strings.Join(got, " ") != want {
		t.Fatalf("tree = %s\nwant   %s", strings.Join(got, " "), want)
	}
	for _, bad := range []string{"<div><p>open</div>", "{{if .a}}<div>{{else}}<section>{{end}}x</div>", "<ul><li>one<li>two</ul>", "</div>"} {
		if _, sound := parseElements([]byte(bad)); sound {
			t.Errorf("%q read as sound", bad)
		}
	}
	script := []byte(`<div><script>if (a < b) { x("</div>") }</script><span>ok</span></div>`)
	if elems, sound := parseElements(script); !sound || len(elems) != 3 {
		t.Errorf("script body confused the tree: %d elements, sound=%v", len(elems), sound)
	}
}

func TestStructureMovesKeepIndentationAndRefuseLogic(t *testing.T) {
	s, read := structureServer(t, structureTmpl)
	if _, err := s.project.EditStructure(structEdit("down", "3", "h1")); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(read(), "<section class=\"hero\">\n    <p class=\"lede\">Lede</p>\n    <h1>Title</h1>\n    <div") {
		t.Fatalf("after moving the heading down:\n%s", read())
	}
	if _, err := s.project.EditStructure(structEdit("up", "4", "h1")); err != nil {
		t.Fatal(err)
	}
	if read() != structureTmpl {
		t.Fatalf("moving back did not restore the file:\n%s", read())
	}
	// Two elements on one line swap in place, told apart by their classes.
	if _, err := s.project.EditStructure(structEdit("up", "6", "a", "btn", "alt")); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(read(), `        <a class="btn alt" href="/b">B</a> <a class="btn" href="/a">A</a>`) {
		t.Fatalf("after swapping the links:\n%s", read())
	}
	before := read()
	for _, c := range []struct {
		edit StructureEdit
		why  string
	}{
		{structEdit("down", "5", "div", "actions"), "template logic"},
		{structEdit("up", "11", "img"), "template logic"},
		{structEdit("up", "3", "h1"), "no layer to move past"},
		{structEdit("down", "2", "section", "hero"), "no layer to move past"},
		{structEdit("spin", "3", "h1"), "no structure edit"},
		{structEdit("up", "40", "h1"), "no source stamp"},
		{StructureEdit{Op: "insert", Source: "templates/pages/index.tmpl:3", Tag: "h1", Kind: "carousel"}, "no layer kind"},
	} {
		if _, err := s.project.EditStructure(c.edit); err == nil || !strings.Contains(err.Error(), c.why) {
			t.Errorf("%s line %s: %v, want an error about %q", c.edit.Op, c.edit.Source, err, c.why)
		}
	}
	if read() != before {
		t.Error("a refused edit changed the file")
	}
}

func TestStructureDuplicateInsertDeleteRename(t *testing.T) {
	s, read := structureServer(t, structureTmpl)
	if _, err := s.project.EditStructure(structEdit("duplicate", "4", "p", "lede")); err != nil {
		t.Fatal(err)
	}
	if strings.Count(read(), "    <p class=\"lede\">Lede</p>\n") != 2 {
		t.Fatalf("duplicate:\n%s", read())
	}
	if _, err := s.project.Undo(); err != nil {
		t.Fatal(err)
	}
	insert := structEdit("insert", "3", "h1")
	insert.Kind = "text"
	if _, err := s.project.EditStructure(insert); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(read(), "    <h1>Title</h1>\n    <p>New text</p>\n    <p class=\"lede\">") {
		t.Fatalf("insert:\n%s", read())
	}
	if _, err := s.project.EditStructure(structEdit("delete", "4", "p")); err != nil {
		t.Fatal(err)
	}
	if read() != structureTmpl {
		t.Fatalf("delete did not remove the inserted line cleanly:\n%s", read())
	}
	// An element sharing its line is removed without taking the line.
	if _, err := s.project.EditStructure(structEdit("delete", "6", "a", "btn", "alt")); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(read(), "        <a class=\"btn\" href=\"/a\">A</a> \n    </div>") {
		t.Fatalf("delete on a shared line:\n%s", read())
	}
	rename := structEdit("rename", "2", "section", "hero")
	rename.Name = `Top "hero"  area`
	if _, err := s.project.EditStructure(rename); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(read(), `<section data-layer="Top &quot;hero&quot; area" class="hero">`) {
		t.Fatalf("rename:\n%s", read())
	}
	rename.Name = "Hero"
	if _, err := s.project.EditStructure(rename); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(read(), `<section data-layer="Hero" class="hero">`) {
		t.Fatalf("second rename:\n%s", read())
	}
	rename.Name = ""
	if _, err := s.project.EditStructure(rename); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(read(), "\n<section class=\"hero\">\n") {
		t.Fatalf("clearing the name:\n%s", read())
	}
}

// A template whose tags are built by logic is never rearranged, but a layer
// in it can still be named.
func TestStructureRefusesAnUnsoundTemplate(t *testing.T) {
	body := "{{if .wide}}<div class=\"wide\">{{else}}<div class=\"narrow\">{{end}}\n<p>One</p>\n<p>Two</p>\n</div>\n"
	s, read := structureServer(t, body)
	if _, err := s.project.EditStructure(structEdit("down", "2", "p")); err == nil || !strings.Contains(err.Error(), "template logic") {
		t.Fatalf("move in an unsound template: %v", err)
	}
	rename := structEdit("rename", "2", "p")
	rename.Name = "First"
	if _, err := s.project.EditStructure(rename); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(read(), `<p data-layer="First">One</p>`) {
		t.Fatalf("rename:\n%s", read())
	}
}

const moveTmpl = `{{define "page"}}
<section class="hero">
    <h1>Title</h1>
    <div class="actions">
        <a class="btn" href="/a">A</a>
    </div>
    <p class="lede">Lede</p>
    {{range .items}}
    <li class="item">{{.}}</li>
    {{end}}
    <footer class="foot"><span>x</span></footer>
    <img src="/x.png" alt="">
</section>
<aside class="side">
    <p class="note">Note</p>
</aside>
{{end}}
`

func moveEdit(line, tag, class, pos, destLine, destTag, destClass string) StructureEdit {
	ref := func(l, t, c string) (string, string, []string) {
		var classes []string
		if c != "" {
			classes = strings.Fields(c)
		}
		return "templates/pages/index.tmpl:" + l, t, classes
	}
	src, tg, cls := ref(line, tag, class)
	dsrc, dtag, dcls := ref(destLine, destTag, destClass)
	return StructureEdit{Op: "move", Source: src, Tag: tg, Classes: cls, Position: pos,
		Dest: &LayerRef{Source: dsrc, Tag: dtag, Classes: dcls}}
}

func TestMoveReordersAndReparentsWithIndentation(t *testing.T) {
	s, read := structureServer(t, moveTmpl)
	// Reorder: the lede goes before the heading.
	if _, err := s.project.EditStructure(moveEdit("7", "p", "lede", "before", "3", "h1", "")); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(read(), "<section class=\"hero\">\n    <p class=\"lede\">Lede</p>\n    <h1>Title</h1>\n    <div class=\"actions\">") {
		t.Fatalf("before:\n%s", read())
	}
	// Reparent: a multi-line block moves into the aside and is indented to its depth.
	if _, err := s.project.EditStructure(moveEdit("5", "div", "actions", "inside", "14", "aside", "side")); err != nil {
		t.Fatal(err)
	}
	want := "<aside class=\"side\">\n    <p class=\"note\">Note</p>\n    <div class=\"actions\">\n        <a class=\"btn\" href=\"/a\">A</a>\n    </div>\n</aside>"
	if !strings.Contains(read(), want) || strings.Count(read(), "class=\"actions\"") != 1 {
		t.Fatalf("inside:\n%s", read())
	}
	// Deeper: the link moves out of the block and after the note, one level up.
	if _, err := s.project.EditStructure(moveEdit("14", "a", "btn", "after", "12", "p", "note")); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(read(), "    <p class=\"note\">Note</p>\n    <a class=\"btn\" href=\"/a\">A</a>\n    <div class=\"actions\">\n    </div>") {
		t.Fatalf("after:\n%s", read())
	}
	// Into an element written on one line.
	if _, err := s.project.EditStructure(moveEdit("12", "p", "note", "inside", "8", "footer", "foot")); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(read(), `<footer class="foot"><span>x</span><p class="note">Note</p></footer>`) {
		t.Fatalf("inside an inline element:\n%s", read())
	}
	if _, sound := parseElements([]byte(read())); !sound {
		t.Fatal("moves left the template unbalanced")
	}
	for range 4 {
		if _, err := s.project.Undo(); err != nil {
			t.Fatal(err)
		}
	}
	if read() != moveTmpl {
		t.Fatalf("undo did not restore the template:\n%s", read())
	}
}

func TestMoveRefusesWhatWouldChangeThePage(t *testing.T) {
	s, read := structureServer(t, moveTmpl)
	for _, c := range []struct {
		edit StructureEdit
		why  string
	}{
		{moveEdit("9", "li", "item", "after", "3", "h1", ""), "template logic"},
		{moveEdit("3", "h1", "", "after", "9", "li", "item"), "template logic"},
		{moveEdit("2", "section", "hero", "inside", "4", "div", "actions"), "into itself"},
		{moveEdit("3", "h1", "", "before", "3", "h1", ""), "into itself"},
		{moveEdit("3", "h1", "", "inside", "12", "img", ""), "cannot hold"},
		{moveEdit("3", "h1", "", "under", "7", "p", "lede"), "before, after, or inside"},
		{moveEdit("3", "h1", "", "after", "99", "p", ""), "no source stamp"},
	} {
		if _, err := s.project.EditStructure(c.edit); err == nil || !strings.Contains(err.Error(), c.why) {
			t.Errorf("move %s %s %s: %v, want an error about %q", c.edit.Source, c.edit.Position, c.edit.Dest.Source, err, c.why)
		}
	}
	other := moveEdit("3", "h1", "", "after", "1", "p", "")
	other.Dest.Source = "templates/layouts/base.tmpl:1"
	if err := os.MkdirAll(filepath.Join(s.project.Root, "templates", "layouts"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(s.project.Root, "templates", "layouts", "base.tmpl"), []byte("<p>x</p>\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := s.project.EditStructure(other); err == nil || !strings.Contains(err.Error(), "different templates") {
		t.Errorf("cross-file move: %v", err)
	}
	if read() != moveTmpl {
		t.Error("a refused move changed the file")
	}
	// Within one branch of the logic a move is fine.
	both := "{{if .a}}\n<p>one</p>\n<p>two</p>\n{{else}}\n<p>three</p>\n{{end}}\n"
	s2, read2 := structureServer(t, both)
	if _, err := s2.project.EditStructure(moveEdit("3", "p", "", "before", "2", "p", "")); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(read2(), "{{if .a}}\n<p>two</p>\n<p>one</p>\n{{else}}") {
		t.Fatalf("move within a branch:\n%s", read2())
	}
	if _, err := s2.project.EditStructure(moveEdit("5", "p", "", "after", "2", "p", "")); err == nil || !strings.Contains(err.Error(), "template logic") {
		t.Errorf("move from the else branch into the if branch: %v", err)
	}
}
