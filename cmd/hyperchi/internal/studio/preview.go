package studio

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"os"
	"strconv"
	"sync"
	"time"
)

// The LAN listener only serves a PNG chosen by the editor. It has no proxy,
// project, agent, or MCP handler. Publishing again revokes the previous link.
type previewShare struct {
	mu                sync.Mutex
	host, fingerprint string
	ticket, session   string
	expires           time.Time
	image             []byte
	rendering         chan struct{}
}

func newPreviewShare() (*previewShare, net.Listener, error) {
	addresses, err := net.InterfaceAddrs()
	if err != nil {
		return nil, nil, err
	}
	var ip net.IP
	for _, a := range addresses {
		n, ok := a.(*net.IPNet)
		if !ok || n.IP.To4() == nil {
			continue
		}
		if n.IP.IsPrivate() {
			ip = n.IP
			break
		}
		if n.IP.IsLinkLocalUnicast() {
			ip = n.IP
		}
	}
	if ip == nil {
		return nil, nil, errors.New("studio: no private or link-local IPv4 address available for sharing")
	}
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, nil, err
	}
	cert := &x509.Certificate{NotBefore: time.Now().Add(-time.Minute), NotAfter: time.Now().Add(24 * time.Hour), IPAddresses: []net.IP{ip}, KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	der, err := x509.CreateCertificate(rand.Reader, cert, cert, &key.PublicKey, key)
	if err != nil {
		return nil, nil, err
	}
	ln, err := tls.Listen("tcp4", net.JoinHostPort(ip.String(), "0"), &tls.Config{MinVersion: tls.VersionTLS13, Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}})
	if err != nil {
		return nil, nil, err
	}
	sum := sha256.Sum256(der)
	return &previewShare{host: ln.Addr().String(), fingerprint: hex.EncodeToString(sum[:]), rendering: make(chan struct{}, 1)}, ln, nil
}

func (s *Server) handleShare(w http.ResponseWriter, r *http.Request) {
	p := s.preview
	if p == nil {
		http.NotFound(w, r)
		return
	}
	select {
	case p.rendering <- struct{}{}:
		defer func() { <-p.rendering }()
	default:
		writeJSON(w, http.StatusConflict, map[string]string{"error": "A preview is already rendering."})
		return
	}
	var body json.RawMessage
	if !readJSON(w, r, &body) {
		return
	}
	in, err := s.pageTarget(body)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	png, err := s.previewPNG(r.Context(), in)
	if err != nil {
		s.opts.Logf("render preview: %v", err)
		writeJSON(w, http.StatusUnprocessableEntity, map[string]string{"error": "Could not render the preview. Check the app and Studio log."})
		return
	}
	p.mu.Lock()
	p.image, p.ticket, p.session, p.expires = png, rand.Text(), "", time.Now().Add(10*time.Minute)
	link := map[string]string{"url": "https://" + p.host + "/pair?code=" + p.ticket, "fingerprint": p.fingerprint, "expires": p.expires.Format(time.RFC3339)}
	p.mu.Unlock()
	writeJSON(w, http.StatusOK, link)
}

func (s *Server) previewPNG(ctx context.Context, in pageArgs) ([]byte, error) {
	file, _, err := s.shoot(ctx, in)
	if err != nil {
		return nil, err
	}
	defer func() {
		if err := os.Remove(file); err != nil {
			s.opts.Logf("remove preview snapshot: %v", err)
		}
	}()
	return os.ReadFile(file)
}

const previewCookie = "__Host-hyperchi_preview"

func (p *previewShare) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'")
	if r.Host != p.host || r.Method != http.MethodGet || (r.URL.Path != "/" && r.URL.Path != "/pair") {
		http.NotFound(w, r)
		return
	}
	p.mu.Lock()
	if !time.Now().Before(p.expires) {
		p.image = nil
		p.ticket = ""
		p.session = ""
		p.mu.Unlock()
		http.Error(w, "Preview expired", http.StatusGone)
		return
	}
	if r.URL.Path == "/pair" {
		code := r.URL.Query().Get("code")
		if p.ticket == "" || subtle.ConstantTimeCompare([]byte(code), []byte(p.ticket)) != 1 {
			p.mu.Unlock()
			http.Error(w, "Invalid pairing link", http.StatusForbidden)
			return
		}
		p.ticket = ""
		p.session = rand.Text()
		cookie := &http.Cookie{Name: previewCookie, Value: p.session, Path: "/", Expires: p.expires, HttpOnly: true, Secure: true, SameSite: http.SameSiteStrictMode}
		p.mu.Unlock()
		http.SetCookie(w, cookie)
		http.Redirect(w, r, "/", http.StatusSeeOther)
		return
	}
	c, err := r.Cookie(previewCookie)
	if err != nil || p.session == "" || subtle.ConstantTimeCompare([]byte(c.Value), []byte(p.session)) != 1 {
		p.mu.Unlock()
		http.Error(w, "Pair this device first", http.StatusForbidden)
		return
	}
	image := p.image
	p.mu.Unlock()
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Content-Length", strconv.Itoa(len(image)))
	_, _ = w.Write(image)
}
