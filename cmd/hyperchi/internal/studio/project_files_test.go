package studio

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestProjectDiscoveryUsesRegularDesignFiles(t *testing.T) {
	s, _ := newTestServer(t)
	p := s.project
	base := t.TempDir()
	if err := os.WriteFile(filepath.Join(base, "example.tmpl"), []byte("<p>fixture</p>"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(base, filepath.Join(p.Root, "templates", "linked")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	for _, name := range []string{"static/css/reference.css", "templates/reference.tmpl", "DESIGN.md"} {
		if err := os.Symlink(filepath.Join(base, "example.tmpl"), filepath.Join(p.Root, name)); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(p.Root, "templates", "notes.txt"), []byte("fixture"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, ok := p.TemplateSource("templates/linked/example.tmpl:1"); ok {
		t.Fatal("linked folder included in source lookup")
	}
	if _, ok := p.TemplateSource("templates/reference.tmpl:1"); ok {
		t.Fatal("linked template included in source lookup")
	}
	sheets, err := p.Stylesheets()
	if err != nil || !slices.Equal(sheets, []string{"static/css/app.css"}) {
		t.Fatalf("stylesheets = %v, %v", sheets, err)
	}
	hits, err := p.FindInTemplates("fixture", 4)
	if err != nil || len(hits) > 0 {
		t.Fatalf("template hits = %v, %v", hits, err)
	}
	if p.DesignDoc() != "" {
		t.Fatal("linked document included in design context")
	}
}

func TestProjectBatchPreservesConcurrentEditorChanges(t *testing.T) {
	s, _ := newTestServer(t)
	p := s.project
	const first = "static/css/app.css"
	const second = "templates/pages/index.tmpl"
	original, err := p.readFile(second)
	if err != nil {
		t.Fatal(err)
	}
	later := append(slices.Clone(original), []byte("new editor save")...)
	if err := os.WriteFile(filepath.Join(p.Root, second), later, 0600); err != nil {
		t.Fatal(err)
	}
	err = p.commit(map[string][]byte{first: []byte(testCSS), second: original}, map[string][]byte{first: []byte(":root{}"), second: []byte("<p>edited</p>")})
	var conflict *undoConflict
	if !errors.As(err, &conflict) || conflict.Changes[second] == "" {
		t.Fatalf("missing file conflict: %v", err)
	}
	if got := readCSS(t, s); got != testCSS {
		t.Fatal("first file left changed after batch conflict")
	}
	if got, err := p.readFile(second); err != nil || string(got) != string(later) {
		t.Errorf("external edit changed, err=%v", err)
	}
	if len(p.undo) != 0 {
		t.Fatal("rolled-back edit left history")
	}
}
