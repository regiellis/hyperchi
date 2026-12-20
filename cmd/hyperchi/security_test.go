package main

import (
	"bytes"
	"os"
	"strings"
	"testing"
)

func TestEnvListRequiresExplicitReveal(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("OPENAI_API_KEY", "fixture-provider-secret-42")
	if err := os.WriteFile(".env", []byte("DATABASE_URL=fixture-db-password-83\n"), 0600); err != nil {
		t.Fatal(err)
	}
	run := func(args ...string) (string, error) {
		cmd := newRootCmd()
		var out bytes.Buffer
		cmd.SetOut(&out)
		cmd.SetErr(&out)
		cmd.SetArgs(args)
		err := cmd.Execute()
		return out.String(), err
	}
	out, err := run("env", "list")
	if err != nil || !strings.Contains(out, "OPENAI_API_KEY\n") || !strings.Contains(out, "DATABASE_URL\n") || strings.Contains(out, "fixture-") {
		t.Fatal("expected variable names only")
	}
	out, err = run("env", "list", "--reveal", "DATABASE_URL")
	if err != nil || out != "DATABASE_URL=fixture-db-password-83\n" {
		t.Fatal("expected only the selected value")
	}
	if _, err = run("env", "list", "--reveal", "NO_SUCH_HYPERCHI_SETTING"); err == nil {
		t.Fatal("expected error for unknown variable")
	}
}

func TestCSPCheckReportsDirectiveLines(t *testing.T) {
	markup := []byte("<p>Example: &lt;button hx-on:click='...'&gt;</p>\n<!-- hc-data='foo' -->\n<div\n   hc-data=\"{}\" data-hc-src=\"template.tmpl:7\"\n  hx-get=\"/ok\"\n  hx-trigger=\"click[allowed]\"\n  @click=\"toggle\"></div>\n<script src=\"/local.js\"></script>\n<script src=\"https://cdn.invalid/js\"></script>\n<script>const demo = 1</script>\n")
	found := map[string]int{}
	err := checkTemplate(markup, func(line int, attr, reason string) { found[attr] = line })
	if err != nil {
		t.Fatal(err)
	}
	for name, line := range map[string]int{"hc-data": 4, "hx-trigger": 6, "@click": 7, "src": 9, "<script>": 10} {
		if found[name] != line {
			t.Errorf("%s line = %d, want %d", name, found[name], line)
		}
	}
	if len(found) != 5 {
		t.Errorf("unexpected findings: %v", found)
	}
}
