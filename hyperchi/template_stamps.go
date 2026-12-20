package hyperchi

import (
	"strconv"
	"strings"
)

// SourceAttr is the attribute a development build can put on every element a
// template writes, naming the template file and line the tag came from, such
// as data-hc-src="templates/pages/index.tmpl:12". Design tools read it to map
// an element on the page back to its source. It is written only when
// Config.Development.SourceStamps is set and the app is in development.
const SourceAttr = "data-hc-src"

// unstamped are elements that get no source attribute: document metadata,
// where nothing is ever selected on a page.
var unstamped = map[string]bool{
	"html": true, "head": true, "meta": true, "link": true, "base": true,
	"title": true, "script": true, "style": true, "noscript": true,
}

// rawText are elements whose content is not markup, so nothing inside them is
// a tag to stamp. An svg is stamped once and its shapes are left alone.
var rawText = map[string]bool{
	"script": true, "style": true, "textarea": true, "title": true, "svg": true,
}

// stampSource returns template source with SourceAttr added to each opening
// tag. It reads the text as html/template will: template actions are skipped
// whole, wherever they appear, and a "<" inside a quoted attribute value or a
// comment is not a tag. The line count of the source is unchanged.
func stampSource(file, src string) string {
	var b strings.Builder
	b.Grow(len(src) + len(src)/8)
	line := 1
	copyTo := func(end int, from int) int {
		line += strings.Count(src[from:end], "\n")
		b.WriteString(src[from:end])
		return end
	}
	for i := 0; i < len(src); {
		switch {
		case strings.HasPrefix(src[i:], "{{"):
			i = copyTo(actionEnd(src, i), i)
		case strings.HasPrefix(src[i:], "<!--"):
			end := len(src)
			if j := strings.Index(src[i+4:], "-->"); j >= 0 {
				end = i + 4 + j + 3
			}
			i = copyTo(end, i)
		case src[i] == '<' && i+1 < len(src) && isTagStart(src[i+1]):
			j := i + 1
			for j < len(src) && isTagChar(src[j]) {
				j++
			}
			name := strings.ToLower(src[i+1 : j])
			b.WriteString(src[i:j])
			if !unstamped[name] && tagNameEnds(src, j) {
				b.WriteString(" " + SourceAttr + `="` + file + ":" + strconv.Itoa(line) + `"`)
			}
			end := tagEnd(src, j)
			if rawText[name] {
				if k := indexFold(src[end:], "</"+name); k >= 0 {
					end += k
				} else {
					end = len(src)
				}
			}
			i = copyTo(end, j)
		default:
			if src[i] == '\n' {
				line++
			}
			b.WriteByte(src[i])
			i++
		}
	}
	return b.String()
}

func isTagStart(c byte) bool { return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' }

func isTagChar(c byte) bool { return isTagStart(c) || c >= '0' && c <= '9' || c == '-' }

// tagNameEnds reports whether the tag name ending at j is followed by
// something that can follow one. "<a{{.x}}" builds its name from an action
// and is left alone.
func tagNameEnds(src string, j int) bool {
	if j >= len(src) {
		return false
	}
	switch src[j] {
	case ' ', '\t', '\n', '\r', '>', '/':
		return true
	}
	return false
}

// tagEnd returns the offset just past the ">" that closes the tag whose name
// ends at j. A ">" inside a quoted value or a template action does not close
// it.
func tagEnd(src string, j int) int {
	for j < len(src) {
		switch {
		case strings.HasPrefix(src[j:], "{{"):
			j = actionEnd(src, j)
		case src[j] == '"' || src[j] == '\'':
			quote := src[j]
			for j++; j < len(src) && src[j] != quote; {
				if strings.HasPrefix(src[j:], "{{") {
					j = actionEnd(src, j)
				} else {
					j++
				}
			}
			j++
		case src[j] == '>':
			return j + 1
		default:
			j++
		}
	}
	return len(src)
}

// actionEnd returns the offset just past the "}}" that closes the action
// opening at i. A "}}" inside a string, a raw string, a character literal, or
// a comment does not close it.
func actionEnd(src string, i int) int {
	j := i + 2
	if rest := strings.TrimLeft(src[j:], "- \t\r\n"); strings.HasPrefix(rest, "/*") {
		if k := strings.Index(src[j:], "*/"); k >= 0 {
			j += k + 2
		}
	}
	for j < len(src) {
		switch c := src[j]; {
		case c == '"' || c == '\'':
			for j++; j < len(src) && src[j] != c && src[j] != '\n'; j++ {
				if src[j] == '\\' {
					j++
				}
			}
			j++
		case c == '`':
			if k := strings.IndexByte(src[j+1:], '`'); k >= 0 {
				j += k + 2
			} else {
				return len(src)
			}
		case strings.HasPrefix(src[j:], "}}"):
			return j + 2
		default:
			j++
		}
	}
	return len(src)
}

// indexFold is strings.Index without regard to ASCII case.
func indexFold(s, substr string) int {
	return strings.Index(strings.ToLower(s), strings.ToLower(substr))
}
