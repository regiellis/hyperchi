package main

import (
	"embed"
	"fmt"
	"strings"
)

// The experiment pages show the code that answers them, cut from these files as
// they were compiled.
//
//go:embed main.go experiments.go lens.go
var sourceFiles embed.FS

var excerpts = mustExcerpts()

// mustExcerpts collects the marked regions of the embedded source: the lines
// between "// snippet: name" and "// end snippet", without their shared indent.
func mustExcerpts() map[string]string {
	found := make(map[string]string)
	for _, file := range []string{"main.go", "experiments.go", "lens.go"} {
		source, err := sourceFiles.ReadFile(file)
		if err != nil {
			panic(err)
		}
		var name string
		var lines []string
		for line := range strings.Lines(string(source)) {
			line = strings.TrimRight(line, "\n")
			mark := strings.TrimSpace(line)
			switch next, starts := strings.CutPrefix(mark, "// snippet: "); {
			case starts:
				name, lines = next, nil
			case name != "" && mark == "// end snippet":
				found[name] = dedent(lines)
				name = ""
			case name != "":
				lines = append(lines, line)
			}
		}
		if name != "" {
			panic(fmt.Sprintf("showcase: snippet %q in %s has no end", name, file))
		}
	}
	return found
}

// excerpt returns a region by name. A missing one is a programming error, and
// every caller runs in tests.
func excerpt(name string) string {
	code, ok := excerpts[name]
	if !ok {
		panic(fmt.Sprintf("showcase: no snippet named %q", name))
	}
	return code
}

func dedent(lines []string) string {
	shared := -1
	for _, line := range lines {
		if strings.TrimSpace(line) == "" {
			continue
		}
		tabs := len(line) - len(strings.TrimLeft(line, "\t"))
		if shared < 0 || tabs < shared {
			shared = tabs
		}
	}
	for i, line := range lines {
		lines[i] = strings.ReplaceAll(line[min(max(shared, 0), len(line)):], "\t", "  ")
	}
	return strings.TrimSpace(strings.Join(lines, "\n"))
}
