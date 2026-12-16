package l5x

import "strings"

// CodeHit is one place SearchCode found its text.
type CodeHit struct{ Ref, Where, Text string }

// SearchCode finds the rungs, lines, steps, transitions, actions and FBD
// elements whose code or comment contains query, case and spaces
// ignored (":= 9" finds ":=9"). total counts every match; the list stops at limit.
func SearchCode(f *File, query string, limit int) (hits []CodeHit, total int) {
	norm := func(s string) string { return strings.Join(strings.Fields(s), " ") }
	bare := func(s string) string { return strings.ToLower(strings.Join(strings.Fields(s), "")) }
	q := bare(query)
	if q == "" || f == nil || f.Controller == nil {
		return nil, 0
	}
	walkUnits(f, true, func(u codeUnit) bool {
		text := norm(u.text)
		if !strings.Contains(bare(text), q) {
			c := norm(u.comment)
			if !strings.Contains(bare(c), q) {
				return true
			}
			text = "// " + c + " // " + text
		}
		total++
		if len(hits) < limit {
			hits = append(hits, CodeHit{u.ref, u.where, text})
		}
		return true
	})
	return hits, total
}
