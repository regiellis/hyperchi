package main

import "github.com/regiellis/hyperchi/hyperchi"

// tool is one program that ships with HyperChi, with a page at /tools/{slug}.
type tool struct {
	Slug    string
	Name    string
	Command string
	Summary string
	Story   []string
	Image   string
	Alt     string
	Steps   []toolStep
	Facts   []use
	Source  string
	More    string
	MoreURL string
}

type toolStep struct{ Command, Does string }

// URL is the tool's page.
func (t tool) URL() string { return "/tools/" + t.Slug }

var tools = []tool{
	{
		Slug: "cli", Name: "The hyperchi command", Command: "hyperchi new",
		Summary: "Starts a project, runs it while you work, and builds the binary you ship.",
		Story: []string{
			"One program covers the day. It writes a project you can read in one sitting: a main.go, a folder of templates, one CSS file, and a guide that tells coding agents which framework call does which job.",
			"It is a separate module from the framework, so your app never downloads what the command needs.",
		},
		Steps: []toolStep{
			{"go install github.com/regiellis/hyperchi/cmd/hyperchi@latest", "Installs it. You need Go 1.26 or newer."},
			{"hyperchi new shop", "Writes a full project with htmx, plain CSS, and Vite for the scripts."},
			{"hyperchi new shop --template site", "Writes a smaller one with Go templates and static files, no Vite."},
			{"hyperchi dev", "Runs Go and Vite together."},
			{"hyperchi build", "Builds the frontend and the binary into bin/app."},
			{"hyperchi deploy init", "Writes a Dockerfile and a compose file to start from."},
		},
		Facts: []use{
			{"--tailwind", "Adds Tailwind v4. Projects are plain CSS without it."},
			{"--strict-csp", "Writes a project with external scripts and a strict production policy."},
			{"hyperchi env list", "Prints variable names. Values stay hidden until you ask for one."},
		},
		Source: sourceRoot + "cmd/hyperchi", More: "Getting started", MoreURL: "/docs",
	},
	{
		Slug: "studio", Name: "Studio", Command: "hyperchi studio",
		Summary: "A design canvas over your running app. What you change is written to your own files.",
		Story: []string{
			"Studio opens your app at desktop, tablet, and phone widths on one canvas. Select a layer to change its spacing, color, and type, or drag it somewhere else. Each edit rewrites one line of your CSS or moves one block of your template, and leaves the rest of the file as you wrote it.",
			"There is a prompt under the canvas too. It hands the page and the layer you selected to Claude Code or Codex, running through the login you already have.",
		},
		Image: "/static/img/studio.webp",
		Alt:   "HyperChi Studio with the Driftlamp example open: the layer tree on the left, desktop and phone frames of its night painting on the canvas with a heading selected, and its settings on the right",
		Steps: []toolStep{
			{"HYPERCHI_STUDIO=1 task dev", "Runs your app and marks each element with the template line that wrote it."},
			{"hyperchi studio", "Opens the canvas in front of it. Run this in a second terminal."},
			{"hyperchi studio --share", "Lets you send a picture of a frame to another device on your network for ten minutes."},
		},
		Facts: []use{
			{"Styles", "Your CSS custom properties, shown as colors, type, and corners you can edit"},
			{"Issues", "Overflow, clipped text, low contrast, small touch targets, and broken images"},
			{"Undo", "Steps back through the last 200 edits made on the canvas"},
			{"Development only", "The markers are never written in production"},
		},
		Source: sourceRoot + "cmd/hyperchi/internal/studio", More: "The Studio guide", MoreURL: "https://github.com/regiellis/hyperchi/blob/main/docs/STUDIO.md",
	},
	{
		Slug: "csp-check", Name: "CSP check", Command: "hyperchi csp check",
		Summary: "Finds the markup a strict content policy will block, before production does.",
		Story: []string{
			"An inline script works on your machine and goes quiet in production, because development sends no content policy. This reads your templates and lists each spot with its file and line.",
			"It exits with an error when it finds something, so it can sit in your build.",
		},
		Steps: []toolStep{
			{"hyperchi csp check", "Reads the templates folder of the project you are in."},
			{"hyperchi csp check web/views", "Reads another folder."},
			{"hyperchi new shop --strict-csp", "Starts a project that already passes."},
		},
		Facts: []use{
			{"<script>", "Code written in the page. Move it to a file."},
			{"onclick", "Handlers written as attributes, every one that starts with on"},
			{"hc-data", "Directive expressions, which need eval. A strict project does without them."},
		},
		Source: sourceRoot + "cmd/hyperchi", More: "Security", MoreURL: "/docs/security",
	},
	{
		Slug: "agent-eval", Name: "Agent eval", Command: "task eval:agents",
		Summary: "Checks that coding agents write HyperChi and do not fall back to plain net/http.",
		Story: []string{
			"Every project the command writes includes a guide for coding agents. This is how we know the guide works. It starts a fresh project, gives an agent a task in ordinary words, and reads the Go it writes.",
			"A task passes when the project builds, vets clean, and has no fallbacks: no hand-written JSON encoders, no raw handlers, no inline scripts. Each result below is a single run of each task, so read it as a check and not a benchmark.",
		},
		Steps: []toolStep{
			{"task eval:agents", "Runs all five tasks. This spends model usage on your account."},
			{"task eval:agents ONLY=4-live-chat", "Runs one."},
			{"task eval:grade DIR=path/to/project", "Grades a project you already have, with no agent."},
		},
		Facts: []use{
			{"2026-11-19", "2 of 2 tasks passed, after new projects moved to plain CSS"},
			{"2026-11-07", "5 of 5, after the guide gained its section on browser code"},
			{"2026-10-27", "4 of 4, after the request helpers grew"},
			{"2026-10-05", "4 of 4 with the guide, and 4 of 4 without it"},
		},
		Source: sourceRoot + "evals/agentidioms", More: "Every recorded run", MoreURL: "https://github.com/regiellis/hyperchi/blob/main/evals/agentidioms/RESULTS.md",
	},
}

func setupTools(app *hyperchi.HyperChi) {
	app.Get("/tools", func(c *hyperchi.Context) error {
		return c.View("tools.tmpl", hyperchi.H{
			"title":       "Tools | HyperChi",
			"description": "The programs that ship with HyperChi: the project command, the Studio design canvas, a content policy check, and an eval for coding agents.",
			"current":     "tools",
			"head": pageHead{"contour", 9, "Tools",
				"The programs that come with the framework, for starting a project, designing it, checking it, and shipping it."},
			"tools": tools,
		})
	})
	for i, t := range tools {
		data := hyperchi.H{
			"title":       t.Name + " | HyperChi tools",
			"description": t.Summary,
			"current":     "tools",
			"tool":        t,
			"next":        tools[(i+1)%len(tools)],
		}
		app.Get(t.URL(), func(c *hyperchi.Context) error {
			return c.View("tool.tmpl", data)
		})
	}
}
