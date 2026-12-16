package l5x

import (
	"fmt"
	"strings"
)

// Following a value through the logic: from a tag to what is computed from
// it (downstream), or to what it is computed from (upstream). It works on
// whole tags: a member is its tag, so a large structure gathers the flows
// of all its members. Aliases, JSR parameter names and the IF/CASE blocks
// around an ST statement are not followed.

const maxTraceLines = 200

type traceEdge struct {
	from, to string // tag keys
	at       string // routine and place
	cond     bool   // the source is only a condition
}

type traceName struct{ scope, name string }

func (n traceName) String() string {
	if n.scope == "" {
		return n.name
	}
	return n.scope + "." + n.name
}

// TraceText is the trace of tag as an indented tree. scope is as for
// TagReferences; depth is how many steps to follow.
func TraceText(f *File, tag, scope string, upstream bool, depth int) (string, error) {
	// declared maps a key to how the tag is written.
	declared := map[string]traceName{}
	declare := func(scope string, tags []*Tag) {
		for _, t := range tags {
			declared[strings.ToLower(scope+"."+t.Name)] = traceName{scope, t.Name}
		}
	}
	declare("", f.Controller.Tags)
	for _, p := range f.Controller.Programs {
		declare(p.Name, p.Tags)
	}
	// resolve finds the tag a name means in a program; "" for a keyword or
	// anything else that is no tag.
	resolve := func(program, name string) string {
		if rest, ok := strings.CutPrefix(name, remoteMark); ok {
			prog, n, _ := strings.Cut(rest, remoteSep)
			program, name = prog, n
		}
		for _, k := range []string{strings.ToLower(program + "." + name), strings.ToLower("." + name)} {
			if _, ok := declared[k]; ok {
				return k
			}
		}
		return ""
	}

	start := strings.ToLower(strings.TrimPrefix(scope, "Program:") + "." + tag)
	if _, ok := declared[start]; !ok {
		return "", fmt.Errorf("l5x: no tag %q in that scope; a program tag needs scope \"Program:<name>\"", tag)
	}

	next := map[string][]traceEdge{}
	seen := map[traceEdge]bool{}
	walkUnits(f, false, func(u codeUnit) bool {
		if u.kind == "step" {
			return true
		}
		at := u.ref + " " + u.where
		add := func(from, to string, cond bool) {
			a, b := resolve(u.program, from), resolve(u.program, to)
			if a == "" || b == "" || a == b {
				return
			}
			key := traceEdge{from: a, to: b, cond: cond}
			if seen[key] {
				return // one place per link keeps the tree readable
			}
			seen[key] = true
			e := traceEdge{a, b, at, cond}
			if upstream {
				next[b] = append(next[b], e)
			} else {
				next[a] = append(next[a], e)
			}
		}
		for _, fl := range unitFlows(f, u) {
			for _, w := range fl.writes {
				for _, r := range fl.reads {
					add(r, w, false)
				}
				for _, c := range fl.conds {
					add(c, w, true)
				}
			}
		}
		return true
	})

	var b strings.Builder
	arrow, what := "->", "downstream (what is computed from it)"
	if upstream {
		arrow, what = "<-", "upstream (what it is computed from)"
	}
	fmt.Fprintf(&b, "%s %s, %d steps; FBD links are not traced\n%s\n", declared[start], what, depth, declared[start])
	expanded := map[string]bool{start: true}
	lines := 0
	var walk func(key string, level int)
	walk = func(key string, level int) {
		for _, e := range next[key] {
			if lines >= maxTraceLines {
				return
			}
			lines++
			other := e.to
			if upstream {
				other = e.from
			}
			cond := ""
			if e.cond {
				cond = " (condition)"
			}
			fmt.Fprintf(&b, "%s%s %s%s  [%s]\n", strings.Repeat("  ", level), arrow, declared[other], cond, e.at)
			if level < depth && !expanded[other] {
				expanded[other] = true
				walk(other, level+1)
			}
		}
	}
	walk(start, 1)
	switch {
	case lines == 0:
		b.WriteString("no link found\n")
	case lines >= maxTraceLines:
		b.WriteString("… cut short: lower depth\n")
	}
	return b.String(), nil
}
