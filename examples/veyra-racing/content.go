package main

// All roles and team stories are fictional recruitment fixtures.
type job struct {
	Slug, Title, Department, Location, Type, Level, Code, Description, Image string
	Responsibilities, Requirements, Overview, Desirable                      []string
	ReportsTo, WorkingPattern, First90Days                                   string
}
type department struct{ Slug, Title, Description, Image string }
type page struct {
	Slug, Title, Description, Image string
	Body                            []string
}

var departments = []department{
	{"engineering", "Engineering", "Turn an idea into the next tenth. Aerodynamics, vehicle dynamics, software, and systems.", "veyra-engineering"},
	{"race-team", "Race team", "Prepare the car. Execute the stop. Make every decision count at the circuit.", "veyra-race-team"},
	{"manufacturing", "Manufacturing", "Build the components that connect simulation with the starting grid.", "veyra-manufacturing"},
	{"operations", "Team operations", "Keep the people, parts, and information moving in the right direction.", "veyra-operations"},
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
	{"team", "One team. Every discipline.", "The car is the outcome. The team is how we get there.", "veyra-team", []string{"Our Formula 1 team concept brings engineering, manufacturing, race operations, and technical support into one development cycle. Each discipline contributes a different way of seeing the same problem.", "We value preparation, useful feedback, and the willingness to change an idea when the evidence changes. Responsibility is shared, and good work is recognized across the team.", "This is a fictional Veyra Racing recruitment concept. The team, vacancies, and programme described here are fictional; this is not a real Formula 1 recruitment service."}},
	{"life-at-team", "Your work. Part of something bigger.", "A demanding environment, built around people who support one another.", "veyra-culture", []string{"The work moves between quiet concentration and close collaboration. Design reviews, workshop conversations, and track feedback are all part of the same process.", "Learning is part of the role. We make time for technical reviews, mentoring, and clear feedback so people can develop their skills as the programme develops.", "The details of working arrangements, travel, and support are discussed in each role. Explore the vacancies to find the environment that fits you."}},
	{"early-careers", "Your first step. Real responsibility.", "Graduate and apprenticeship routes into race engineering and manufacturing.", "veyra-early-careers", []string{"You do not need a motorsport career behind you to start one. We are interested in how you approach a problem, what you have learned, and the questions you ask.", "Our concept graduate and apprenticeship roles pair practical work with structured support. You will learn alongside experienced engineers and technicians, with clear opportunities to contribute.", "Explore the Early careers filter on the job board for the current sample programmes."}},
	{"locations", "Connected across the programme.", "Engineering in Munich. Manufacturing in Hinwil. Execution at the circuit.", "veyra-locations", []string{"The fictional programme is organized across three working environments: a Munich engineering office, a Hinwil technical base, and a travelling race team.", "Office and workshop roles focus on development and preparation. Trackside roles bring those decisions into the event environment and return useful observations to the factory.", "These are illustrative locations for the concept, not a claim about real facilities, vacancies, or a real Formula 1 operation."}},
	{"privacy", "Your information in this demo.", "Use fictional details when trying the application forms.", "", []string{"Applications, talent alerts, and recruiter appointments are held in server memory until restart. No information is sent to a racing team, a recruiter, or an email provider.", "Saved jobs are stored in your browser’s local storage. A CSRF cookie protects form submissions. This example uses no analytics or advertising services.", "Search and filter choices appear in page URLs and may be retained in browser history or server logs. Images, fonts, styles, and scripts are served locally."}},
	{"terms", "Built with HyperChi.", "Discover the Go framework powering every page, search, application, and interaction in Veyra Racing.", "", []string{"A fictional team. A working HyperChi application."}},
}
var questions = []struct{ Title, Answer string }{
	{"Do I need previous Formula 1 experience?", "Not for every role. Each listing describes the experience that matters. We welcome relevant skills from other technical environments, and our early-career roles focus on potential."},
	{"What should I include in my application?", "Describe the experience or projects most relevant to the role. You can include a portfolio link. This demo does not request a CV upload; please use fictional personal details."},
	{"Can I apply for more than one role?", "Yes. You can submit a separate mock application for each role. The service prevents duplicate applications for the same role and email address."},
	{"What happens after I apply?", "You receive a mock application reference. No email is sent, and no real recruitment process begins. You can also try the recruiter-conversation booking flow."},
	{"Where are saved roles stored?", "In this browser’s local storage. You can remove them individually or clear the list from Saved roles."},
	{"Is Veyra Racing a real team?", "No. Veyra Racing is a fictional Grand Prix team created for this HyperChi recruitment example with fictional roles and mock Go services."},
}
