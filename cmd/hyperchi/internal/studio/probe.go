package studio

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"time"
)

// ProbeReport is what a headless browser measured on one page.
type ProbeReport struct {
	URL        string  `json:"url"`
	Width      int     `json:"width"`
	Theme      string  `json:"theme,omitempty"`
	PageHeight int     `json:"pageHeight"`
	Issues     []Issue `json:"issues"`
	Rect       *struct {
		X, Y, W, H int
	} `json:"rect,omitempty"`
	Error string `json:"error,omitempty"`
}

var resultRe = regexp.MustCompile(`(?s)<pre id="studio-result">(.*?)</pre>`)

// workDir is the session's scratch directory for screenshots, attachments,
// and browser profiles. It is removed when the studio stops.
func (s *Server) workDir() (string, error) {
	s.tmpOnce.Do(func() {
		s.tmpDir, s.tmpErr = os.MkdirTemp("", "hyperchi-studio-")
	})
	return s.tmpDir, s.tmpErr
}

// probeURL is the studio page a headless browser loads: it frames the app
// page at the asked width and theme, then measures it or holds it still for
// a screenshot.
func (s *Server) probeURL(in pageArgs, mode string, extra url.Values) (string, error) {
	if !validAppPath(in.URL) {
		return "", errors.New("probe needs an app path")
	}
	q := url.Values{"u": {in.URL}, "w": {strconv.Itoa(in.Width)}, "mode": {mode}}
	if in.Selector != "" {
		q.Set("sel", in.Selector)
	}
	if in.Theme != "" {
		st, err := s.state()
		if err != nil {
			return "", err
		}
		for _, th := range st.Themes {
			if th.Name == in.Theme {
				q.Set("tc", th.Class)
				q.Set("ta", th.Attr)
				q.Set("tv", th.Value)
			}
		}
	}
	for k, v := range extra {
		q[k] = v
	}
	return "http://" + s.addr + "/__studio/probe.html?" + q.Encode(), nil
}

// chromeRun runs the headless browser once with a throwaway profile.
func (s *Server) chromeRun(ctx context.Context, args ...string) ([]byte, error) {
	if s.chrome == "" {
		return nil, errors.New("no Chrome or Chromium was found on this machine, so the studio cannot measure or render pages")
	}
	dir, err := s.workDir()
	if err != nil {
		return nil, err
	}
	profile, err := os.MkdirTemp(dir, "profile-")
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()
	base := []string{"--headless=new", "--disable-gpu", "--hide-scrollbars", "--no-first-run",
		"--no-default-browser-check", "--user-data-dir=" + profile}
	cmd := exec.CommandContext(ctx, s.chrome, append(base, args...)...)
	cmd.Env = childEnv("XDG_RUNTIME_DIR")
	cmd.WaitDelay = 3 * time.Second
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, runErr := cmd.Output()
	if err := os.RemoveAll(profile); err != nil {
		s.opts.Logf("studio: remove %s: %v", profile, err)
	}
	if runErr != nil {
		return nil, fmt.Errorf("headless browser: %w: %s", runErr, bytes.TrimSpace(stderr.Bytes()))
	}
	return out, nil
}

// probe loads a page headlessly and returns what it measured.
func (s *Server) probe(ctx context.Context, in pageArgs) (*ProbeReport, error) {
	target, err := s.probeURL(in, "check", nil)
	if err != nil {
		return nil, err
	}
	dom, err := s.chromeRun(ctx, "--window-size="+strconv.Itoa(in.Width)+",900",
		"--virtual-time-budget=8000", "--dump-dom", target)
	if err != nil {
		return nil, err
	}
	m := resultRe.FindSubmatch(dom)
	if m == nil {
		return nil, errors.New("the probe page produced no result; is the app running?")
	}
	var report ProbeReport
	if err := json.Unmarshal([]byte(html.UnescapeString(string(m[1]))), &report); err != nil {
		return nil, fmt.Errorf("unreadable probe result: %w", err)
	}
	if report.Error != "" {
		return nil, errors.New(report.Error)
	}
	report.URL, report.Width, report.Theme = in.URL, in.Width, in.Theme
	report.Issues = nonNil(report.Issues)
	return &report, nil
}

// shoot renders a page, or one element of it, to a PNG in the work directory.
func (s *Server) shoot(ctx context.Context, in pageArgs) (string, *ProbeReport, error) {
	report, err := s.probe(ctx, in)
	if err != nil {
		return "", nil, err
	}
	width, height := in.Width, min(max(report.PageHeight, 400), 5000)
	extra := url.Values{}
	if in.Selector != "" {
		if report.Rect == nil {
			return "", nil, fmt.Errorf("no element matches %q on %s", in.Selector, in.URL)
		}
		width, height = min(max(report.Rect.W, 40), 2560), min(max(report.Rect.H, 40), 5000)
		extra.Set("ox", strconv.Itoa(report.Rect.X))
		extra.Set("oy", strconv.Itoa(report.Rect.Y))
		extra.Set("fh", strconv.Itoa(report.PageHeight))
	}
	target, err := s.probeURL(in, "shot", extra)
	if err != nil {
		return "", nil, err
	}
	dir, err := s.workDir()
	if err != nil {
		return "", nil, err
	}
	file := filepath.Join(dir, fmt.Sprintf("shot-%d.png", time.Now().UnixNano()))
	if _, err := s.chromeRun(ctx, fmt.Sprintf("--window-size=%d,%d", width, height),
		"--virtual-time-budget=8000", "--screenshot="+file, target); err != nil {
		return "", nil, err
	}
	if _, err := os.Stat(file); err != nil {
		return "", nil, errors.New("the headless browser wrote no screenshot")
	}
	return file, report, nil
}
