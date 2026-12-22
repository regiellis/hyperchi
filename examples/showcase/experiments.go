package main

import (
	"fmt"
	"html/template"
	"net/http"
	"strings"
	"time"

	"github.com/regiellis/hyperchi/hyperchi"
	"github.com/regiellis/hyperchi/hyperchi/security"
)

// experiment is one demo with a page of its own at /experiments/{slug}. Demo
// names the template that holds the live part; Anchor is the id its row keeps
// on the homepage, where the demo used to live.
type experiment struct {
	Slug     string
	Anchor   string
	Kind     string
	Title    string
	Summary  string
	Lede     string
	Demo     string
	Notes    []string
	Code     []codeSample
	DocURL   string
	DocLabel string
}

type codeSample struct{ File, Caption, Snippet string }

// Block renders the marked region of the running program.
func (s codeSample) Block() template.HTML { return codeBlock(excerpt(s.Snippet)) }

// URL is the experiment's page.
func (e experiment) URL() string { return "/experiments/" + e.Slug }

var experiments = []experiment{
	{
		Slug: "round-trip", Anchor: "flow", Kind: "Requests", Demo: "demo-round-trip",
		Title:   "One request, two answers",
		Summary: "Press a button and get HTML back. Ask the same address for JSON and it answers that too.",
		Lede:    "The button makes a GET request. A Go handler renders a small template and htmx puts the markup on the page. The second button calls the same route and asks for JSON.",
		Notes: []string{
			"The browser needs no code for this. The address, the target, and the swap are attributes on the button.",
			"The panel shows what the handler saw. The target comes from the header htmx sends, and the template escapes it.",
			"Open the network tab and press the button. The response is a few lines of HTML.",
		},
		Code:   []codeSample{{"experiments.go", "The handler for both buttons", "echo"}},
		DocURL: "/docs/routing", DocLabel: "Routing and responses",
	},
	{
		Slug: "live-metrics", Anchor: "proof", Kind: "Server-sent events", Demo: "demo-live-metrics",
		Title:   "Watch this server work",
		Summary: "Requests, totals, and uptime from the process serving this page, pushed once a second.",
		Lede:    "Every dot is a request this server answered in the last second. Open a few more pages of the site in another tab and watch them arrive here.",
		Notes: []string{
			"The numbers are counted by middleware in front of every route. Restart the server and they start again from zero.",
			"One goroutine renders the strip once a second and the hub sends it to every open page. A visitor costs one connection and no polling.",
			"The picture shows at most forty dots a second. The number beside it is the real count.",
		},
		Code:   []codeSample{{"experiments.go", "The loop behind the strip", "metrics"}},
		DocURL: "/docs/realtime", DocLabel: "Realtime",
	},
	{
		Slug: "room", Anchor: "realtime", Kind: "WebSockets", Demo: "demo-room",
		Title:   "Talk to every open tab",
		Summary: "Post a line and it lands in every browser that has the page open.",
		Lede:    "Open this page in a second tab, or on your phone, and send something. Everyone here sees it at the same moment, so be kind.",
		Notes: []string{
			"The form is an ordinary POST. The handler renders one line and hands it to the room, and the hub sends the HTML to each socket.",
			"This socket only receives. Browsers cannot write to it, and they cannot join any other room.",
			"Messages are cut at 140 characters and escaped by the template. Nothing is stored, so a reload starts with an empty room.",
		},
		Code:   []codeSample{{"experiments.go", "From the form to the room", "room"}},
		DocURL: "/docs/realtime", DocLabel: "Realtime",
	},
	{
		Slug: "search", Anchor: "changelog", Kind: "Search and scroll", Demo: "demo-search",
		Title:   "Search as you type",
		Summary: "The framework's own changelog, with live search and pages that load as you scroll.",
		Lede:    "These are the real release notes, read from CHANGELOG.md. Type two letters to search them, or scroll the list and the next page loads when you reach the end.",
		Notes: []string{
			"LiveSearch and InfiniteScroll are patterns in the framework. You give each one a function that returns data and the name of a template.",
			"The search waits 300 milliseconds after your last key, then asks once.",
			"The last row of each page carries the request for the next one. It goes out when the row scrolls into view.",
		},
		Code:   []codeSample{{"main.go", "Both patterns, as this site registers them", "search"}},
		DocURL: "/docs/filters", DocLabel: "Template filters",
	},
	{
		Slug: "uploads", Anchor: "upload", Kind: "File validation", Demo: "demo-uploads",
		Title:   "Hand it a bad file",
		Summary: "The server checks size, extension, and contents before it accepts anything.",
		Lede:    "Try a photo, then rename a program to photo.png and try that. The server reads the start of the file to see what it is, so the name does not fool it. Your file is checked and dropped, never stored.",
		Notes: []string{
			"This page takes PNG, JPG, WebP, text, and PDF files up to 2 MB, one at a time.",
			"A refused file comes back as a 422 with the reasons, and htmx puts them where the result would have gone.",
			"An app that keeps its uploads calls SaveAll on the same result. The framework picks the file name.",
		},
		Code:   []codeSample{{"experiments.go", "The rules and the handler", "upload"}},
		DocURL: "/docs/security", DocLabel: "Security",
	},
	{
		Slug: "steps", Anchor: "waitlist", Kind: "Multi-step form", Demo: "demo-steps",
		Title:   "A form in three steps",
		Summary: "Each step is checked on the server and your answers survive the back button.",
		Lede:    "Fill it in, or try to get past the first step with a bad address. There is no waitlist. The site counts finished forms and keeps none of the answers.",
		Notes: []string{
			"Your answers sit in a session that lives in memory for thirty minutes. Only this form sets a cookie.",
			"The draft saves while you type. Watch the note beside the button.",
			"The last step answers with a redirect header, so the browser moves to a full page.",
		},
		Code: []codeSample{
			{"main.go", "The three steps", "wizard"},
			{"main.go", "The check on step one", "wizard-check"},
		},
		DocURL: "/docs/forms", DocLabel: "Forms and validation",
	},
	{
		Slug: "lens", Anchor: "lens", Kind: "Three.js and typed events", Demo: "demo-lens",
		Title:   "Bend the picture",
		Summary: "Five shader filters over the black hole, driven by settings the server checks.",
		Lede:    "The picture is a Three.js shader. The controls are a plain form that goes to Go, and Go answers with the settings as a browser event the shader listens for.",
		Notes: []string{
			"The server owns the state, so the address in your browser always opens the picture you see.",
			"A value outside the rules gets a 422. Edit the address and try cell=900.",
			"The filters run as a second pass over the finished frame. The new one opens as a circle from the center of the shadow.",
		},
		Code:   []codeSample{{"lens.go", "The settings, the event, and the route", "lens"}},
		DocURL: "/docs/routing#events", DocLabel: "typed events",
	},
}

func setupExperiments(app *hyperchi.HyperChi) error {
	setupDemoRoutes(app)
	setupLens(app)

	app.Get("/experiments", func(c *hyperchi.Context) error {
		return c.View("experiments.tmpl", hyperchi.H{
			"title":       "Experiments | HyperChi",
			"description": "Working HyperChi demos: requests, live metrics, WebSockets, search, uploads, forms, and a shader lab, each with the Go that runs it.",
			"current":     "experiments",
			"head": pageHead{"terminal", 9, "Experiments",
				"Working demos on the real framework. Each one has a page with the Go that runs it, cut from the source of this server."},
			"experiments": experiments,
		})
	})
	for i, e := range experiments {
		data := hyperchi.H{
			"title":       e.Title + " | HyperChi experiments",
			"description": e.Summary,
			"current":     "experiments",
			"exp":         e,
			"next":        experiments[(i+1)%len(experiments)],
			"filters":     lensFilters,
		}
		app.Get(e.URL(), func(c *hyperchi.Context) error {
			lens := defaultLens
			if e.Slug == "lens" { // a shared link carries its settings
				if err := c.Bind(&lens); err != nil {
					return err
				}
			}
			page := hyperchi.H{"lens": lens}
			for key, value := range data {
				page[key] = value
			}
			return c.View("experiment.tmpl", page)
		})
	}
	return nil
}

// pageHead is the band that opens an index page: a filter over the black hole,
// its cell size, and the words on top.
type pageHead struct {
	Filter string
	Cell   int
	Title  string
	Lede   string
}

// activityMessage is the activity room form. Bind reads it and answers 400 for a
// body that is not a readable form.
type activityMessage struct {
	Message string `form:"message"`
}

// setupDemoRoutes registers the endpoints the demos call.
func setupDemoRoutes(app *hyperchi.HyperChi) {
	// snippet: echo
	app.Get("/demo/echo", func(c *hyperchi.Context) error {
		seen := hyperchi.H{
			"method": c.Method(),
			"path":   c.Path(),
			"htmx":   c.IsHTMX(),
			"served": time.Now().Format("15:04:05"),
		}
		if c.Query("format") == "json" {
			return c.JSON(seen)
		}
		seen["target"] = c.HX().Target()
		return c.Fragment("echo-result", seen)
	})
	// end snippet

	// snippet: room
	app.Post("/activity/send", func(c *hyperchi.Context) error {
		in, err := hyperchi.Bind[activityMessage](c)
		if err != nil {
			return err // a malformed form is a 400
		}
		text := []rune(strings.TrimSpace(in.Message))
		if len(text) == 0 {
			return c.NoContent()
		}
		line, err := app.RenderToString("activity-line", hyperchi.H{
			"text": string(text[:min(len(text), 140)]),
			"sent": time.Now().Format("15:04:05"),
		})
		if err != nil {
			return err
		}
		if hub := app.Extensions().GetWebSocketHub(); hub != nil {
			hub.BroadcastSwap("activity", "#activity-log", "beforeend", string(line))
		}
		return c.NoContent()
	})
	// end snippet

	// The file is validated and reported, never stored: this is a public site
	// whose container has a read-only root and no data volume. An app that keeps
	// uploads stores them with res.SaveAll or security.SaveUpload.
	//
	// snippet: upload
	rules := security.DefaultUploadConfig()
	rules.MaxFileSize = 2 * 1024 * 1024
	rules.MaxFiles = 1
	rules.AllowedExtensions = []string{".png", ".jpg", ".jpeg", ".webp", ".txt", ".pdf"}
	rules.RequireAuth = false // a public demo; keep it on in a real app

	app.Post("/upload", func(c *hyperchi.Context) error {
		res := security.NewUploadValidator(rules).ValidateUpload(c.Request())
		if !res.Valid {
			c.Status(http.StatusUnprocessableEntity)
		}
		return c.Fragment("upload-result", hyperchi.H{"upload": res})
	})
	// end snippet
}

// snippet: metrics

// broadcastMetrics sends the strip once a second: requests in the last second,
// the total, and uptime, all from the counter in countMiddleware.
func broadcastMetrics(app *hyperchi.HyperChi) {
	hub := app.Extensions().GetSSEHub()
	last := reqCount.Load()
	for range time.Tick(time.Second) {
		total := reqCount.Load()
		strip, err := app.RenderToString("metrics-strip", hyperchi.H{
			"recent": total - last,
			"total":  total,
			"uptime": time.Since(startTime).Truncate(time.Second).String(),
		})
		if err != nil {
			app.Helpers.Logger.Error("metrics strip: %v", err)
			return
		}
		last = total
		hub.BroadcastSwap("metrics", string(strip))
	}
}

// end snippet

// codeBlock renders source the way the docs do, copy button included.
func codeBlock(code string) template.HTML {
	return withCopyButtons(fmt.Sprintf("<pre><code>%s</code></pre>", template.HTMLEscapeString(code)))
}
