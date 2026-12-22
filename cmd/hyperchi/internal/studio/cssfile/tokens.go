package cssfile

import (
	"regexp"
	"strings"
)

// Token is a custom property declared on the document root: a design token.
type Token struct {
	Name  string `json:"name"`  // the property name, leading hyphens included
	Value string `json:"value"` // as written
	Type  string `json:"type"`  // color, length, font, time, easing, number, shadow, alias, other
	Scope string `json:"scope"` // where it is declared, such as ":root" or ":root.dark"
	Line  int    `json:"line"`
	Rule  int    `json:"-"` // index into Sheet.Rules
}

// Tokens returns every custom property declared in a rule that targets the
// document root, in source order. A theme override (":root.dark", a
// prefers-color-scheme block) is its own scope.
func (s *Sheet) Tokens() []Token {
	var out []Token
	for i, r := range s.Rules {
		if !rootSelector(r.Selector) {
			continue
		}
		scope := Scope(r)
		for _, d := range r.Decls {
			if !strings.HasPrefix(d.Prop, "--") {
				continue
			}
			out = append(out, Token{
				Name: d.Prop, Value: d.Value, Type: TokenType(d.Prop, d.Value),
				Scope: scope, Line: d.Line, Rule: i,
			})
		}
	}
	return out
}

// Scope names where a rule applies: its at-rule context, then its selector.
func Scope(r Rule) string {
	parts := append(append([]string{}, r.Context...), NormalizeSelector(r.Selector))
	return strings.Join(parts, " ")
}

// rootSelector reports whether any part of the selector list targets the
// root element: ":root", "html", or either with a class or attribute.
func rootSelector(sel string) bool {
	for part := range strings.SplitSeq(sel, ",") {
		part = strings.TrimSpace(part)
		for _, root := range []string{":root", "html"} {
			rest, ok := strings.CutPrefix(part, root)
			if !ok {
				continue
			}
			if rest == "" || rest[0] == '.' || rest[0] == '[' || rest[0] == ':' {
				return true
			}
		}
	}
	return false
}

var (
	hexRe    = regexp.MustCompile(`^#(?:[0-9a-fA-F]{3,4}|[0-9a-fA-F]{6}|[0-9a-fA-F]{8})$`)
	lengthRe = regexp.MustCompile(`^-?(?:\d+\.?\d*|\.\d+)(?:px|rem|em|%|vh|vw|vmin|vmax|svh|lvh|dvh|ch|ex|pt|cqw|cqi)$`)
	timeRe   = regexp.MustCompile(`^(?:\d+\.?\d*|\.\d+)m?s$`)
	numberRe = regexp.MustCompile(`^-?(?:\d+\.?\d*|\.\d+)$`)
	aliasRe  = regexp.MustCompile(`^var\(\s*--[A-Za-z0-9_-]+\s*\)$`)
)

var colorFuncs = []string{
	"rgb(", "rgba(", "hsl(", "hsla(", "hwb(", "lab(", "lch(", "oklab(", "oklch(",
	"color(", "color-mix(", "light-dark(",
}

var colorNames = map[string]bool{
	"transparent": true, "currentcolor": true, "white": true, "black": true,
	"red": true, "green": true, "blue": true, "gray": true, "grey": true,
	"silver": true, "navy": true, "teal": true, "orange": true, "yellow": true,
	"purple": true, "pink": true, "brown": true, "gold": true, "ivory": true,
}

// TokenType classifies a token by its value, so a panel can offer the right
// control without the project following a naming convention. The name only
// settles what a comma-separated list is.
func TokenType(name, value string) string {
	v := strings.ToLower(strings.TrimSpace(value))
	switch {
	case aliasRe.MatchString(v):
		return "alias"
	case hexRe.MatchString(v), colorNames[v]:
		return "color"
	case timeRe.MatchString(v):
		return "time"
	case lengthRe.MatchString(v):
		return "length"
	case numberRe.MatchString(v):
		return "number"
	case strings.HasPrefix(v, "cubic-bezier("), strings.HasPrefix(v, "steps("), strings.HasPrefix(v, "linear("),
		v == "linear", v == "ease", v == "ease-in", v == "ease-out", v == "ease-in-out":
		return "easing"
	}
	for _, fn := range colorFuncs {
		if strings.HasPrefix(v, fn) && strings.HasSuffix(v, ")") && balancedSingle(v) {
			return "color"
		}
	}
	for _, fn := range []string{"clamp(", "min(", "max(", "calc("} {
		if strings.HasPrefix(v, fn) && balancedSingle(v) {
			return "length"
		}
	}
	if strings.Contains(name, "font") && !strings.Contains(name, "size") && !strings.Contains(name, "weight") {
		return "font"
	}
	if strings.Contains(name, "shadow") || (strings.Contains(v, "px ") && (strings.Contains(v, "rgb") || strings.Contains(v, "#") || strings.Contains(v, "var("))) {
		return "shadow"
	}
	return "other"
}

// balancedSingle reports whether v is one function call: its first opening
// parenthesis closes at the very end.
func balancedSingle(v string) bool {
	depth := 0
	for i, r := range v {
		switch r {
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 && i != len(v)-1 {
				return false
			}
		}
	}
	return depth == 0
}
