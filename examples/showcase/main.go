// Command showcase serves HyperChi's landing page and documentation. Every
// section runs on the framework feature it describes, so a broken feature shows
// on screen.
package main

import (
	_ "embed"
	"encoding/json"
	"errors"
	"html/template"
	"io/fs"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/regiellis/hyperchi/hyperchi"
	"github.com/regiellis/hyperchi/hyperchi/config"
	"github.com/regiellis/hyperchi/hyperchi/helpers"
	"github.com/regiellis/hyperchi/hyperchi/patterns"

	changelogdata "showcase/internal/changelog"
)

// reqCount counts requests to this process (countMiddleware increments it). The
// live metrics strip reports it, so every number shown is real.
var (
	reqCount  atomic.Int64
	startTime = time.Now()
)

// frameworkVersion is the newest release in the changelog, framework or CLI.
const frameworkVersion = "v0.8.2"

// releaseVersion is stamped into the image for deployment verification.
var releaseVersion = "development"

func main() {
	host := os.Getenv("HOST")
	if host == "" {
		host = "127.0.0.1"
	}
	port := os.Getenv("PORT")
	if port == "" {
		port = "9999"
	}
	policy, err := newSitePolicyWithPreview(host, port, os.Getenv("PUBLIC_ORIGIN"), os.Getenv("PREVIEW_ORIGIN"))
	if err != nil {
		log.Fatal(err)
	}
	// This site always runs with production behavior, even under Air. Some
	// framework subsystems read ENVIRONMENT or GO_ENV instead of Config, so set
	// both as well as config.Production.
	if err := os.Setenv("ENVIRONMENT", "production"); err != nil {
		log.Fatal(err)
	}
	if err := os.Setenv("GO_ENV", "production"); err != nil {
		log.Fatal(err)
	}
	cfg := config.Production()
	cfg.Database.Name = ":memory:"
	app := hyperchi.NewWithConfig(cfg)
	sessions, err := waitlistSessions(app, os.Getenv("PUBLIC_ORIGIN") != "")
	if err != nil {
		log.Fatal(err)
	}
	// Intentionally do not trust forwarding headers or enable permissive CORS.
	app.Use(policy.middleware(app), app.Middleware.Recovery(), app.Middleware.HTMX(), countMiddleware, sessions)
	app.Extensions().GetWebSocketHub().SetInsecureSkipVerify(false)
	app.Extensions().GetWebSocketHub().SetReceiveOnly(true)
	app.Extensions().EnableAllExtensions()
	helpers.Must(app.LoadTemplates("templates/*.tmpl"))
	helpers.Must(setupRoutes(app, os.Getenv("PUBLIC_ORIGIN")))
	helpers.Must(setupIntegrations(app))
	go broadcastMetrics(app)
	addr := net.JoinHostPort(host, port)
	app.Helpers.Logger.Info("HyperChi showcase listening on %s", addr)
	// The site policy answers only these hosts; any other address the server
	// lists below gets 421 Unrecognized host.
	for _, origin := range policy.Origins() {
		app.Helpers.Logger.Info("Open %s", origin)
	}
	helpers.Must(app.Serve(addr))
}

func countMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reqCount.Add(1)
		next.ServeHTTP(w, r)
	})
}

// setupRoutes registers every page and demo endpoint. publicOrigin is the
// validated PUBLIC_ORIGIN used for absolute documentation links, or "".
func setupRoutes(app *hyperchi.HyperChi, publicOrigin string) error {
	// Site-wide template values are set once instead of in every handler.
	app.SetGlobal("version", frameworkVersion)

	// The embedded static files. Pages link them with {{asset "/static/..."}},
	// which adds a content version (?v=) that StaticFS answers with a one-year
	// immutable Cache-Control, so a changed file gets a new URL.
	static, err := fs.Sub(publicAssets, "static")
	if err != nil {
		return err
	}
	if err := app.StaticFS("/static/*", static, hyperchi.StaticOptions{}); err != nil {
		return err
	}

	app.OnError(siteError)

	healthz := func(c *hyperchi.Context) error {
		return c.SetHeader("Cache-Control", "no-store").Text("ok\n")
	}
	app.Get("/healthz", healthz)
	app.Head("/healthz", healthz)

	app.Get("/", func(c *hyperchi.Context) error {
		return c.View("index.tmpl", hyperchi.H{
			"title":       "HyperChi | Stay close to the web.",
			"current":     "home",
			"experiments": experiments,
			"tools":       tools,
			"sites":       showcaseSites,
			"apps":        showcaseApps,
			"stage":       showcaseSites[0],
			"filters":     lensFilters,
			"handler":     codeBlock(excerpt("echo")),
		})
	})

	// Documentation is rendered by the same HyperChi application as the homepage,
	// from the Markdown files in docs/ (see docs.go).
	if err := setupDocs(app, publicOrigin); err != nil {
		return err
	}
	setupShowcase(app)

	if err := setupExperiments(app); err != nil {
		return err
	}
	setupTools(app)
	setupPatterns(app)
	setupWaitlist(app)
	return nil
}

// setupWaitlist registers the three-step waitlist wizard (the MultiStepForm
// pattern, validated on the server step by step) and an AutoSave endpoint.
// Nothing a visitor enters is stored past the wizard: its answers live in the
// visitor's session until the last step, and Complete only counts the run.
//
// The wizard keeps answers in the session, so its route needs the session
// middleware from waitlistSessions. The last step's POST answers with
// HX-Redirect to /waitlist/done, a full navigation, so the completion page is
// a whole page rather than a fragment.
func setupWaitlist(app *hyperchi.HyperChi) {
	pm := app.Extensions().GetPatternManager()
	if pm == nil {
		app.Helpers.Logger.Error("pattern manager is nil; waitlist section disabled")
		return
	}

	// The step templates are inline strings, so they are registered with the
	// pattern manager. It also finds templates loaded with app.LoadTemplates.
	pm.RegisterTemplate("wizard-step-1",
		template.Must(template.New("wizard-step-1").Parse(wizardStep1Tmpl)))
	pm.RegisterTemplate("wizard-step-2",
		template.Must(template.New("wizard-step-2").Parse(wizardStep2Tmpl)))
	pm.RegisterTemplate("wizard-step-3",
		template.Must(template.New("wizard-step-3").Parse(wizardStep3Tmpl)))

	// snippet: wizard
	pm.MultiStepForm(waitlistPath, patterns.MultiStepFormConfig{
		SuccessURL: "/waitlist/done",
		Steps: []patterns.FormStep{
			{
				Name: "identity", Title: "Where do we reach you?", Template: "wizard-step-1",
				Fields: []string{"email"}, Validate: validateWaitlistEmail,
			},
			{
				Name: "context", Title: "What are you building with?", Template: "wizard-step-2",
				Fields: []string{"role", "stack"}, Validate: validateWaitlistRole,
			},
			{Name: "confirm", Title: "Confirm and join", Template: "wizard-step-3"},
		},
		// Complete gets every accepted answer. This public demo keeps none of
		// them: it counts the finished run for the completion page.
		Complete: func(_ *http.Request, _ url.Values) error {
			waitlistCompletions.Add(1)
			return nil
		},
	})
	// end snippet

	// AutoSave demonstrates a server round trip. The callback only counts requests;
	// it does not persist email addresses, roles, or drafts.
	pm.AutoSave("/waitlist/save", patterns.AutoSaveConfig{
		DraftKey: "waitlist",
		SaveFunc: func(data map[string]any) error {
			waitlistSaves.Add(1)
			return nil
		},
	})

	// The completion page, reached by the full navigation that ends the wizard.
	app.Get("/waitlist/done", func(c *hyperchi.Context) error {
		return c.View("done.tmpl", hyperchi.H{
			"title":     "Form complete | HyperChi",
			"current":   "experiments",
			"saves":     waitlistSaves.Load(),
			"completed": waitlistCompletions.Load(),
		})
	})
}

// waitlistPath is the wizard's route, and the only path that runs with a
// session.
const waitlistPath = "/waitlist"

// waitlistSessions sets up the in-memory session store the wizard keeps its
// answers in, and returns session middleware limited to the wizard's route.
// The rest of the site never touches a session, so it sets no session cookie
// and stores no session record. Sessions expire after 30 minutes; the memory
// store drops them on its own. https says whether the site has an HTTPS
// origin: without one (loopback or the Tailscale preview) a Secure cookie
// never comes back, and the wizard would forget every answer.
func waitlistSessions(app *hyperchi.HyperChi, https bool) (func(http.Handler) http.Handler, error) {
	if err := app.UseKVStoreMemoryAdvanced("sessions"); err != nil {
		return nil, err
	}
	if err := app.UseSessions(hyperchi.KVSessionConfig{Backend: "sessions", MaxAge: 30 * time.Minute, InsecureCookies: !https}); err != nil {
		return nil, err
	}
	sessions := app.SessionMiddleware()
	return func(next http.Handler) http.Handler {
		withSession := sessions(next)
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == waitlistPath {
				withSession.ServeHTTP(w, r)
				return
			}
			next.ServeHTTP(w, r)
		})
	}, nil
}

// waitlistSaves counts AutoSave round trips so the draft indicator is real, and
// waitlistCompletions counts finished wizards for the completion page.
var (
	waitlistSaves       atomic.Int64
	waitlistCompletions atomic.Int64
)

// snippet: wizard-check

// validateWaitlistEmail is the server-side gate for step 1. A rejected step
// comes back as 422 with the message under its field.
func validateWaitlistEmail(values url.Values) map[string][]string {
	email := strings.TrimSpace(values.Get("email"))
	if !strings.Contains(email, "@") || !strings.Contains(email, ".") {
		return map[string][]string{"email": {"Enter a valid work email so we can reach you."}}
	}
	return nil
}

// end snippet

// validateWaitlistRole is the gate for step 2: a role from the list is
// required, and the optional stack boxes must be ones the form offers.
func validateWaitlistRole(values url.Values) map[string][]string {
	errs := map[string][]string{}
	if !slices.Contains(waitlistRoles, values.Get("role")) {
		errs["role"] = []string{"Pick the role that fits best."}
	}
	for _, s := range values["stack"] {
		if !slices.Contains(waitlistStacks, s) {
			errs["stack"] = []string{"Choose from the listed options."}
		}
	}
	return errs
}

var (
	waitlistRoles  = []string{"backend", "fullstack", "lead", "founder"}
	waitlistStacks = []string{"htmx", "sqlite", "templ"}
)

// The wizard steps target #wizard directly: MultiStepForm's POST returns the
// next step on success, and the current step on a validation failure with
// .errors (messages per field) and .values (the submitted answers). Going back
// to a step shows its stored answers through .values too.
const wizardStep1Tmpl = `<form hx-post="/waitlist" hx-target="#wizard" hx-swap="innerHTML" class="stack">
  <div class="wiz-head">
    <span class="mono muted">step {{.step}} / {{.total_steps}}</span>
    <div class="wiz-bar"><span style="width:{{.progress}}%"></span></div>
  </div>
  <h3>{{.step_info.Title}}</h3>
  <input type="hidden" name="step" value="{{.step}}">
  <label class="field"><span>work email</span>
    <input name="email" type="email" required placeholder="you@company.com" autocomplete="email" value="{{.values.Get "email"}}"
           hx-post="/waitlist/save" hx-trigger="input changed delay:600ms" hx-swap="none"></label>
  {{range index .errors "email"}}<div class="wiz-err" aria-live="polite">{{.}}</div>{{end}}
  <div class="wiz-actions"><button class="btn btn-primary" type="submit">continue</button>
    <span id="draft-status" class="mono muted"></span></div>
</form>`

const wizardStep2Tmpl = `<form hx-post="/waitlist" hx-target="#wizard" hx-swap="innerHTML" class="stack">
  <div class="wiz-head">
    <span class="mono muted">step {{.step}} / {{.total_steps}}</span>
    <div class="wiz-bar"><span style="width:{{.progress}}%"></span></div>
  </div>
  <h3>{{.step_info.Title}}</h3>
  <input type="hidden" name="step" value="{{.step}}">
  {{$role := .values.Get "role"}}{{$stack := index .values "stack"}}
  <label class="field"><span>your role</span>
    <select name="role" hx-post="/waitlist/save" hx-trigger="change" hx-swap="none">
      <option value="" {{if not $role}}selected{{end}}>choose one</option>
      <option value="backend" {{if eq $role "backend"}}selected{{end}}>Backend engineer</option>
      <option value="fullstack" {{if eq $role "fullstack"}}selected{{end}}>Full-stack engineer</option>
      <option value="lead" {{if eq $role "lead"}}selected{{end}}>Tech lead / architect</option>
      <option value="founder" {{if eq $role "founder"}}selected{{end}}>Founder</option>
    </select></label>
  {{range index .errors "role"}}<div class="wiz-err" aria-live="polite">{{.}}</div>{{end}}
  <fieldset class="field"><span>stack (optional)</span>
    <div class="checks">
      <label><input type="checkbox" name="stack" value="htmx"{{range $stack}}{{if eq . "htmx"}} checked{{end}}{{end}}> htmx</label>
      <label><input type="checkbox" name="stack" value="sqlite"{{range $stack}}{{if eq . "sqlite"}} checked{{end}}{{end}}> SQLite</label>
      <label><input type="checkbox" name="stack" value="templ"{{range $stack}}{{if eq . "templ"}} checked{{end}}{{end}}> templates</label>
    </div></fieldset>
  {{range index .errors "stack"}}<div class="wiz-err" aria-live="polite">{{.}}</div>{{end}}
  <div class="wiz-actions"><button class="btn btn-ghost" type="button" hx-get="/waitlist?step=1" hx-target="#wizard" hx-swap="innerHTML">back</button>
    <button class="btn btn-primary" type="submit">continue</button>
    <span id="draft-status" class="mono muted"></span></div>
</form>`

const wizardStep3Tmpl = `<form hx-post="/waitlist" hx-target="#wizard" hx-swap="innerHTML" class="stack">
  <div class="wiz-head">
    <span class="mono muted">step {{.step}} / {{.total_steps}}</span>
    <div class="wiz-bar"><span style="width:{{.progress}}%"></span></div>
  </div>
  <h3>{{.step_info.Title}}</h3>
  <input type="hidden" name="step" value="{{.step}}">
  <p class="muted">Joining as <b>{{.values.Get "email"}}</b>, {{.values.Get "role"}}. Each step was
     validated on the server as you went. Submitting completes the multi-step form and the
     pattern redirects you to a confirmation page.</p>
  <div class="wiz-actions"><button class="btn btn-ghost" type="button" hx-get="/waitlist?step=2" hx-target="#wizard" hx-swap="innerHTML">back</button>
    <button class="btn btn-accent" type="submit">join the waitlist</button>
    <span id="draft-status" class="mono muted"></span></div>
</form>`

// setupPatterns registers the LiveSearch and InfiniteScroll patterns over the
// in-memory changelog.
func setupPatterns(app *hyperchi.HyperChi) {
	pm := app.Extensions().GetPatternManager()
	if pm == nil {
		app.Helpers.Logger.Error("pattern manager is nil; patterns section disabled")
		return
	}

	// Inline templates (one with its own FuncMap) are registered with the
	// pattern manager. It also finds templates loaded with app.LoadTemplates.
	pm.RegisterTemplate("changelog-search",
		template.Must(template.New("changelog-search").Parse(searchTmpl)))
	pm.RegisterTemplate("changelog-page",
		template.Must(template.New("changelog-page").
			Funcs(template.FuncMap{"add": func(a, b int) int { return a + b }}).
			Parse(pageTmpl)))

	// snippet: search
	pm.LiveSearch("/patterns/search", patterns.LiveSearchConfig{
		SearchFunc:  searchChangelog,
		Template:    "changelog-search",
		MinQueryLen: 2,
		MaxResults:  8,
	})

	pm.InfiniteScroll("/patterns/changelog", patterns.InfiniteScrollConfig{
		DataFunc: changelogPage,
		Template: "changelog-page",
		PageSize: changelogPageSize,
		// Without HasMoreFunc the pattern guesses from whether a page came back
		// full, which asks for one empty page when the changelog divides evenly.
		HasMoreFunc: func(page int) bool {
			return page >= 1 && page < (len(changelog)+changelogPageSize-1)/changelogPageSize
		},
	})
	// end snippet
}

const changelogPageSize = 6

// Entry is one line of the framework's changelog, backing both the live search
// and the infinite scroll.
type Entry = changelogdata.Entry

// changelog is CHANGELOG.md as go generate read it (internal/changelog).
var changelog = mustChangelog()

//go:embed reference/changelog.json
var changelogJSON []byte

func mustChangelog() []Entry {
	var entries []Entry
	helpers.Must(json.Unmarshal(changelogJSON, &entries))
	return entries
}

// searchChangelog backs LiveSearch: case-insensitive match on tag, title, and body.
func searchChangelog(query string, limit int) (any, error) {
	q := strings.ToLower(query)
	out := make([]Entry, 0, limit)
	for _, e := range changelog {
		hay := strings.ToLower(e.Tag + " " + e.Version + " " + e.Title + " " + e.Body)
		if strings.Contains(hay, q) {
			out = append(out, e)
			if len(out) >= limit {
				break
			}
		}
	}
	return out, nil
}

// changelogPage backs InfiniteScroll: a slice of the changelog for the given page.
func changelogPage(page, pageSize int) (any, error) {
	if page < 1 || pageSize < 1 || len(changelog) == 0 || page > (len(changelog)-1)/pageSize+1 {
		return []Entry{}, nil
	}
	start := (page - 1) * pageSize
	end := len(changelog)
	if pageSize < len(changelog)-start {
		end = start + pageSize
	}
	return changelog[start:end], nil
}

const searchTmpl = `{{if .results}}{{range .results}}<div class="result"><span class="tag mono">{{.Tag}}</span> <b>{{.Title}}</b> <span class="when mono">v{{.Version}}</span><div class="muted">{{.Body}}</div></div>{{end}}{{else}}<div class="result muted">Nothing in the changelog matches "{{.query}}".</div>{{end}}`

const pageTmpl = `{{range .data}}<div class="result"><span class="tag mono">{{.Tag}}</span> <b>{{.Title}}</b> <span class="when mono">v{{.Version}}, {{.Date}}</span><div class="muted">{{.Body}}</div></div>{{end}}{{if .has_more}}<div hx-get="/patterns/changelog?page={{add .page 1}}" hx-trigger="revealed" hx-swap="afterend"><div class="result muted mono">loading more…</div></div>{{end}}`

// siteError renders the errors a browser sees, router misses and site policy
// refusals included, as a page in the site's design. htmx and JSON clients
// keep the framework default (an error fragment or JSON), so an htmx target
// never receives a whole page.
func siteError(c *hyperchi.Context, err error) {
	if c.IsHTMX() || c.WantsJSON() {
		c.App().DefaultError(c, err)
		return
	}
	code, message := http.StatusInternalServerError, "Something went wrong on our side. Try again in a moment."
	var he *hyperchi.HTTPError
	if errors.As(err, &he) {
		code = he.Code
		if code < http.StatusInternalServerError {
			message = he.Message
		}
	}
	if code >= http.StatusInternalServerError {
		log.Printf("showcase: %s %s: %v", c.Method(), c.Path(), err)
	}
	heading := http.StatusText(code)
	if code == http.StatusNotFound {
		heading, message = "Nothing lives here.", "There is no page at this address. Try the documentation or the experiments."
	}
	if rerr := c.Status(code).View("error-page.tmpl", hyperchi.H{
		"title":   heading + " | HyperChi",
		"status":  code,
		"heading": heading,
		"message": message,
	}); rerr != nil {
		log.Printf("showcase: error page: %v", rerr)
		c.App().DefaultError(c, err)
	}
}
