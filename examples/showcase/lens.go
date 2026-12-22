package main

import (
	"fmt"
	"net/url"
	"strconv"

	"github.com/regiellis/hyperchi/hyperchi"
)

// snippet: lens

// lensSettings is the state of the filter lab. Its tags are the whole contract:
// Bind reads the query by form name and refuses anything outside the rules.
type lensSettings struct {
	Filter string `form:"filter" json:"filter" validate:"oneof=none terminal halftone dither signal contour"`
	Cell   int    `form:"cell" json:"cell" validate:"min=4,max=24"`
	Spin   int    `form:"spin" json:"spin" validate:"min=0,max=300"`
	Tilt   int    `form:"tilt" json:"tilt" validate:"min=4,max=40"`
}

// lensChanged reaches the shader as a browser event named "lens".
var lensChanged = hyperchi.NewEvent[lensSettings]("lens")

func setupLens(app *hyperchi.HyperChi) {
	app.Get("/experiments/lens/settings", func(c *hyperchi.Context) error {
		in := defaultLens
		if err := c.Bind(&in); err != nil {
			return err // a 422 that names the fields
		}
		return lensChanged.Fire(c.HX(), in).
			ReplaceURL("/experiments/lens?"+in.query()).
			Fragment("lens-panel", hyperchi.H{"lens": in, "filters": lensFilters})
	})
}

// end snippet

var defaultLens = lensSettings{Filter: "terminal", Cell: 9, Spin: 100, Tilt: 12}

// Link is the address that opens the lab with these settings.
func (l lensSettings) Link() string { return "/experiments/lens?" + l.query() }

func (l lensSettings) query() string {
	return url.Values{
		"filter": {l.Filter},
		"cell":   {strconv.Itoa(l.Cell)},
		"spin":   {strconv.Itoa(l.Spin)},
		"tilt":   {strconv.Itoa(l.Tilt)},
	}.Encode()
}

// Header is the HX-Trigger value the panel prints.
func (l lensSettings) Header() string {
	return fmt.Sprintf(`HX-Trigger: {"lens":{"filter":%q,"cell":%d,"spin":%d,"tilt":%d}}`, l.Filter, l.Cell, l.Spin, l.Tilt)
}

type lensFilter struct{ Name, Label, Note string }

// lensFilters are the filters filters.js draws, in its order.
var lensFilters = []lensFilter{
	{"none", "None", "The shader as it is drawn, with no second pass."},
	{"terminal", "Terminal", "Each cell becomes one of twelve characters, picked by how bright it is."},
	{"halftone", "Halftone", "Ink dots on a grid turned thirty degrees. Brighter areas get bigger dots."},
	{"dither", "Dither", "Four colors from the site's palette and an 8 by 8 ordered threshold."},
	{"signal", "Signal", "Red, green, and blue drift apart, with scan lines and the odd torn row."},
	{"contour", "Contour", "Lines of equal brightness, drawn the way a map draws height."},
}
