package main

import (
	"fmt"
	"slices"
	"testing"
)

func TestLeavesKeepOrderAndPositions(t *testing.T) {
	if got := leaves(nil); len(got) != 0 {
		t.Errorf("no hits made %d leaves", len(got))
	}
	hits := make([]Hit, leafSize*2+1)
	for i := range hits {
		hits[i].Title = fmt.Sprintf("entry %d", i+1)
	}
	got := leaves(hits)
	if len(got) != 3 {
		t.Fatalf("%d leaves, want 3", len(got))
	}
	next := 1
	for _, l := range got {
		if l.From != next || l.To != l.From+len(l.Hits)-1 {
			t.Errorf("leaf runs %d to %d with %d hits, want it to start at %d", l.From, l.To, len(l.Hits), next)
		}
		if l.First() != fmt.Sprintf("entry %d", l.From) || l.Last() != fmt.Sprintf("entry %d", l.To) {
			t.Errorf("guide words %q and %q on leaf %d to %d", l.First(), l.Last(), l.From, l.To)
		}
		next = l.To + 1
	}
}

func TestTypeTabsListEveryType(t *testing.T) {
	got := typeTabs([]Facet{{Name: TypeScript, Count: 2}, {Name: TypeConfig, Count: 7}})
	want := []Facet{{TypeMarkdown, 0}, {TypeText, 0}, {TypeConfig, 7}, {TypeScript, 2}, {TypeOther, 0}}
	if !slices.Equal(got, want) {
		t.Errorf("tabs %v, want %v", got, want)
	}
}

func TestSubjectsAreTheMostUsedInAlphabeticalOrder(t *testing.T) {
	var tags []Facet // sorted by use, as Facets returns them
	for i := range openSubjects + 5 {
		tags = append(tags, Facet{Name: fmt.Sprintf("tag%02d", 90-i), Count: 100 - i})
	}
	first := tags[0]
	got := subjects(tags)
	if len(got) != openSubjects || !slices.IsSortedFunc(got, func(a, b Facet) int { return slices.Compare([]byte(a.Name), []byte(b.Name)) }) {
		t.Errorf("subjects %v", got)
	}
	if !slices.Contains(got, first) || slices.Contains(got, tags[len(tags)-1]) {
		t.Error("subjects are not the most used tags")
	}
	if tags[0] != first {
		t.Error("subjects reordered the caller's tags")
	}
}

// The thumb tabs filter without scripts, so the form must carry the type.
func TestTypeTabsAreFormControls(t *testing.T) {
	s := testSite(t, sampleLibrary)
	_, page := get(t, s, "/?q=nginx&type=config")
	mustContain(t, page, `<input type="radio" name="type" value="config" checked>`, `<input type="radio" name="type" value="script">`)
	mustNotContain(t, page, `<input type="radio" name="type" value="" checked>`)
	_, opening := get(t, s, "/")
	mustContain(t, opening, "data-opening", `href="/?tag=nginx"`, `id="subjects-heading"`)
	mustNotContain(t, page, `id="subjects-heading"`)
}
