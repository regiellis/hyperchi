package studio

import (
	"bytes"
	"context"
	"embed"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"regexp"
	"sort"
	"strings"

	"github.com/regiellis/hyperchi/cmd/hyperchi/internal/studio/cssfile"
)

//go:embed guide
var guideFS embed.FS

// CoreGuide is the design guide every agent run starts with.
func CoreGuide() string {
	data, err := guideFS.ReadFile("guide/core.md")
	if err != nil {
		panic(err) // embedded at build time
	}
	return string(data)
}

// topics lists the guideline topics get_guidelines serves, in reading order.
var topics = []string{"tokens", "layout", "typography", "color", "components", "motion", "structure", "anti-patterns", "copy"}

func guideline(topic string) (string, bool) {
	for _, t := range topics {
		if t == topic {
			data, err := guideFS.ReadFile("guide/topics/" + t + ".md")
			if err != nil {
				return "", false
			}
			return string(data), true
		}
	}
	return "", false
}

// mcpInstructions is sent to an MCP client when it connects. An agent the
// studio starts gets the full guide in its system prompt; any other agent
// gets it by following this.
const mcpInstructions = `HyperChi Studio: design tools for the web app open on the studio canvas.
Call get_context first on every task (pass guide:true the first time to receive the studio design guide), then follow the numbered steps in each tool's description.
Edit CSS through set_tokens and set_styles; edit templates as files. Finish with the finish tool.`

type rpcRequest struct {
	ID     json.RawMessage `json:"id"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type tool struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
	call        func(s *Server, ctx context.Context, args json.RawMessage) (any, []content, error)
}

// content is one block of an MCP tool result.
type content struct {
	Type     string `json:"type"`
	Text     string `json:"text,omitempty"`
	Data     string `json:"data,omitempty"`
	MimeType string `json:"mimeType,omitempty"`
}

func obj(props map[string]any, required ...string) map[string]any {
	schema := map[string]any{"type": "object", "properties": props, "additionalProperties": false}
	if len(required) > 0 {
		schema["required"] = required
	}
	return schema
}

var pageProps = map[string]any{
	"url":   map[string]any{"type": "string", "description": "Path of the page, such as /pricing. Default: the page on the canvas."},
	"width": map[string]any{"type": "integer", "description": "Viewport width in CSS pixels. Default: the canvas width. Use 390 for a phone."},
	"theme": map[string]any{"type": "string", "description": "A theme name from get_context, such as dark. Default: the canvas theme."},
}

// tools is the whole agent surface. It is kept small on purpose: each tool's
// description carries its place in the loop, so an agent that reads only the
// tool list still works in the right order.
var tools = []tool{
	{
		Name: "get_context",
		Description: "STEP 1, every task: call this before anything else. Returns the page on the canvas, the selected element " +
			"(its HTML, the rules that style it with file and line, and `source`: the template file, line, and surrounding lines it " +
			"comes from, or `templates`: likely lines when the app runs without source stamps), every stylesheet with " +
			"the classes it defines, every design token grouped by theme scope, the project's design document, and the guideline " +
			"topics. Pass guide:true once per conversation to also receive the studio design guide.",
		InputSchema: obj(map[string]any{
			"guide": map[string]any{"type": "boolean", "description": "Include the studio design guide. Default false."},
		}),
		call: (*Server).toolContext,
	},
	{
		Name: "get_guidelines",
		Description: "STEP 2, before designing anything new: fetch the guidance for the topics your task touches. " +
			"Topics: " + strings.Join(topics, ", ") + ". Skip this for a one-value change.",
		InputSchema: obj(map[string]any{
			"topics": map[string]any{"type": "array", "items": map[string]any{"type": "string", "enum": topics}, "description": "One to three topics."},
		}, "topics"),
		call: (*Server).toolGuidelines,
	},
	{
		Name: "set_tokens",
		Description: "STEP 3a: change or add design tokens (custom properties on :root). All edits in one call apply together or " +
			"not at all. Give a new color token a value in every theme scope; change an existing one in each scope that overrides " +
			"it. Returns the files changed and `issues`: measured facts " +
			"you must fix before the next step.",
		InputSchema: obj(map[string]any{
			"edits": map[string]any{"type": "array", "minItems": 1, "items": obj(map[string]any{
				"name":  map[string]any{"type": "string", "description": "Token name with its two leading hyphens."},
				"value": map[string]any{"type": "string"},
				"scope": map[string]any{"type": "string", "description": "A scope from get_context, such as :root.dark. Default :root."},
				"file":  map[string]any{"type": "string", "description": "Stylesheet path. Default: where the token or its scope already lives."},
			}, "name", "value")},
		}, "edits"),
		call: (*Server).toolSetTokens,
	},
	{
		Name: "set_styles",
		Description: "STEP 3b: change the declarations of CSS rules, or create rules. Each edit names a rule by its selector " +
			"(and its at-rule context, as get_context reports it) and lists declarations; a null value removes one. A selector " +
			"that matches no rule creates it at the end of the stylesheet. Values use var(--token), never a raw color. All edits " +
			"apply together or not at all. Returns `issues` you must fix before the next step. Edit template files directly with " +
			"your file tools.",
		InputSchema: obj(map[string]any{
			"edits": map[string]any{"type": "array", "minItems": 1, "items": obj(map[string]any{
				"selector": map[string]any{"type": "string"},
				"context":  map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "Enclosing at-rules, outermost first, such as [\"@media (min-width: 768px)\"]."},
				"file":     map[string]any{"type": "string", "description": "Stylesheet path. Default: where the rule lives, or the main stylesheet for a new rule."},
				"declarations": map[string]any{"type": "array", "minItems": 1, "items": obj(map[string]any{
					"prop":  map[string]any{"type": "string"},
					"value": map[string]any{"type": []string{"string", "null"}},
				}, "prop", "value")},
			}, "selector", "declarations")},
		}, "edits"),
		call: (*Server).toolSetStyles,
	},
	{
		Name: "check_layout",
		Description: "STEP 4, after a change to structure or spacing: load the page in a headless browser and measure it. Reports " +
			"sideways scrolling, clipped text, low contrast, small touch targets, and broken images as `issues`. Cheap; run it at " +
			"the canvas width and at 390.",
		InputSchema: obj(pageProps),
		call:        (*Server).toolCheckLayout,
	},
	{
		Name: "screenshot",
		Description: "STEP 5, when a section is complete: render the page (or one element) and look at it. Compare it with your " +
			"plan and the design document, and fix what is off. Only your newest screenshot matters.",
		InputSchema: obj(map[string]any{
			"url": pageProps["url"], "width": pageProps["width"], "theme": pageProps["theme"],
			"selector": map[string]any{"type": "string", "description": "Render only this element. Default: the whole page."},
		}),
		call: (*Server).toolScreenshot,
	},
	{
		Name: "finish",
		Description: "LAST STEP: check the whole project. Parses every stylesheet, looks for tokens that are used but not declared " +
			"and for inline styles and scripts in templates, and measures the canvas page at desktop and phone widths. Do not " +
			"tell the user the work is done while this returns complete:false; fix every error and call it again.",
		InputSchema: obj(map[string]any{}),
		call:        (*Server).toolFinish,
	},
}

func (s *Server) handleMCP(w http.ResponseWriter, r *http.Request) {
	var req rpcRequest
	if !readJSON(w, r, &req) {
		return
	}
	if len(req.ID) == 0 { // a notification: nothing to answer
		w.WriteHeader(http.StatusAccepted)
		return
	}
	reply := func(result any, rpcErr *rpcError) {
		out := map[string]any{"jsonrpc": "2.0", "id": req.ID}
		if rpcErr != nil {
			out["error"] = rpcErr
		} else {
			out["result"] = result
		}
		writeJSON(w, http.StatusOK, out)
	}
	switch req.Method {
	case "initialize":
		var p struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil || p.ProtocolVersion == "" {
			p.ProtocolVersion = "2025-06-18"
		}
		reply(map[string]any{
			"protocolVersion": p.ProtocolVersion,
			"capabilities":    map[string]any{"tools": map[string]any{}},
			"serverInfo":      map[string]any{"name": "hyperchi-studio", "version": "0.1.0"},
			"instructions":    mcpInstructions,
		}, nil)
	case "ping":
		reply(map[string]any{}, nil)
	case "tools/list":
		reply(map[string]any{"tools": tools}, nil)
	case "tools/call":
		var p struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if err := json.Unmarshal(req.Params, &p); err != nil {
			reply(nil, &rpcError{Code: -32602, Message: "unreadable tools/call params"})
			return
		}
		reply(s.callTool(r.Context(), p.Name, p.Arguments), nil)
	default:
		reply(nil, &rpcError{Code: -32601, Message: "method not found: " + req.Method})
	}
}

// callTool runs one tool and shapes its answer as an MCP result. A tool
// failure is a result with isError, not a protocol error, so the agent reads
// the message and corrects itself.
func (s *Server) callTool(ctx context.Context, name string, args json.RawMessage) map[string]any {
	if len(args) == 0 {
		args = json.RawMessage("{}")
	}
	for _, t := range tools {
		if t.Name != name {
			continue
		}
		value, extra, err := t.call(s, ctx, args)
		s.hub.send("tool", map[string]any{"name": name, "ok": err == nil})
		if err != nil {
			return map[string]any{"isError": true, "content": []content{{Type: "text", Text: err.Error()}}}
		}
		// Selectors are full of ">" and "&": keep them readable for the agent.
		var text bytes.Buffer
		enc := json.NewEncoder(&text)
		enc.SetEscapeHTML(false)
		enc.SetIndent("", " ")
		if err := enc.Encode(value); err != nil {
			return map[string]any{"isError": true, "content": []content{{Type: "text", Text: err.Error()}}}
		}
		return map[string]any{"content": append([]content{{Type: "text", Text: strings.TrimSpace(text.String())}}, extra...)}
	}
	return map[string]any{"isError": true, "content": []content{{Type: "text", Text: "no tool named " + name}}}
}

// Theme is a token scope that restyles the page when a class or attribute is
// set on the root element.
type Theme struct {
	Name  string `json:"name"`
	Scope string `json:"scope"`
	Class string `json:"class,omitempty"`
	Attr  string `json:"attr,omitempty"`
	Value string `json:"value,omitempty"`
}

var (
	themeClassRe = regexp.MustCompile(`^(?::root|html)\.([A-Za-z0-9_-]+)$`)
	themeAttrRe  = regexp.MustCompile(`^(?::root|html)\[([A-Za-z0-9_-]+)="([^"]*)"\]$`)
)

// themes derives the switchable themes from the token scopes.
func themes(sheets []SheetInfo) []Theme {
	seen := map[string]bool{}
	var out []Theme
	for _, sh := range sheets {
		for _, tok := range sh.Tokens {
			if seen[tok.Scope] {
				continue
			}
			seen[tok.Scope] = true
			if m := themeClassRe.FindStringSubmatch(tok.Scope); m != nil {
				out = append(out, Theme{Name: m[1], Scope: tok.Scope, Class: m[1]})
			} else if m := themeAttrRe.FindStringSubmatch(tok.Scope); m != nil {
				out = append(out, Theme{Name: m[2], Scope: tok.Scope, Attr: m[1], Value: m[2]})
			}
		}
	}
	return out
}

var classRe = regexp.MustCompile(`\.(-?[A-Za-z_][A-Za-z0-9_-]*)`)

func (s *Server) toolContext(_ context.Context, args json.RawMessage) (any, []content, error) {
	var in struct {
		Guide bool `json:"guide"`
	}
	if err := json.Unmarshal(args, &in); err != nil {
		return nil, nil, err
	}
	st, err := s.state()
	if err != nil {
		return nil, nil, err
	}
	canvas := s.currentCanvas()

	type sheetOut struct {
		File    string   `json:"file"`
		Rules   int      `json:"rules"`
		Classes []string `json:"classes"`
	}
	type tokenOut struct {
		Name  string `json:"name"`
		Value string `json:"value"`
		Type  string `json:"type"`
		File  string `json:"file"`
		Line  int    `json:"line"`
	}
	var sheetsOut []sheetOut
	tokens := map[string][]tokenOut{}
	for _, sh := range st.Sheets {
		sheet, err := s.project.Sheet(sh.File)
		if err != nil {
			return nil, nil, err
		}
		set := map[string]bool{}
		for _, r := range sheet.Rules {
			for _, m := range classRe.FindAllStringSubmatch(r.Selector, -1) {
				set[m[1]] = true
			}
		}
		classes := make([]string, 0, len(set))
		for c := range set {
			classes = append(classes, c)
		}
		sort.Strings(classes)
		sheetsOut = append(sheetsOut, sheetOut{File: sh.File, Rules: sh.Rules, Classes: classes})
		for _, t := range sh.Tokens {
			tokens[t.Scope] = append(tokens[t.Scope], tokenOut{t.Name, t.Value, t.Type, sh.File, t.Line})
		}
	}

	out := map[string]any{
		"project":     st.Project,
		"root":        st.Root,
		"canvas":      map[string]any{"url": canvas.URL, "width": canvas.Width, "theme": canvas.Theme},
		"stylesheets": sheetsOut,
		"tokens":      tokens,
		"themes":      themes(st.Sheets),
		"guidelines":  topics,
	}
	if sel := canvas.Selection; sel != nil {
		out["selection"] = s.describeSelection(sel)
	} else {
		out["selection"] = nil
	}
	if doc := s.project.DesignDoc(); doc != "" {
		out["designDocument"] = doc
	} else {
		out["designDocument"] = "This project has no DESIGN.md. Read the tokens and the existing pages as the design, and keep to them."
	}
	if in.Guide {
		out["designGuide"] = CoreGuide()
	}
	return out, nil, nil
}

// describeSelection adds to a selection what only the files know: where each
// matched rule sits, what it declares, and which template lines mention the
// element.
func (s *Server) describeSelection(sel *Selection) map[string]any {
	type ruleOut struct {
		File         string            `json:"file,omitempty"`
		Line         int               `json:"line,omitempty"`
		Selector     string            `json:"selector"`
		Context      []string          `json:"context,omitempty"`
		Declarations map[string]string `json:"declarations,omitempty"`
	}
	var rules []ruleOut
	for _, m := range sel.Rules {
		r := ruleOut{Selector: m.Selector, Context: m.Context}
		if file, err := s.project.SheetFile(pathOf(m.Href)); err == nil {
			if sheet, err := s.project.Sheet(file); err == nil {
				if idx := sheet.Find(m.Selector, m.Context, m.Nth); idx >= 0 {
					r.File, r.Line = file, sheet.Rules[idx].Line
					r.Selector = sheet.Rules[idx].Selector
					r.Declarations = map[string]string{}
					for _, d := range sheet.Rules[idx].Decls {
						r.Declarations[d.Prop] = d.Value
					}
				}
			}
		}
		rules = append(rules, r)
	}
	out := map[string]any{
		"path": sel.Path, "tag": sel.Tag, "classes": sel.Classes,
		"text": sel.Text, "html": sel.HTML, "box": sel.Box, "rules": rules,
	}
	// A stamped element names its template line exactly. Without stamps the
	// studio can only search the templates for the element's id or classes.
	if src, ok := s.project.TemplateSource(sel.Source); ok {
		out["source"] = src
		return out
	}
	var needles []string
	if sel.ID != "" {
		needles = append(needles, `id="`+sel.ID+`"`)
	}
	if len(sel.Classes) > 0 {
		needles = append(needles, `class="`+strings.Join(sel.Classes, " ")+`"`, sel.Classes[0])
	}
	for _, needle := range needles {
		hits, err := s.project.FindInTemplates(needle, 5)
		if err == nil && len(hits) > 0 {
			out["templates"] = hits
			break
		}
	}
	return out
}

// pathOf returns the path of a URL, or the input when it is already one.
func pathOf(href string) string {
	if i := strings.Index(href, "://"); i >= 0 {
		rest := href[i+3:]
		if j := strings.IndexByte(rest, '/'); j >= 0 {
			return rest[j:]
		}
		return "/"
	}
	return href
}

func (s *Server) toolGuidelines(_ context.Context, args json.RawMessage) (any, []content, error) {
	var in struct {
		Topics []string `json:"topics"`
	}
	if err := json.Unmarshal(args, &in); err != nil {
		return nil, nil, err
	}
	if len(in.Topics) == 0 {
		return nil, nil, fmt.Errorf("name one to three topics from: %s", strings.Join(topics, ", "))
	}
	out := map[string]string{}
	for _, t := range in.Topics {
		text, ok := guideline(t)
		if !ok {
			return nil, nil, fmt.Errorf("no guideline topic %q; topics are: %s", t, strings.Join(topics, ", "))
		}
		out[t] = text
	}
	return out, nil, nil
}

func (s *Server) toolSetTokens(_ context.Context, args json.RawMessage) (any, []content, error) {
	var in struct {
		Edits []TokenEdit `json:"edits"`
	}
	if err := json.Unmarshal(args, &in); err != nil {
		return nil, nil, err
	}
	files, issues, err := s.project.SetTokens(in.Edits)
	if err != nil {
		return nil, nil, fmt.Errorf("nothing was written: %w", err)
	}
	s.changed(files)
	return writeResult{Files: files, Issues: nonNil(issues)}, nil, nil
}

func (s *Server) toolSetStyles(_ context.Context, args json.RawMessage) (any, []content, error) {
	var in struct {
		Edits []StyleEdit `json:"edits"`
	}
	if err := json.Unmarshal(args, &in); err != nil {
		return nil, nil, err
	}
	files, issues, err := s.project.SetStyles(in.Edits)
	if err != nil {
		return nil, nil, fmt.Errorf("nothing was written: %w", err)
	}
	s.changed(files)
	return writeResult{Files: files, Issues: nonNil(issues)}, nil, nil
}

func nonNil(issues []Issue) []Issue {
	if issues == nil {
		return []Issue{}
	}
	return issues
}

type pageArgs struct {
	URL      string `json:"url"`
	Width    int    `json:"width"`
	Theme    string `json:"theme"`
	Selector string `json:"selector"`
}

// pageTarget fills what a page tool left out from the canvas.
func (s *Server) pageTarget(args json.RawMessage) (pageArgs, error) {
	var in pageArgs
	if err := json.Unmarshal(args, &in); err != nil {
		return in, err
	}
	canvas := s.currentCanvas()
	if in.URL == "" {
		in.URL = canvas.URL
	}
	if !validAppPath(in.URL) {
		return in, fmt.Errorf("url must be a path in the app, such as /pricing")
	}
	if in.Width == 0 {
		in.Width = canvas.Width
	}
	if in.Width < 280 || in.Width > 2560 {
		in.Width = 1280
	}
	if in.Theme == "" {
		in.Theme = canvas.Theme
	}
	return in, nil
}

func (s *Server) toolCheckLayout(ctx context.Context, args json.RawMessage) (any, []content, error) {
	in, err := s.pageTarget(args)
	if err != nil {
		return nil, nil, err
	}
	report, err := s.probe(ctx, in)
	if err != nil {
		return nil, nil, err
	}
	return report, nil, nil
}

func (s *Server) toolScreenshot(ctx context.Context, args json.RawMessage) (any, []content, error) {
	in, err := s.pageTarget(args)
	if err != nil {
		return nil, nil, err
	}
	file, report, err := s.shoot(ctx, in)
	if err != nil {
		return nil, nil, err
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return nil, nil, err
	}
	s.hub.send("screenshot", map[string]any{"file": file, "url": in.URL, "width": in.Width})
	return map[string]any{"file": file, "url": in.URL, "width": in.Width, "theme": in.Theme, "pageHeight": report.PageHeight},
		[]content{{Type: "image", Data: base64.StdEncoding.EncodeToString(data), MimeType: "image/png"}}, nil
}

func (s *Server) toolFinish(ctx context.Context, _ json.RawMessage) (any, []content, error) {
	var issues []Issue
	sheets, err := s.project.Stylesheets()
	if err != nil {
		return nil, nil, err
	}
	parsed := map[string]*cssfile.Sheet{}
	for _, file := range sheets {
		sheet, err := s.project.Sheet(file)
		if err != nil {
			issues = append(issues, Issue{Severity: "error", Code: "css-parse", File: file, Message: err.Error()})
			continue
		}
		parsed[file] = sheet
	}
	defined := map[string]bool{}
	for _, sheet := range parsed {
		for _, r := range sheet.Rules {
			for _, d := range r.Decls {
				if strings.HasPrefix(d.Prop, "--") {
					defined[d.Prop] = true
				}
			}
		}
	}
	for _, file := range sheets {
		sheet := parsed[file]
		if sheet == nil {
			continue
		}
		for _, r := range sheet.Rules {
			for _, is := range lintRule(file, r, defined) {
				if is.Code == "unknown-token" { // raw colors already in the file are the project's history
					issues = append(issues, is)
				}
			}
		}
	}
	tmpl, err := s.project.lintTemplates()
	if err != nil {
		return nil, nil, err
	}
	issues = append(issues, tmpl...)

	measured := []string{}
	if s.chrome != "" {
		canvas := s.currentCanvas()
		for _, width := range []int{1280, 390} {
			report, err := s.probe(ctx, pageArgs{URL: canvas.URL, Width: width, Theme: canvas.Theme})
			if err != nil {
				issues = append(issues, Issue{Severity: "warning", Code: "probe", Message: fmt.Sprintf("could not measure %s at %dpx: %v", canvas.URL, width, err)})
				continue
			}
			measured = append(measured, fmt.Sprintf("%s at %dpx", canvas.URL, width))
			for _, is := range report.Issues {
				is.Message = fmt.Sprintf("[%dpx] %s", width, is.Message)
				issues = append(issues, is)
			}
		}
	}
	complete := true
	for _, is := range issues {
		if is.Severity == "error" {
			complete = false
		}
	}
	return map[string]any{"complete": complete, "measured": measured, "issues": nonNil(issues)}, nil, nil
}
