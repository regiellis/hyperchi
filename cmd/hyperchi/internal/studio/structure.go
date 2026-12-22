package studio

import (
	"bytes"
	"errors"
	"fmt"
	"slices"
	"strings"
)

// Structure edits move, copy, remove, insert, and name elements in a
// template. They work on the template's own element tree, read from the
// source, and refuse whenever the source does not have one the studio can
// trust: tags left unclosed, or tags opened and closed by template logic.

// element is one element in a template's source.
type element struct {
	tag     string
	start   int // the "<" of its opening tag
	nameEnd int // just past its tag name
	openEnd int // just past the ">" of its opening tag
	end     int // just past its closing tag (or openEnd for a void element)
	parent  int // index of the enclosing element, or -1
}

// rawTextTags hold text, not markup, so nothing inside them is an element.
var rawTextTags = map[string]bool{"script": true, "style": true, "textarea": true, "title": true}

// parseElements reads the element tree of a template. sound is false when
// the tags do not balance, which means template logic builds the structure
// (an {{if}} that opens a tag another branch closes) or end tags are left
// out; structure edits are refused on such a file.
func parseElements(data []byte) (elems []element, sound bool) {
	lower := bytes.ToLower(data)
	sound = true
	var stack []int
	for pos := 0; pos < len(data); {
		switch {
		case bytes.HasPrefix(data[pos:], []byte("{{")):
			pos = skipTemplateAction(data, pos)
		case bytes.HasPrefix(data[pos:], []byte("<!--")):
			k := bytes.Index(data[pos:], []byte("-->"))
			if k < 0 {
				return elems, false
			}
			pos += k + 3
		case bytes.HasPrefix(data[pos:], []byte("</")):
			j := pos + 2
			for j < len(data) && isNameByte(lower[j]) {
				j++
			}
			name := string(lower[pos+2 : j])
			end := templateTagEnd(data, j)
			if len(stack) == 0 || elems[stack[len(stack)-1]].tag != name {
				sound = false
				// Recover as a browser would: close back to the matching tag.
				for k := len(stack) - 1; k >= 0; k-- {
					if elems[stack[k]].tag == name {
						for _, open := range stack[k+1:] {
							elems[open].end = pos
						}
						stack = stack[:k+1]
						break
					}
				}
			}
			if len(stack) > 0 && elems[stack[len(stack)-1]].tag == name {
				elems[stack[len(stack)-1]].end = end
				stack = stack[:len(stack)-1]
			}
			pos = end
		case data[pos] == '<' && pos+1 < len(data) && lower[pos+1] >= 'a' && lower[pos+1] <= 'z':
			j := pos + 1
			for j < len(data) && isNameByte(lower[j]) {
				j++
			}
			e := element{tag: string(lower[pos+1 : j]), start: pos, nameEnd: j, openEnd: templateTagEnd(data, j), parent: -1}
			if len(stack) > 0 {
				e.parent = stack[len(stack)-1]
			}
			e.end = e.openEnd
			pos = e.openEnd
			selfClosed := e.openEnd >= 2 && data[e.openEnd-2] == '/'
			switch {
			case voidTags[e.tag] || selfClosed:
			case rawTextTags[e.tag]:
				k := bytes.Index(lower[pos:], []byte("</"+e.tag))
				if k < 0 {
					return append(elems, e), false
				}
				e.end = templateTagEnd(data, pos+k+2+len(e.tag))
				pos = e.end
			default:
				stack = append(stack, len(elems))
			}
			elems = append(elems, e)
		default:
			pos++
		}
	}
	if len(stack) > 0 {
		sound = false
		for _, open := range stack {
			elems[open].end = len(data)
		}
	}
	return elems, sound
}

// locate finds the element a stamp, a tag, and the page's class list name.
// Several elements of one tag can open on a line; the classes tell them
// apart.
func locate(data []byte, elems []element, line int, tag string, classes []string) int {
	first := -1
	for i, e := range elems {
		if e.tag != tag || bytes.Count(data[:e.start], []byte("\n"))+1 != line {
			continue
		}
		if first < 0 {
			first = i
		}
		m := classAttrRe.FindSubmatchIndex(data[e.nameEnd:e.openEnd])
		switch {
		case m == nil && len(classes) == 0:
			return i
		case m != nil && slices.Equal(strings.Fields(string(data[e.nameEnd+m[2]:e.nameEnd+m[3]])), classes):
			return i
		}
	}
	return first
}

// sibling returns the element before (step -1) or after (step +1) elems[i]
// under the same parent, or -1.
func sibling(elems []element, i, step int) int {
	for j := i + step; j >= 0 && j < len(elems); j += step {
		if elems[j].parent == elems[i].parent && (step > 0 && elems[j].start >= elems[i].end || step < 0 && elems[j].end <= elems[i].start) {
			return j
		}
	}
	return -1
}

// snippets are the layers the studio can insert. Each is plain markup with
// no class, so it takes the page's base styles until it is given a style.
var snippets = map[string]string{
	"text":    "<p>New text</p>",
	"heading": "<h2>New heading</h2>",
	"box":     "<div>New box</div>",
	"button":  `<a href="#">New button</a>`,
}

// StructureEdit is one change to a template's structure.
type StructureEdit struct {
	Op      string   `json:"op"` // up, down, move, duplicate, delete, insert, rename
	Source  string   `json:"source"`
	Tag     string   `json:"tag"`
	Classes []string `json:"classes"`
	Kind    string   `json:"kind,omitempty"` // for insert: text, heading, box, button
	Name    string   `json:"name,omitempty"` // for rename

	// For move: the layer to place this one against, and where.
	Dest     *LayerRef `json:"dest,omitempty"`
	Position string    `json:"position,omitempty"` // before, after, inside
}

// LayerRef names an element the way the page knows it.
type LayerRef struct {
	Source  string   `json:"source"`
	Tag     string   `json:"tag"`
	Classes []string `json:"classes"`
}

// EditStructure applies one structure edit and returns the template it wrote.
func (p *Project) EditStructure(edit StructureEdit) (string, error) {
	src, ok := p.TemplateSource(edit.Source)
	if !ok {
		return "", errors.New("studio: this layer has no source stamp; start the app with HYPERCHI_STUDIO=1 to change the page's structure")
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	data, err := p.readFile(src.File)
	if err != nil {
		return "", err
	}
	elems, sound := parseElements(data)
	if !sound && edit.Op != "rename" {
		return "", fmt.Errorf("studio: %s builds part of its structure with template logic or leaves tags unclosed, so the studio will not rearrange it; ask the agent", src.File)
	}
	i := locate(data, elems, src.Line, strings.ToLower(edit.Tag), edit.Classes)
	if i < 0 {
		return "", fmt.Errorf("studio: could not find this layer on %s:%d; the template may have changed since the page loaded", src.File, src.Line)
	}
	e := elems[i]
	var out []byte
	switch edit.Op {
	case "up", "down":
		step := 1
		if edit.Op == "up" {
			step = -1
		}
		j := sibling(elems, i, step)
		if j < 0 {
			return "", errors.New("studio: there is no layer to move past in that direction")
		}
		a, b := elems[j], e // a comes first in the file
		if step > 0 {
			a, b = e, elems[j]
		}
		between := data[a.end:b.start]
		if len(bytes.TrimSpace(between)) > 0 {
			return "", errors.New("studio: template logic or text sits between these two layers, so swapping them would change what the page does; ask the agent")
		}
		out = slices.Concat(data[:a.start], data[b.start:b.end], between, data[a.start:a.end], data[b.end:])
	case "move":
		out, err = p.moveElement(data, elems, i, src.File, edit)
		if err != nil {
			return "", err
		}
	case "duplicate":
		out = slices.Concat(data[:e.end], lead(data, e.start), data[e.start:e.end], data[e.end:])
	case "insert":
		snippet, ok := snippets[edit.Kind]
		if !ok {
			return "", fmt.Errorf("studio: no layer kind %q; choose text, heading, box, or button", edit.Kind)
		}
		out = slices.Concat(data[:e.end], lead(data, e.start), []byte(snippet), data[e.end:])
	case "delete":
		start, end := e.start, e.end
		lineStart := bytes.LastIndexByte(data[:start], '\n') + 1
		if len(bytes.TrimSpace(data[lineStart:start])) == 0 {
			if nl := bytes.IndexByte(data[end:], '\n'); nl >= 0 && len(bytes.TrimSpace(data[end:end+nl])) == 0 {
				start, end = lineStart, end+nl+1
			}
		}
		out = slices.Concat(data[:start], data[end:])
	case "rename":
		out, err = setLayerName(data, e, strings.Join(strings.Fields(edit.Name), " "))
		if err != nil {
			return "", err
		}
	default:
		return "", fmt.Errorf("studio: no structure edit named %q", edit.Op)
	}
	if edit.Op != "rename" {
		if _, sound := parseElements(out); !sound {
			return "", errors.New("studio: that edit would leave the template unbalanced; nothing was written")
		}
	}
	if err := p.commit(map[string][]byte{src.File: data}, map[string][]byte{src.File: out}); err != nil {
		return "", err
	}
	return src.File, nil
}

// lead is what separates an element from one placed after it: a line break
// and the element's own indentation, or a space for an element that shares
// its line.
func lead(data []byte, start int) []byte {
	lineStart := bytes.LastIndexByte(data[:start], '\n') + 1
	if len(bytes.TrimSpace(data[lineStart:start])) == 0 {
		return append([]byte("\n"), data[lineStart:start]...)
	}
	return []byte(" ")
}

// LayerAttr is the attribute that carries a layer's name, set by renaming a
// layer in the studio. It is plain markup, so the name travels with the
// template.
const LayerAttr = "data-layer"

// setLayerName writes, replaces, or (for an empty name) removes the layer
// name on an element's opening tag.
func setLayerName(data []byte, e element, name string) ([]byte, error) {
	if strings.Contains(name, "{{") {
		return nil, errors.New("studio: a layer name may not contain {{, which starts a template action")
	}
	attr := ` ` + LayerAttr + `="` + strings.NewReplacer("&", "&amp;", `"`, "&quot;", "<", "&lt;").Replace(name) + `"`
	open := data[e.nameEnd:e.openEnd]
	if at := bytes.Index(open, []byte(" "+LayerAttr+`="`)); at >= 0 {
		valueEnd := bytes.IndexByte(open[at+len(LayerAttr)+3:], '"')
		if valueEnd < 0 {
			return nil, errors.New("studio: this layer's name attribute is not closed")
		}
		end := e.nameEnd + at + len(LayerAttr) + 3 + valueEnd + 1
		if name == "" {
			attr = ""
		}
		return slices.Concat(data[:e.nameEnd+at], []byte(attr), data[end:]), nil
	}
	if name == "" {
		return data, nil
	}
	return slices.Concat(data[:e.nameEnd], []byte(attr), data[e.nameEnd:]), nil
}

// moveElement takes elems[i] out of the template and puts it before, after,
// or inside another element of the same file.
//
// A move must not change what the template does, so the element may only
// land in the action block it left: the same {{if}} branch, {{range}} body,
// or {{define}}. Carrying it across one would run it a different number of
// times, or with a different dot.
func (p *Project) moveElement(data []byte, elems []element, i int, file string, edit StructureEdit) ([]byte, error) {
	if edit.Dest == nil {
		return nil, errors.New("studio: a move needs a layer to move against")
	}
	destSrc, ok := p.TemplateSource(edit.Dest.Source)
	if !ok {
		return nil, errors.New("studio: the layer you dropped on has no source stamp")
	}
	if destSrc.File != file {
		return nil, fmt.Errorf("studio: these layers come from different templates (%s and %s); a layer can only be moved within its own template", file, destSrc.File)
	}
	j := locate(data, elems, destSrc.Line, strings.ToLower(edit.Dest.Tag), edit.Dest.Classes)
	if j < 0 {
		return nil, fmt.Errorf("studio: could not find the layer you dropped on at %s:%d", destSrc.File, destSrc.Line)
	}
	e, dest := elems[i], elems[j]
	if i == j || dest.start >= e.start && dest.end <= e.end {
		return nil, errors.New("studio: a layer cannot be moved into itself")
	}

	// Where the element goes, and the text that joins it to its new place.
	var at int
	var before, after, indent []byte
	switch edit.Position {
	case "before":
		at, indent = dest.start, lineIndent(data, dest.start)
		if indent != nil {
			after = append([]byte("\n"), indent...)
		} else {
			after = []byte(" ")
		}
	case "after":
		at, indent = dest.end, lineIndent(data, dest.start)
		if indent != nil {
			before = append([]byte("\n"), indent...)
		} else {
			before = []byte(" ")
		}
	case "inside":
		if dest.end == dest.openEnd {
			return nil, fmt.Errorf("studio: a <%s> cannot hold other layers", dest.tag)
		}
		at = bytes.LastIndex(data[:dest.end], []byte("</"))
		if closeIndent := lineIndent(data, at); closeIndent != nil {
			// The closing tag has its own line: the new child gets a line above it.
			indent = append(append([]byte{}, closeIndent...), "    "...)
			for _, child := range elems {
				if child.parent == j {
					if ci := lineIndent(data, child.start); ci != nil {
						indent = ci
					}
					break
				}
			}
			at -= len(closeIndent)
			after = []byte("\n")
			before = indent
		}
	default:
		return nil, fmt.Errorf("studio: place a layer before, after, or inside another; %q is none of them", edit.Position)
	}
	if actionScope(data, e.start) != actionScope(data, at) {
		return nil, errors.New("studio: that would carry the layer across template logic (an {{if}}, {{range}}, or {{with}}), which would change what the page shows; ask the agent")
	}

	// What leaves: the element, and its line when it had one to itself.
	cutStart, cutEnd := e.start, e.end
	own := lineIndent(data, e.start)
	if own != nil {
		if nl := bytes.IndexByte(data[e.end:], '\n'); nl >= 0 && len(bytes.TrimSpace(data[e.end:e.end+nl])) == 0 {
			cutStart, cutEnd = e.start-len(own), e.end+nl+1
		}
	}
	if at > cutStart && at < cutEnd {
		at = cutStart // dropped next to where it already was
	}
	moved := slices.Concat(before, reindent(data[e.start:e.end], own, indent), after)
	if at >= cutEnd {
		return slices.Concat(data[:cutStart], data[cutEnd:at], moved, data[at:]), nil
	}
	return slices.Concat(data[:at], moved, data[at:cutStart], data[cutEnd:]), nil
}

// lineIndent returns the whitespace before pos when nothing else precedes it
// on its line, and nil when something does.
func lineIndent(data []byte, pos int) []byte {
	lineStart := bytes.LastIndexByte(data[:pos], '\n') + 1
	if len(bytes.TrimSpace(data[lineStart:pos])) != 0 {
		return nil
	}
	return data[lineStart:pos:pos]
}

// reindent shifts every line of an element after its first from one
// indentation to another, so a moved block sits at its new depth.
func reindent(text, from, to []byte) []byte {
	if from == nil || to == nil || bytes.Equal(from, to) {
		return text
	}
	lines := bytes.Split(text, []byte("\n"))
	for n := 1; n < len(lines); n++ {
		if rest, ok := bytes.CutPrefix(lines[n], from); ok {
			lines[n] = append(append([]byte{}, to...), rest...)
		}
	}
	return bytes.Join(lines, []byte("\n"))
}

// actionScope identifies the template block that encloses pos: the offset of
// the {{if}}, {{range}}, {{with}}, {{define}}, {{block}}, or {{else}} that
// opened it, or -1 at the top level. An {{else}} starts a scope of its own,
// because its branch runs when the other does not.
func actionScope(data []byte, pos int) int {
	var stack []int
	for at := 0; at < pos; {
		i := bytes.Index(data[at:pos], []byte("{{"))
		if i < 0 {
			break
		}
		at += i
		end := skipTemplateAction(data, at)
		word := strings.TrimLeft(string(data[at+2:min(end, len(data))]), "- \t\r\n")
		switch {
		case hasKeyword(word, "if"), hasKeyword(word, "range"), hasKeyword(word, "with"), hasKeyword(word, "define"), hasKeyword(word, "block"):
			stack = append(stack, at)
		case hasKeyword(word, "else"):
			if len(stack) > 0 {
				stack[len(stack)-1] = at
			}
		case hasKeyword(word, "end"):
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
		}
		at = end
	}
	if len(stack) == 0 {
		return -1
	}
	return stack[len(stack)-1]
}

// hasKeyword reports whether an action's text starts with the keyword as a
// whole word.
func hasKeyword(text, keyword string) bool {
	rest, ok := strings.CutPrefix(text, keyword)
	return ok && (rest == "" || rest[0] == ' ' || rest[0] == '\t' || rest[0] == '\n' || rest[0] == '}' || rest[0] == '-')
}
