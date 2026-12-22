package studio

import (
	"bytes"
	"fmt"
	"strings"
)

// Show the divergent span with the on-disk content first and proposed
// restoration second. Cap both sides so a minified sheet fits in the dialog.
func undoDiff(current, before []byte) string {
	old, newLines := bytes.Split(current, []byte("\n")), bytes.Split(before, []byte("\n"))
	start := 0
	for start < len(old) && start < len(newLines) && bytes.Equal(old[start], newLines[start]) {
		start++
	}
	end, nextEnd := len(old), len(newLines)
	for end > start && nextEnd > start && bytes.Equal(old[end-1], newLines[nextEnd-1]) {
		end--
		nextEnd--
	}
	var out strings.Builder
	fmt.Fprintf(&out, "@@ -%d,%d +%d,%d @@\n", start+1, end-start, start+1, nextEnd-start)
	write := func(prefix string, lines [][]byte) {
		for _, line := range lines[:min(len(lines), 40)] {
			out.WriteString(prefix)
			if len(line) > 300 {
				out.Write(line[:300])
				out.WriteString("…")
			} else {
				out.Write(line)
			}
			out.WriteByte('\n')
		}
		if len(lines) > 40 {
			fmt.Fprintf(&out, "… %d more lines\n", len(lines)-40)
		}
	}
	write("-", old[start:end])
	write("+", newLines[start:nextEnd])
	return out.String()
}
