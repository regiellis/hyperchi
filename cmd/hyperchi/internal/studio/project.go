package studio

import (
	"bufio"
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"html"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/regiellis/hyperchi/cmd/hyperchi/internal/studio/cssfile"
)

// Project is the app the studio edits: a directory with plain CSS under
// static/ and Go templates under templates/. Every write goes through it, so
// one mutex orders them and one stack can undo them.
type Project struct {
	Root string
	root *os.Root

	mu   sync.Mutex
	undo []map[string]undoFile
}

type undoFile struct {
	before  []byte
	written [sha256.Size]byte
	saved   string
}

type undoConflict struct {
	Changes map[string]string `json:"changes"`
	saved   string
}

func (c *undoConflict) Error() string {
	if c.saved != "" {
		return fmt.Sprintf("File changed during the Studio edit. The preserved version is at %s.", c.saved)
	}
	return "File contents changed on disk. Review the differences before retrying."
}

// OpenProject checks that dir has the layout the studio needs.
func OpenProject(dir string) (*Project, error) {
	root, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	anchor, err := os.OpenRoot(root)
	if err != nil {
		return nil, err
	}
	p := &Project{Root: root, root: anchor}
	sheets, err := p.Stylesheets()
	if err != nil {
		return nil, errors.Join(err, p.Close())
	}
	if len(sheets) == 0 {
		return nil, errors.Join(fmt.Errorf("studio: no stylesheet under %s: the studio edits plain CSS files in static/", filepath.Join(root, "static")), p.Close())
	}
	return p, nil
}

// Stylesheets lists the project's own CSS files as slash paths under Root,
// such as "static/css/app.css". Minified vendor files are left out.
func (p *Project) Stylesheets() ([]string, error) {
	var out []string
	err := p.walkFiles("static", func(file string, d fs.DirEntry) error {
		if strings.HasSuffix(file, ".css") && !strings.HasSuffix(file, ".min.css") {
			out = append(out, file)
		}
		return nil
	})
	return out, err
}

// SheetFile turns what names a stylesheet (a URL path such as
// "/static/css/app.css?v=1", or a path under Root) into its slash path under
// Root. It refuses anything that is not one of the project's stylesheets, so
// a request can never name a file outside static/.
func (p *Project) SheetFile(name string) (string, error) {
	if i := strings.IndexAny(name, "?#"); i >= 0 {
		name = name[:i]
	}
	rel := path.Clean(strings.TrimPrefix(name, "/"))
	sheets, err := p.Stylesheets()
	if err != nil {
		return "", err
	}
	if slices.Contains(sheets, rel) {
		return rel, nil
	}
	return "", fmt.Errorf("studio: %q is not a stylesheet in this project's static/ directory", name)
}

// Sheet reads and parses one stylesheet.
func (p *Project) Sheet(rel string) (*cssfile.Sheet, error) {
	data, err := p.readFile(rel)
	if err != nil {
		return nil, err
	}
	sheet, err := cssfile.Parse(data)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", rel, err)
	}
	return sheet, nil
}

// DesignDoc returns the project's design document, DESIGN.md at its root, or
// "" when it has none.
func (p *Project) DesignDoc() string {
	data, err := p.readFile("DESIGN.md")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(data))
}

// commit publishes complete files and records one undo step.
func (p *Project) commit(original, changed map[string][]byte) error {
	changes := make(map[string]fileChange, len(changed))
	for name, data := range changed {
		old, ok := original[name]
		if !ok {
			return fmt.Errorf("studio: missing original version of %s", name)
		}
		if !bytes.Equal(old, data) {
			changes[name] = fileChange{before: old, after: data}
		}
	}
	applied, err := p.applyChanges(changes)
	if len(applied) > 0 {
		step := make(map[string]undoFile, len(applied))
		for name, saved := range applied {
			step[name] = undoFile{saved: saved, before: changes[name].before, written: sha256.Sum256(changes[name].after)}
		}
		p.undo = append(p.undo, step)
		if len(p.undo) > 200 {
			p.undo = p.undo[len(p.undo)-200:]
		}
	}
	return err
}

// Undo restores the files of the most recent studio write and returns their
// paths. It covers writes made through the studio only, not an agent's own
// file edits.
func (p *Project) Undo() ([]string, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.undo) == 0 {
		return nil, errors.New("studio: nothing to undo")
	}
	step := p.undo[len(p.undo)-1]
	changes := make(map[string]fileChange, len(step))
	conflict := &undoConflict{Changes: map[string]string{}}
	for rel, file := range step {
		current, err := p.readFile(rel)
		if errors.Is(err, fs.ErrNotExist) {
			conflict.Changes[rel] = "The file was removed or renamed."
			continue
		}
		if err != nil {
			return nil, err
		}
		// A writer may have held the old file open across publication. Its
		// subsequent writes are still attached to the archived inode.
		archived, err := p.readFile(file.saved)
		if err != nil {
			return nil, fmt.Errorf("read recovery version %s: %w", file.saved, err)
		}
		if !bytes.Equal(archived, file.before) {
			conflict.Changes[rel] = fmt.Sprintf("A later save is preserved in %s.\n%s", file.saved, undoDiff(current, archived))
			continue
		}
		if sha256.Sum256(current) != file.written {
			conflict.Changes[rel] = undoDiff(current, file.before)
			continue
		}
		changes[rel] = fileChange{before: current, after: file.before}
	}
	if len(conflict.Changes) > 0 {
		return nil, conflict
	}
	files, err := p.applyChanges(changes)
	for name := range files {
		delete(step, name)
	}
	if len(step) == 0 {
		p.undo = p.undo[:len(p.undo)-1]
	}
	return slices.Sorted(maps.Keys(files)), err
}

// TokenEdit sets one token in one scope. Scope "" means ":root". File ""
// means the stylesheet that already declares the token in that scope, or the
// one that holds that scope's rule.
type TokenEdit struct {
	Name  string `json:"name"`
	Value string `json:"value"`
	Scope string `json:"scope,omitempty"`
	File  string `json:"file,omitempty"`
}

// DeclEdit sets one declaration, or removes it when Value is nil.
type DeclEdit struct {
	Prop  string  `json:"prop"`
	Value *string `json:"value"`
}

// StyleEdit changes the declarations of one rule. A rule that does not exist
// yet is appended to File (or the main stylesheet).
type StyleEdit struct {
	File         string     `json:"file,omitempty"`
	Selector     string     `json:"selector"`
	Context      []string   `json:"context,omitempty"`
	Nth          int        `json:"nth,omitempty"`
	Declarations []DeclEdit `json:"declarations"`
}

// Issue is a measured fact about the files after a write.
type Issue struct {
	Severity string `json:"severity"` // error, warning, info
	Code     string `json:"code"`
	Message  string `json:"message"`
	File     string `json:"file,omitempty"`
	Line     int    `json:"line,omitempty"`
}

// work is the set of files one batch has touched, held in memory until every
// edit in the batch has applied.
type work struct {
	p        *Project
	files    map[string][]byte
	original map[string][]byte
}

func (w *work) sheet(rel string) (*cssfile.Sheet, error) {
	if data, ok := w.files[rel]; ok {
		return cssfile.Parse(data)
	}
	if data, ok := w.original[rel]; ok {
		return cssfile.Parse(data)
	}
	sheet, err := w.p.Sheet(rel)
	if err == nil {
		w.original[rel] = sheet.Src
	}
	return sheet, err
}

// SetTokens applies every edit or none. It returns the files it changed and
// what it measured afterwards.
func (p *Project) SetTokens(edits []TokenEdit) ([]string, []Issue, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	sheets, err := p.Stylesheets()
	if err != nil {
		return nil, nil, err
	}
	w := &work{p: p, files: map[string][]byte{}, original: map[string][]byte{}}
	var added []TokenEdit
	for _, e := range edits {
		if !strings.HasPrefix(e.Name, "--") {
			return nil, nil, fmt.Errorf("studio: token %q must start with two hyphens", e.Name)
		}
		scope := e.Scope
		if scope == "" {
			scope = ":root"
		}
		rel, rule, isNew, err := w.locateToken(sheets, e, scope)
		if err != nil {
			return nil, nil, err
		}
		sheet, err := w.sheet(rel)
		if err != nil {
			return nil, nil, err
		}
		out, err := sheet.Set(rule, e.Name, e.Value)
		if err != nil {
			return nil, nil, err
		}
		w.files[rel] = out
		if isNew {
			added = append(added, e)
		}
	}
	if err := p.commit(w.original, w.files); err != nil {
		return nil, nil, err
	}
	issues, err := p.lintTokens(sheets, added)
	return keys(w.files), issues, err
}

// locateToken finds the file and rule that hold a token in a scope.
func (w *work) locateToken(sheets []string, e TokenEdit, scope string) (rel string, rule int, isNew bool, err error) {
	want := normalizeScope(scope)
	candidates := sheets
	if e.File != "" {
		file, err := w.p.SheetFile(e.File)
		if err != nil {
			return "", 0, false, err
		}
		candidates = []string{file}
	}
	scopeFile, scopeRule := "", -1
	for _, file := range candidates {
		sheet, err := w.sheet(file)
		if err != nil {
			return "", 0, false, err
		}
		for _, tok := range sheet.Tokens() {
			if normalizeScope(tok.Scope) != want {
				continue
			}
			if tok.Name == e.Name {
				return file, tok.Rule, false, nil
			}
			if scopeRule < 0 {
				scopeFile, scopeRule = file, tok.Rule
			}
		}
	}
	if scopeRule < 0 {
		return "", 0, false, fmt.Errorf("studio: no rule for scope %q declares tokens; scopes come from get_context", scope)
	}
	return scopeFile, scopeRule, true, nil
}

// normalizeScope makes two spellings of a scope compare equal: no
// whitespace, one case, one kind of quote.
func normalizeScope(scope string) string {
	joined := strings.ToLower(strings.Join(strings.Fields(scope), ""))
	return strings.ReplaceAll(joined, "'", `"`)
}

// SetStyles applies every edit or none.
func (p *Project) SetStyles(edits []StyleEdit) ([]string, []Issue, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	sheets, err := p.Stylesheets()
	if err != nil {
		return nil, nil, err
	}
	w := &work{p: p, files: map[string][]byte{}, original: map[string][]byte{}}
	type touched struct {
		file, selector string
		context        []string
	}
	var rules []touched
	for _, e := range edits {
		if strings.TrimSpace(e.Selector) == "" {
			return nil, nil, errors.New("studio: a style edit needs a selector")
		}
		rel, err := w.locateRule(sheets, e)
		if err != nil {
			return nil, nil, err
		}
		sheet, err := w.sheet(rel)
		if err != nil {
			return nil, nil, err
		}
		idx := sheet.Find(e.Selector, e.Context, e.Nth)
		if idx < 0 {
			text, err := newRule(e)
			if err != nil {
				return nil, nil, err
			}
			w.files[rel] = sheet.Append(text)
			rules = append(rules, touched{rel, e.Selector, e.Context})
			continue
		}
		for _, d := range e.Declarations {
			var out []byte
			if d.Value == nil {
				out, err = sheet.Remove(idx, d.Prop)
			} else {
				out, err = sheet.Set(idx, d.Prop, *d.Value)
			}
			if err != nil {
				return nil, nil, err
			}
			w.files[rel] = out
			if sheet, err = cssfile.Parse(out); err != nil {
				return nil, nil, err
			}
			if idx = sheet.Find(e.Selector, e.Context, e.Nth); idx < 0 {
				return nil, nil, fmt.Errorf("studio: lost %s after editing it", e.Selector)
			}
		}
		rules = append(rules, touched{rel, e.Selector, e.Context})
	}
	for rel, data := range w.files {
		if _, err := cssfile.Parse(data); err != nil {
			return nil, nil, fmt.Errorf("studio: the edit would leave %s unparseable: %w", rel, err)
		}
	}
	if err := p.commit(w.original, w.files); err != nil {
		return nil, nil, err
	}
	defined, err := p.definedTokens(sheets)
	if err != nil {
		return nil, nil, err
	}
	var issues []Issue
	for _, t := range rules {
		sheet, err := p.Sheet(t.file)
		if err != nil {
			return nil, nil, err
		}
		if idx := sheet.Find(t.selector, t.context, 0); idx >= 0 {
			issues = append(issues, lintRule(t.file, sheet.Rules[idx], defined)...)
		}
	}
	return keys(w.files), issues, nil
}

// locateRule picks the stylesheet an edit applies to: the named one, else the
// first that already has the rule, else the main stylesheet.
func (w *work) locateRule(sheets []string, e StyleEdit) (string, error) {
	if e.File != "" {
		return w.p.SheetFile(e.File)
	}
	for _, file := range sheets {
		sheet, err := w.sheet(file)
		if err != nil {
			return "", err
		}
		if sheet.Find(e.Selector, e.Context, e.Nth) >= 0 {
			return file, nil
		}
	}
	return w.p.mainSheet(sheets)
}

// mainSheet is the stylesheet that declares the most tokens: where a new rule
// goes when nothing says otherwise.
func (p *Project) mainSheet(sheets []string) (string, error) {
	best, most := sheets[0], -1
	for _, file := range sheets {
		sheet, err := p.Sheet(file)
		if err != nil {
			return "", err
		}
		if n := len(sheet.Tokens()); n > most {
			best, most = file, n
		}
	}
	return best, nil
}

var selectorRe = regexp.MustCompile(`^[^{};]+$`)

func newRule(e StyleEdit) (string, error) {
	if !selectorRe.MatchString(e.Selector) {
		return "", fmt.Errorf("studio: %q is not a selector", e.Selector)
	}
	var body strings.Builder
	for _, d := range e.Declarations {
		if d.Value == nil {
			continue
		}
		// Reuse Set's checks on a throwaway rule so a new rule is held to the
		// same rules as an edit.
		probe, err := cssfile.Parse([]byte("x {}"))
		if err != nil {
			return "", err
		}
		if _, err := probe.Set(0, d.Prop, *d.Value); err != nil {
			return "", err
		}
		fmt.Fprintf(&body, "    %s: %s;\n", strings.TrimSpace(d.Prop), strings.TrimSpace(*d.Value))
	}
	if body.Len() == 0 {
		return "", fmt.Errorf("studio: %s does not exist yet and the edit gives it no declarations", e.Selector)
	}
	rule := strings.TrimSpace(e.Selector) + " {\n" + body.String() + "}"
	for _, entry := range slices.Backward(e.Context) {
		ctx := strings.TrimSpace(entry)
		if !strings.HasPrefix(ctx, "@") || !selectorRe.MatchString(ctx) {
			return "", fmt.Errorf("studio: %q is not an at-rule a new rule can sit in", entry)
		}
		rule = ctx + " {\n" + indent(rule) + "\n}"
	}
	return rule, nil
}

func indent(text string) string {
	lines := strings.Split(text, "\n")
	for i, l := range lines {
		lines[i] = "    " + l
	}
	return strings.Join(lines, "\n")
}

// definedTokens is the set of custom property names declared anywhere in the
// project's stylesheets.
func (p *Project) definedTokens(sheets []string) (map[string]bool, error) {
	defined := map[string]bool{}
	for _, file := range sheets {
		sheet, err := p.Sheet(file)
		if err != nil {
			return nil, err
		}
		for _, r := range sheet.Rules {
			for _, d := range r.Decls {
				if strings.HasPrefix(d.Prop, "--") {
					defined[d.Prop] = true
				}
			}
		}
	}
	return defined, nil
}

var (
	varRe      = regexp.MustCompile(`var\(\s*(--[A-Za-z0-9_-]+)`)
	rawColorRe = regexp.MustCompile(`(?i)#[0-9a-f]{3,8}\b|\b(?:rgba?|hsla?|oklch|oklab)\(`)
)

// lintRule reports what is measurably off in one rule: a color written
// outside the token list, and a var() that names no token.
func lintRule(file string, r cssfile.Rule, defined map[string]bool) []Issue {
	var issues []Issue
	for _, d := range r.Decls {
		if strings.HasPrefix(d.Prop, "--") {
			continue
		}
		if m := rawColorRe.FindString(d.Value); m != "" {
			issues = append(issues, Issue{
				Severity: "warning", Code: "raw-color", File: file, Line: d.Line,
				Message: fmt.Sprintf("%s { %s: %s } writes a color directly. Use an existing token, or add one with set_tokens.", r.Selector, d.Prop, d.Value),
			})
		}
		for _, m := range varRe.FindAllStringSubmatch(d.Value, -1) {
			if !defined[m[1]] {
				issues = append(issues, Issue{
					Severity: "error", Code: "unknown-token", File: file, Line: d.Line,
					Message: fmt.Sprintf("%s { %s } uses %s, which no stylesheet declares.", r.Selector, d.Prop, m[1]),
				})
			}
		}
	}
	return issues
}

// lintTokens reports a new color token that some theme scope does not
// override, and a token value that points at a token nothing declares.
func (p *Project) lintTokens(sheets []string, added []TokenEdit) ([]Issue, error) {
	if len(added) == 0 {
		return nil, nil
	}
	scopes := map[string]map[string]bool{} // scope to the token names it declares
	defined := map[string]bool{}
	for _, file := range sheets {
		sheet, err := p.Sheet(file)
		if err != nil {
			return nil, err
		}
		for _, tok := range sheet.Tokens() {
			if scopes[tok.Scope] == nil {
				scopes[tok.Scope] = map[string]bool{}
			}
			scopes[tok.Scope][tok.Name] = true
			defined[tok.Name] = true
		}
	}
	var issues []Issue
	for _, e := range added {
		for _, m := range varRe.FindAllStringSubmatch(e.Value, -1) {
			if !defined[m[1]] {
				issues = append(issues, Issue{Severity: "error", Code: "unknown-token",
					Message: fmt.Sprintf("%s points at %s, which no stylesheet declares.", e.Name, m[1])})
			}
		}
		if cssfile.TokenType(e.Name, e.Value) != "color" {
			continue
		}
		var missing []string
		for scope, names := range scopes {
			if !names[e.Name] {
				missing = append(missing, scope)
			}
		}
		sort.Strings(missing)
		if len(missing) > 0 {
			issues = append(issues, Issue{Severity: "warning", Code: "theme-gap",
				Message: fmt.Sprintf("%s is a new color with no value in %s. Give it one there, or confirm the same value is right in that theme.", e.Name, strings.Join(missing, ", "))})
		}
	}
	return issues, nil
}

// TemplateHit is one line of a template that mentions something.
type TemplateHit struct {
	File string `json:"file"`
	Line int    `json:"line"`
	Text string `json:"text"`
}

// FindInTemplates returns up to limit template lines containing needle. It is
// how the studio points from an element on the canvas at its source without
// the framework marking every tag.
func (p *Project) FindInTemplates(needle string, limit int) ([]TemplateHit, error) {
	if strings.TrimSpace(needle) == "" {
		return nil, nil
	}
	var hits []TemplateHit
	err := p.walkFiles("templates", func(file string, d fs.DirEntry) error {
		if !templateExts[path.Ext(file)] {
			return nil
		}
		if len(hits) >= limit {
			return fs.SkipAll
		}
		f, err := openRegular(p.root, filepath.FromSlash(file))
		if err != nil {
			return err
		}
		scanner := bufio.NewScanner(f)
		scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
		for n := 1; scanner.Scan() && len(hits) < limit; n++ {
			if !strings.Contains(scanner.Text(), needle) {
				continue
			}
			text := strings.TrimSpace(scanner.Text())
			if len(text) > 200 {
				text = text[:200]
			}
			hits = append(hits, TemplateHit{File: file, Line: n, Text: text})
		}
		return errors.Join(scanner.Err(), f.Close())
	})
	return hits, err
}

func keys(m map[string][]byte) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

var (
	inlineStyleRe = regexp.MustCompile(`\sstyle="`)
	styleBlockRe  = regexp.MustCompile(`(?i)<style\b`)
	scriptTagRe   = regexp.MustCompile(`(?i)<script\b([^>]*)>`)
	scriptSrcRe   = regexp.MustCompile(`\bsrc=`)
	scriptJSONRe  = regexp.MustCompile(`type="application/(?:ld\+)?json"`)
)

// lintTemplates reports markup that carries its own styling or script. An
// inline script is an error: the framework's production policy blocks it. A
// style attribute or block is a warning, since it puts styling where the
// studio and the token list cannot reach it.
func (p *Project) lintTemplates() ([]Issue, error) {
	var issues []Issue
	err := p.walkFiles("templates", func(rel string, d fs.DirEntry) error {
		if !templateExts[path.Ext(rel)] {
			return nil
		}
		data, err := p.readFile(rel)
		if err != nil {
			return err
		}
		for n, line := range strings.Split(string(data), "\n") {
			switch {
			case inlineStyleRe.MatchString(line):
				issues = append(issues, Issue{Severity: "warning", Code: "inline-style", File: rel, Line: n + 1,
					Message: "a style attribute: move it to a class in the stylesheet"})
			case styleBlockRe.MatchString(line):
				issues = append(issues, Issue{Severity: "warning", Code: "style-block", File: rel, Line: n + 1,
					Message: "a <style> block: move its rules to the stylesheet"})
			}
			for _, m := range scriptTagRe.FindAllStringSubmatch(line, -1) {
				if !scriptSrcRe.MatchString(m[1]) && !scriptJSONRe.MatchString(m[1]) {
					issues = append(issues, Issue{Severity: "error", Code: "inline-script", File: rel, Line: n + 1,
						Message: "an inline <script>: production blocks it; put the code in the project's script file"})
				}
			}
		}
		return nil
	})
	return issues, err
}

// TemplateSource is where an element comes from in a template: the file, the
// line of its opening tag, and the lines around it.
type TemplateSource struct {
	File  string   `json:"file"`
	Line  int      `json:"line"`
	Lines []string `json:"lines"` // "12: <a class=...>", a few lines either side
}

var templateExts = map[string]bool{".tmpl": true, ".html": true, ".htm": true, ".gohtml": true}

// TemplateSource reads a "file:line" stamp taken from a page. The stamp is
// text from the browser, so the file must be a template inside the project:
// a relative path with no "..", a template extension, and a regular file.
func (p *Project) TemplateSource(stamp string) (TemplateSource, bool) {
	file, lineText, ok := cutLast(stamp, ":")
	if !ok {
		return TemplateSource{}, false
	}
	line, err := strconv.Atoi(lineText)
	rel := path.Clean(filepath.ToSlash(file))
	if err != nil || line < 1 || path.IsAbs(rel) || rel == ".." || strings.HasPrefix(rel, "../") || !templateExts[path.Ext(rel)] {
		return TemplateSource{}, false
	}
	data, err := p.readFile(rel)
	if err != nil {
		return TemplateSource{}, false
	}
	all := strings.Split(string(data), "\n")
	if line > len(all) {
		return TemplateSource{}, false
	}
	src := TemplateSource{File: rel, Line: line}
	for n := max(1, line-2); n <= min(len(all), line+8); n++ {
		src.Lines = append(src.Lines, fmt.Sprintf("%d: %s", n, strings.TrimRight(all[n-1], "\r")))
	}
	return src, true
}

func cutLast(s, sep string) (before, after string, found bool) {
	i := strings.LastIndex(s, sep)
	if i < 0 {
		return s, "", false
	}
	return s[:i], s[i+len(sep):], true
}

// SetText replaces one run of static text in a template and returns where it
// wrote. stamp is the source stamp of the element that holds the text, tag
// its name, and old the text the page shows: the whole content of an element
// that holds only text, or one text run between the child elements of one
// that holds more. A run containing a template action is never matched,
// because that text comes from data.
//
// Several elements can open on one line, so the element is found by its
// stamp's line and its tag, and the run by its current text.
func (p *Project) SetText(stamp, tag, old, text string) (TemplateSource, error) {
	src, ok := p.TemplateSource(stamp)
	if !ok {
		return TemplateSource{}, errors.New("studio: this layer has no source stamp; start the app with HYPERCHI_STUDIO=1 to edit text on the canvas")
	}
	tag = strings.ToLower(tag)
	if !tagNameRe.MatchString(tag) {
		return TemplateSource{}, fmt.Errorf("studio: %q is not a tag name", tag)
	}
	text = strings.Join(strings.Fields(text), " ")
	if strings.Contains(text, "{{") {
		return TemplateSource{}, errors.New("studio: text may not contain {{, which starts a template action")
	}
	want := strings.Join(strings.Fields(old), " ")
	if want == "" {
		return TemplateSource{}, errors.New("studio: there is no text here to replace")
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	data, err := p.readFile(src.File)
	if err != nil {
		return TemplateSource{}, err
	}
	lower := bytes.ToLower(data)
	dynamic := false
	for _, at := range tagsOnLine(data, lower, src.Line, tag) {
		start := templateTagEnd(data, at)
		end := elementEnd(data, lower, start, tag)
		if end < 0 {
			continue
		}
		for _, run := range directRuns(data, start, end) {
			inner := data[run.start:run.end]
			if run.dynamic {
				dynamic = true
				continue
			}
			if strings.Join(strings.Fields(html.UnescapeString(string(inner))), " ") != want {
				continue
			}
			trimmed := bytes.TrimSpace(inner)
			lead := inner[:bytes.Index(inner, trimmed)]
			trail := inner[len(lead)+len(trimmed):]
			var out []byte
			out = append(out, data[:run.start]...)
			out = append(out, lead...)
			out = append(out, textEscaper.Replace(text)...)
			out = append(out, trail...)
			out = append(out, data[run.end:]...)
			if err := p.commit(map[string][]byte{src.File: data}, map[string][]byte{src.File: out}); err != nil {
				return TemplateSource{}, err
			}
			return src, nil
		}
	}
	if dynamic {
		return TemplateSource{}, errors.New("studio: this text comes from template data, so it cannot be edited on the canvas; change the data, or ask the agent")
	}
	return TemplateSource{}, fmt.Errorf("studio: could not find that text on %s:%d; the template may have changed since the page loaded", src.File, src.Line)
}

// OwnStyle gives one element a class of its own and makes sure a rule for it
// exists, so the layer can be styled apart from the others that share its
// current style. classes is what the page shows in the element's class
// attribute, which tells apart several elements opening on one line. It
// returns the template and stylesheet it wrote.
func (p *Project) OwnStyle(stamp, tag string, classes []string, name string) ([]string, error) {
	src, ok := p.TemplateSource(stamp)
	if !ok {
		return nil, errors.New("studio: this layer has no source stamp; start the app with HYPERCHI_STUDIO=1 to give it a style")
	}
	tag = strings.ToLower(tag)
	if !tagNameRe.MatchString(tag) || !tagNameRe.MatchString(name) {
		return nil, fmt.Errorf("studio: name the style in lowercase words joined by hyphens, such as plan-card; %q is not one", name)
	}
	if slices.Contains(classes, name) {
		return nil, fmt.Errorf("studio: this layer already has the class %s", name)
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	data, err := p.readFile(src.File)
	if err != nil {
		return nil, err
	}
	var out []byte
	built := false
	for _, at := range tagsOnLine(data, bytes.ToLower(data), src.Line, tag) {
		end := templateTagEnd(data, at)
		m := classAttrRe.FindSubmatchIndex(data[at:end])
		switch {
		case m == nil && len(classes) == 0:
			out = splice(data, at, ` class="`+name+`"`)
		case m != nil && bytes.Contains(data[at+m[2]:at+m[3]], []byte("{{")):
			built = true
		case m != nil && slices.Equal(strings.Fields(string(data[at+m[2]:at+m[3]])), classes):
			out = splice(data, at+m[3], " "+name)
		}
		if out != nil {
			break
		}
	}
	if out == nil {
		if built {
			return nil, errors.New("studio: this layer's classes are built by the template, so the studio will not rewrite them; ask the agent")
		}
		return nil, fmt.Errorf("studio: could not find this layer on %s:%d; the template may have changed since the page loaded", src.File, src.Line)
	}
	original := map[string][]byte{src.File: data}
	changed := map[string][]byte{src.File: out}
	sheets, err := p.Stylesheets()
	if err != nil {
		return nil, err
	}
	exists := false
	for _, file := range sheets {
		sheet, err := p.Sheet(file)
		if err != nil {
			return nil, err
		}
		if sheet.Find("."+name, nil, 0) >= 0 {
			exists = true
		}
	}
	if !exists {
		main, err := p.mainSheet(sheets)
		if err != nil {
			return nil, err
		}
		sheet, err := p.Sheet(main)
		if err != nil {
			return nil, err
		}
		original[main] = sheet.Src
		changed[main] = sheet.Append("." + name + " {\n}")
	}
	if err := p.commit(original, changed); err != nil {
		return nil, err
	}
	return keys(changed), nil
}

func splice(data []byte, at int, text string) []byte {
	out := make([]byte, 0, len(data)+len(text))
	out = append(out, data[:at]...)
	out = append(out, text...)
	return append(out, data[at:]...)
}

var classAttrRe = regexp.MustCompile(`\sclass\s*=\s*"([^"]*)"`)

// tagsOnLine returns, for each <tag that opens on the given line, the offset
// just past its name.
func tagsOnLine(data, lower []byte, line int, tag string) []int {
	lineStart := 0
	for n := 1; n < line; n++ {
		lineStart += bytes.IndexByte(data[lineStart:], '\n') + 1
	}
	lineEnd := len(data)
	if i := bytes.IndexByte(data[lineStart:], '\n'); i >= 0 {
		lineEnd = lineStart + i
	}
	open := []byte("<" + tag)
	var out []int
	for at := lineStart; at < lineEnd; {
		i := bytes.Index(lower[at:lineEnd], open)
		if i < 0 {
			break
		}
		at += i + len(open)
		if at < len(data) && isNameByte(lower[at]) {
			continue // a longer tag name, such as <button> when looking for <b>
		}
		out = append(out, at)
	}
	return out
}

func isNameByte(c byte) bool { return c == '-' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9' }

func skipTemplateAction(src []byte, j int) int {
	if k := bytes.Index(src[j:], []byte("}}")); k >= 0 {
		return j + k + 2
	}
	return len(src)
}

// elementEnd returns the offset of the closing tag of the element whose
// content starts at start, counting nested elements of the same name, or -1.
func elementEnd(data, lower []byte, start int, tag string) int {
	open, closing := []byte("<"+tag), []byte("</"+tag)
	depth := 1
	for pos := start; pos < len(data); {
		switch {
		case bytes.HasPrefix(data[pos:], []byte("{{")):
			pos = skipTemplateAction(data, pos)
		case bytes.HasPrefix(data[pos:], []byte("<!--")):
			k := bytes.Index(data[pos:], []byte("-->"))
			if k < 0 {
				return -1
			}
			pos += k + 3
		case bytes.HasPrefix(lower[pos:], closing) && (pos+len(closing) >= len(data) || !isNameByte(lower[pos+len(closing)])):
			depth--
			if depth == 0 {
				return pos
			}
			pos += len(closing)
		case bytes.HasPrefix(lower[pos:], open) && pos+len(open) < len(data) && !isNameByte(lower[pos+len(open)]):
			end := templateTagEnd(data, pos+len(open))
			if end < 2 || data[end-2] != '/' {
				depth++
			}
			pos = end
		default:
			pos++
		}
	}
	return -1
}

// voidTags never have content, so they open nothing.
var voidTags = map[string]bool{
	"area": true, "base": true, "br": true, "col": true, "embed": true, "hr": true, "img": true,
	"input": true, "link": true, "meta": true, "source": true, "track": true, "wbr": true,
}

// textRun is a stretch of an element's own text, between its child elements.
type textRun struct {
	start, end int
	dynamic    bool // it holds a template action
}

// directRuns splits an element's content into its own text runs: the text
// that is not inside a child element. A child element or a comment ends a
// run; an action inside a run marks it dynamic.
func directRuns(data []byte, start, end int) []textRun {
	var runs []textRun
	cur := textRun{start: start}
	flush := func(at, next int) {
		if len(bytes.TrimSpace(data[cur.start:at])) > 0 {
			cur.end = at
			runs = append(runs, cur)
		}
		cur = textRun{start: next}
	}
	depth := 0
	for pos := start; pos < end; {
		switch {
		case bytes.HasPrefix(data[pos:end], []byte("{{")):
			if depth == 0 {
				cur.dynamic = true
			}
			pos = min(skipTemplateAction(data, pos), end)
		case bytes.HasPrefix(data[pos:end], []byte("<!--")):
			next := end
			if k := bytes.Index(data[pos:end], []byte("-->")); k >= 0 {
				next = pos + k + 3
			}
			if depth == 0 {
				flush(pos, next)
			}
			pos = next
		case bytes.HasPrefix(data[pos:end], []byte("</")):
			next := min(templateTagEnd(data, pos+2), end)
			if depth > 0 {
				depth--
				if depth == 0 {
					cur = textRun{start: next}
				}
			}
			pos = next
		case data[pos] == '<' && pos+1 < end && (data[pos+1]|0x20) >= 'a' && (data[pos+1]|0x20) <= 'z':
			j := pos + 1
			for j < end && isNameByte(data[j]|0x20) {
				j++
			}
			name := strings.ToLower(string(data[pos+1 : j]))
			next := min(templateTagEnd(data, j), end)
			if depth == 0 {
				flush(pos, next)
			}
			if !voidTags[name] && (next < 2 || data[next-2] != '/') {
				depth++
			}
			pos = next
		default:
			pos++
		}
	}
	flush(end, end)
	return runs
}

var (
	tagNameRe   = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)
	textEscaper = strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")
)

// templateTagEnd returns the offset just past the ">" closing the tag whose
// name ends at j. A ">" inside a quoted value or a template action does not
// close it.
func templateTagEnd(src []byte, j int) int {
	for j < len(src) {
		switch {
		case bytes.HasPrefix(src[j:], []byte("{{")):
			j = skipTemplateAction(src, j)
		case src[j] == '"' || src[j] == '\'':
			quote := src[j]
			for j++; j < len(src) && src[j] != quote; {
				if bytes.HasPrefix(src[j:], []byte("{{")) {
					j = skipTemplateAction(src, j)
				} else {
					j++
				}
			}
			j++
		case src[j] == '>':
			return j + 1
		default:
			j++
		}
	}
	return len(src)
}
