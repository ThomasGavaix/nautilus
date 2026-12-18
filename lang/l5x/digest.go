package l5x

import (
	"fmt"
	"sort"
	"strings"
)

// What one routine does, without reading it: what it calls and is called
// by, the tags it writes and reads, and for each the other routines on the
// other side of it. The same questions a person asks when a routine is open
// and the next thing to read is not yet clear.

const digestTags = 30

// DigestText summarises the routine ref.
func DigestText(f *File, ref string) (string, error) {
	o, err := findRoutine(f, ref, true)
	if err != nil {
		return "", err
	}
	full := o.scope + "/" + o.r.Name
	var b strings.Builder
	extra := o.r.Type
	if sz := routineSize(o); sz != "" {
		extra += ", " + sz
	}
	fmt.Fprintf(&b, "%s (%s)", full, extra)
	if d := blurb(o.r); d != "" {
		fmt.Fprintf(&b, " — %s", d)
	}
	b.WriteString("\n")

	var calls, callers []string
	for _, c := range Calls(f) {
		if strings.EqualFold(c.From, full) {
			calls = append(calls, c.To)
		}
		if strings.EqualFold(c.To, full) {
			callers = append(callers, c.From)
		}
	}
	short := func(l []string) string {
		if len(l) == 0 {
			return "nothing"
		}
		out := make([]string, len(l))
		for i, r := range l {
			out[i] = strings.TrimPrefix(r, o.scope+"/")
		}
		return strings.Join(out, ", ")
	}
	fmt.Fprintf(&b, "Called by %s\nCalls %s\n", short(callers), short(calls))
	if strings.HasPrefix(o.scope, "AOI:") {
		b.WriteString("An Add-On Instruction's logic names its parameters and local tags, not the project's tags: the aoi tool gives each call and what is bound to each parameter.\n")
		return b.String(), nil
	}

	self := o.owner + "/" + o.r.Name // how the activity names a routine
	local, global := activity(f, full), activity(f, "")
	type row struct {
		a      *tagActivity
		places int
		others string
	}
	var writes, reads, both []row
	for key, a := range local {
		if a.reads+a.writes == 0 || strings.HasPrefix(strings.ToUpper(a.dataType), "SFC_") {
			continue // not used here, or the chart's own step
		}
		g := global[key]
		switch {
		case a.writes > 0 && a.reads > 0:
			both = append(both, row{a, a.reads + a.writes, elsewhereBoth(g, self)})
		case a.writes > 0:
			writes = append(writes, row{a, a.writes, "read by " + elsewhereList(g.readers, self)})
		default:
			reads = append(reads, row{a, a.reads, "written by " + elsewhereList(g.writers, self)})
		}
	}
	show := func(title string, rows []row) {
		if len(rows) == 0 {
			return
		}
		sort.Slice(rows, func(i, j int) bool {
			if rows[i].places != rows[j].places {
				return rows[i].places > rows[j].places
			}
			return rows[i].a.name < rows[j].a.name
		})
		fmt.Fprintf(&b, "\n%s (%d", title, len(rows))
		if len(rows) > digestTags {
			fmt.Fprintf(&b, ", %d with the most uses", digestTags)
			rows = rows[:digestTags]
		}
		b.WriteString(")\n")
		for _, r := range rows {
			fmt.Fprintf(&b, "  %s : %s (%d) — %s\n", r.a.name, r.a.dataType, r.places, r.others)
		}
	}
	show("Writes", writes)
	show("Reads", reads)
	show("Reads and writes", both)
	if len(writes)+len(reads)+len(both) == 0 {
		b.WriteString("\nno tag of the project is used here\n")
	}
	return b.String(), nil
}

// elsewhereList names the routines of m other than self.
func elsewhereList(m map[string]int, self string) string {
	other := map[string]int{}
	for r, n := range m {
		if !strings.EqualFold(r, self) {
			other[r] = n
		}
	}
	if len(other) == 0 {
		return "no other code (the outside, or a constant)"
	}
	return topRoutines(other)
}

// elsewhereBoth says who else reads and writes a tag this routine does both
// with.
func elsewhereBoth(g *tagActivity, self string) string {
	count := func(m map[string]int) int {
		n := 0
		for r := range m {
			if !strings.EqualFold(r, self) {
				n++
			}
		}
		return n
	}
	r, w := count(g.readers), count(g.writers)
	if r == 0 && w == 0 {
		return "used by this routine only"
	}
	return fmt.Sprintf("also read by %d and written by %d other routines", r, w)
}
