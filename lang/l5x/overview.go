package l5x

import (
	"fmt"
	"sort"
	"strings"
)

// A page to start from: how the programs are scheduled, how a program's
// routines call one another, and what it exchanges with the outside, read
// from the logic rather than from names. An agent or a person new to a
// project reads this before any routine.

const (
	overviewTags    = 25  // tags listed per section
	overviewRoutine = 110 // characters of a routine's one-line description
)

// tagActivity counts what the code does to one declared tag.
type tagActivity struct {
	name, scope, dataType string
	reads, writes         int
	readers, writers      map[string]int // routine -> places
}

// activity is the use of every declared tag, over the programs, or over one
// routine when ref names it ("Program:P/Routine").
func activity(f *File, ref string) map[string]*tagActivity {
	out := map[string]*tagActivity{}
	declare := func(scope string, tags []*Tag) {
		for _, t := range tags {
			out[strings.ToLower(scope+"."+t.Name)] = &tagActivity{name: t.Name, scope: scope, dataType: t.DataType,
				readers: map[string]int{}, writers: map[string]int{}}
		}
	}
	declare("", f.Controller.Tags)
	for _, p := range f.Controller.Programs {
		declare(p.Name, p.Tags)
	}
	resolve := func(program, name string) *tagActivity {
		if rest, ok := strings.CutPrefix(name, remoteMark); ok {
			prog, n, _ := strings.Cut(rest, remoteSep)
			program, name = prog, n
		}
		for _, k := range []string{strings.ToLower(program + "." + name), strings.ToLower("." + name)} {
			if a, ok := out[k]; ok {
				return a
			}
		}
		return nil
	}
	walkUnits(f, false, func(u codeUnit) bool {
		if u.kind == "step" || ref != "" && !strings.EqualFold(u.ref, ref) {
			return true
		}
		reads, writes := map[*tagActivity]bool{}, map[*tagActivity]bool{}
		for _, fl := range unitFlows(f, u) {
			for _, n := range append(append([]string{}, fl.reads...), fl.conds...) {
				if a := resolve(u.program, n); a != nil {
					reads[a] = true
				}
			}
			for _, n := range fl.writes {
				if a := resolve(u.program, n); a != nil {
					writes[a] = true
				}
			}
		}
		for a := range reads {
			a.reads++
			a.readers[u.routine]++
		}
		for a := range writes {
			a.writes++
			a.writers[u.routine]++
		}
		return true
	})
	return out
}

// blurb is the one line that says what a routine is: its description, else
// its first comment.
func blurb(r *Routine) string {
	s := strings.TrimSpace(r.Description)
	if s == "" {
		switch r.Type {
		case "RLL":
			for _, ru := range r.Rungs {
				if c := strings.TrimSpace(ru.Comment); c != "" {
					s = c
					break
				}
			}
		case "ST":
			for _, l := range strings.Split(r.Text, "\n") {
				l = strings.TrimSpace(l)
				if rest, ok := strings.CutPrefix(l, "//"); ok {
					l = strings.Trim(strings.TrimSpace(rest), "=-_* ")
				} else if rest, ok := strings.CutPrefix(l, "(*"); ok {
					l = strings.Trim(strings.TrimSuffix(strings.TrimSpace(rest), "*)"), "=-_* ")
				} else {
					continue
				}
				if l != "" {
					s = l
					break
				}
			}
		}
	}
	s = firstWords(s)
	if r := []rune(s); len(r) > overviewRoutine {
		s = string(r[:overviewRoutine]) + "…"
	}
	return s
}

// firstWords is the first line of a comment that has words in it, without
// the stars and rules that frame it.
func firstWords(s string) string {
	for _, l := range strings.Split(s, "\n") {
		l = strings.TrimSpace(strings.Trim(strings.TrimSpace(l), "*=-_# "))
		if strings.ContainsFunc(l, func(r rune) bool { return r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' }) {
			return strings.Join(strings.Fields(l), " ")
		}
	}
	return ""
}

func routineSize(o owned) string {
	switch o.r.Type {
	case "RLL":
		return fmt.Sprintf("%d rungs", len(o.r.Rungs))
	case "ST":
		return fmt.Sprintf("%d lines", len(strings.Split(strings.TrimRight(o.r.Text, "\n"), "\n")))
	case "SFC":
		if m, err := drawSFC(o); err == nil {
			return fmt.Sprintf("%d steps", len(m.Steps))
		}
	}
	return ""
}

// OverviewText is the page for the whole controller, or for one program.
func OverviewText(f *File, program string) (string, error) {
	if f == nil || f.Controller == nil {
		return "", fmt.Errorf("l5x: no controller")
	}
	o := ProjectOutline(f)
	var b strings.Builder
	fmt.Fprintf(&b, "Controller %s\n", o.Controller)
	for _, t := range o.Tasks {
		rate := ""
		if t.RateMs > 0 {
			rate = fmt.Sprintf(" every %g ms", t.RateMs)
		}
		fmt.Fprintf(&b, "Task %s (%s%s): %s\n", t.Name, strings.ToLower(t.Type), rate, strings.Join(t.Programs, ", "))
	}
	if program == "" {
		b.WriteString("\nPrograms (ask for one to get its routines and what it exchanges)\n")
		for _, p := range f.Controller.Programs {
			fmt.Fprintf(&b, "  %s: %d routines, %d tags, main %s", p.Name, len(p.Routines), len(p.Tags), p.MainRoutineName)
			if p.Disabled {
				b.WriteString(", disabled")
			}
			if d := strings.Join(strings.Fields(p.Description), " "); d != "" {
				fmt.Fprintf(&b, " — %s", d)
			}
			b.WriteString("\n")
		}
		if len(f.Controller.AOIs) > 0 {
			var names []string
			for _, a := range f.Controller.AOIs {
				names = append(names, a.Name)
			}
			fmt.Fprintf(&b, "Add-On Instructions: %s (the aoi tool shows one with its calls)\n", strings.Join(names, ", "))
		}
		return b.String(), nil
	}

	var prog *Program
	for _, p := range f.Controller.Programs {
		if strings.EqualFold(p.Name, program) || strings.EqualFold("Program:"+p.Name, program) {
			prog = p
		}
	}
	if prog == nil {
		var names []string
		for _, p := range f.Controller.Programs {
			names = append(names, p.Name)
		}
		return "", fmt.Errorf("l5x: no program %q (have: %s)", program, strings.Join(names, ", "))
	}
	fmt.Fprintf(&b, "\nProgram %s: %d routines, %d tags, main routine %s\n", prog.Name, len(prog.Routines), len(prog.Tags), prog.MainRoutineName)
	if d := strings.Join(strings.Fields(prog.Description), " "); d != "" {
		fmt.Fprintf(&b, "%s\n", d)
	}

	byName := map[string]owned{}
	var order []string
	for _, ow := range allRoutines(f, false) {
		if ow.owner == prog.Name {
			byName[ow.r.Name] = ow
			order = append(order, ow.r.Name)
		}
	}
	callees := map[string][]string{}
	called := map[string]bool{}
	for _, c := range Calls(f) {
		from, ok1 := strings.CutPrefix(c.From, "Program:"+prog.Name+"/")
		to, ok2 := strings.CutPrefix(c.To, "Program:"+prog.Name+"/")
		if ok1 && ok2 {
			callees[from] = append(callees[from], to)
			called[to] = true
		}
	}
	line := func(depth int, name string, again bool) {
		ow, ok := byName[name]
		if !ok {
			fmt.Fprintf(&b, "%s%s (not found)\n", strings.Repeat("  ", depth), name)
			return
		}
		extra := ow.r.Type
		if sz := routineSize(ow); sz != "" {
			extra += ", " + sz
		}
		text := fmt.Sprintf("%s%s (%s)", strings.Repeat("  ", depth), name, extra)
		if again {
			text += " — see above"
		} else if d := blurb(ow.r); d != "" {
			text += " — " + d
		}
		b.WriteString(text + "\n")
	}
	b.WriteString("\nRoutines, as the main routine calls them (JSR)\n")
	seen := map[string]bool{}
	var walk func(string, int)
	walk = func(name string, depth int) {
		again := seen[name]
		line(depth, name, again)
		if again {
			return
		}
		seen[name] = true
		for _, c := range callees[name] {
			walk(c, depth+1)
		}
	}
	walk(prog.MainRoutineName, 1)
	var loose []string
	for _, n := range order {
		if !seen[n] {
			loose = append(loose, n)
		}
	}
	if len(loose) > 0 {
		b.WriteString("\nNot reached from the main routine (called by an instruction this does not follow, or unused)\n")
		for _, n := range loose {
			line(1, n, false)
		}
	}

	act := activity(f, "")
	var inputs, outputs, exchanges []*tagActivity
	for _, a := range act {
		if a.scope != "" && !strings.EqualFold(a.scope, prog.Name) {
			continue
		}
		if a.scope == "" && !touches(a, prog.Name) {
			continue
		}
		if strings.HasPrefix(strings.ToUpper(a.dataType), "SFC_") {
			continue // written by the chart, not the outside
		}
		switch {
		case a.reads > 0 && a.writes == 0:
			inputs = append(inputs, a)
		case a.writes > 0 && a.reads == 0:
			outputs = append(outputs, a)
		}
		if strings.Contains(strings.ToLower(a.dataType), "exch") || strings.Contains(strings.ToLower(a.name), "exch") {
			exchanges = append(exchanges, a)
		}
	}
	list := func(title string, tags []*tagActivity, side func(*tagActivity) map[string]int) {
		if len(tags) == 0 {
			return
		}
		sort.Slice(tags, func(i, j int) bool {
			if wi, wj := tags[i].reads+tags[i].writes, tags[j].reads+tags[j].writes; wi != wj {
				return wi > wj
			}
			return tags[i].name < tags[j].name
		})
		fmt.Fprintf(&b, "\n%s (%d", title, len(tags))
		if len(tags) > overviewTags {
			fmt.Fprintf(&b, ", %d with the most uses", overviewTags)
			tags = tags[:overviewTags]
		}
		b.WriteString(")\n")
		for _, a := range tags {
			fmt.Fprintf(&b, "  %s : %s — %s\n", a.name, a.dataType, topRoutines(side(a)))
		}
	}
	list("Read by the code and never written by it: set from outside (HMI, PC, robot, I/O) or constant", inputs, func(a *tagActivity) map[string]int { return a.readers })
	list("Written by the code and never read by it: for the outside (I/O, PC, HMI)", outputs, func(a *tagActivity) map[string]int { return a.writers })
	if len(exchanges) > 0 {
		sort.Slice(exchanges, func(i, j int) bool { return exchanges[i].name < exchanges[j].name })
		fmt.Fprintf(&b, "\nExchange structures (a data type or a name with \"exch\"; who writes and who reads)\n")
		for i, a := range exchanges {
			if i == overviewTags {
				fmt.Fprintf(&b, "  … %d more\n", len(exchanges)-i)
				break
			}
			fmt.Fprintf(&b, "  %s : %s — written by %s; read by %s\n", a.name, a.dataType, topRoutines(a.writers), topRoutines(a.readers))
		}
	}
	return b.String(), nil
}

// touches says a controller tag is used by a routine of the program.
func touches(a *tagActivity, program string) bool {
	for r := range a.readers {
		if strings.HasPrefix(r, program+"/") {
			return true
		}
	}
	for r := range a.writers {
		if strings.HasPrefix(r, program+"/") {
			return true
		}
	}
	return false
}

// topRoutines names where a tag is used: the busiest routines first.
func topRoutines(m map[string]int) string {
	if len(m) == 0 {
		return "no code"
	}
	type kv struct {
		r string
		n int
	}
	var all []kv
	for r, n := range m {
		all = append(all, kv{r, n})
	}
	sort.Slice(all, func(i, j int) bool { return all[i].n > all[j].n || all[i].n == all[j].n && all[i].r < all[j].r })
	var out []string
	for i, x := range all {
		if i == 3 {
			out = append(out, fmt.Sprintf("%d more", len(all)-i))
			break
		}
		out = append(out, x.r)
	}
	return strings.Join(out, ", ")
}
