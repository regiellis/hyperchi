package hyperchi

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/regiellis/hyperchi/hyperchi/config"
)

func touchTemplate(t *testing.T, file, body string) {
	t.Helper()
	if err := os.WriteFile(file, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	// Move the modification time on so the change is seen even when two
	// writes land in the same clock tick.
	when := time.Now().Add(time.Duration(len(body)) * time.Second)
	if err := os.Chtimes(file, when, when); err != nil {
		t.Fatal(err)
	}
}

func renderCard(t *testing.T, app *HyperChi) string {
	t.Helper()
	out, err := app.RenderToString("card", H{})
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

// pastInterval makes the next render look at the files again.
func pastInterval(app *HyperChi) { app.reload.checked.Store(0) }

// In studio mode an edited template shows on the next render, a new file is
// picked up, and a set that does not parse leaves the last good one serving.
func TestStudioModeReloadsChangedTemplates(t *testing.T) {
	dir := t.TempDir()
	card := filepath.Join(dir, "card.tmpl")
	touchTemplate(t, card, `{{define "card"}}<p>one</p>{{end}}`)
	cfg := config.Default()
	cfg.Development.SourceStamps = true
	app := stampApp(t, cfg)
	if err := app.LoadTemplates(filepath.Join(dir, "*.tmpl")); err != nil {
		t.Fatal(err)
	}
	if got := renderCard(t, app); !strings.Contains(got, ">one</p>") {
		t.Fatalf("first render: %s", got)
	}

	touchTemplate(t, card, `{{define "card"}}<p>two</p>{{template "extra"}}{{end}}`)
	touchTemplate(t, filepath.Join(dir, "extra.tmpl"), `{{define "extra"}}<i>new file</i>{{end}}`)
	pastInterval(app)
	got := renderCard(t, app)
	if !strings.Contains(got, ">two</p>") || !strings.Contains(got, ">new file</i>") || !strings.Contains(got, SourceAttr) {
		t.Fatalf("after the edit: %s", got)
	}

	touchTemplate(t, card, `{{define "card"}}<p>{{.broken</p>{{end}}`)
	pastInterval(app)
	if got := renderCard(t, app); !strings.Contains(got, ">two</p>") {
		t.Fatalf("a template that does not parse replaced the good set: %s", got)
	}

	touchTemplate(t, card, `{{define "card"}}<p>three</p>{{end}}`)
	pastInterval(app)
	if got := renderCard(t, app); !strings.Contains(got, ">three</p>") {
		t.Fatalf("after the fix: %s", got)
	}
}

// Outside studio mode templates are fixed once loaded, as they always were.
func TestTemplatesDoNotReloadWithoutStudioMode(t *testing.T) {
	dir := t.TempDir()
	card := filepath.Join(dir, "card.tmpl")
	touchTemplate(t, card, `{{define "card"}}<p>one</p>{{end}}`)
	for name, cfg := range map[string]*config.Config{"development": config.Default(), "production": config.Production()} {
		t.Run(name, func(t *testing.T) {
			touchTemplate(t, card, `{{define "card"}}<p>one</p>{{end}}`)
			app := stampApp(t, cfg)
			if err := app.LoadTemplates(filepath.Join(dir, "*.tmpl")); err != nil {
				t.Fatal(err)
			}
			touchTemplate(t, card, `{{define "card"}}<p>two</p>{{end}}`)
			pastInterval(app)
			if got := renderCard(t, app); got != "<p>one</p>" {
				t.Fatalf("render = %s", got)
			}
		})
	}
}

// Renders and reloads run together without a data race (run with -race).
func TestReloadIsSafeWhileRendering(t *testing.T) {
	dir := t.TempDir()
	card := filepath.Join(dir, "card.tmpl")
	touchTemplate(t, card, `{{define "card"}}<p>0</p>{{end}}`)
	cfg := config.Default()
	cfg.Development.SourceStamps = true
	app := stampApp(t, cfg)
	if err := app.LoadTemplates(filepath.Join(dir, "*.tmpl")); err != nil {
		t.Fatal(err)
	}
	var group *HyperChi
	app.Group("/admin", func(r *HyperChi) { group = r })
	var wg sync.WaitGroup
	stop := make(chan struct{})
	for range 4 {
		wg.Go(func() {
			for {
				select {
				case <-stop:
					return
				default:
				}
				for _, a := range []*HyperChi{app, group} {
					if _, err := a.RenderToString("card", H{}); err != nil {
						t.Error(err)
						return
					}
				}
			}
		})
	}
	for i := range 20 {
		touchTemplate(t, card, `{{define "card"}}<p>`+strings.Repeat("x", i+1)+`</p>{{end}}`)
		pastInterval(app)
		time.Sleep(2 * time.Millisecond)
	}
	close(stop)
	wg.Wait()
	pastInterval(app)
	if got, err := group.RenderToString("card", H{}); err != nil || !strings.Contains(string(got), strings.Repeat("x", 20)) {
		t.Fatalf("a group did not see the reloaded set: %s, %v", got, err)
	}
}
