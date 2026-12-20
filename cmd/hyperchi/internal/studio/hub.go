package studio

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// hub fans events out to every open studio tab over server-sent events.
type hub struct {
	mu      sync.Mutex
	clients map[chan []byte]struct{}
}

func newHub() *hub { return &hub{clients: map[chan []byte]struct{}{}} }

// send queues one event for every client. A client too slow to keep up loses
// the event instead of holding the sender.
func (h *hub) send(event string, data any) {
	payload, err := json.Marshal(data)
	if err != nil {
		return
	}
	msg := fmt.Appendf(nil, "event: %s\ndata: %s\n\n", event, payload)
	h.mu.Lock()
	defer h.mu.Unlock()
	for ch := range h.clients {
		select {
		case ch <- msg:
		default:
		}
	}
}

func (h *hub) serve(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}
	ch := make(chan []byte, 256)
	h.mu.Lock()
	h.clients[ch] = struct{}{}
	h.mu.Unlock()
	defer func() {
		h.mu.Lock()
		delete(h.clients, ch)
		h.mu.Unlock()
	}()
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Accel-Buffering", "no")
	if _, err := fmt.Fprint(w, ": connected\n\n"); err != nil {
		return
	}
	flusher.Flush()
	ping := time.NewTicker(25 * time.Second)
	defer ping.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case msg := <-ch:
			if _, err := w.Write(msg); err != nil {
				return
			}
		case <-ping.C:
			if _, err := fmt.Fprint(w, ": ping\n\n"); err != nil {
				return
			}
		}
		flusher.Flush()
	}
}

// watch polls the project's stylesheets and templates and reports files that
// changed outside the studio's own writes: an agent's file edit, or the
// owner's editor. Polling keeps the studio free of a file-watching
// dependency, and the tree is small.
func (s *Server) watch(ctx context.Context) {
	s.seenMu.Lock()
	s.seen = s.snapshot()
	s.seenMu.Unlock()
	tick := time.NewTicker(700 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		now := s.snapshot()
		var changed []string
		s.seenMu.Lock()
		for file, stamp := range now {
			if s.seen[file] != stamp {
				changed = append(changed, file)
			}
		}
		for file := range s.seen {
			if _, ok := now[file]; !ok {
				changed = append(changed, file)
			}
		}
		s.seen = now
		s.seenMu.Unlock()
		if len(changed) > 0 {
			sort.Strings(changed)
			s.hub.send("changed", map[string]any{"files": changed})
		}
	}
}

// snapshot maps each watched file to its size and modification time.
func (s *Server) snapshot() map[string]string {
	out := map[string]string{}
	for _, dir := range []string{"static", "templates"} {
		err := s.project.walkFiles(dir, func(file string, d fs.DirEntry) error {
			name := d.Name()
			if strings.HasPrefix(name, ".") {
				return nil
			}
			if ext := filepath.Ext(name); dir == "static" && ext != ".css" {
				return nil
			}
			info, err := s.project.root.Lstat(filepath.FromSlash(file))
			if err != nil {
				return nil
			}
			out[file] = fmt.Sprintf("%d-%d", info.Size(), info.ModTime().UnixNano())
			return nil
		})
		if err != nil {
			s.opts.Logf("studio: watch %s: %v", dir, err)
		}
	}
	return out
}
