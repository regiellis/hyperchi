package main

import (
	"encoding/xml"
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/regiellis/hyperchi/hyperchi"
	"github.com/regiellis/hyperchi/hyperchi/content"
)

type site struct {
	articles []*hyperchi.ContentItem
	mock     *mockService
}
type searchResult struct{ Title, Description, URL, Section string }

func newSite(app *hyperchi.HyperChi) (*site, error) {
	schema := content.NewSchema("journal").Field("title", content.FieldTypeString).Required().Build().Field("description", content.FieldTypeString).Required().Build().Field("category", content.FieldTypeString).Required().Build().Field("image", content.FieldTypeString).Required().Build().Field("alt", content.FieldTypeString).Required().Build().Field("date", content.FieldTypeTime).Required().Build().Field("author", content.FieldTypeString).Required().Build().Field("tag", content.FieldTypeString).Required().Build().Build()
	if err := app.Content.LoadFS(files, "content", hyperchi.WithContentCollection(content.CollectionConfig{Name: "journal", Schema: schema})); err != nil {
		return nil, err
	}
	articles, err := app.Content.Query("journal").OrderBy("date", "desc").All()
	if err != nil {
		return nil, err
	}
	return &site{articles: articles, mock: newMockService()}, nil
}
func (s *site) routes(app *hyperchi.HyperChi) {
	app.Get("/", func(c *hyperchi.Context) error {
		return c.Page("home", hyperchi.H{"Title": "Jobs at a grand prix team", "Description": "Engineering, race crew, manufacturing and logistics jobs at Veyra Racing, a fictional grand prix team.", "Jobs": jobs[:6], "Programmes": filterJobs(func(j job) bool { return j.Level == "Early careers" }), "Posts": s.articles[:3]})
	})
	app.Get("/jobs", s.jobList)
	app.Get("/api/jobs", s.jobList)
	app.Get("/jobs/{slug}", func(c *hyperchi.Context) error {
		j := findJob(c.Param("slug"))
		if j == nil {
			return missing(c)
		}
		related := filterJobs(func(r job) bool { return r.Department == j.Department && r.Slug != j.Slug })
		return c.Page("job-detail", hyperchi.H{"Title": j.Title, "Description": j.Description, "Job": j, "Related": related})
	})
	app.Get("/saved", func(c *hyperchi.Context) error {
		return c.Page("saved", hyperchi.H{"Title": "Saved roles", "Description": "The jobs you kept, stored in this browser only.", "Jobs": jobs})
	})
	app.Get("/departments", func(c *hyperchi.Context) error {
		return c.Page("departments", hyperchi.H{"Title": "Four departments", "Description": "Who does what at Veyra Racing, and which jobs are open in each department."})
	})
	app.Get("/departments/{slug}", func(c *hyperchi.Context) error {
		for _, d := range departments {
			if d.Slug == c.Param("slug") {
				return c.Page("department", hyperchi.H{"Title": d.Title, "Description": d.Description, "Department": d})
			}
		}
		return missing(c)
	})
	for _, p := range pages {
		p.Alt = imageAlt[p.Image]
		app.Get("/"+p.Slug, func(c *hyperchi.Context) error {
			if p.Slug == "terms" {
				return c.Page("demo", p)
			}
			return c.Page("information", p)
		})
	}
	app.Get("/faq", func(c *hyperchi.Context) error {
		return c.Page("faq", hyperchi.H{"Title": "Before you apply", "Description": "Six questions people ask about the jobs, the forms and this demo.", "Questions": questions})
	})
	app.Get("/search", s.search)
	app.Get("/api/search", s.search)
	app.Get("/journal", s.journal)
	app.Get("/api/journal", s.journal)
	app.Get("/journal/{slug}", func(c *hyperchi.Context) error {
		for _, a := range s.articles {
			if a.Slug == c.Param("slug") {
				return c.Page("article", hyperchi.H{"Title": a.Title, "Description": a.Description, "Article": a, "Date": a.Metadata["date"].(time.Time).Format("2 January 2006")})
			}
		}
		return missing(c)
	})
	app.Get("/rss.xml", s.feed)
	app.Get("/system", func(c *hyperchi.Context) error {
		return c.Page("system", hyperchi.H{"Title": "API playground", "Description": "Live endpoints and error states you can trigger from this page."})
	})
	app.Get("/track", func(c *hyperchi.Context) error {
		return c.Page("track-page", hyperchi.H{"Title": "A lap takes three departments", "Description": "An illustrative circuit in three sectors, one for each department that shapes the lap."})
	})
	app.Get("/track/sector/{sector}", func(c *hyperchi.Context) error {
		sector := c.Param("sector")
		details := map[string]hyperchi.H{"engineering": {"Title": "Sector one is won before the car runs", "Description": "Aerodynamics and simulation turn the circuit into questions that can be tested, then compare the answers with track data.", "Department": "engineering"}, "race-team": {"Title": "Sector two belongs to the garage", "Description": "The race crew prepares the setup, checks the pit equipment, and tells the engineers clearly what the car did.", "Department": "race-team"}, "manufacturing": {"Title": "Sector three depends on the parts", "Description": "Machinists and composites technicians turn a design decision into hardware the driver can trust.", "Department": "manufacturing"}}
		d, ok := details[sector]
		if !ok {
			return hyperchi.NotFound("Sector not found.")
		}
		return c.Fragment("sector-detail", d)
	})
	app.Get("/api/availability", s.availability)
	app.Get("/interview/slots", s.availability)
	for _, kind := range []string{"contact", "interview", "alerts"} {
		app.Get("/"+kind, func(c *hyperchi.Context) error { return s.formPage(c, kind) })
		app.Post("/"+kind, func(c *hyperchi.Context) error { return s.submit(c, kind) })
		app.Post("/api/"+kind, func(c *hyperchi.Context) error { return s.submit(c, kind) })
	}
	app.Get("/apply/{slug}", func(c *hyperchi.Context) error { return s.formPage(c, "application") })
	app.Post("/apply", func(c *hyperchi.Context) error { return s.submit(c, "application") })
	app.Post("/api/applications", func(c *hyperchi.Context) error { return s.submit(c, "application") })
	app.Get("/thanks/{kind}", func(c *hyperchi.Context) error {
		kind := c.Param("kind")
		if kind != "application" && kind != "alerts" && kind != "interview" && kind != "contact" {
			return missing(c)
		}
		return c.Page("form-thanks", hyperchi.H{"Title": "Received", "Description": "Your demo submission has been received.", "Kind": kind})
	})
	app.Get("/api/csrf", func(c *hyperchi.Context) error {
		c.SetHeader("Cache-Control", "no-store")
		return c.JSON(hyperchi.H{"token": c.CSRFToken()})
	})
	for from, to := range map[string]string{"/careers": "/jobs", "/newsletter": "/alerts", "/consultation": "/interview", "/about": "/team", "/expertise": "/departments"} {
		app.Get(from, func(c *hyperchi.Context) error { return c.Redirect(to) })
	}
}

type jobView struct {
	Title, Description, Query, Department, Location, Level, Sort string
	Jobs                                                         []job
	Departments                                                  []department
	Locations                                                    []string
	Total, Page, Pages                                           int
	Offset                                                       int `json:"-"`
	PreviousURL, NextURL                                         string
}

func (s *site) jobList(c *hyperchi.Context) error {
	v := jobView{Title: "Open roles", Description: "Every open job at Veyra Racing. Filter by department, location or level, and share the address to share the result.", Query: strings.TrimSpace(c.Query("q")), Department: c.Query("department"), Location: c.Query("location"), Level: c.Query("level"), Sort: c.QueryDefault("sort", "featured"), Page: c.QueryInt("page", 1), Departments: departments, Locations: []string{"Munich, Germany", "Hinwil, Switzerland", "Trackside, worldwide"}, Jobs: []job{}}
	if v.Page < 1 || v.Page > 10000 {
		return hyperchi.BadRequest("Choose a valid page number.")
	}
	for _, j := range jobs {
		if v.Department != "" && j.Department != v.Department {
			continue
		}
		if v.Location != "" && j.Location != v.Location {
			continue
		}
		if v.Level != "" && j.Level != v.Level {
			continue
		}
		if !matches(v.Query, jobSearchText(j)) {
			continue
		}
		v.Jobs = append(v.Jobs, j)
	}
	switch v.Sort {
	case "featured":
	case "title":
		sort.Slice(v.Jobs, func(i, j int) bool { return v.Jobs[i].Title < v.Jobs[j].Title })
	default:
		return hyperchi.BadRequest("Choose a valid sort order.")
	}
	const size = 6
	v.Total = len(v.Jobs)
	v.Pages = max(1, (v.Total+size-1)/size)
	if v.Page > v.Pages {
		if strings.HasPrefix(c.Path(), "/api/") {
			return c.Status(404).JSON(hyperchi.H{"error": "Page not found"})
		}
		return missing(c)
	}
	start := (v.Page - 1) * size
	v.Offset = start
	v.Jobs = v.Jobs[min(start, v.Total):min(start+size, v.Total)]
	pageURL := func(p int) string {
		q := url.Values{"page": {strconv.Itoa(p)}, "sort": {v.Sort}}
		for k, value := range map[string]string{"q": v.Query, "department": v.Department, "location": v.Location, "level": v.Level} {
			if value != "" {
				q.Set(k, value)
			}
		}
		return "/jobs?" + q.Encode()
	}
	if v.Page > 1 {
		v.PreviousURL = pageURL(v.Page - 1)
	}
	if v.Page < v.Pages {
		v.NextURL = pageURL(v.Page + 1)
	}
	c.SetHeader("Vary", "HX-Request")
	if c.Path() == "/api/jobs" {
		return c.JSON(v)
	}
	if c.IsHTMX() {
		return c.Fragment("job-results", v)
	}
	return c.Page("jobs", v)
}
func jobSearchText(j job) string {
	return strings.Join([]string{
		j.Title, j.Description, departmentName(j.Department), j.Location,
		strings.Join(j.Overview, " "), strings.Join(j.Responsibilities, " "),
		strings.Join(j.Requirements, " "), strings.Join(j.Desirable, " "),
	}, " ")
}

func matches(q, text string) bool {
	text = strings.ToLower(text)
	for _, word := range strings.Fields(strings.ToLower(q)) {
		if !strings.Contains(text, word) {
			return false
		}
	}
	return true
}
func (s *site) search(c *hyperchi.Context) error {
	q := strings.TrimSpace(c.Query("q"))
	section := c.Query("section")
	results := []searchResult{}
	if q != "" {
		if section == "" || section == "jobs" {
			for _, j := range jobs {
				if matches(q, jobSearchText(j)) {
					results = append(results, searchResult{j.Title, j.Description, "/jobs/" + j.Slug, "Open role · " + j.Location})
				}
			}
		}
		if section == "" || section == "journal" {
			for _, a := range s.articles {
				if matches(q, a.Title+" "+a.Content) {
					results = append(results, searchResult{a.Title, a.Description, "/journal/" + a.Slug, "Journal"})
				}
			}
		}
		if section == "" || section == "team" {
			for _, p := range pages {
				if matches(q, p.Title+" "+p.Description) {
					results = append(results, searchResult{p.Title, p.Description, "/" + p.Slug, "The team"})
				}
			}
		}
	}
	data := hyperchi.H{"Title": "Search", "Description": "Look through open roles, team pages and journal stories.", "Query": q, "Results": results, "Count": len(results)}
	c.SetHeader("Vary", "HX-Request")
	if c.Path() == "/api/search" {
		return c.JSON(data)
	}
	if c.IsHTMX() {
		return c.Fragment("search-results", data)
	}
	return c.Page("search", data)
}
func (s *site) journal(c *hyperchi.Context) error {
	tag := c.Query("tag")
	items := []*hyperchi.ContentItem{}
	for _, a := range s.articles {
		if tag == "" || a.Metadata["tag"] == tag {
			items = append(items, a)
		}
	}
	data := hyperchi.H{"Title": "Journal", "Description": "Short pieces on how the work gets done, from the wind tunnel to the freight apron.", "Posts": items, "Tag": tag}
	if c.Path() == "/api/journal" {
		return c.JSON(data)
	}
	if c.IsHTMX() {
		return c.Fragment("journal-results", data)
	}
	return c.Page("journal", data)
}
func (s *site) feed(c *hyperchi.Context) error {
	type item struct {
		Title       string `xml:"title"`
		Description string `xml:"description"`
		Link        string `xml:"link"`
		Date        string `xml:"pubDate"`
	}
	type channel struct {
		Title       string `xml:"title"`
		Link        string `xml:"link"`
		Description string `xml:"description"`
		Items       []item `xml:"item"`
	}
	scheme := "http"
	if c.Request().TLS != nil {
		scheme = "https"
	}
	origin := scheme + "://" + c.Request().Host
	ch := channel{Title: "Veyra Racing journal", Link: origin + "/journal", Description: "How the work gets done at a fictional grand prix team"}
	for _, a := range s.articles {
		ch.Items = append(ch.Items, item{a.Title, a.Description, origin + "/journal/" + a.Slug, a.Metadata["date"].(time.Time).Format(time.RFC1123Z)})
	}
	data := struct {
		XMLName xml.Name `xml:"rss"`
		Version string   `xml:"version,attr"`
		Channel channel  `xml:"channel"`
	}{Version: "2.0", Channel: ch}
	b, err := xml.MarshalIndent(data, "", "  ")
	if err != nil {
		return fmt.Errorf("encode feed: %w", err)
	}
	return c.Blob("application/rss+xml; charset=utf-8", append([]byte(xml.Header), b...))
}
