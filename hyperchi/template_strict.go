package hyperchi

import (
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"html/template"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"text/template/parse"
)

// newTemplateSet starts an empty set with the app's functions. In development
// a template that reads a missing map key fails instead of rendering nothing,
// unless Development.AllowMissingKeys is set; the option is shared by every
// template later added to the set.
func (g *HyperChi) newTemplateSet() *template.Template {
	set := template.New("").Funcs(g.funcMap)
	if g.strictTemplateKeys() {
		set = set.Option("missingkey=error")
	}
	return set
}

// syncTemplateKeyOption re-applies the missing-key option to the loaded sets
// after the environment changes (Production, Configure().Env) and when Serve
// starts, so a set loaded in development does not stay strict in production.
// It runs during setup, before any render reads the option.
func (g *HyperChi) syncTemplateKeyOption() {
	opt := "missingkey=default"
	if g.strictTemplateKeys() {
		opt = "missingkey=error"
	}
	if g.templates != nil {
		g.templates.Option(opt)
	}
	if r := g.reload; r != nil {
		r.mu.Lock()
		if r.current != nil {
			r.current.Option(opt)
		}
		r.mu.Unlock()
	}
}

// strictTemplateKeys reports whether templates fail on a missing map key.
func (g *HyperChi) strictTemplateKeys() bool {
	return g.isDevelopment() && !g.Config.Development.AllowMissingKeys
}

// checkTemplateCalls returns an error naming every {{template "x"}} in set
// whose target is not defined, with the template that calls it. html/template
// finds these only when the call executes, which may be a branch no one hits
// in development.
func checkTemplateCalls(set *template.Template) error {
	if set == nil {
		return nil
	}
	var missing []string
	for _, t := range set.Templates() {
		if t.Tree == nil || t.Tree.Root == nil {
			continue
		}
		walkTemplateCalls(t.Tree.Root, func(name string) {
			if set.Lookup(name) == nil {
				missing = append(missing, fmt.Sprintf("%q calls undefined template %q", t.Name(), name))
			}
		})
	}
	if len(missing) == 0 {
		return nil
	}
	sort.Strings(missing)
	return fmt.Errorf("hyperchi: %s", strings.Join(missing, "; "))
}

// walkTemplateCalls calls fn with the name of each {{template}} under node.
func walkTemplateCalls(node parse.Node, fn func(string)) {
	switch n := node.(type) {
	case *parse.ListNode:
		if n == nil {
			return
		}
		for _, child := range n.Nodes {
			walkTemplateCalls(child, fn)
		}
	case *parse.TemplateNode:
		fn(n.Name)
	case *parse.IfNode:
		walkTemplateCalls(n.List, fn)
		walkTemplateCalls(n.ElseList, fn)
	case *parse.RangeNode:
		walkTemplateCalls(n.List, fn)
		walkTemplateCalls(n.ElseList, fn)
	case *parse.WithNode:
		walkTemplateCalls(n.List, fn)
		walkTemplateCalls(n.ElseList, fn)
	}
}

// templateRefMethods are the calls whose first argument names a template, and
// how the name is looked up. A layout name is stored as "layout-<name>".
var templateRefMethods = map[string]string{
	"View":           "",
	"Page":           "",
	"Fragment":       "",
	"RenderWith":     "",
	"RenderToString": "",
	"Template":       "",
	"PreRender":      "",
	"Layout":         "layout-",
}

// templateRefSwapMethods take the template name as their third argument:
// Socket.Swap and Room.Swap (target, swap, name, data).
var templateRefSwapMethods = map[string]bool{"Swap": true}

// TemplateRef is a template name written as a string literal in Go source.
type TemplateRef struct {
	Pos  string // file:line
	Call string // the method, such as "View"
	Name string // the name as written
}

// CheckTemplateRefs reads the Go files under dir (skipping tests, vendor,
// node_modules, testdata, hidden directories, nested modules, and package main
// files below dir, which are other programs) and returns
// an error listing each template name written as a string literal in a call
// such as c.View("x"), c.Fragment("x"), c.Layout("x"), or room.Swap(t, s,
// "x", d) that the loaded templates do not resolve. Names built at run time
// ("docs-"+slug) are not checked. The match is by method name, without type
// information, so another type's View method with a string argument is
// checked too.
//
// Serve runs it on the working directory in development (see
// Development.SkipTemplateRefCheck); a test can call it to fail the build:
//
//	if err := app.CheckTemplateRefs("."); err != nil {
//		t.Fatal(err)
//	}
func (g *HyperChi) CheckTemplateRefs(dir string) error {
	return g.checkTemplateRefs(dir, dir)
}

// checkTemplateRefs is CheckTemplateRefs over root, reading package main
// files only in mainDir.
func (g *HyperChi) checkTemplateRefs(root, mainDir string) error {
	set := g.liveTemplates()
	if set == nil {
		return fmt.Errorf("hyperchi: CheckTemplateRefs: no templates loaded")
	}
	refs, err := findTemplateRefs(root, mainDir)
	if err != nil {
		return err
	}
	var problems []string
	for _, ref := range refs {
		prefix := templateRefMethods[ref.Call]
		if prefix == "layout-" && ref.Name == "none" {
			continue
		}
		if resolveNameIn(set, prefix+ref.Name) == "" {
			problems = append(problems, fmt.Sprintf("%s: %s(%q): no template named %q",
				ref.Pos, ref.Call, ref.Name, prefix+ref.Name))
		}
	}
	if len(problems) == 0 {
		return nil
	}
	return fmt.Errorf("hyperchi: template names in Go source that are not loaded (loaded: %s):\n  %s",
		strings.Join(templateNames(set), ", "), strings.Join(problems, "\n  "))
}

// FindTemplateRefs returns the template names written as string literals in
// the Go files under dir, in file order; see CheckTemplateRefs for which
// files and calls it reads.
func FindTemplateRefs(dir string) ([]TemplateRef, error) {
	return findTemplateRefs(dir, dir)
}

// findTemplateRefs walks root and skips package main files outside mainDir:
// a module may hold several programs, each with its own templates.
func findTemplateRefs(root, mainDir string) ([]TemplateRef, error) {
	dir := root
	mainDir = filepath.Clean(mainDir)
	var refs []TemplateRef
	fset := token.NewFileSet()
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if path == dir {
				return nil
			}
			name := d.Name()
			if name == "vendor" || name == "node_modules" || name == "testdata" ||
				strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_") {
				return filepath.SkipDir
			}
			if _, err := os.Stat(filepath.Join(path, "go.mod")); err == nil {
				return filepath.SkipDir // another module, with its own templates
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		file, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
		if err != nil {
			return fmt.Errorf("hyperchi: reading template names from %s: %w", path, err)
		}
		if file.Name.Name == "main" && filepath.Clean(filepath.Dir(path)) != mainDir {
			return nil
		}
		ast.Inspect(file, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			method := sel.Sel.Name
			arg := -1
			if _, ok := templateRefMethods[method]; ok {
				arg = 0
			} else if templateRefSwapMethods[method] && len(call.Args) == 4 {
				arg = 2
			}
			if arg < 0 || len(call.Args) <= arg {
				return true
			}
			lit, ok := call.Args[arg].(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				return true
			}
			name, err := strconv.Unquote(lit.Value)
			if err != nil {
				return true
			}
			if templateRefSwapMethods[method] {
				method = "Swap"
			}
			refs = append(refs, TemplateRef{
				Pos:  fset.Position(lit.Pos()).String(),
				Call: method,
				Name: name,
			})
			return true
		})
		return nil
	})
	if err != nil {
		return nil, err
	}
	return refs, nil
}

// checkTemplateRefsOnServe runs the template-name check when Serve starts in
// development with templates loaded. It reads the module holding the running
// program's main package, and that program's main package only; without a
// main function on the stack whose source is on disk (Serve called from a
// goroutine, a -trimpath build), it reads the working directory.
func (g *HyperChi) checkTemplateRefsOnServe() error {
	if !g.isDevelopment() || g.Config.Development.SkipTemplateRefCheck || g.liveTemplates() == nil {
		return nil
	}
	root, mainDir := programSource()
	err := g.checkTemplateRefs(root, mainDir)
	if err == nil {
		return nil
	}
	return errors.Join(err, errors.New("hyperchi: fix the names, or set Development.SkipTemplateRefCheck"))
}

// programSource returns the module root and main package directory of the
// running program, from main.main's source file, or "." for both.
func programSource() (root, mainDir string) {
	pcs := make([]uintptr, 64)
	frames := runtime.CallersFrames(pcs[:runtime.Callers(2, pcs)])
	for {
		frame, more := frames.Next()
		if frame.Function == "main.main" {
			if _, err := os.Stat(frame.File); err == nil {
				mainDir = filepath.Dir(frame.File)
				return moduleRoot(mainDir), mainDir
			}
			break
		}
		if !more {
			break
		}
	}
	return ".", "."
}

// moduleRoot is the nearest directory at or above dir holding a go.mod, or
// dir when there is none.
func moduleRoot(dir string) string {
	for d := dir; ; {
		if _, err := os.Stat(filepath.Join(d, "go.mod")); err == nil {
			return d
		}
		parent := filepath.Dir(d)
		if parent == d {
			return dir
		}
		d = parent
	}
}
