package main

import (
	"slices"

	"github.com/regiellis/hyperchi/hyperchi"
)

const sourceRoot = "https://github.com/regiellis/hyperchi/tree/main/"

// showcase is one entry on /showcase, with its own page at /showcase/{slug}.
// Image is a 16:10 screenshot of the running site or app under
// static/img/showcase/, stored at 1200x750. A production site has URL and Host,
// an app has Source and Run, and an example this server also runs has Live.
type showcase struct {
	Slug    string
	Name    string
	Kind    string
	URL     string
	Host    string
	Live    string
	Source  string
	Run     string
	Image   string
	Alt     string
	Summary string
	Story   []string
	Uses    []use
}

// use is one framework feature and the job it does there.
type use struct{ Call, Job string }

// Page is the entry's own address on this site.
func (s showcase) Page() string { return "/showcase/" + s.Slug }

// showcaseSites lists sites that run on HyperChi in production.
var showcaseSites = []showcase{
	{
		Slug:    "playlogic",
		Name:    "Playlogic",
		Kind:    "Studio site",
		URL:     "https://playlogic.io/",
		Host:    "playlogic.io",
		Image:   "/static/img/showcase/playlogic.webp",
		Alt:     "The Playlogic homepage: GAMES WITH A LITTLE BITE in black on a yellow field, beside a play-button mark",
		Summary: "An independent game studio making small, sharp games you can learn in a minute and keep coming back to.",
		Story: []string{
			"The studio's front page, its games, and its notes. The pages do not change between releases, so the server renders each one once when it starts and then serves the finished HTML.",
			"The one part that takes input is the mailing list form, and it is guarded for that: same-origin only, a small body limit, and a limit on tries per visitor.",
		},
		Uses: []use{
			{"app.PreRender", "Renders every page at startup, the error pages included"},
			{"hyperchi.ProtectForm", "Guards the mailing list form"},
			{"hyperchi.NewRateLimiter", "Limits signups for each visitor"},
		},
	},
	{
		Slug:    "dueling-dice",
		Name:    "Dueling Dice",
		Kind:    "Game site",
		URL:     "https://duelingdice.playlogic.io/",
		Host:    "duelingdice.playlogic.io",
		Image:   "/static/img/showcase/dueling-dice.webp",
		Alt:     "The Dueling Dice homepage: the DUELING DICE title on plum felt, ringed by the rivals' faces",
		Summary: "A dice battler from Playlogic: six dice, three rounds to win, five ways to play, and nine rivals to read. Out now on PC.",
		Story: []string{
			"One page that sells one game. It is the smallest site on this list, and it shows how little HyperChi asks for when that is all you need: Go templates, a folder of static files, and one binary in a container.",
		},
		Uses: []use{
			{"app.LoadTemplates", "Go templates for the page"},
			{"hyperchi.NewStaticHandler", "Serves the art, styles, and scripts with cache headers"},
		},
	},
	{
		Slug:    "final-state",
		Name:    "Final State",
		Kind:    "Game devlog",
		URL:     "https://final-state.playlogic.io/",
		Host:    "final-state.playlogic.io",
		Image:   "/static/img/showcase/final-state.webp",
		Alt:     "The Final State devlog: the FINAL STATE title on cobalt blue, beside the submission clock and a chart of records per day",
		Summary: "The devlog of an Unreal Engine 5.9 game made for the 2026 Epic AI MegaJam by one developer and a team of AI agents, kept from kickoff to submission.",
		Story: []string{
			"A jam log with a lot of entries and not much time to write them. Posts are Markdown files with front matter, and the site loads them as collections it can sort and filter.",
			"The category filters and the pager are ordinary links. With htmx they swap the list in place and update the address, and without it they load the page.",
		},
		Uses: []use{
			{"app.Content", "Markdown collections with front matter"},
			{"c.Fragment", "The filtered log, sent alone to htmx"},
			{"c.Blob", "The sitemap and other generated files"},
		},
	},
	{
		Slug:    "number-rail",
		Name:    "Number Rail",
		Kind:    "Game devlog",
		URL:     "https://number-rail.playlogic.io/",
		Host:    "number-rail.playlogic.io",
		Image:   "/static/img/showcase/number-rail.webp",
		Alt:     "The Number Rail devlog: Ride the NUMBER RAIL in navy on a sunburst of yellow, above a passenger train numbered 22 beside palm trees and a timetable of pages",
		Summary: "I’m building a train game for my three-year-old son. He can practice counting cars and ride a miniature railway through Central Florida.",
		Story: []string{
			"A devlog with a lot of pictures. Templates and images are embedded, so the whole site ships as one file, and every image address carries a hash of its contents so browsers can keep it for a year.",
			"Stations and entries each have their own page, with a feed and a sitemap built from the same data.",
		},
		Uses: []use{
			{"app.LoadTemplatesFS", "Templates embedded in the binary"},
			{"{{asset}}", "Hashed addresses for the art"},
			{"app.OnError", "A missing page in the site's own design"},
		},
	},
	{
		Slug:    "hyperchi",
		Name:    "HyperChi",
		Kind:    "This site",
		URL:     "https://hyperchi.regiellis.com/",
		Host:    "hyperchi.regiellis.com",
		Source:  sourceRoot + "examples/showcase",
		Run:     "cd hyperchi/examples/showcase\ntask run",
		Image:   "/static/img/showcase/hyperchi-docs.webp",
		Alt:     "The HyperChi homepage: Stay close to the web, beside a black hole ringed by a glowing orange disk",
		Summary: "This page, the experiments, and the documentation with its search and llms.txt, all served by one HyperChi app.",
		Story: []string{
			"This site runs on the features it describes, so when the framework breaks, the site shows it. Building it found nine framework bugs, and each fix went into the framework with a test.",
			"The documentation is Markdown, embedded and rendered at startup. The same files feed the pages, the search, and the plain text version for coding assistants.",
		},
		Uses: []use{
			{"app.Extensions", "The live metrics and the WebSocket room"},
			{"patterns", "Live search, infinite scroll, and the three-step form"},
			{"hyperchi.NewEvent", "The settings the filter lab sends to its shader"},
			{"modules/markdown", "The documentation"},
		},
	},
}

// showcaseApps are the example applications in the repository.
var showcaseApps = []showcase{
	{
		Slug:    "dice-arena",
		Name:    "Dice Arena",
		Kind:    "Multiplayer game",
		Source:  sourceRoot + "examples/dice-arena",
		Run:     "cd hyperchi/examples/dice-arena\ngo run .",
		Image:   "/static/img/showcase/dice-arena.webp",
		Alt:     "A Dice Arena table on green felt: six red dice on Mika's turn, with the player list and the table log beside them",
		Summary: "Hot Dice for two to four players in the browser, with a live lobby and room for people to watch.",
		Story: []string{
			"The server rolls the dice and keeps the score. A browser only says what the player wants to do, and every message is checked before the game sees it.",
			"If you drop off the network, your seat waits for you. Reconnect within the grace period and you are back at the table.",
		},
		Uses: []use{
			{"app.WebSocket", "One socket for each player, both ways"},
			{"hyperchi.BindMessage", "Checks every move before the game sees it"},
			{"app.Room", "Sends the new board to the whole table"},
			{"c.SetSignedCookie", "Remembers who you are when you reconnect"},
		},
	},
	{
		Slug:    "driftlamp",
		Name:    "Driftlamp",
		Kind:    "Content site",
		Source:  sourceRoot + "examples/studio",
		Run:     "cd hyperchi/examples/studio\ngo run .",
		Image:   "/static/img/showcase/driftlamp.webp",
		Alt:     "The Driftlamp homepage: The Lamplit Crossing in blackletter over a dark painting of a snowy ferry, lit by the lantern its captain is tending",
		Summary: "The website of an invented three-person game studio, with games, a devlog, a press kit, and careers.",
		Story: []string{
			"Start here for a marketing site. Every page is a Markdown file with front matter, checked against a schema when the server starts, so a missing field stops it there and never reaches a visitor.",
			"The newsletter form writes to SQLite and tells you plainly that no email goes out.",
		},
		Uses: []use{
			{"app.Content.LoadFS", "Embedded Markdown, one schema for each collection"},
			{"app.PreRenderedPage", "Fixed pages with an ETag, rendered once"},
			{"app.ProtectForm", "Guards the newsletter form"},
			{"c.View", "One call for the full devlog and the filtered part"},
		},
	},
	{
		Slug:    "mailgrid",
		Name:    "Mailgrid",
		Kind:    "Internal tool",
		Source:  sourceRoot + "examples/mailgrid",
		Run:     "cd hyperchi/examples/mailgrid\ngo run .",
		Image:   "/static/img/showcase/mailgrid.webp",
		Alt:     "The Mailgrid letter editor: a letter with merge fields on the left and its preview on the right, on kraft paper with an airmail stripe",
		Summary: "A team tool that writes one letter to a list of people and renders a copy for each of them.",
		Story: []string{
			"Import a list from CSV, write a letter with merge fields, and preview it for a real row. A background job then renders every letter into an outbox while the page shows how far it is. Reload, and the progress picks up where it was.",
			"It never sends email. The letters stay in the outbox for you to export.",
		},
		Uses: []use{
			{"modules/gomponents", "Every screen written in Go, with no templates"},
			{"SSE hub", "Progress while the job runs"},
			{"KV sessions", "Team login"},
			{"database", "SQLite for lists, letters, and the outbox"},
		},
	},
	{
		Slug:    "homelab-search",
		Name:    "Homelab Search",
		Kind:    "Search engine",
		Source:  sourceRoot + "examples/homelab-search",
		Run:     "cd hyperchi/examples/homelab-search\nLIBRARY_DIR=./library go run .",
		Image:   "/static/img/showcase/homelab-search.webp",
		Alt:     "Homelab Search with the word backup set large on a ruled line, five entries below it like a printed directory, and file types as thumb tabs on the right edge",
		Summary: "Search over a folder of manuals, notes, and configs on your own network.",
		Story: []string{
			"Point it at a directory and it builds a full-text index in SQLite. Results rank by relevance and update as you type, and the keyboard moves through them.",
			"It only reads. What you type is quoted before it reaches the index, and files open through a root that a crafted path cannot leave.",
		},
		Uses: []use{
			{"database", "SQLite full-text search with no C compiler"},
			{"FileWatcher", "Picks up files as they change"},
			{"SSE hub", "Shows the index catching up"},
			{"modules/markdown", "Previews"},
		},
	},
	{
		Slug:    "veyra-racing",
		Name:    "Veyra Racing",
		Kind:    "Recruitment site",
		Source:  sourceRoot + "examples/veyra-racing",
		Run:     "cd hyperchi/examples/veyra-racing\ngo run .",
		Image:   "/static/img/showcase/veyra-racing.webp",
		Alt:     "The Veyra Racing homepage: 12 jobs on the grid in worn white road paint, beside a yellow race car parked in its grid box, seen from above",
		Summary: "A careers site for an invented Grand Prix team, with job search, applications, and interview booking.",
		Story: []string{
			"The largest example. You can filter the roles and share the link, save a few, apply with a form that keeps what you typed, and book an interview slot that two people cannot both take.",
			"The team is invented and so is the data. Applications live in memory and are gone when the server restarts.",
		},
		Uses: []use{
			{"hyperchi.Bind", "Applications, with an error beside each field"},
			{"c.Page and c.Fragment", "Filters that work with and without htmx"},
			{"hc-persist", "Saved roles, kept in the browser"},
			{"Three.js", "An interactive circuit with a drawing behind it"},
		},
	},
}

// showcasePages are the three integration examples. This server runs them.
var showcasePages = []showcase{
	{
		Slug:    "form-and-field",
		Name:    "Form & Field",
		Kind:    "templ and htmx",
		Live:    "/examples/templ",
		Source:  sourceRoot + "examples/showcase/marketing.templ",
		Image:   "/static/img/showcase/form-and-field.webp",
		Alt:     "The Form and Field homepage: A clearer point of view, in heavy red letters on pink above a row of painted wooden shapes",
		Summary: "An invented design studio, built from typed templ components.",
		Story: []string{
			"Choose a project scope and the estimate changes. The server renders the new figures with the same component that drew the page, so the two cannot drift apart.",
		},
		Uses: []use{
			{"modules/templ", "Typed components, compiled to Go"},
			{"c.RenderWith", "Renders the page, or only the estimate"},
		},
	},
	{
		Slug:    "relay",
		Name:    "Relay",
		Kind:    "Jet and htmx",
		Live:    "/examples/jet",
		Source:  sourceRoot + "examples/showcase/marketing",
		Image:   "/static/img/showcase/relay.webp",
		Alt:     "The Relay homepage: Less chasing. More making. above two printed arms, one blue and one red, holding the same baton",
		Summary: "An invented collaboration product, rendered with Jet templates.",
		Story: []string{
			"Switch the billing period and the prices come back from the server as HTML. The page also works as plain links when scripts are off.",
		},
		Uses: []use{
			{"modules/jet", "Jet v6 templates, loaded at startup"},
			{"c.RenderWith", "The page and the pricing block"},
		},
	},
	{
		Slug:    "outpost",
		Name:    "Outpost",
		Kind:    "Alpine.js and JSON",
		Live:    "/examples/alpine",
		Source:  sourceRoot + "examples/showcase/templates/outpost.tmpl",
		Image:   "/static/img/showcase/outpost.webp",
		Alt:     "The Outpost homepage: Make room for outside, lettered across the sky of a painted mountain range",
		Summary: "An invented outdoor club where Alpine.js filters trips from a Go JSON endpoint.",
		Story: []string{
			"For when you already have Alpine and want to keep it. Go serves the page and a small JSON endpoint, and the browser draws the list.",
		},
		Uses: []use{
			{"c.JSON", "The trip catalog"},
			{"hyperchi.JSONErrors", "Errors on that route are always JSON"},
		},
	},
}

func setupShowcase(app *hyperchi.HyperChi) {
	app.Get("/showcase", func(c *hyperchi.Context) error {
		return c.View("showcase.tmpl", hyperchi.H{
			"title":       "Showcase | Built with HyperChi",
			"description": "Sites running on HyperChi in production, and the example apps you can read and run: a multiplayer game, a studio site, an internal tool, a search engine, and a careers site.",
			"current":     "showcase",
			"head": pageHead{"halftone", 8, "Showcase",
				"Sites that run on HyperChi in production, and complete apps you can read, run, and take apart."},
			"sites": showcaseSites,
			"apps":  showcaseApps,
			"pages": showcasePages,
		})
	})
	all := slices.Concat(showcaseSites, showcaseApps, showcasePages)
	for i, s := range all {
		data := hyperchi.H{
			"title":       s.Name + " | Built with HyperChi",
			"description": s.Summary,
			"current":     "showcase",
			"site":        s,
			"next":        all[(i+1)%len(all)],
		}
		app.Get(s.Page(), func(c *hyperchi.Context) error {
			return c.View("showcase-page.tmpl", data)
		})
	}
}
