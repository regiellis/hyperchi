// Command gen writes reference/helpers.json from the framework source and
// reference/changelog.json from the repository's CHANGELOG.md. Run it from the
// showcase directory with go generate.
package main

import (
	"log"

	"showcase/internal/apiref"
	"showcase/internal/changelog"
)

func main() {
	if err := apiref.WriteFile("../..", "reference/helpers.json"); err != nil {
		log.Fatal(err)
	}
	if err := changelog.WriteFile("../..", "reference/changelog.json"); err != nil {
		log.Fatal(err)
	}
}
