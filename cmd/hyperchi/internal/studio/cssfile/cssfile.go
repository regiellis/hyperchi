// Package cssfile reads a hand-written stylesheet into rules and declarations
// that remember where they sit in the file, and edits one declaration at a
// time by byte offset. It never reformats: a file written as one packed line
// stays one packed line, and an edit shows up in a diff as the value it
// changed.
//
// It understands what the studio edits: style rules, declarations, custom
// properties, grouping at-rules (@media, @supports, @layer, @container,
// @scope), and nested style rules. Other at-rules (@keyframes, @font-face,
// @import) are skipped whole.
package cssfile

import (
	"bytes"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strings"
)

// Decl is one declaration inside a rule.
type Decl struct {
	Prop      string
	Value     string // without !important
	Important bool
	Line      int // 1-based line of the property name

	start, end           int // the declaration, its semicolon included
	valueStart, valueEnd int // the value as written, !important included
	compact              bool
}

// Rule is one style rule.
type Rule struct {
	Selector string   // the prelude as written, trimmed
	Context  []string // enclosing at-rule preludes and parent selectors, outermost first
	Decls    []Decl
	Line     int // 1-based line of the selector

	start, bodyStart, bodyEnd, end int
}

// Sheet is a parsed stylesheet.
type Sheet struct {
	Src   []byte
	Rules []Rule // in source order; a nested rule follows its parent

	lineStarts []int
}

// grouping at-rules hold style rules; every other at-rule block is opaque.
var grouping = map[string]bool{
	"media": true, "supports": true, "layer": true, "container": true,
	"scope": true, "starting-style": true, "document": true,
}

// Parse reads src. It returns an error only for a block that never closes;
// anything else it does not understand is skipped.
func Parse(src []byte) (*Sheet, error) {
	s := &Sheet{Src: src, lineStarts: []int{0}}
	for i, b := range src {
		if b == '\n' {
			s.lineStarts = append(s.lineStarts, i+1)
		}
	}
	if err := s.parseItems(0, len(src), nil, -1); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *Sheet) line(offset int) int {
	return sort.Search(len(s.lineStarts), func(i int) bool { return s.lineStarts[i] > offset })
}

// parseItems reads the statements between pos and end. Declarations go to the
// rule at index owner (-1 at the top level and inside a grouping at-rule).
func (s *Sheet) parseItems(pos, end int, ctx []string, owner int) error {
	for {
		pos = s.skipSpace(pos, end)
		if pos >= end {
			return nil
		}
		itemStart := pos
		idx, ch := s.scanTo(pos, end)
		if ch != '{' {
			if owner >= 0 {
				s.addDecl(owner, itemStart, idx, ch == ';')
			}
			pos = idx
			if ch == ';' {
				pos = idx + 1
			}
			continue
		}
		closeIdx, ok := s.matchBrace(idx, end)
		if !ok {
			return fmt.Errorf("css: block opened on line %d never closes", s.line(idx))
		}
		prelude := strings.TrimSpace(string(s.Src[itemStart:idx]))
		switch {
		case strings.HasPrefix(prelude, "@"):
			if grouping[atName(prelude)] {
				inner := append(append([]string{}, ctx...), prelude)
				if err := s.parseItems(idx+1, closeIdx, inner, -1); err != nil {
					return err
				}
			}
		case prelude != "":
			s.Rules = append(s.Rules, Rule{
				Selector: prelude, Context: ctx, Line: s.line(itemStart),
				start: itemStart, bodyStart: idx + 1, bodyEnd: closeIdx, end: closeIdx + 1,
			})
			inner := append(append([]string{}, ctx...), prelude)
			if err := s.parseItems(idx+1, closeIdx, inner, len(s.Rules)-1); err != nil {
				return err
			}
		}
		pos = closeIdx + 1
	}
}

func atName(prelude string) string {
	name := strings.TrimPrefix(prelude, "@")
	if i := strings.IndexAny(name, " \t\n("); i >= 0 {
		name = name[:i]
	}
	return strings.ToLower(name)
}

func (s *Sheet) addDecl(owner, start, end int, semicolon bool) {
	text := s.Src[start:end]
	colon := bytes.IndexByte(text, ':')
	if colon <= 0 || text[0] == '@' {
		return
	}
	prop := strings.TrimSpace(string(text[:colon]))
	if prop == "" || strings.ContainsAny(prop, " \t\n") {
		return
	}
	raw := text[colon+1:]
	lead := len(raw) - len(bytes.TrimLeft(raw, " \t\r\n"))
	trimmed := bytes.TrimSpace(raw)
	valueStart := start + colon + 1 + lead
	valueEnd := valueStart + len(trimmed)
	value := string(trimmed)
	important := false
	if lower := strings.ToLower(value); strings.HasSuffix(lower, "!important") {
		important = true
		value = strings.TrimSpace(value[:len(value)-len("!important")])
	}
	declEnd := valueEnd
	if semicolon {
		declEnd = end + 1
	}
	s.Rules[owner].Decls = append(s.Rules[owner].Decls, Decl{
		Prop: prop, Value: value, Important: important, Line: s.line(start),
		start: start, end: declEnd, valueStart: valueStart, valueEnd: valueEnd,
		compact: lead == 0,
	})
}

// skipSpace moves past whitespace and comments.
func (s *Sheet) skipSpace(pos, end int) int {
	for pos < end {
		switch {
		case s.Src[pos] == ' ' || s.Src[pos] == '\t' || s.Src[pos] == '\n' || s.Src[pos] == '\r' || s.Src[pos] == '\f':
			pos++
		case pos+1 < end && s.Src[pos] == '/' && s.Src[pos+1] == '*':
			pos = s.skipComment(pos, end)
		default:
			return pos
		}
	}
	return pos
}

func (s *Sheet) skipComment(pos, end int) int {
	if i := bytes.Index(s.Src[pos+2:end], []byte("*/")); i >= 0 {
		return pos + 2 + i + 2
	}
	return end
}

func (s *Sheet) skipString(pos, end int) int {
	quote := s.Src[pos]
	for pos++; pos < end; pos++ {
		switch s.Src[pos] {
		case '\\':
			pos++
		case quote:
			return pos + 1
		}
	}
	return end
}

// scanTo returns the offset of the first '{', ';', or '}' at nesting depth
// zero from pos, and which it was. At end it returns (end, 0).
func (s *Sheet) scanTo(pos, end int) (int, byte) {
	depth := 0
	for pos < end {
		switch c := s.Src[pos]; {
		case c == '"' || c == '\'':
			pos = s.skipString(pos, end)
			continue
		case c == '/' && pos+1 < end && s.Src[pos+1] == '*':
			pos = s.skipComment(pos, end)
			continue
		case c == '\\':
			pos++
		case c == '(' || c == '[':
			depth++
		case c == ')' || c == ']':
			if depth > 0 {
				depth--
			}
		case depth == 0 && (c == '{' || c == ';' || c == '}'):
			return pos, c
		}
		pos++
	}
	return end, 0
}

// matchBrace returns the offset of the '}' that closes the '{' at open.
func (s *Sheet) matchBrace(open, end int) (int, bool) {
	depth := 0
	for pos := open; pos < end; {
		switch c := s.Src[pos]; {
		case c == '"' || c == '\'':
			pos = s.skipString(pos, end)
			continue
		case c == '/' && pos+1 < end && s.Src[pos+1] == '*':
			pos = s.skipComment(pos, end)
			continue
		case c == '\\':
			pos++
		case c == '{':
			depth++
		case c == '}':
			depth--
			if depth == 0 {
				return pos, true
			}
		}
		pos++
	}
	return 0, false
}

// universalRe matches a universal selector a browser drops when it reports a
// rule: the "*" in "*::before" or "*.card".
var universalRe = regexp.MustCompile(`\*([:.#\[])`)

// NormalizeSelector makes a selector comparable with the text a browser
// reports for the same rule: one space between parts, none around
// combinators and commas, double quotes, and no redundant "*".
func NormalizeSelector(sel string) string {
	var b strings.Builder
	space := false
	for _, r := range universalRe.ReplaceAllString(strings.TrimSpace(sel), "$1") {
		switch r {
		case ' ', '\t', '\n', '\r', '\f':
			space = true
			continue
		case '\'':
			r = '"'
		}
		tight := r == '>' || r == '+' || r == '~' || r == ',' || r == ')'
		if space && !tight && b.Len() > 0 {
			last := b.String()[b.Len()-1]
			if last != '>' && last != '+' && last != '~' && last != ',' && last != '(' {
				b.WriteByte(' ')
			}
		}
		space = false
		b.WriteRune(r)
	}
	return b.String()
}

// NormalizeContext makes one Context entry comparable: an at-rule prelude
// loses its case and all whitespace, a parent selector is normalized as one.
func NormalizeContext(entry string) string {
	entry = strings.TrimSpace(entry)
	if !strings.HasPrefix(entry, "@") {
		return NormalizeSelector(entry)
	}
	return strings.Map(func(r rune) rune {
		if r == ' ' || r == '\t' || r == '\n' || r == '\r' {
			return -1
		}
		return r
	}, strings.ToLower(entry))
}

// Find returns the index of the nth rule (0-based) whose selector and context
// match, or -1.
func (s *Sheet) Find(selector string, context []string, nth int) int {
	want := NormalizeSelector(selector)
	for i, r := range s.Rules {
		if NormalizeSelector(r.Selector) != want || !sameContext(r.Context, context) {
			continue
		}
		if nth == 0 {
			return i
		}
		nth--
	}
	return -1
}

func sameContext(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if NormalizeContext(a[i]) != NormalizeContext(b[i]) {
			return false
		}
	}
	return true
}

// Set gives prop the value in the rule and returns the new file. It replaces
// the rule's last declaration of prop, keeping its !important, or adds one in
// the style of the declarations beside it.
func (s *Sheet) Set(rule int, prop, value string) ([]byte, error) {
	if rule < 0 || rule >= len(s.Rules) {
		return nil, fmt.Errorf("css: no rule %d", rule)
	}
	prop, value = strings.TrimSpace(prop), strings.TrimSpace(value)
	if err := checkDecl(prop, value); err != nil {
		return nil, err
	}
	r := s.Rules[rule]
	for _, d := range slices.Backward(r.Decls) {
		if d.Prop != prop {
			continue
		}
		if d.Important && !strings.HasSuffix(strings.ToLower(value), "!important") {
			value += " !important"
		}
		return splice(s.Src, d.valueStart, d.valueEnd, value), nil
	}
	return s.insert(r, prop, value), nil
}

func (s *Sheet) insert(r Rule, prop, value string) []byte {
	if len(r.Decls) == 0 {
		body := s.Src[r.bodyStart:r.bodyEnd]
		if bytes.Contains(body, []byte("\n")) {
			return splice(s.Src, r.bodyStart, r.bodyStart, "\n    "+prop+": "+value+";")
		}
		return splice(s.Src, r.bodyStart, r.bodyEnd, " "+prop+": "+value+"; ")
	}
	last := r.Decls[len(r.Decls)-1]
	decl := prop + ": " + value + ";"
	if last.compact {
		decl = prop + ":" + value + ";"
	}
	lineStart := s.lineStarts[last.Line-1]
	indent := s.Src[lineStart:last.start]
	ownLine := len(bytes.TrimSpace(indent)) == 0 && bytes.Contains(s.Src[r.bodyStart:r.bodyEnd], []byte("\n"))
	var text string
	switch {
	case ownLine:
		text = "\n" + string(indent) + decl
	case last.compact:
		text = decl
	default:
		text = " " + decl
	}
	at := last.end
	if s.Src[last.end-1] != ';' {
		text = ";" + text
	}
	return splice(s.Src, at, at, text)
}

// Remove deletes the rule's last declaration of prop and returns the new
// file. A declaration alone on its line takes the line with it.
func (s *Sheet) Remove(rule int, prop string) ([]byte, error) {
	if rule < 0 || rule >= len(s.Rules) {
		return nil, fmt.Errorf("css: no rule %d", rule)
	}
	r := s.Rules[rule]
	for _, d := range slices.Backward(r.Decls) {
		if d.Prop != prop {
			continue
		}
		start, end := d.start, d.end
		lineStart := s.lineStarts[d.Line-1]
		if len(bytes.TrimSpace(s.Src[lineStart:start])) == 0 && end < len(s.Src) && s.Src[end] == '\n' {
			start, end = lineStart, end+1
		} else if end < len(s.Src) && s.Src[end] == ' ' {
			end++
		}
		return splice(s.Src, start, end, ""), nil
	}
	return nil, fmt.Errorf("css: %s has no %s declaration", r.Selector, prop)
}

// Append adds rule text at the end of the file, after one blank line.
func (s *Sheet) Append(rule string) []byte {
	out := bytes.TrimRight(append([]byte{}, s.Src...), " \t\r\n")
	if len(out) > 0 {
		out = append(out, '\n', '\n')
	}
	out = append(out, strings.TrimSpace(rule)...)
	return append(out, '\n')
}

// checkDecl refuses text that would end the declaration or the rule early.
func checkDecl(prop, value string) error {
	if prop == "" || strings.ContainsAny(prop, " \t\n:;{}") {
		return fmt.Errorf("css: %q is not a property name", prop)
	}
	if value == "" {
		return fmt.Errorf("css: %s needs a value", prop)
	}
	probe := &Sheet{Src: []byte(value)}
	if idx, ch := probe.scanTo(0, len(value)); ch != 0 || idx != len(value) {
		return fmt.Errorf("css: the value for %s may not contain %q", prop, string(ch))
	}
	if strings.Contains(value, "*/") || strings.Contains(value, "/*") || strings.Contains(value, "\n") {
		return fmt.Errorf("css: the value for %s may not contain a comment or a line break", prop)
	}
	return nil
}

func splice(src []byte, start, end int, text string) []byte {
	out := make([]byte, 0, len(src)-(end-start)+len(text))
	out = append(out, src[:start]...)
	out = append(out, text...)
	return append(out, src[end:]...)
}
