package main

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/regiellis/hyperchi/hyperchi"
)

func csrf(t *testing.T, app *hyperchi.HyperChi) (string, *http.Cookie) {
	t.Helper()
	rec := request(app, "/contact")
	matches := regexp.MustCompile(`name="csrf_token" value="([^"]+)"`).FindStringSubmatch(rec.Body.String())
	if len(matches) != 2 {
		t.Fatalf("missing csrf token: %s", rec.Body.String())
	}
	for _, cookie := range rec.Result().Cookies() {
		if cookie.Name == "csrf_token" {
			return matches[1], cookie
		}
	}
	t.Fatal("missing csrf cookie")
	return "", nil
}
func validForm() demoForm {
	return demoForm{FirstName: "Demo", LastName: "Visitor", Email: "demo@example.com", Area: "engineering", Message: "I have experience in aerodynamics and simulation.", Consent: "yes"}
}
func postJSON(app *hyperchi.HyperChi, path string, in demoForm, token string, cookie *http.Cookie) *httptest.ResponseRecorder {
	body, _ := json.Marshal(in)
	req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("X-CSRF-Token", token)
	if cookie != nil {
		req.AddCookie(cookie)
	}
	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, req)
	return rec
}
func TestMockForms(t *testing.T) {
	app := testApp(t)
	token, cookie := csrf(t, app)
	cases := []struct {
		name, path string
		input      demoForm
		want       int
	}{
		{"contact accepts", "/api/contact", validForm(), 201},
		{"validation fails", "/api/contact", demoForm{}, 422},
		{"alerts accepts", "/api/alerts", validForm(), 201},
		{"alerts duplicate", "/api/alerts", validForm(), 409},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			rec := postJSON(app, tt.path, tt.input, token, cookie)
			if rec.Code != tt.want {
				t.Fatalf("got %d want %d: %s", rec.Code, tt.want, rec.Body.String())
			}
		})
	}
	in := validForm()
	in.Scenario = "unavailable"
	rec := postJSON(app, "/api/contact", in, token, cookie)
	if rec.Code != 503 {
		t.Fatalf("service failure = %d: %s", rec.Code, rec.Body.String())
	}
	rec = postJSON(app, "/api/contact", validForm(), "", nil)
	if rec.Code != 403 {
		t.Fatalf("missing csrf = %d", rec.Code)
	}
	rec = postJSON(app, "/api/contact", demoForm{Message: strings.Repeat("x", 20<<10)}, token, cookie)
	if rec.Code != 413 {
		t.Fatalf("oversized body = %d: %s", rec.Code, rec.Body.String())
	}
	body := `{"firstName":"Demo"}`
	req := httptest.NewRequest("POST", "/api/contact", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", "https://outside.example")
	req.Header.Set("X-CSRF-Token", token)
	req.AddCookie(cookie)
	rec = httptest.NewRecorder()
	app.ServeHTTP(rec, req)
	if rec.Code != 403 {
		t.Fatalf("foreign origin = %d", rec.Code)
	}
}
func TestInterviewRace(t *testing.T) {
	app := testApp(t)
	token, cookie := csrf(t, app)
	in := validForm()
	in.Mode = "video"
	in.Slot = availableSlots("video")[0].ID
	statuses := make(chan int, 2)
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); statuses <- postJSON(app, "/api/interview", in, token, cookie).Code }()
	}
	wg.Wait()
	close(statuses)
	counts := map[int]int{}
	for status := range statuses {
		counts[status]++
	}
	if counts[201] != 1 || counts[409] != 1 {
		t.Fatalf("booking race: %v", counts)
	}
	rec := request(app, "/api/availability?mode=video")
	var data struct{ Slots []slot }
	if err := json.Unmarshal(rec.Body.Bytes(), &data); err != nil {
		t.Fatal(err)
	}
	if len(data.Slots) == 0 || data.Slots[0].Available {
		t.Fatal("booked slot still available")
	}
	in.Slot = "invented-slot"
	if rec := postJSON(app, "/api/interview", in, token, cookie); rec.Code != 422 {
		t.Fatalf("unknown slot = %d", rec.Code)
	}
	fresh := testApp(t)
	freshToken, freshCookie := csrf(t, fresh)
	in.Slot = availableSlots("video")[0].ID
	if rec := postJSON(fresh, "/api/interview", in, freshToken, freshCookie); rec.Code != 201 {
		t.Fatal("mock state leaked between app instances")
	}
}
func TestHTMLFormFallback(t *testing.T) {
	app := testApp(t)
	token, cookie := csrf(t, app)
	values := url.Values{"csrf_token": {token}, "firstName": {"Demo"}, "lastName": {"Visitor"}, "email": {"fallback@example.com"}, "area": {"all"}, "consent": {"yes"}}
	req := httptest.NewRequest("POST", "/alerts", strings.NewReader(values.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(cookie)
	rec := httptest.NewRecorder()
	app.ServeHTTP(rec, req)
	if rec.Code != 303 || rec.Header().Get("Location") != "/thanks/alerts" {
		t.Fatalf("fallback = %d: %s", rec.Code, rec.Body.String())
	}
	values.Set("email", "<script>alert(1)</script>")
	req = httptest.NewRequest("POST", "/alerts", strings.NewReader(values.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("HX-Request", "true")
	req.AddCookie(cookie)
	rec = httptest.NewRecorder()
	app.ServeHTTP(rec, req)
	body := rec.Body.String()
	if rec.Code != 422 || strings.Contains(body, "<!doctype") || strings.Contains(body, "<script>") || !strings.Contains(body, "aria-invalid") {
		t.Fatalf("invalid fragment = %d: %s", rec.Code, body)
	}
}
func TestContentAndFragments(t *testing.T) {
	app := testApp(t)
	cases := []struct{ name, path, want string }{
		{"search roles", "/search?q=aerodynamics", "Senior Aerodynamics Engineer"},
		{"filtered roles", "/jobs?department=race-team", "Race Mechanic"},
		{"job pagination", "/jobs?page=2", "PAGE 2 OF 2"},
		{"tag archive", "/journal?tag=engineering", "From simulation to circuit"},
		{"empty filter", "/jobs?q=nothing-matches", "No roles match"},
	}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest("GET", tt.path, nil)
			req.Header.Set("HX-Request", "true")
			rec := httptest.NewRecorder()
			app.ServeHTTP(rec, req)
			if rec.Code != 200 || !strings.Contains(rec.Body.String(), tt.want) || strings.Contains(rec.Body.String(), "<!doctype") {
				t.Fatalf("bad fragment: %d %s", rec.Code, rec.Body.String())
			}
		})
	}
	rec := request(app, "/api/jobs?page=2")
	var data struct {
		Total, Pages, Page int
		Jobs               []job
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &data); err != nil {
		t.Fatal(err)
	}
	if data.Total != 12 || data.Pages != 2 || data.Page != 2 || len(data.Jobs) != 6 {
		t.Fatalf("bad JSON page: %+v", data)
	}
	rec = request(app, "/rss.xml")
	var feed struct {
		Channel struct {
			Items []struct{ Title string } `xml:"item"`
		} `xml:"channel"`
	}
	if err := xml.Unmarshal(rec.Body.Bytes(), &feed); err != nil {
		t.Fatal(err)
	}
	if len(feed.Channel.Items) != 6 {
		t.Fatalf("feed items %d", len(feed.Channel.Items))
	}
	if rec := request(app, "/api/availability?mode=unknown"); rec.Code != 400 {
		t.Fatalf("unknown mode = %d", rec.Code)
	}
}

func TestApplications(t *testing.T) {
	app := testApp(t)
	token, cookie := csrf(t, app)
	in := validForm()
	in.Role = "senior-aerodynamics-engineer"
	statuses := make(chan int, 2)
	var wg sync.WaitGroup
	for range 2 {
		wg.Go(func() { statuses <- postJSON(app, "/api/applications", in, token, cookie).Code })
	}
	wg.Wait()
	close(statuses)
	counts := map[int]int{}
	for status := range statuses {
		counts[status]++
	}
	if counts[201] != 1 || counts[409] != 1 {
		t.Fatalf("duplicate application race: %v", counts)
	}
	in.Role = "vehicle-dynamics-engineer"
	if rec := postJSON(app, "/api/applications", in, token, cookie); rec.Code != 201 {
		t.Fatalf("different role: %d %s", rec.Code, rec.Body.String())
	}
	in.Role = "not-a-role"
	if rec := postJSON(app, "/api/applications", in, token, cookie); rec.Code != 422 {
		t.Fatalf("invalid role: %d", rec.Code)
	}
	in.Role = "race-mechanic"
	in.Portfolio = "not-a-url"
	if rec := postJSON(app, "/api/applications", in, token, cookie); rec.Code != 422 || !strings.Contains(rec.Body.String(), "portfolio") {
		t.Fatalf("invalid portfolio: %d %s", rec.Code, rec.Body.String())
	}
}

func TestJobFilters(t *testing.T) {
	app := testApp(t)
	for _, tt := range []struct {
		query string
		total int
	}{
		{"department=engineering", 4},
		{"department=race-team&location=" + url.QueryEscape("Trackside, worldwide"), 3},
		{"level=" + url.QueryEscape("Early careers"), 2},
		{"q=senior+aerodynamics", 1},
		{"q=no-such-role", 0},
	} {
		rec := request(app, "/api/jobs?"+tt.query)
		var got jobView
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		if rec.Code != 200 || got.Total != tt.total {
			t.Errorf("%s: status %d total %d", tt.query, rec.Code, got.Total)
		}
	}
	for _, tt := range []struct {
		query  string
		status int
	}{{"page=0", 400}, {"page=3", 404}, {"sort=invalid", 400}} {
		if rec := request(app, "/api/jobs?"+tt.query); rec.Code != tt.status {
			t.Errorf("%s: status %d", tt.query, rec.Code)
		}
	}
}
