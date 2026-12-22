// Package changelog reads the repository's CHANGELOG.md into the entries the
// search experiment serves, so its results are the framework's real history.
package changelog

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// Entry is one bullet of the changelog.
type Entry struct {
	Tag     string `json:"tag"`
	Title   string `json:"title"`
	Body    string `json:"body,omitempty"`
	Version string `json:"version"`
	Date    string `json:"date"`
}

var (
	release  = regexp.MustCompile(`^## \[([^\]]+)\] - (\d{4}-\d{2}-\d{2})`)
	link     = regexp.MustCompile(`\[([^\]]+)\]\([^)]+\)`)
	sentence = regexp.MustCompile(`[.:] `)
)

// The sections worth searching. The rest are upgrade notes and commentary.
var tags = map[string]string{
	"Added": "added", "Changed": "changed", "Fixed": "fixed", "Security": "security",
	"Dependencies": "deps",
}

// Build parses root's CHANGELOG.md, newest entries first as the file has them.
func Build(root string) ([]Entry, error) {
	source, err := os.ReadFile(filepath.Join(root, "CHANGELOG.md"))
	if err != nil {
		return nil, err
	}
	return parse(string(source)), nil
}

func parse(source string) []Entry {
	var entries []Entry
	var version, date, tag, bullet string
	flush := func() {
		if bullet != "" && version != "" && tag != "" {
			title, body := split(plain(bullet))
			entries = append(entries, Entry{Tag: tag, Title: title, Body: body, Version: version, Date: date})
		}
		bullet = ""
	}
	for line := range strings.Lines(source) {
		line = strings.TrimRight(line, "\r\n")
		switch {
		case strings.HasPrefix(line, "## "):
			flush()
			version, date, tag = "", "", ""
			if m := release.FindStringSubmatch(line); m != nil {
				version, date = m[1], m[2]
			}
		case strings.HasPrefix(line, "### "):
			flush()
			name, _, _ := strings.Cut(strings.TrimPrefix(line, "### "), " ")
			tag = tags[name]
		case strings.HasPrefix(line, "- "):
			flush()
			bullet = strings.TrimPrefix(line, "- ")
		case bullet != "" && strings.HasPrefix(line, "  ") && strings.TrimSpace(line) != "":
			bullet += " " + strings.TrimPrefix(strings.TrimSpace(line), "- ")
		default:
			flush()
		}
	}
	flush()
	return entries
}

// plain drops the inline Markdown a result row does not render.
func plain(s string) string {
	s = link.ReplaceAllString(s, "$1")
	s = strings.NewReplacer("**", "", "`", "").Replace(s)
	return strings.TrimPrefix(s, "BREAKING CHANGE: ")
}

// split takes the first sentence, or the first clause up to a colon, as the title.
func split(s string) (title, body string) {
	at := sentence.FindStringIndex(s)
	if at == nil {
		return strings.TrimSuffix(s, "."), ""
	}
	return s[:at[0]], s[at[1]:]
}

// Encode renders the entries as the committed JSON file.
func Encode(entries []Entry) ([]byte, error) {
	out, err := json.MarshalIndent(entries, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(out, '\n'), nil
}

// WriteFile builds the entries from root and writes them to path.
func WriteFile(root, path string) error {
	entries, err := Build(root)
	if err != nil {
		return err
	}
	out, err := Encode(entries)
	if err != nil {
		return err
	}
	return os.WriteFile(path, out, 0o644)
}
