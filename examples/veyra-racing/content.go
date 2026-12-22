package main

// All roles and team stories are fictional recruitment fixtures.
type job struct {
	Slug, Title, Department, Location, Type, Level, Code, Description, Image string
	Responsibilities, Requirements, Overview, Desirable                      []string
	ReportsTo, WorkingPattern, First90Days                                   string
}
type department struct{ Slug, Title, Description, Image string }

// fact is one line of the table at the top of an information page.
type fact struct{ Name, Text, URL string }
type page struct {
	Slug, Title, Description, Image, Alt string
	Body                                 []string
	Facts                                []fact
}

// imageAlt describes each photograph once; every template that shows one reads it here.
// Journal pictures carry their own alt text in the Markdown front matter.
var imageAlt = map[string]string{
	"veyra-team":            "Six crew members in plain yellow and black overalls laughing together along a concrete pit wall at dusk",
	"veyra-culture":         "Four engineers in black shirts eating noodles around a stack of slick tyres in the garage at night",
	"veyra-early-careers":   "An apprentice in yellow overalls and safety glasses working at a vice while a technician points with a pencil",
	"veyra-locations":       "A low black factory with a glowing yellow saw-tooth roof, ringed by a wet test track under dark hills",
	"veyra-engineering":     "Overhead view of a carbon wing on a black table, with hands in yellow sleeves holding calipers and pencils around it",
	"veyra-race-team":       "Five mechanics in black helmets and overalls around a yellow single-seater, one with a wheel gun on the front wheel",
	"veyra-manufacturing":   "Black-gloved hands laying a strip of carbon weave onto a curved yellow mould",
	"veyra-operations":      "A coordinator in a yellow jacket walking between stacked black flight cases under the belly of a cargo plane",
	"veyra-story-aero":      "A yellow scale model of an open-wheel car hanging in a dark wind tunnel, with lines of white smoke at its nose",
	"veyra-story-pit":       "A long row of slick tyres in black heated blankets beside a yellow line in the pit lane at night",
	"veyra-story-workshop":  "A technician in white gloves holding a curved carbon part up to a yellow work lamp",
	"veyra-story-graduate":  "A young engineer pointing at a corner on the middle of three simulator screens",
	"veyra-story-logistics": "Two machined metal parts in yellow foam inside an open black flight case",
	"veyra-story-feedback":  "A driver in a yellow race suit explaining a corner to four engineers around a small table at night",
	"veyra-job-dynamics":    "An engineer with a head torch lying on the tarmac, measuring ride height beside a yellow car’s front wheel",
	"veyra-job-software":    "An engineer in a yellow jacket and headphones working at a laptop on the pit wall at night",
	"veyra-job-cnc":         "A milling cutter shaping an aluminium block in a spray of white coolant",
	"veyra-job-electronics": "Tweezers placing a tiny connector on a bundle of black and yellow braided wire",
}

func (j job) Alt() string            { return imageAlt[j.Image] }
func (j job) DepartmentName() string { return departmentName(j.Department) }
func (d department) Alt() string     { return imageAlt[d.Image] }

// Jobs lists the open roles in one department, in entry-list order.
func (d department) Jobs() []job {
	return filterJobs(func(j job) bool { return j.Department == d.Slug })
}

func filterJobs(keep func(job) bool) []job {
	out := []job{}
	for _, j := range jobs {
		if keep(j) {
			out = append(out, j)
		}
	}
	return out
}

var departments = []department{
	{"engineering", "Engineering", "Aerodynamics, vehicle dynamics, software and simulation. The people who ask the question and design the test.", "veyra-engineering"},
	{"race-team", "Race team", "Mechanics, pit crew and trackside electronics. They build the car in the garage and run it at the circuit.", "veyra-race-team"},
	{"manufacturing", "Manufacturing", "Composites and machining. Drawings come in, and inspected parts go out.", "veyra-manufacturing"},
	{"operations", "Team operations", "Freight, schedules and project coordination. They get people, parts and information to the right place.", "veyra-operations"},
}

func findJob(slug string) *job {
	for i := range jobs {
		if jobs[i].Slug == slug {
			return &jobs[i]
		}
	}
	return nil
}
func departmentName(slug string) string {
	for _, d := range departments {
		if d.Slug == slug {
			return d.Title
		}
	}
	return slug
}

var pages = []page{
	{Slug: "team", Title: "How the team fits together", Description: "Engineering, manufacturing, race operations and support, and how the work passes between them.", Image: "veyra-team",
		Body: []string{
			"Our grand prix team puts engineering, manufacturing, race operations and technical support into one development cycle. Each department sees the same problem from a different side, and the car only gets better when those views meet.",
			"We value preparation and useful feedback, and we change an idea when the evidence changes. Responsibility is shared, and good work is recognised wherever in the team it happens.",
			"This is a fictional recruitment concept. The team, the vacancies and the programme described here are invented, and this is not a real recruitment service.",
		},
		Facts: []fact{
			{"Engineering", "Asks the question, models it, and says what to test.", "/departments/engineering"},
			{"Manufacturing", "Turns the drawing into a part with an inspection record.", "/departments/manufacturing"},
			{"Race team", "Builds and runs the car, then reports what it did.", "/departments/race-team"},
			{"Team operations", "Moves the people, the freight and the information.", "/departments/operations"},
		}},
	{Slug: "life-at-team", Title: "What the work is like", Description: "Long stretches of quiet concentration, then a room full of people with opinions.", Image: "veyra-culture",
		Body: []string{
			"The work moves between concentration and close collaboration. Design reviews, workshop conversations and track feedback are all part of the same process.",
			"Learning is part of the role. We make time for technical reviews, mentoring and clear feedback, so people develop their skills as the programme develops.",
			"Working arrangements, travel and support differ by job. Each listing says where the work happens, how much of it travels, and what the first 90 days look like.",
		}},
	{Slug: "early-careers", Title: "Graduates and apprentices", Description: "Two ways in: a graduate programme in simulation and an apprenticeship in manufacturing.", Image: "veyra-early-careers",
		Body: []string{
			"You do not need a motorsport career behind you to start one. We are interested in how you approach a problem, what you have learned, and the questions you ask.",
			"Both routes pair practical work with structured support. You work beside experienced engineers and technicians, on tasks that other people in the team are waiting for.",
			"If you are not sure which one fits, read both listings. Each one describes a normal week and the first 90 days.",
		},
		Facts: []fact{
			{"Graduate Simulation Engineer", "Graduate programme in engineering. Munich, Germany.", "/jobs/graduate-simulation-engineer"},
			{"Engineering Apprentice", "Apprenticeship in manufacturing. Hinwil, Switzerland.", "/jobs/engineering-apprentice"},
		}},
	{Slug: "locations", Title: "Munich, Hinwil and the circuit", Description: "Where the desks, the machines and the garage are, and which jobs sit at each.", Image: "veyra-locations",
		Body: []string{
			"The programme runs from three working environments: an engineering office in Munich, a technical base in Hinwil, and a race team that travels.",
			"Office and workshop roles deal with development and preparation. Trackside roles take those decisions to the event and bring useful observations back to the factory.",
			"These locations are illustrative. They are not a claim about real facilities, vacancies or a real racing operation.",
		},
		Facts: []fact{
			{"Munich, Germany", "Engineering office. Aerodynamics, software and project coordination.", "/jobs?location=Munich%2C+Germany"},
			{"Hinwil, Switzerland", "Technical base. Composites, machining, vehicle dynamics and logistics.", "/jobs?location=Hinwil%2C+Switzerland"},
			{"Trackside, worldwide", "The garage and pit lane. Mechanics, pit crew and electronics.", "/jobs?location=Trackside%2C+worldwide"},
		}},
	{Slug: "privacy", Title: "What this demo stores", Description: "Use fictional details when you try the application forms.",
		Body: []string{
			"Applications, job alerts and recruiter appointments are held in server memory until restart. No information is sent to a racing team, a recruiter or an email provider.",
			"Saved jobs are stored in your browser’s local storage. A CSRF cookie protects form submissions. This example uses no analytics or advertising services.",
			"Search and filter choices appear in page URLs and may be retained in browser history or server logs. Images, fonts, styles and scripts are served locally.",
		},
		Facts: []fact{
			{Name: "Applications, alerts, bookings", Text: "Server memory. Gone when the server restarts."},
			{Name: "Saved roles", Text: "Local storage in this browser. Clear them on the saved roles page."},
			{Name: "Cookies", Text: "One, for CSRF protection."},
			{Name: "Third parties", Text: "None."},
		}},
	{Slug: "terms", Title: "Built with HyperChi", Description: "The Go framework behind every page, search and form on this site, feature by feature."},
}

var questions = []struct{ Title, Answer string }{
	{"Do I need grand prix experience?", "Not for every role. Each listing says which experience matters. Relevant skills from other technical work are welcome, and the early-career roles look at potential."},
	{"What should I put in my application?", "Describe the experience or projects closest to the role, and add a portfolio link if you have one. This demo does not ask for a CV upload. Please use fictional personal details."},
	{"Can I apply for more than one role?", "Yes. Send a separate mock application for each. The service refuses a second application for the same role from the same email address."},
	{"What happens after I apply?", "You get a mock reference number. No email is sent and no real recruitment process begins. You can also try booking a conversation with a recruiter."},
	{"Where are saved roles stored?", "In this browser’s local storage. Remove them one at a time, or clear the whole list from Saved roles."},
	{"Is Veyra Racing a real team?", "No. It is an invented grand prix team made for this HyperChi example, with fictional roles and mock Go services."},
}
