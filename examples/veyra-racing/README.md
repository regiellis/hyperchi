# Veyra Racing: a HyperChi recruitment showcase

Veyra Racing is an invented grand prix team. Its recruitment site demonstrates a complete
HyperChi application: detailed vacancies, reactive saved roles, live filters, search,
validated applications, recruiter bookings, Markdown stories, and an interactive circuit.

The design is the starting grid seen from above: dark tarmac, white road paint, one yellow, and
matte black. Roles on the home page sit in staggered grid boxes (P1, P2, P3), `/jobs` is an entry
list in full-width rows, and pages meant for reading (roles, articles, forms, answers) are white
documents laid on the tarmac. The one page animation is the car rolling into its grid box on the
home page. It does not run when the visitor asks for reduced motion.

The **Built with HyperChi** page at `/terms` maps eight
framework capabilities to working examples, includes live search, and links to the official
documentation and source. `/system` remains the API and error-state playground.

## Requirements and standalone use

- Go 1.26 or newer and this repository checkout to run or compile the source.
- Run commands below from `examples/veyra-racing`.
- Go downloads module dependencies on the first run unless they are already cached.
- No `.env` file, API key, database, ComfyUI service, or frontend build is needed.

This example has its own `go.mod`, with `replace github.com/regiellis/hyperchi => ../..`
so it uses the framework in this checkout. Copying only this directory elsewhere is not
sufficient to compile it: keep the checkout layout or update that replacement to point to
an available HyperChi checkout. It does not silently depend on a published release matching
this development version.

A compiled executable is self-contained at runtime: templates, Markdown, fonts, images,
and JavaScript are embedded. It can start from an empty directory without the source tree.
To package it, run `go build -o /your/output/path/veyra-racing .` from this directory.
Build for the target operating system and architecture when distributing an executable.
The only writable state is process memory and the visitor's browser storage; restarting
clears mock submissions and reservations. No Taskfile is required to launch it.

## Run

```sh
HOST=0.0.0.0 PORT=18097 go run .
```

Open `http://<server-lan-ip>:18097` from another machine. The default host is `0.0.0.0`.
Use development mode for the HTTP LAN preview; production uses Secure CSRF cookies and
expects HTTPS. Templates, Markdown, fonts, images, and browser scripts are embedded.

No Node, npm, Astro, Tailwind, frontend build, or database is required. Three.js is vendored
as native browser modules. The hero animation is CSS; the optional circuit uses Three.js.

```sh
go test -race ./...
go vet ./...
```

## Working features

| Route | Interaction | Framework feature |
| --- | --- | --- |
| `/jobs` | 12 roles, keyword/department/location/level filters, sorting, pagination, bookmarkable URLs | Go query handlers, `c.Page` / `c.Fragment`, htmx history and request cancellation |
| `/jobs/{slug}` | Role detail, responsibilities, requirements, related opportunities | Shared templates and typed Go fixtures |
| `/saved` | Save, remove, and clear roles across page visits | `hc-data`, `hc-on`, `hc-show`, `hc-text`, `hc-bind`, `hc-persist` |
| `/apply/{slug}` | Application, optional portfolio, retained input, validation, duplicate prevention, receipt | `Bind[T]`, field errors, CSRF, 422/409 fragments |
| `/interview` | Video/phone-dependent slots and atomic mock reservations | Server-rendered fragments, concurrency-safe service, stale-slot conflict handling |
| `/alerts` | Department preference and duplicate email detection | Shared HTML/JSON handler, mock subscription service |
| `/contact` | Validated recruiter enquiry | Progressive enhancement and POST/redirect/GET |
| `/search` and navigation search | Debounced cross-content search, scoped search, keyboard result navigation, Ctrl/Cmd+K | Reactive directives, fragments, native dialog focus management |
| `/journal` | Category filtering, six articles, dates and authors | Schema-validated Markdown collection, `Content.Query().OrderBy` |
| `/rss.xml` | Team-story feed | Go XML encoding and `c.Blob` |
| `/track` and homepage | Interactive illustrative circuit, lap pause, top view, department selection | Local Three.js module plus Go sector fragments |
| `/system` | Inspect live endpoints and trigger recoverable service outage | Explicit 503 mock scenario with retained form data |

Navigation includes a desktop mega menu and a mobile menu. Pages work with ordinary links;
search, filters, and forms work without JavaScript. Saved roles require browser storage.
The circuit retains an SVG fallback if WebGL is unavailable, stops animation when offscreen
or hidden, and respects reduced-motion preferences. No remote assets load in the browser.

## Mock API

GET endpoints:

- `/api/jobs?q=&department=&location=&level=&sort=featured&page=1`: paginated roles; six per page.
  `sort` accepts `featured` or `title`; levels are `Experienced` and `Early careers`.
- `/api/search?q=&section=`: search jobs, journal, or team pages.
- `/api/journal?tag=`: filtered content collection.
- `/api/availability?mode=video`: current slots; mode accepts `video` or `phone`.
- `/api/csrf`: token for same-origin JSON clients; retain its matching cookie.

POST `/api/applications`, `/api/contact`, `/api/interview`, or `/api/alerts` with JSON,
the CSRF cookie, and `X-CSRF-Token`. HTML forms use the same service with hidden tokens.

```json
{
  "role": "senior-aerodynamics-engineer",
  "firstName": "Demo",
  "lastName": "Applicant",
  "email": "demo@example.com",
  "area": "engineering",
  "message": "My experience in simulation would contribute to the engineering team.",
  "portfolio": "https://example.com/portfolio",
  "consent": "yes"
}
```

`role` is required for applications; `portfolio` and `phone` are optional. Department `area`
accepts `engineering`, `race-team`, `manufacturing`, `operations`, or `all`. Applications
use the selected role's department. All forms require names, email, and consent; all except
alerts require a message of at least 20 characters. Interviews also require `mode` and a
current `slot` ID from availability. `scenario: "unavailable"` explicitly exercises a 503.

Successful JSON writes return 201 with a mock reference. Invalid input returns 422;
duplicate applications/alerts and booked slots return 409. Missing CSRF and cross-origin
writes return 403; request bodies over 16 KiB return 413. Ordinary HTML POSTs redirect to
`/thanks/{kind}`; enhanced forms return a success fragment.

Records are protected by a mutex, capped at 1,000, and reset on server restart. No email,
real application, or real appointment is created. Please use fictional contact details.
This is intentionally a process-local mock, not a persistent recruitment database.

## Files and assets

- `main.go`: configuration, embedded assets, middleware, template setup.
- `site.go`: routes, filters, search, Markdown collection, RSS.
- `content.go`: departments, informational pages, FAQs.
- `jobs.go`: 12 detailed role fixtures, including responsibilities, skills, working patterns, and first-90-day expectations.
- `mock.go`: shared form validation and in-memory service.
- `templates/`: server pages and reusable HTML fragments.
- `static/site.css`: colour and type tokens, layouts, the hero animation. Plain CSS, served as is.
- `static/fonts/`, `static/images/`: self-hosted fonts and WebP photographs, each with a 900 px version where it is shown large.
- `static/js/site.js`: HyperChi component state, the current-page mark in the header, and form feedback.
- `static/js/track.js`: optional Three.js circuit enhancement.

Sofia Sans Extra Condensed (lettering, roman and italic) and Sofia Sans (text) are self-hosted
under the SIL Open Font License (`static/fonts/OFL-SofiaSans.txt`). Three.js includes its MIT
license in `static/js/three/LICENSE`. The Veyra mark, a yellow plate with a V in an open grid box,
is an original SVG at `static/veyra-mark.svg` and `static/favicon.svg`.

Every photograph is generated, and shows no real person, place, team, or brand. The hero was made
with Nano Banana Pro through Comfy Cloud, then split into an empty grid box and a transparent car
layer so the car can move. The other 19 were made with Qwen Image 2.1 Turbo running locally in
ComfyUI. `image-provenance.json` records each prompt, seed, and edit.

The tarmac behind the pages (`tarmac.webp`) is a seamless tile cut from the hero photograph.
Painted lettering is live text under a CSS mask (`paint.webp`), so it stays selectable and is read
normally by assistive technology.

Alt text lives in `imageAlt` in `content.go` for roles, departments, and pages, and in the front
matter for journal stories. A test fails if a role, department, or page uses a picture without it.
