package main

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

// helperEnv makes the test binary exit at once when a test runs it as a child
// process, so serveApp can be exercised against a real executable.
const helperEnv = "HYPERCHI_CLI_TEST_HELPER"

func TestMain(m *testing.M) {
	if os.Getenv(helperEnv) == "exit" {
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func TestValidateProjectName(t *testing.T) {
	valid := []string{"app", "my-app", "my_app", "app2", "a-1-b"}
	invalid := []string{"", "My App", "MyApp", "my app", "1app", "-app", "_app",
		"../evil", "a/b", "a.b", "app!", "ápp"}
	for _, name := range valid {
		if err := validateProjectName(name); err != nil {
			t.Errorf("validateProjectName(%q) = %v, want nil", name, err)
		}
	}
	for _, name := range invalid {
		if err := validateProjectName(name); err == nil {
			t.Errorf("validateProjectName(%q) = nil, want an error", name)
		}
	}
}

func TestCreateProjectRejectsInvalidNameBeforeWriting(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := createProject("My App", "", "full", false, false); err == nil {
		t.Fatal("createProject accepted a name with a space and uppercase letters")
	}
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("rejected name still wrote %d entries", len(entries))
	}
}

func TestServePath(t *testing.T) {
	abs := filepath.Join(t.TempDir(), "app")
	cases := map[string]string{
		"app":     "." + string(filepath.Separator) + "app",
		"bin/app": "bin/app",
		abs:       abs,
	}
	for in, want := range cases {
		if got := servePath(in); got != want {
			t.Errorf("servePath(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestServeAppRunsAnAbsoluteBinary(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if !filepath.IsAbs(exe) {
		t.Fatalf("test executable path %q is not absolute", exe)
	}
	t.Setenv(helperEnv, "exit")
	if err := serveApp(exe, 0); err != nil {
		t.Fatalf("serveApp(%q): %v", exe, err)
	}
}

// The CLI registers no command that only prints instructions for endpoints
// the framework does not serve (profiler start/stats/reset, deploy health).
func TestInstructionOnlyCommandsAreGone(t *testing.T) {
	paths := map[string]bool{}
	var walk func(*cobra.Command)
	walk = func(c *cobra.Command) {
		paths[c.CommandPath()] = true
		for _, child := range c.Commands() {
			walk(child)
		}
	}
	walk(newRootCmd())
	for _, gone := range []string{"hyperchi profiler", "hyperchi deploy health"} {
		if paths[gone] {
			t.Errorf("%q is still registered", gone)
		}
	}
	for _, kept := range []string{"hyperchi new", "hyperchi dev", "hyperchi deploy init"} {
		if !paths[kept] {
			t.Errorf("%q is missing", kept)
		}
	}
}

// The templates must request the framework version this CLI is built against,
// or a project generated without --framework-path pins a release whose API
// does not match the generated code.
func TestScaffoldsRequireTheCLIFrameworkVersion(t *testing.T) {
	requireRe := regexp.MustCompile(`github\.com/regiellis/hyperchi (v\S+)`)
	cliMod, err := os.ReadFile("go.mod")
	if err != nil {
		t.Fatal(err)
	}
	want := requireRe.FindSubmatch(cliMod)
	if want == nil {
		t.Fatal("cmd/hyperchi/go.mod does not require the framework")
	}
	for _, tpl := range []string{"_scaffold/go.mod.tpl", "_site/go.mod.tpl"} {
		data, err := scaffoldFS.ReadFile(tpl)
		if err != nil {
			t.Fatal(err)
		}
		got := requireRe.FindSubmatch(data)
		if got == nil || string(got[1]) != string(want[1]) {
			t.Errorf("%s requires %q, CLI go.mod requires %s", tpl, got, want[1])
		}
	}
}

// Generated layouts keep htmx 4's own defaults. Overriding noSwap with
// "4xx"/"5xx" silently drops every error fragment (a Bind 422, a DefaultError
// 404) and pre-empts hx-status:4xx; implicitInheritance teaches htmx 2
// markup; defaultTimeout 0 removes the request timeout.
func TestScaffoldLayoutsKeepHtmx4Defaults(t *testing.T) {
	metaRe := regexp.MustCompile(`<meta name="htmx-config" content='([^']*)'`)
	forbidden := []string{"noSwap", "implicitInheritance", "defaultTimeout"}
	found := 0
	if err := fs.WalkDir(scaffoldFS, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || filepath.Ext(path) != ".tmpl" {
			return nil
		}
		data, err := scaffoldFS.ReadFile(path)
		if err != nil {
			return err
		}
		for _, m := range metaRe.FindAllSubmatch(data, -1) {
			found++
			var cfg map[string]any
			if err := json.Unmarshal(m[1], &cfg); err != nil {
				t.Errorf("%s: htmx-config is not JSON: %v", path, err)
				continue
			}
			for _, key := range forbidden {
				if _, ok := cfg[key]; ok {
					t.Errorf("%s: htmx-config overrides htmx 4 default %q", path, key)
				}
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if found == 0 {
		t.Fatal("no htmx-config meta found in the embedded scaffold templates")
	}
}

// Production's CSP blocks an inline script that lacks the response's nonce, and
// a script inside an htmx swap never has the page's. The scaffold once called
// HyperChi.start() inline, and hc-cloak kept the whole page hidden. Scripts load
// from files.
func TestScaffoldTemplatesHaveNoInlineScripts(t *testing.T) {
	scriptRe := regexp.MustCompile(`(?is)<script\b([^>]*)>`)
	srcRe := regexp.MustCompile(`\bsrc=`)
	if err := fs.WalkDir(scaffoldFS, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || filepath.Ext(path) != ".tmpl" {
			return nil
		}
		data, err := scaffoldFS.ReadFile(path)
		if err != nil {
			return err
		}
		for _, m := range scriptRe.FindAllSubmatch(data, -1) {
			if !srcRe.Match(m[1]) {
				t.Errorf("%s: inline %s is blocked by the production CSP", path, m[0])
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

// hc-data uses the object its expression returns. A bare registered name
// evaluates to the factory itself, so the scope is empty. Call it: "app()".
func TestScaffoldTemplatesCallComponentFactories(t *testing.T) {
	// Escaped (&quot;) forms are the docs pages' code samples, which teach it.
	bareRe := regexp.MustCompile(`hc-data=(?:"|&quot;)[A-Za-z_][A-Za-z0-9_]*(?:"|&quot;)`)
	if err := fs.WalkDir(scaffoldFS, ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() || filepath.Ext(path) != ".tmpl" {
			return nil
		}
		data, err := scaffoldFS.ReadFile(path)
		if err != nil {
			return err
		}
		for _, m := range bareRe.FindAll(data, -1) {
			t.Errorf("%s: %s names a factory without calling it", path, m)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

// The agent guide ships under names a public mirror keeps (no file named like
// the repo's own agent tooling), and hyperchi new writes the names agents read.
func TestCreateProjectWritesTheAgentGuide(t *testing.T) {
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	t.Chdir(t.TempDir())
	if err := createProject("guided", root, "full", false, false); err != nil {
		t.Fatal(err)
	}
	guide, err := os.ReadFile(filepath.Join("guided", "AGENTS.md"))
	if err != nil || !strings.Contains(string(guide), "hyperchi.Context") {
		t.Fatalf("AGENTS.md = %d bytes, %v", len(guide), err)
	}
	bridge, err := os.ReadFile(filepath.Join("guided", "CLAUDE.md"))
	if err != nil || strings.TrimSpace(string(bridge)) != "@AGENTS.md" {
		t.Fatalf("CLAUDE.md = %q, %v", bridge, err)
	}
	for _, stale := range []string{"agent-guide.md", "assistant-bridge.md"} {
		if _, err := os.Stat(filepath.Join("guided", stale)); err == nil {
			t.Errorf("%s was written under its source name", stale)
		}
	}
	if err := fs.WalkDir(scaffoldFS, "_scaffold", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		lower := strings.ToLower(path)
		if strings.Contains(lower, "claude") || strings.Contains(lower, "agents.md") {
			t.Errorf("embedded scaffold path %s would be stripped by a public mirror", path)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

// The default full project is plain CSS: no Tailwind in its toolchain, and no
// utility classes in its templates. Tailwind arrives only through --tailwind,
// which lays _tailwind over this tree.
func TestDefaultScaffoldHasNoTailwind(t *testing.T) {
	classRe := regexp.MustCompile(`class="([^"]*)"`)
	utilityRe := regexp.MustCompile(`^(?:[a-z]+:.*|(?:bg|text|border)-(?:slate|emerald|white)\b.*|(?:p|m)[xytblr]?-\d.*)$`)
	if err := fs.WalkDir(scaffoldFS, "_scaffold", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := scaffoldFS.ReadFile(path)
		if err != nil {
			return err
		}
		// The README and agent guide name the --tailwind flag.
		if filepath.Ext(path) != ".md" && strings.Contains(strings.ToLower(string(data)), "tailwind") {
			t.Errorf("%s mentions Tailwind", path)
		}
		if filepath.Ext(path) != ".tmpl" {
			return nil
		}
		for _, m := range classRe.FindAllSubmatch(data, -1) {
			for _, class := range strings.Fields(string(m[1])) {
				if utilityRe.MatchString(class) {
					t.Errorf("%s: class %q is a Tailwind utility", path, class)
				}
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := scaffoldFS.ReadFile("_scaffold/static/css/app.css"); err != nil {
		t.Fatalf("default stylesheet: %v", err)
	}
}

func TestTailwindNeedsTheFullTemplate(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := createProject("sample", "", "site", true, false); err == nil {
		t.Fatal("createProject added Tailwind to the site template")
	}
	if _, err := os.Stat("sample"); !os.IsNotExist(err) {
		t.Fatal("rejected --tailwind still wrote the project")
	}
}
