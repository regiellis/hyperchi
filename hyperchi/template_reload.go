package hyperchi

import (
	"fmt"
	"html/template"
	"log"
	"maps"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"
)

// templateReloader re-reads the templates LoadTemplates loaded when their
// files change, so a design tool's edit shows on the next request without a
// restart. It is armed only in studio mode (Config.Development.SourceStamps
// in development); otherwise templates are fixed once loaded, as before.
//
// Renders read the live set under a read lock and a reload swaps it under the
// write lock, so a request never sees half a set. It is shared by pointer, so
// the copies Group makes see the same templates.
type templateReloader struct {
	mu      sync.RWMutex
	pattern string // "" while disarmed
	current *template.Template
	stamps  map[string]string // file to size and modification time

	checked atomic.Int64 // when the files were last looked at, in Unix nanoseconds
}

// reloadInterval bounds how often a render looks at the files.
const reloadInterval = 250 * time.Millisecond

func (r *templateReloader) arm(pattern string, files []string, set *template.Template) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.pattern, r.current, r.stamps = pattern, set, fileStamps(files)
	r.checked.Store(time.Now().UnixNano())
}

func (r *templateReloader) disarm() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.pattern, r.current, r.stamps = "", nil, nil
}

func fileStamps(files []string) map[string]string {
	out := make(map[string]string, len(files))
	for _, file := range files {
		if info, err := os.Stat(file); err == nil {
			out[file] = fmt.Sprintf("%d-%d", info.Size(), info.ModTime().UnixNano())
		}
	}
	return out
}

// liveTemplates is the set a render uses: the reloader's, brought up to date,
// when it is armed, and otherwise the set loaded at startup.
func (g *HyperChi) liveTemplates() *template.Template {
	r := g.reload
	if r == nil {
		return g.templates
	}
	r.mu.RLock()
	pattern := r.pattern
	r.mu.RUnlock()
	if pattern == "" {
		return g.templates
	}
	g.refreshTemplates(r, pattern)
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.current
}

// refreshTemplates reloads the set when a file was added, removed, or
// changed. A set that fails to parse is logged and the last good one stays in
// use, so a half-typed edit does not take the page down.
func (g *HyperChi) refreshTemplates(r *templateReloader, pattern string) {
	now := time.Now().UnixNano()
	last := r.checked.Load()
	if now-last < int64(reloadInterval) || !r.checked.CompareAndSwap(last, now) {
		return
	}
	files, err := resolveTemplatePattern(pattern)
	if err != nil || len(files) == 0 {
		return
	}
	stamps := fileStamps(files)
	r.mu.RLock()
	same := maps.Equal(stamps, r.stamps)
	r.mu.RUnlock()
	if same {
		return
	}
	set, err := g.parseStamped(files)
	r.mu.Lock()
	defer r.mu.Unlock()
	r.stamps = stamps
	if err != nil {
		log.Printf("hyperchi: templates changed but did not parse; still serving the last good set: %v", err)
		return
	}
	r.current = set
}

// parseStamped parses template files with source stamps on their elements,
// naming each template by its base filename as ParseFiles does.
func (g *HyperChi) parseStamped(files []string) (*template.Template, error) {
	set := g.newTemplateSet()
	for _, file := range files {
		src, err := os.ReadFile(file)
		if err != nil {
			return nil, fmt.Errorf("hyperchi: read template %s: %w", file, err)
		}
		stamped := stampSource(sourceName(file), string(src))
		if _, err := set.New(filepath.Base(file)).Parse(stamped); err != nil {
			return nil, fmt.Errorf("hyperchi: parse template %s: %w", file, err)
		}
	}
	if err := checkTemplateCalls(set); err != nil {
		return nil, err
	}
	return set, nil
}
