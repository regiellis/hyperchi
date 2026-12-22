package studio

import (
	"crypto/sha256"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
)

func TestPublicationPreservesAtomicSavesAtBothBoundaries(t *testing.T) {
	for _, timing := range []string{"before displacement", "after displacement"} {
		t.Run(timing, func(t *testing.T) {
			s, _ := newTestServer(t)
			p := s.project
			const file = "static/css/app.css"
			data := []byte(".studio {}")
			expected := sha256.Sum256([]byte(testCSS))
			pub, err := p.preparePublication(file, data, expected)
			if err != nil {
				t.Fatal(err)
			}
			const editor = ".editor {}"
			save := func() {
				name := filepath.Join(p.Root, file)
				if err := os.WriteFile(name+".saving", []byte(editor), 0600); err != nil {
					t.Fatal(err)
				}
				if err := os.Rename(name+".saving", name); err != nil {
					t.Fatal(err)
				}
			}
			if timing == "before displacement" {
				save()
			}
			if err := pub.displace(); err != nil {
				t.Fatal(err)
			}
			if timing == "after displacement" {
				save()
			}
			err = pub.install(data, expected)
			var conflict *undoConflict
			if !errors.As(err, &conflict) || conflict.saved != pub.before {
				t.Fatalf("missing recovery conflict: %v", err)
			}
			if got := readCSS(t, s); got != editor {
				t.Fatalf("external save replaced, live contents %q", got)
			}
			before, err := p.readFile(pub.before)
			want := testCSS
			if timing == "before displacement" {
				want = editor
			}
			if err != nil || string(before) != want {
				t.Fatalf("recovered %q, %v", before, err)
			}
			// A retry using the newly read version can publish normally.
			if _, err := p.replaceFile(file, data, sha256.Sum256([]byte(editor))); err != nil {
				t.Fatal(err)
			}
			if got := readCSS(t, s); got != string(data) {
				t.Fatalf("retry left %q", got)
			}
		})
	}
}

func TestLateInPlaceSaveSurvivesPublicationAndRestart(t *testing.T) {
	s, _ := newTestServer(t)
	p := s.project
	const name = "static/css/app.css"
	editor, err := os.OpenFile(filepath.Join(p.Root, name), os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = editor.Close() }()
	const next = ".published {}"
	err = p.commit(map[string][]byte{name: []byte(testCSS)}, map[string][]byte{name: []byte(next)})
	if err != nil && runtime.GOOS == "windows" && (errors.Is(err, fs.ErrPermission) || errors.Is(err, syscall.Errno(32))) {
		// Windows editors may deny rename sharing while the handle is open.
		if got := readCSS(t, s); got != testCSS {
			t.Fatalf("rename rejection changed the file: %q", got)
		}
		return
	}
	if err != nil {
		t.Fatal(err)
	}
	archived := p.undo[len(p.undo)-1][name].saved
	const external = "/* the already-open editor saved after publication */"
	if err := editor.Truncate(0); err != nil {
		t.Fatal(err)
	}
	if _, err := editor.WriteString(external); err != nil {
		t.Fatal(err)
	}
	if err := editor.Close(); err != nil {
		t.Fatal(err)
	}
	_, err = p.Undo()
	var conflict *undoConflict
	if !errors.As(err, &conflict) || !strings.Contains(conflict.Changes[name], archived) {
		t.Fatalf("late-save conflict: %v", err)
	}
	if got := readCSS(t, s); got != next {
		t.Fatalf("undo lost published version: %q", got)
	}
	reopened, err := OpenProject(p.Root)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = reopened.Close() }()
	recovery, err := reopened.readFile(archived)
	if err != nil || string(recovery) != external {
		t.Fatalf("late save on reopen = %q, %v", recovery, err)
	}
}

func TestInterruptedInstallationRecoversExactDisplacedVersion(t *testing.T) {
	s, _ := newTestServer(t)
	p := s.project
	const file = "static/css/app.css"
	edit := []byte("body{}")
	expected := sha256.Sum256([]byte(testCSS))
	pub, err := p.preparePublication(file, edit, expected)
	if err != nil {
		t.Fatal(err)
	}
	if err := pub.displace(); err != nil {
		t.Fatal(err)
	}
	reopened, err := os.OpenRoot(p.Root)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = reopened.Close() }()
	before, err := reopened.ReadFile(filepath.FromSlash(pub.before))
	if err != nil || string(before) != testCSS {
		t.Fatalf("interrupted original %v", err)
	}
	after, err := reopened.ReadFile(filepath.FromSlash(pub.next))
	if err != nil || string(after) != string(edit) {
		t.Fatalf("interrupted proposal %v", err)
	}
	// Prevent installation of the staged file; restore must leave the original accessible.
	if err := p.root.Remove(filepath.FromSlash(pub.next)); err != nil {
		t.Fatal(err)
	}
	if err := pub.install(edit, expected); err == nil {
		t.Fatal("installed a missing staged file")
	}
	if got := readCSS(t, s); got != testCSS {
		t.Fatalf("failed installation left %q", got)
	}
}

func TestRestoringConflictNeverReplacesAnotherSave(t *testing.T) {
	s, _ := newTestServer(t)
	p := s.project
	const name = "static/css/app.css"
	edit := []byte("body{}")
	expected := sha256.Sum256([]byte(testCSS))
	pub, err := p.preparePublication(name, edit, expected)
	if err != nil {
		t.Fatal(err)
	}
	// Two distinct saves straddle the move. Neither belongs to Studio.
	path := filepath.Join(p.Root, name)
	if err := os.WriteFile(path, []byte(".first {}"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := pub.displace(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(".second {}"), 0600); err != nil {
		t.Fatal(err)
	}
	err = pub.install(edit, expected)
	var conflict *undoConflict
	if !errors.As(err, &conflict) || !strings.Contains(conflict.Changes[name], ".second") {
		t.Fatalf("current conflict: %v", err)
	}
	if got := readCSS(t, s); got != ".second {}" {
		t.Fatalf("restoration overwrote the newer save: %q", got)
	}
	if got, err := p.readFile(pub.before); err != nil || string(got) != ".first {}" {
		t.Fatalf("displaced save: %q, %v", got, err)
	}
}

func TestRecoveryDirectoryMustBePrivate(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix permission bits")
	}
	s, _ := newTestServer(t)
	p := s.project
	dir := filepath.Join(p.Root, recoveryDir)
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0755); err != nil {
		t.Fatal(err)
	}
	_, err := p.replaceFile("static/css/app.css", []byte("body{}"), sha256.Sum256([]byte(testCSS)))
	if err == nil || readCSS(t, s) != testCSS {
		t.Fatal("non-private recovery accepted or original was changed")
	}
}
