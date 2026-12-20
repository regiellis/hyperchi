package studio

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// The studio drives an agent only through its command line: `claude -p` and
// `codex exec`. Both run in the project directory with the studio's MCP
// server attached, so they bill and authenticate however the owner's own CLI
// does.

// AgentInfo describes one agent the studio can run.
type AgentInfo struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Available bool   `json:"available"`
	Billing   string `json:"billing"`
}

type runner struct {
	s *Server

	mu       sync.Mutex
	cancel   context.CancelFunc
	done     chan struct{}
	sessions map[string]string // agent id to the session it resumes
}

func newRunner(s *Server) *runner {
	return &runner{s: s, sessions: map[string]string{}}
}

// keyVar is the environment variable that would move an agent's billing from
// the owner's subscription login to a metered API key.
var keyVar = map[string]string{"claude": "ANTHROPIC_API_KEY", "codex": "OPENAI_API_KEY"}

func (r *runner) agents() []AgentInfo {
	out := []AgentInfo{{ID: "claude", Name: "Claude Code"}, {ID: "codex", Name: "Codex"}}
	for i := range out {
		_, err := exec.LookPath(out[i].ID)
		out[i].Available = err == nil
		out[i].Billing = "the " + out[i].ID + " CLI's own login"
		if key := keyVar[out[i].ID]; os.Getenv(key) != "" {
			if r.s.opts.UseAPIKey {
				out[i].Billing = key + " (metered)"
			} else {
				out[i].Billing += "; " + key + " is set and is withheld from the agent"
			}
		}
	}
	return out
}

// env gives the selected CLI its executable search path, platform directories,
// login configuration and (only if requested) its own provider key.
func (r *runner) env(agent string) []string {
	var names []string
	switch agent {
	case "claude":
		names = append(names, "CLAUDE_CONFIG_DIR", "CLAUDE_CODE_OAUTH_TOKEN")
	case "codex":
		names = append(names, "CODEX_HOME")
	}
	if r.s.opts.UseAPIKey {
		names = append(names, keyVar[agent])
	}
	return append(childEnv(names...), "HYPERCHI_STUDIO_TOKEN="+r.s.mcpToken)
}

// childEnv builds the platform environment for Studio's local processes.
// Each caller opts in to its own configuration and login variables.
func childEnv(extra ...string) []string {
	names := []string{
		"PATH", "HOME", "USERPROFILE", "SYSTEMROOT", "SystemRoot", "PATHEXT", "APPDATA", "LOCALAPPDATA",
		"TMPDIR", "TEMP", "TMP", "LANG", "LC_ALL",
		"XDG_CONFIG_HOME", "XDG_CACHE_HOME", "XDG_DATA_HOME", "SSL_CERT_FILE", "SSL_CERT_DIR",
	}
	var out []string
	for _, name := range append(names, extra...) {
		if value, ok := os.LookupEnv(name); ok {
			out = append(out, name+"="+value)
		}
	}
	return out
}

func (r *runner) mcpURL() string { return "http://" + r.s.addr + "/__studio/mcp" }

// sessionNote is appended to the design guide for an agent the studio runs.
const sessionNote = `
## This session

- The studio tools are the MCP server named "studio": get_context, get_guidelines, set_tokens, set_styles, check_layout, screenshot, finish.
- Your file tools work in the project directory. Use them to read and edit templates. Change CSS through set_tokens and set_styles, which keep the file's formatting and report issues.
- The user sees the canvas reload as files change. Keep your messages short: a plan in two or three lines, then a summary of what changed.
- Images the user attached are files; their paths are in the message. Look at them before you answer.
`

func (r *runner) claudeCmd(ctx context.Context, model, session, workDir string) (*exec.Cmd, error) {
	cfg, err := json.Marshal(map[string]any{"mcpServers": map[string]any{"studio": map[string]any{
		"type": "http", "url": r.mcpURL(),
		"headers": map[string]string{"Authorization": "Bearer ${HYPERCHI_STUDIO_TOKEN}"},
	}}})
	if err != nil {
		return nil, err
	}
	// The prompt goes in on stdin: several of these flags take a list and
	// would swallow a trailing positional prompt.
	args := []string{"-p", "--verbose", "--output-format", "stream-json",
		"--strict-mcp-config", "--mcp-config", string(cfg),
		"--setting-sources", "user",
		"--append-system-prompt", CoreGuide() + sessionNote,
		"--tools", "Read,Edit,Write,Glob,Grep",
		"--allowedTools", "mcp__studio,Read,Edit,Write,Glob,Grep",
		"--permission-mode", "acceptEdits",
		"--add-dir", workDir,
	}
	if model != "" {
		args = append(args, "--model", model)
	}
	if session != "" {
		args = append(args, "--resume", session)
	}
	return exec.CommandContext(ctx, "claude", args...), nil
}

func (r *runner) codexCmd(ctx context.Context, model, session string, images []string) *exec.Cmd {
	args := []string{"exec"}
	if session != "" {
		args = append(args, "resume")
	}
	args = append(args, "--json", "--skip-git-repo-check",
		"-c", `sandbox_mode="workspace-write"`,
		"-c", fmt.Sprintf("mcp_servers.studio.url=%q", r.mcpURL()),
		"-c", `mcp_servers.studio.bearer_token_env_var="HYPERCHI_STUDIO_TOKEN"`,
		// exec never prompts, so the studio's own tools are approved up front
		// (checked against the Codex config reference, 2026-11-19).
		"-c", `mcp_servers.studio.default_tools_approval_mode="approve"`,
	)
	if model != "" {
		args = append(args, "-m", model)
	}
	for _, img := range images {
		args = append(args, "-i", img)
	}
	if session != "" {
		args = append(args, session)
	}
	return exec.CommandContext(ctx, "codex", append(args, "-")...)
}

type chatRequest struct {
	Agent   string   `json:"agent"`
	Message string   `json:"message"`
	Images  []string `json:"images"` // data: URLs
	Fresh   bool     `json:"fresh"`  // start a new conversation
}

func (s *Server) handleChat(w http.ResponseWriter, r *http.Request) {
	var req chatRequest
	if !readJSON(w, r, &req) {
		return
	}
	if strings.TrimSpace(req.Message) == "" {
		writeJSON(w, http.StatusUnprocessableEntity, map[string]string{"error": "write a message first"})
		return
	}
	if req.Agent == "" {
		req.Agent = s.opts.Agent
	}
	if err := s.runs.start(req); err != nil {
		writeJSON(w, http.StatusConflict, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]bool{"ok": true})
}

func (s *Server) handleStop(w http.ResponseWriter, r *http.Request) {
	s.runs.stop()
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// stop ends the running agent, if any, and waits for it to exit.
func (r *runner) stop() {
	r.mu.Lock()
	cancel, done := r.cancel, r.done
	r.mu.Unlock()
	if cancel != nil {
		cancel()
		<-done
	}
}

// saveImages writes attached data: URLs to the work directory and returns
// their paths.
func (r *runner) saveImages(urls []string) ([]string, error) {
	if len(urls) == 0 {
		return nil, nil
	}
	if len(urls) > 6 {
		return nil, errors.New("attach at most six images")
	}
	dir, err := r.s.workDir()
	if err != nil {
		return nil, err
	}
	exts := map[string]string{"image/png": ".png", "image/jpeg": ".jpg", "image/webp": ".webp", "image/gif": ".gif"}
	var out []string
	for i, u := range urls {
		head, data, ok := strings.Cut(u, ",")
		mime := strings.TrimSuffix(strings.TrimPrefix(head, "data:"), ";base64")
		ext, known := exts[mime]
		if !ok || !known || !strings.HasSuffix(head, ";base64") {
			return nil, errors.New("attachments must be PNG, JPEG, WebP, or GIF images")
		}
		raw, err := base64.StdEncoding.DecodeString(data)
		if err != nil {
			return nil, fmt.Errorf("attachment %d is not valid base64", i+1)
		}
		file := filepath.Join(dir, fmt.Sprintf("attach-%d-%d%s", time.Now().UnixNano(), i, ext))
		if err := os.WriteFile(file, raw, 0o600); err != nil {
			return nil, err
		}
		out = append(out, file)
	}
	return out, nil
}

// turn is the user's message with the canvas state in front of it, so the
// agent knows what "this" means before its first tool call.
func (r *runner) turn(message string, images []string, agent string) string {
	c := r.s.currentCanvas()
	var b strings.Builder
	fmt.Fprintf(&b, "[Canvas: page %s at %dpx", c.URL, c.Width)
	if c.Theme != "" {
		fmt.Fprintf(&b, ", theme %s", c.Theme)
	}
	if sel := c.Selection; sel != nil {
		fmt.Fprintf(&b, "; selected element <%s", sel.Tag)
		if len(sel.Classes) > 0 {
			fmt.Fprintf(&b, ` class="%s"`, strings.Join(sel.Classes, " "))
		}
		b.WriteString(">")
		if sel.Text != "" {
			fmt.Fprintf(&b, " %q", truncate(sel.Text, 80))
		}
		if src, ok := r.s.project.TemplateSource(sel.Source); ok {
			fmt.Fprintf(&b, " from %s:%d", src.File, src.Line)
		}
	} else {
		b.WriteString("; nothing selected")
	}
	b.WriteString("]\n\n")
	b.WriteString(strings.TrimSpace(message))
	if len(images) > 0 && agent == "claude" {
		b.WriteString("\n\nAttached images (read each one):\n")
		for _, img := range images {
			b.WriteString("- " + img + "\n")
		}
	}
	return b.String()
}

func truncate(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}

// start launches one agent turn. Only one runs at a time: two agents writing
// the same stylesheet would undo each other.
func (r *runner) start(req chatRequest) error {
	if _, ok := keyVar[req.Agent]; !ok {
		return fmt.Errorf("unknown agent %q: choose claude or codex", req.Agent)
	}
	if _, err := exec.LookPath(req.Agent); err != nil {
		return fmt.Errorf("the %s command is not installed on this machine", req.Agent)
	}
	images, err := r.saveImages(req.Images)
	if err != nil {
		return err
	}
	workDir, err := r.s.workDir()
	if err != nil {
		return err
	}

	r.mu.Lock()
	if r.cancel != nil {
		r.mu.Unlock()
		return errors.New("an agent is already working; stop it or wait")
	}
	if req.Fresh {
		delete(r.sessions, req.Agent)
	}
	session := r.sessions[req.Agent]
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	r.cancel, r.done = cancel, done
	r.mu.Unlock()

	var cmd *exec.Cmd
	prompt := r.turn(req.Message, images, req.Agent)
	switch req.Agent {
	case "claude":
		cmd, err = r.claudeCmd(ctx, r.s.opts.Model, session, workDir)
	case "codex":
		if session == "" { // Codex has no system-prompt flag: the guide leads the first message
			prompt = CoreGuide() + sessionNote + "\n---\n\n" + prompt
		}
		cmd = r.codexCmd(ctx, r.s.opts.Model, session, images)
	}
	if err == nil {
		cmd.Dir = r.s.project.Root
		cmd.Env = r.env(req.Agent)
		cmd.Stdin = strings.NewReader(prompt)
		cmd.WaitDelay = 3 * time.Second
		cmd.Cancel = func() error { return cmd.Process.Signal(os.Interrupt) }
	}
	var stdout io.ReadCloser
	var stderr strings.Builder
	if err == nil {
		cmd.Stderr = &stderr
		stdout, err = cmd.StdoutPipe()
	}
	if err == nil {
		err = cmd.Start()
	}
	if err != nil {
		cancel()
		r.mu.Lock()
		r.cancel, r.done = nil, nil
		r.mu.Unlock()
		close(done)
		return err
	}

	r.s.hub.send("agent", map[string]any{"kind": "start", "agent": req.Agent, "resumed": session != ""})
	go func() {
		defer close(done)
		started := time.Now()
		finished := false
		scanner := bufio.NewScanner(stdout)
		scanner.Buffer(make([]byte, 0, 1<<20), 64<<20) // a screenshot result is one long line
		for scanner.Scan() {
			var ev map[string]any
			if err := json.Unmarshal(scanner.Bytes(), &ev); err != nil {
				continue
			}
			if id := r.handleEvent(req.Agent, ev, &finished); id != "" {
				r.mu.Lock()
				r.sessions[req.Agent] = id
				r.mu.Unlock()
			}
		}
		waitErr := cmd.Wait()
		stopped := ctx.Err() != nil
		cancel()
		r.mu.Lock()
		r.cancel, r.done = nil, nil
		r.mu.Unlock()
		switch {
		case stopped:
			r.s.hub.send("agent", map[string]any{"kind": "done", "ok": false, "text": "Stopped."})
		case waitErr != nil && !finished:
			msg := strings.TrimSpace(stderr.String())
			if msg == "" {
				msg = waitErr.Error()
			}
			r.s.hub.send("agent", map[string]any{"kind": "done", "ok": false, "text": truncate(msg, 600)})
		case !finished:
			r.s.hub.send("agent", map[string]any{"kind": "done", "ok": true, "seconds": int(time.Since(started).Seconds())})
		}
	}()
	return nil
}

// handleEvent turns one line of an agent's JSON stream into studio events.
// It returns the session id when the line carries one.
func (r *runner) handleEvent(agent string, ev map[string]any, finished *bool) string {
	send := func(data map[string]any) { r.s.hub.send("agent", data) }
	str := func(m map[string]any, k string) string { v, _ := m[k].(string); return v }
	typ := str(ev, "type")

	if agent == "claude" {
		switch typ {
		case "system":
			return str(ev, "session_id")
		case "assistant":
			msg, _ := ev["message"].(map[string]any)
			blocks, _ := msg["content"].([]any)
			for _, b := range blocks {
				block, _ := b.(map[string]any)
				switch str(block, "type") {
				case "text":
					if t := str(block, "text"); strings.TrimSpace(t) != "" {
						send(map[string]any{"kind": "text", "text": t})
					}
				case "tool_use":
					if str(block, "name") == "ToolSearch" { // the CLI loading its own tool list
						continue
					}
					input, _ := block["input"].(map[string]any)
					send(map[string]any{"kind": "tool", "name": toolLabel(str(block, "name")), "detail": toolDetail(input)})
				}
			}
		case "result":
			*finished = true
			ok := ev["is_error"] != true
			out := map[string]any{"kind": "done", "ok": ok}
			if !ok {
				out["text"] = truncate(str(ev, "result"), 600)
			}
			if ms, isNum := ev["duration_ms"].(float64); isNum {
				out["seconds"] = int(ms / 1000)
			}
			send(out)
			return str(ev, "session_id")
		}
		return ""
	}

	// Codex.
	switch typ {
	case "thread.started":
		return str(ev, "thread_id")
	case "item.started", "item.completed":
		item, _ := ev["item"].(map[string]any)
		switch str(item, "type") {
		case "agent_message":
			if t := str(item, "text"); typ == "item.completed" && strings.TrimSpace(t) != "" {
				send(map[string]any{"kind": "text", "text": t})
			}
		case "mcp_tool_call":
			if typ == "item.started" {
				send(map[string]any{"kind": "tool", "name": str(item, "tool")})
			}
		case "command_execution":
			if typ == "item.started" {
				send(map[string]any{"kind": "tool", "name": "shell", "detail": truncate(str(item, "command"), 90)})
			}
		case "file_change":
			if typ == "item.completed" {
				var paths []string
				changes, _ := item["changes"].([]any)
				for _, c := range changes {
					change, _ := c.(map[string]any)
					paths = append(paths, filepath.Base(str(change, "path")))
				}
				send(map[string]any{"kind": "tool", "name": "edit", "detail": strings.Join(paths, ", ")})
			}
		}
	case "turn.completed":
		*finished = true
		send(map[string]any{"kind": "done", "ok": true})
	case "turn.failed", "error":
		*finished = true
		msg := str(ev, "message")
		if e, ok := ev["error"].(map[string]any); ok {
			msg = str(e, "message")
		}
		send(map[string]any{"kind": "done", "ok": false, "text": truncate(msg, 600)})
	}
	return ""
}

func toolLabel(name string) string {
	return strings.TrimPrefix(name, "mcp__studio__")
}

// toolDetail picks the one argument worth showing beside a tool's name.
func toolDetail(input map[string]any) string {
	for _, key := range []string{"file_path", "pattern", "url", "selector"} {
		if v, ok := input[key].(string); ok && v != "" {
			return truncate(filepath.Base(v), 60)
		}
	}
	if list, ok := input["topics"].([]any); ok {
		var names []string
		for _, t := range list {
			if s, ok := t.(string); ok {
				names = append(names, s)
			}
		}
		return strings.Join(names, ", ")
	}
	if edits, ok := input["edits"].([]any); ok {
		var names []string
		for _, e := range edits {
			edit, _ := e.(map[string]any)
			for _, key := range []string{"name", "selector"} {
				if v, ok := edit[key].(string); ok {
					names = append(names, v)
				}
			}
		}
		return truncate(strings.Join(names, ", "), 80)
	}
	return ""
}
