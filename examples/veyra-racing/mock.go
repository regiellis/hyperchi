package main

import (
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/regiellis/hyperchi/hyperchi"
)

// mockService is deliberately process-local. Replace these methods with a
// database or upstream client without changing the routes or templates.
// It retains at most 1000 records and never sends email or books a real visit.
type mockService struct {
	mu           sync.Mutex
	submissions  map[string]demoForm
	subscribers  map[string]demoForm
	booked       map[string]bool
	applications map[string]bool
	next         int
}

func newMockService() *mockService {
	return &mockService{submissions: map[string]demoForm{}, subscribers: map[string]demoForm{}, booked: map[string]bool{}, applications: map[string]bool{}}
}

type demoForm struct {
	Role      string `form:"role" json:"role" validate:"max=100"`
	Portfolio string `form:"portfolio" json:"portfolio" validate:"url,max=500"`
	FirstName string `form:"firstName" json:"firstName" validate:"required,max=80"`
	LastName  string `form:"lastName" json:"lastName" validate:"required,max=80"`
	Email     string `form:"email" json:"email" validate:"required,email,max=254"`
	Phone     string `form:"phone" json:"phone" validate:"max=40"`
	Area      string `form:"area" json:"area" validate:"required,oneof=engineering race-team manufacturing operations all"`
	Message   string `form:"message" json:"message" validate:"max=4000"`
	Mode      string `form:"mode" json:"mode" validate:"oneof=video phone"`
	Slot      string `form:"slot" json:"slot" validate:"max=100"`
	Consent   string `form:"consent" json:"consent" validate:"required,oneof=yes"`
	Website   string `form:"website" json:"website" validate:"max=200"`
	// An explicit test scenario, exercised by /system. Not a hidden email rule.
	Scenario string `form:"scenario" json:"scenario" validate:"oneof=unavailable"`
}

type formView struct {
	Title, Description, Kind string
	Form                     demoForm
	Errors                   map[string]string
	Notice                   string
	Slots                    []slot
	Job                      *job
	Action                   string
}

func formData(kind string) formView {
	titles := map[string]string{"contact": "Talk to the recruitment team.", "interview": "Make time for your next step.", "alerts": "Your next opportunity. In focus.", "application": "Put your experience on the grid."}
	descriptions := map[string]string{"contact": "Ask about a role, a discipline, or the application process.", "interview": "Choose a format and a time for an introductory recruiter conversation.", "alerts": "Choose your discipline and hear about relevant opportunities.", "application": "Tell us what you can bring to the team."}
	action := "/" + kind
	if kind == "application" {
		action = "/apply"
	}
	return formView{Title: titles[kind], Description: descriptions[kind], Kind: kind, Action: action, Form: demoForm{Area: "all", Mode: "video"}, Errors: map[string]string{}}
}

func (s *site) formPage(c *hyperchi.Context, kind string) error {
	data := formData(kind)
	if kind == "application" {
		data.Job = findJob(c.Param("slug"))
		if data.Job == nil {
			return missing(c)
		}
		data.Form.Role = data.Job.Slug
		data.Form.Area = data.Job.Department
	}
	data.Slots = s.mock.slots("video")
	c.SetHeader("Cache-Control", "no-store")
	return c.Page("form-page", data)
}

func (s *site) submit(c *hyperchi.Context, kind string) error {
	c.SetHeader("Cache-Control", "no-store")
	in, err := hyperchi.Bind[demoForm](c)
	data := formData(kind)
	data.Form = in
	if kind == "application" {
		data.Job = findJob(in.Role)
		if data.Job == nil {
			if strings.HasPrefix(c.Path(), "/api/") {
				return c.Status(422).JSON(hyperchi.H{"ok": false, "errors": map[string]string{"role": "Choose an open role."}})
			}
			return hyperchi.BadRequest("Choose an open role.")
		}
		in.Area = data.Job.Department
		data.Form.Area = in.Area
	}
	data.Errors = map[string]string{}
	if err != nil {
		fields := hyperchi.FieldErrors(err)
		if fields == nil {
			return err
		}
		messages := map[string]string{"portfolio": "Enter a valid portfolio URL.", "role": "Choose an open role.", "firstName": "Enter your first name (up to 80 characters).", "lastName": "Enter your last name (up to 80 characters).", "email": "Enter a valid email address.", "phone": "Use no more than 40 characters.", "area": "Choose an area of interest.", "message": "Keep your message under 4,000 characters.", "mode": "Choose video or phone.", "slot": "Choose a valid time.", "consent": "Please confirm the demo data notice.", "website": "Leave this field empty.", "scenario": "Choose a supported demo scenario."}
		for key := range fields {
			data.Errors[key] = messages[key]
		}
	}
	if strings.TrimSpace(in.FirstName) == "" {
		data.Errors["firstName"] = "Enter your first name."
	}
	if strings.TrimSpace(in.LastName) == "" {
		data.Errors["lastName"] = "Enter your last name."
	}
	if kind != "alerts" && len(strings.TrimSpace(in.Message)) < 20 {
		data.Errors["message"] = "Tell us a little more (at least 20 characters)."
	}
	if kind == "interview" {
		if in.Mode != "video" && in.Mode != "phone" {
			data.Errors["mode"] = "Choose video or phone."
		}
		if in.Slot == "" {
			data.Errors["slot"] = "Choose an available interview time."
		}
	}
	data.Slots = s.mock.slots(in.Mode)
	if len(data.Errors) > 0 {
		return s.formResponse(c, data, http.StatusUnprocessableEntity)
	}
	if in.Scenario == "unavailable" {
		data.Notice = "The demo service is temporarily unavailable. Your details are still here; please try again."
		return s.formResponse(c, data, http.StatusServiceUnavailable)
	}
	if in.Website != "" {
		return s.accept(c, kind, "DEMO-FILTERED")
	}
	receipt, field, problem, status := s.mock.save(kind, in)
	if problem != "" {
		if field != "" {
			data.Errors[field] = problem
		} else {
			data.Notice = problem
		}
		data.Slots = s.mock.slots(in.Mode)
		return s.formResponse(c, data, status)
	}
	return s.accept(c, kind, receipt)
}
func (s *site) formResponse(c *hyperchi.Context, data formView, status int) error {
	c.Status(status)
	if strings.HasPrefix(c.Path(), "/api/") || c.WantsJSON() {
		return c.JSON(hyperchi.H{"ok": false, "errors": data.Errors, "message": data.Notice})
	}
	if c.IsHTMX() {
		return c.Fragment("demo-form", data)
	}
	return c.Page("form-page", data)
}
func (s *site) accept(c *hyperchi.Context, kind, receipt string) error {
	if strings.HasPrefix(c.Path(), "/api/") || c.WantsJSON() {
		return c.Status(http.StatusCreated).JSON(hyperchi.H{"ok": true, "reference": receipt, "kind": kind, "mock": true, "message": "Saved in memory for this demo. No email was sent."})
	}
	if c.IsHTMX() {
		return c.HX().Trigger("submission-saved").Fragment("form-success", hyperchi.H{"Kind": kind, "Reference": receipt})
	}
	return c.Redirect("/thanks/" + kind)
}
func (m *mockService) save(kind string, in demoForm) (receipt, field, problem string, status int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	email := strings.ToLower(strings.TrimSpace(in.Email))
	in.Email = email
	if len(m.submissions)+len(m.subscribers) >= 1000 {
		return "", "", "This demo has reached its capacity. Restart the server to clear mock records.", 503
	}
	if kind == "alerts" {
		if _, ok := m.subscribers[email]; ok {
			return "", "email", "That address is already subscribed in this demo.", 409
		}
	}
	if kind == "application" {
		key := email + ":" + in.Role
		if m.applications[key] {
			return "", "email", "You have already applied for this role in the demo.", 409
		}
		m.applications[key] = true
	}
	if kind == "interview" {
		valid := false
		for _, slot := range availableSlots(in.Mode) {
			if slot.ID == in.Slot {
				valid = true
			}
		}
		if !valid {
			return "", "slot", "Choose a time from the current schedule.", 422
		}
		if m.booked[in.Slot] {
			return "", "slot", "That time was just taken. Please choose another.", 409
		}
		m.booked[in.Slot] = true
	}
	m.next++
	receipt = fmt.Sprintf("VYR-%04d", m.next)
	if kind == "alerts" {
		m.subscribers[email] = in
	} else {
		m.submissions[receipt] = in
	}
	return receipt, "", "", 201
}

type slot struct {
	ID, Label string
	Available bool
}

func availableSlots(mode string) []slot {
	if mode != "video" && mode != "phone" {
		return nil
	}
	now := time.Now().UTC()
	slots := []slot{}
	for day := 1; day <= 3; day++ {
		date := now.AddDate(0, 0, day)
		for _, hour := range []string{"10:00", "14:00"} {
			slots = append(slots, slot{ID: date.Format("2006-01-02") + "T" + hour + "/" + mode, Label: date.Format("Mon, 2 Jan") + " · " + hour + " UTC", Available: true})
		}
	}
	return slots
}
func (m *mockService) slots(mode string) []slot {
	m.mu.Lock()
	defer m.mu.Unlock()
	slots := availableSlots(mode)
	for i := range slots {
		slots[i].Available = !m.booked[slots[i].ID]
	}
	return slots
}
func (s *site) availability(c *hyperchi.Context) error {
	mode := c.QueryDefault("mode", "video")
	if mode != "video" && mode != "phone" {
		return hyperchi.BadRequest("Choose video or phone.")
	}
	data := formData("interview")
	data.Form.Mode = mode
	data.Slots = s.mock.slots(mode)
	c.SetHeader("Cache-Control", "no-store")
	if c.Path() == "/api/availability" {
		return c.JSON(hyperchi.H{"mode": mode, "slots": data.Slots, "timezone": "UTC", "mock": true})
	}
	return c.Fragment("interview-slots", data)
}
