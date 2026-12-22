package studio

import (
	"io/fs"
	"net/http"
	"net/url"
	"path"
	"strings"
)

// A frame may name only a document in the configured app. Check decoded
// paths too, so server and browser normalization cannot select Studio routes.
func validAppPath(raw string) bool {
	if !strings.HasPrefix(raw, "/") || strings.HasPrefix(raw, "//") || strings.ContainsAny(raw, "\\\r\n\t") {
		return false
	}
	u, err := url.ParseRequestURI(raw)
	if err != nil || u.IsAbs() || u.Host != "" || strings.ContainsAny(u.Path, "\\\r\n\t") || strings.HasPrefix(u.Path, "//") {
		return false
	}
	clean := path.Clean(u.Path)
	return clean != "/__studio" && !strings.HasPrefix(clean, "/__studio/")
}

// Only this host serves active app scripts. The wrapper can report the live
// route, height and Escape key to its parent. It has no access to the editor.
func (s *Server) liveHandler(host string) http.Handler {
	mux := http.NewServeMux()
	ui, err := fs.Sub(uiFS, "ui")
	if err != nil {
		panic(err)
	}
	files := http.StripPrefix("/__studio/", http.FileServerFS(ui))
	for _, asset := range []string{"live.html", "live.js", "lib.js"} {
		mux.HandleFunc("GET /__studio/"+asset, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Security-Policy", "default-src 'self'; style-src 'unsafe-inline'; frame-ancestors http://"+s.addr+"; base-uri 'none'; object-src 'none'")
			w.Header().Set("Referrer-Policy", "no-referrer")
			noStore(files).ServeHTTP(w, r)
		})
	}
	mux.HandleFunc("/__studio/", http.NotFound)
	mux.Handle("/", s.proxy(true))
	guarded := http.NewCrossOriginProtection().Handler(mux)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != host || r.Header.Get("Service-Worker") != "" {
			http.Error(w, "invalid preview request", http.StatusForbidden)
			return
		}
		guarded.ServeHTTP(w, r)
	})
}

// Keep the app's script, network and other policies in Preview. Each policy
// must allow both ancestors: the live wrapper and the editor above it.
func allowLiveFraming(header http.Header, editor string) {
	const name = "Content-Security-Policy"
	policies := header.Values(name)
	header.Del(name)
	for _, value := range policies {
		for policy := range strings.SplitSeq(value, ",") {
			var kept []string
			for directive := range strings.SplitSeq(policy, ";") {
				fields := strings.Fields(directive)
				if len(fields) > 0 && !strings.EqualFold(fields[0], "frame-ancestors") {
					kept = append(kept, strings.TrimSpace(directive))
				}
			}
			if len(kept) > 0 {
				header.Add(name, strings.Join(kept, "; "))
			}
		}
	}
	header.Add(name, "frame-ancestors 'self' "+editor)
}
