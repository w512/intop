package ui

import (
	"regexp"

	"github.com/charmbracelet/x/ansi"
)

// Search in the operation details: / asks for text, n and N move between
// matches, esc clears the search. Matching ignores case and styling.

// findMatches returns the byte ranges of query in styled content, as the
// viewport's highlights expect: offsets into the content with its escape
// sequences, while matching only the visible text.
func findMatches(content, query string) [][]int {
	if query == "" {
		return nil
	}
	// plain is the visible text; at[i] is the content offset of plain[i].
	var (
		plain []byte
		at    []int
		state byte
		rest  = content
		off   = 0
	)
	for len(rest) > 0 {
		seq, _, n, next := ansi.DecodeSequence(rest, state, nil)
		state = next
		if n <= 0 {
			break
		}
		if !(seq[0] == 0x1b || seq[0] == 0x9b) {
			for i := 0; i < len(seq); i++ {
				plain = append(plain, seq[i])
				at = append(at, off+i)
			}
		}
		off += n
		rest = rest[n:]
	}
	re := regexp.MustCompile("(?i)" + regexp.QuoteMeta(query))
	found := re.FindAllIndex(plain, -1)
	out := make([][]int, 0, len(found))
	for _, f := range found {
		if f[1] <= f[0] {
			continue
		}
		out = append(out, []int{at[f[0]], at[f[1]-1] + 1})
	}
	return out
}

// applyFind highlights the search in the detail viewport. When jump is
// false the scroll position is kept, so a background refresh does not move
// the view.
func (m *Model) applyFind(jump bool) {
	m.vp.ClearHighlights()
	m.findCount = 0
	if m.findQuery == "" {
		return
	}
	matches := findMatches(m.vp.GetContent(), m.findQuery)
	m.findCount = len(matches)
	if len(matches) == 0 {
		return
	}
	y := m.vp.YOffset()
	if jump {
		m.vp.GotoTop()
	}
	m.vp.SetHighlights(matches)
	if !jump {
		m.vp.SetYOffset(y)
	}
}
