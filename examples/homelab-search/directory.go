package main

import (
	"slices"
	"strings"
)

// The page is set like a printed directory: results fill numbered leaves,
// each with its own guide words, and the opening page carries a short index
// of subjects beside the first leaf.
const (
	leafSize     = 18 // entries on one leaf, about a screenful in three columns
	openSubjects = 28 // subjects listed on the opening page
)

// leaf is one page of the directory. From and To are the positions of its
// first and last entries in the whole result, counted from 1.
type leaf struct {
	From, To int
	Hits     []Hit
}

// First and Last are the leaf's guide words, the titles at its two ends.
func (l leaf) First() string { return l.Hits[0].Title }

// Last is the second guide word.
func (l leaf) Last() string { return l.Hits[len(l.Hits)-1].Title }

// leaves splits hits into leaves in order.
func leaves(hits []Hit) []leaf {
	var out []leaf
	from := 1
	for chunk := range slices.Chunk(hits, leafSize) {
		out = append(out, leaf{From: from, To: from + len(chunk) - 1, Hits: chunk})
		from += len(chunk)
	}
	return out
}

// typeTabs returns one thumb tab per document type in the order of Types, so
// the page edge keeps its shape when the library has no files of a type.
func typeTabs(counted []Facet) []Facet {
	tabs := make([]Facet, len(Types))
	for i, name := range Types {
		tabs[i].Name = name
		for _, f := range counted {
			if f.Name == name {
				tabs[i].Count = f.Count
			}
		}
	}
	return tabs
}

// subjects returns the most used tags in alphabetical order. tags arrives
// sorted by use.
func subjects(tags []Facet) []Facet {
	out := slices.Clone(tags[:min(len(tags), openSubjects)])
	slices.SortFunc(out, func(a, b Facet) int { return strings.Compare(a.Name, b.Name) })
	return out
}
