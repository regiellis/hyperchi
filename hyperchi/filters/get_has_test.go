package filters

import (
	"bytes"
	"html/template"
	"testing"
)

type namedMap map[string]int

func TestGetAndHasReadOptionalKeys(t *testing.T) {
	data := map[string]any{"q": "go", "zero": ""}
	if get(data, "q") != "go" || get(data, "missing") != nil {
		t.Fatalf("get = %v, %v", get(data, "q"), get(data, "missing"))
	}
	if !has(data, "zero") || has(data, "missing") {
		t.Fatal("has did not tell a present empty value from a missing key")
	}
	if get(namedMap{"n": 3}, "n") != 3 || !has(namedMap{"n": 3}, "n") {
		t.Fatal("get/has on a named map type")
	}
	if get(nil, "x") != nil || has([]string{"x"}, "x") || has(map[int]string{1: "x"}, "1") {
		t.Fatal("get/has on a non-map")
	}
}

// TestGetSurvivesMissingKeyError: the reason get exists is to read optional
// keys in a set parsed with missingkey=error.
func TestGetSurvivesMissingKeyError(t *testing.T) {
	tmpl := template.Must(template.New("t").Option("missingkey=error").Funcs(FuncMap()).
		Parse(`[{{get . "q"}}]{{if has . "flashes"}}F{{end}}`))
	var buf bytes.Buffer
	if err := tmpl.Execute(&buf, map[string]any{}); err != nil {
		t.Fatal(err)
	}
	if buf.String() != "[]" {
		t.Fatalf("got %q", buf.String())
	}
}
