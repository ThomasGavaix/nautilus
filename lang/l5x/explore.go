package l5x

import (
	"fmt"
	"regexp"
	"strings"
)

// A project read as text, for a person or an agent that wants to understand
// it without Logix Designer: its structure, one routine at a time, its tags
// and which routine calls which.

// ProjectText is the Controller Organizer as indented text.
func ProjectText(f *File) string {
	o := ProjectOutline(f)
	var b strings.Builder
	fmt.Fprintf(&b, "Controller %s\n", o.Controller)
	routines := func(rs []OutlineRoutine) {
		for _, r := range rs {
			fmt.Fprintf(&b, "    %s (%s)\n", r.Ref, r.Type)
		}
	}
	for _, t := range o.Tasks {
		fmt.Fprintf(&b, "Task %s (%s): %s\n", t.Name, t.Type, strings.Join(t.Programs, ", "))
	}
	for _, p := range o.Programs {
		fmt.Fprintf(&b, "Program %s: main routine %s, %d tags\n", p.Name, p.Main, len(p.Tags))
		routines(p.Routines)
	}
	for _, a := range o.AOIs {
		fmt.Fprintf(&b, "Add-On Instruction %s\n", a.Name)
		routines(a.Routines)
	}
	fmt.Fprintf(&b, "%d controller tags, %d data types, %d I/O modules\n", len(o.Tags), len(o.DataTypes), len(o.Modules))
	for _, m := range o.Modules {
		fmt.Fprintf(&b, "  module %s %s under %s %s\n", m.Name, m.Catalog, m.Parent, m.Address)
	}
	return b.String()
}

// RoutineText is one routine as text. ref is a name, "Program/Routine" or
// an OutlineRoutine.Ref.
func RoutineText(f *File, ref string) (string, error) {
	o, err := findRoutine(f, ref, true)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s/%s (%s)\n", o.scope, o.r.Name, o.r.Type)
	if o.r.Description != "" {
		fmt.Fprintln(&b, o.r.Description)
	}
	switch o.r.Type {
	case "RLL":
		for _, ru := range o.r.Rungs {
			fmt.Fprintf(&b, "\nrung %d\n", ru.Number)
			if c := strings.TrimSpace(ru.Comment); c != "" {
				fmt.Fprintf(&b, "  // %s\n", strings.ReplaceAll(c, "\n", "\n  // "))
			}
			fmt.Fprintf(&b, "  %s\n", strings.TrimSpace(ru.Text))
		}
	case "ST":
		b.WriteString("\n" + o.r.Text)
	case "SFC":
		m, err := drawSFC(o)
		if err != nil {
			return "", err
		}
		b.WriteString("\nSteps\n")
		for _, s := range m.Steps {
			initial := ""
			if s.Initial {
				initial = " (initial)"
			}
			fmt.Fprintf(&b, "  %s%s\n", s.Name, initial)
			for _, a := range s.Actions {
				fmt.Fprintf(&b, "    %s %s\n", a.Qualifier, a.Target)
			}
		}
		b.WriteString("\nTransitions\n")
		conds := sfcConditions(o)
		for _, t := range m.Trans {
			cond, ok := conds[t.Name]
			if !ok {
				cond = t.Cond
			}
			fmt.Fprintf(&b, "  %s: %s -> %s when %s\n", t.Name, strings.Join(t.From, "+"), strings.Join(t.To, "+"), conditionText(cond))
		}
		b.WriteString("\nActions\n")
		for _, a := range m.Actions {
			fmt.Fprintf(&b, "  %s:\n    %s\n", a.Name, strings.ReplaceAll(a.Body, "\n", "\n    "))
		}
	default:
		return "", fmt.Errorf("l5x: %s routines cannot be read as text yet", o.r.Type)
	}
	return b.String(), nil
}

// TagHit is one tag found by SearchTags.
type TagHit struct {
	OutlineTag
	Scope string // "" controller, else "Program:<name>"
}

// SearchTags finds tags whose name or description contains query, case
// ignored, controller tags first. total counts every match; the list stops
// at limit.
func SearchTags(f *File, query string, limit int) (hits []TagHit, total int) {
	o := ProjectOutline(f)
	q := strings.ToLower(query)
	add := func(ts []OutlineTag, scope string) {
		for _, t := range ts {
			if !strings.Contains(strings.ToLower(t.Name), q) && !strings.Contains(strings.ToLower(t.Description), q) {
				continue
			}
			total++
			if len(hits) < limit {
				hits = append(hits, TagHit{t, scope})
			}
		}
	}
	add(o.Tags, "")
	for _, p := range o.Programs {
		add(p.Tags, "Program:"+p.Name)
	}
	return hits, total
}

var jsrCall = regexp.MustCompile(`(?i)\bJSR\s*\(\s*([A-Za-z0-9_]+)`)

// Call is one routine calling another with JSR.
type Call struct{ From, To string } // OutlineRoutine.Ref

// Calls lists every JSR in the programs' ladder, ST and SFC routines, once
// per caller and callee. JSR reaches a routine of the same program.
func Calls(f *File) []Call {
	var out []Call
	if f == nil || f.Controller == nil {
		return out
	}
	seen := map[Call]bool{}
	for _, o := range allRoutines(f, false) {
		var texts []string
		switch o.r.Type {
		case "RLL":
			for _, ru := range o.r.Rungs {
				texts = append(texts, ru.Text)
			}
		case "ST":
			texts = append(texts, o.r.Text)
		case "SFC":
			if m, err := drawSFC(o); err == nil {
				for _, a := range m.Actions {
					texts = append(texts, a.Body)
				}
			}
		}
		for _, t := range texts {
			for _, m := range jsrCall.FindAllStringSubmatch(t, -1) {
				c := Call{o.scope + "/" + o.r.Name, o.scope + "/" + m[1]}
				if !seen[c] {
					seen[c] = true
					out = append(out, c)
				}
			}
		}
	}
	return out
}
