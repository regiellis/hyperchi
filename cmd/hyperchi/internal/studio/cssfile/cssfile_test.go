package cssfile

import (
	"strings"
	"testing"
)

const expanded = `/* Tokens */
:root {
    --ink: #0f172a;
    --radius-md: 0.375rem;
    --font-sans: ui-sans-serif, system-ui, sans-serif;
    --ease: cubic-bezier(0.4, 0, 0.2, 1);
}

:root.dark {
    --ink: #ffffff;
}

.btn {
    padding: 0.625rem 1.25rem;
    color: var(--ink) !important;
}
.card { display: block; padding: 1.5rem; }
.empty {}
@media (min-width: 768px) {
    .card { padding: 2rem; }
}
@keyframes spin { from { opacity: 0 } to { opacity: 1 } }
.nav a[aria-current='page'] > span { color: red }
`

func mustParse(t *testing.T, src string) *Sheet {
	t.Helper()
	s, err := Parse([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestParseFindsRulesAndSkipsOpaqueAtRules(t *testing.T) {
	s := mustParse(t, expanded)
	var got []string
	for _, r := range s.Rules {
		got = append(got, Scope(r))
	}
	want := []string{":root", ":root.dark", ".btn", ".card", ".empty",
		"@media (min-width: 768px) .card", `.nav a[aria-current="page"]>span`}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("rules = %q\nwant    %q", got, want)
	}
	btn := s.Rules[s.Find(".btn", nil, 0)]
	if len(btn.Decls) != 2 || btn.Decls[1].Value != "var(--ink)" || !btn.Decls[1].Important {
		t.Fatalf(".btn decls = %+v", btn.Decls)
	}
	if btn.Line != 13 || btn.Decls[0].Line != 14 {
		t.Errorf(".btn line %d, first decl line %d", btn.Line, btn.Decls[0].Line)
	}
}

func TestFindMatchesBrowserSelectorText(t *testing.T) {
	s := mustParse(t, expanded)
	// What CSSOM reports for the last rule and for the media rule.
	if s.Find(`.nav a[aria-current="page"] > span`, nil, 0) < 0 {
		t.Error("attribute and combinator spelling did not match")
	}
	if s.Find(".card", []string{"@media (min-width:768px)"}, 0) < 0 {
		t.Error("media context did not match")
	}
	if i := s.Find(".card", nil, 0); i < 0 || len(s.Rules[i].Context) != 0 {
		t.Error("top-level .card not found apart from the media one")
	}
	reset := mustParse(t, "*, *::before, *::after { box-sizing: border-box; }")
	if reset.Find("*, ::before, ::after", nil, 0) != 0 {
		t.Error("the browser's spelling of *::before did not match")
	}
	if s.Find(".card", nil, 1) != -1 {
		t.Error("found a second top-level .card")
	}
}

func TestSetReplacesOnlyTheValue(t *testing.T) {
	s := mustParse(t, expanded)
	out, err := s.Set(s.Find(":root.dark", nil, 0), "--ink", "#f8fafc")
	if err != nil {
		t.Fatal(err)
	}
	want := strings.Replace(expanded, "--ink: #ffffff;", "--ink: #f8fafc;", 1)
	if string(out) != want {
		t.Fatalf("got:\n%s", out)
	}
}

func TestSetKeepsImportant(t *testing.T) {
	s := mustParse(t, expanded)
	out, err := s.Set(s.Find(".btn", nil, 0), "color", "var(--text)")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), "color: var(--text) !important;") {
		t.Fatalf("got:\n%s", out)
	}
}

func TestSetAddsInTheStyleOfTheRule(t *testing.T) {
	cases := []struct{ name, selector, want string }{
		{"own lines", ".btn", "    color: var(--ink) !important;\n    gap: 1rem;\n}"},
		{"one line", ".card", ".card { display: block; padding: 1.5rem; gap: 1rem; }"},
		{"empty", ".empty", ".empty { gap: 1rem; }"},
		{"no final semicolon", `.nav a[aria-current="page"]>span`, "span { color: red; gap: 1rem; }"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := mustParse(t, expanded)
			out, err := s.Set(s.Find(c.selector, nil, 0), "gap", "1rem")
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(out), c.want) {
				t.Fatalf("missing %q in:\n%s", c.want, out)
			}
			if _, err := Parse(out); err != nil {
				t.Fatalf("result does not parse: %v", err)
			}
		})
	}
}

func TestSetOnAPackedFileStaysPacked(t *testing.T) {
	packed := `:root{--plum:#3a1020;--deep:#260b16}*{box-sizing:border-box}.wrap{width:min(100% - 48px,var(--width));margin-inline:auto}`
	s := mustParse(t, packed)
	out, err := s.Set(s.Find(":root", nil, 0), "--plum", "#401224")
	if err != nil {
		t.Fatal(err)
	}
	if want := strings.Replace(packed, "#3a1020", "#401224", 1); string(out) != want {
		t.Fatalf("got %s", out)
	}
	s = mustParse(t, packed)
	out, err = s.Set(s.Find(".wrap", nil, 0), "padding", "0")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(string(out), "margin-inline:auto;padding:0;}") {
		t.Fatalf("got %s", out)
	}
}

func TestRemoveTakesTheLine(t *testing.T) {
	s := mustParse(t, expanded)
	out, err := s.Remove(s.Find(":root", nil, 0), "--radius-md")
	if err != nil {
		t.Fatal(err)
	}
	if want := strings.Replace(expanded, "    --radius-md: 0.375rem;\n", "", 1); string(out) != want {
		t.Fatalf("got:\n%s", out)
	}
	s = mustParse(t, expanded)
	out, err = s.Remove(s.Find(".card", nil, 0), "display")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), ".card { padding: 1.5rem; }") {
		t.Fatalf("got:\n%s", out)
	}
}

func TestSetRefusesValuesThatBreakOut(t *testing.T) {
	s := mustParse(t, expanded)
	rule := s.Find(".btn", nil, 0)
	for _, bad := range []string{"red; } body { display: none", "red }", "url(x) /* c */", "a\nb", ""} {
		if _, err := s.Set(rule, "color", bad); err == nil {
			t.Errorf("Set accepted %q", bad)
		}
	}
	if _, err := s.Set(rule, "co lor", "red"); err == nil {
		t.Error("Set accepted a property name with a space")
	}
	if _, err := s.Set(rule, "background", `url("a;b}.png")`); err != nil {
		t.Errorf("Set refused a semicolon inside a string: %v", err)
	}
}

func TestTokensAndTypes(t *testing.T) {
	s := mustParse(t, expanded)
	tokens := s.Tokens()
	if len(tokens) != 5 {
		t.Fatalf("tokens = %+v", tokens)
	}
	want := map[string]string{"--ink": "color", "--radius-md": "length", "--font-sans": "font", "--ease": "easing"}
	for _, tok := range tokens[:4] {
		if tok.Type != want[tok.Name] || tok.Scope != ":root" {
			t.Errorf("%s: type %s scope %s", tok.Name, tok.Type, tok.Scope)
		}
	}
	if tokens[4].Scope != ":root.dark" || tokens[4].Line != 10 {
		t.Errorf("dark token = %+v", tokens[4])
	}
	types := map[string]string{
		"rgb(255 255 255 / 0.7)": "color", "light-dark(#fff, #000)": "color", "180ms": "time",
		"clamp(2.2rem, 4.8vw, 3.5rem)": "length", "7px 7px 0 var(--deep)": "shadow",
		"var(--plum)": "alias", "1160px": "length", "1.5": "number",
	}
	for value, typ := range types {
		if got := TokenType("--x", value); got != typ {
			t.Errorf("TokenType(%q) = %s, want %s", value, got, typ)
		}
	}
}

func TestNestedRulesCarryTheirParent(t *testing.T) {
	s := mustParse(t, ".card { color: red; &:hover { color: blue; } .title { margin: 0 } }")
	if len(s.Rules) != 3 || len(s.Rules[0].Decls) != 1 {
		t.Fatalf("rules = %+v", s.Rules)
	}
	if s.Find("&:hover", []string{".card"}, 0) != 1 || s.Find(".title", []string{".card"}, 0) != 2 {
		t.Error("nested rules not found under their parent")
	}
}

func TestParseReportsAnUnclosedBlock(t *testing.T) {
	if _, err := Parse([]byte(".a { color: red;\n.b { color: blue }")); err == nil {
		t.Fatal("unclosed block parsed")
	}
}

func TestAppend(t *testing.T) {
	s := mustParse(t, ".a { color: red }\n\n\n")
	if got := string(s.Append("  .b { color: blue }\n")); got != ".a { color: red }\n\n.b { color: blue }\n" {
		t.Fatalf("got %q", got)
	}
}
