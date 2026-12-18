package l5x

import (
	"regexp"
	"strings"
)

// Where a tag is used: the question a person asks first when reading a
// controller they did not write. Ladder rungs, structured text lines, SFC
// steps, transitions and actions, and FBD elements are searched.
//
// A hit is a word match on the tag's name as an operand's base: "Motor"
// matches Motor, Motor.Run and Motor[2].Run, never Pump.Motor (a member of
// another tag) nor Motor2. Logix names compare case-insensitively. An alias
// tag is its own name here: uses through its target are not followed.

// TagUse is one place a tag is used.
type TagUse struct {
	Ref     string `json:"ref"`     // the routine, as OutlineRoutine.Ref
	Kind    string `json:"kind"`    // rung | line | step | transition | action | fbd
	Where   string `json:"where"`   // "rung 19", "line 4", "step S[1]"
	Text    string `json:"text"`    // the rung, line or condition, trimmed
	Line    int    `json:"line"`    // 1-based line of the routine in the source
	Routine string `json:"routine"` // Program/Routine, for display
	// Access is "read", "write", "read/write", "?" (an instruction whose
	// direction is not tabled) or "" (named in a comment only).
	Access string `json:"access,omitempty"`
	// Via is "whole tag" when a member was asked for and the use is of the
	// whole tag, which reaches the member without naming it.
	Via string `json:"via,omitempty"`
	// Name is the name the code uses here when it is not the one searched:
	// an alias of the tag, or the target of an alias.
	Name string `json:"name,omitempty"`
	// What Present adds, so that a list shows a use without deciding anything:
	Writes bool   `json:"writes,omitempty"` // it changes the tag, or may (direction not known)
	Mark   string `json:"mark,omitempty"`   // the name to mark in the code here
	Label  string `json:"label,omitempty"`  // Text, led by the way the tag is reached when not by its own name
	Does   string `json:"does,omitempty"`   // what the use does to the tag, in words
	Full   string `json:"-"`                // Text without the clip
}

// ChangesTag says the use writes the tag, or may: an instruction whose
// direction is not known is not ruled out.
func (u TagUse) ChangesTag() bool {
	return u.Access == "write" || u.Access == "read/write" || u.Access == "?"
}

// TagRefs are the uses of one tag.
type TagRefs struct {
	Tag       string   `json:"tag"`
	Scope     string   `json:"scope,omitempty"` // "" controller, else "Program:<name>"
	Uses      []TagUse `json:"uses"`
	Truncated bool     `json:"truncated,omitempty"`
	// Groups are Uses by routine, in the order the routines were first met;
	// Summary says what the list holds. Both are set by Present.
	Groups  []UseGroup `json:"groups,omitempty"`
	Summary string     `json:"summary,omitempty"`
}

// UseGroup is the uses of one routine.
type UseGroup struct {
	Routine string   `json:"routine"` // Program/Routine, for display
	Ref     string   `json:"ref"`     // as OutlineRoutine.Ref
	Uses    []TagUse `json:"uses"`
}

const maxTagUses = 1000

// TagReferences lists where the tag called name is used. scope is "" for a
// controller tag, else "Program:<name>" for that program's own tag: a
// program tag is visible in its program only, and a controller tag in every
// program that has not declared a tag of the same name (which shadows it).
// "AOI:<name>" searches a parameter or local tag of that Add-On Instruction
// in the routines of its definition.
func TagReferences(f *File, name, scope string) TagRefs {
	return TagReferencesMember(f, name, scope, "")
}

// TagReferencesMember is TagReferences for one member of the tag: "Run",
// "[6].PRE", "Result.fit_ok". The uses of the whole tag, which reach the
// member without naming it, are listed with it and marked Via.
func TagReferencesMember(f *File, name, scope, member string) TagRefs {
	out := TagRefs{Tag: name, Scope: scope, Uses: []TagUse{}}
	if f == nil || f.Controller == nil || name == "" {
		return out
	}
	re := regexp.MustCompile(`(?i)(?:^|[^A-Za-z0-9_.])` + regexp.QuoteMeta(name) + `(?:[^A-Za-z0-9_]|$)`)
	aoi, inAOI := strings.CutPrefix(scope, "AOI:")
	// A program's own tag is also reached from another program as
	// \Program.Tag (a safety tag read from the standard task, say).
	var remote *regexp.Regexp
	if prog, ok := strings.CutPrefix(scope, "Program:"); ok {
		remote = regexp.MustCompile(`(?i)\\` + regexp.QuoteMeta(prog) + `\.` + regexp.QuoteMeta(name) + `(?:[^A-Za-z0-9_]|$)`)
	}
	var patterns [3]*regexp.Regexp
	if member != "" {
		patterns[0], patterns[1], patterns[2] = memberPatterns(name, member)
	}
	own := map[string]*Program{}
	for _, p := range f.Controller.Programs {
		own[p.Name] = p
	}
	walkUnits(f, inAOI, func(u codeUnit) bool {
		match, asName := re, name
		switch {
		case inAOI:
			if !strings.HasPrefix(strings.ToLower(u.ref), strings.ToLower("AOI:"+aoi+"/")) {
				return true
			}
		case scope != "" && !strings.EqualFold(scope, "Program:"+u.program):
			if remote == nil || member != "" {
				return true
			}
			match = remote
			asName = remoteMark + strings.TrimPrefix(scope, "Program:") + remoteSep + name
		case scope == "" && declares(own[u.program], name):
			return true
		}
		if !match.MatchString(u.text) && !(u.kind == "transition" && match.MatchString(u.comment)) &&
			!(u.kind == "action" && match.MatchString(u.comment)) {
			return true
		}
		access, via := "", ""
		if member == "" {
			access = accessOf(unitFlows(f, u), asName)
		} else {
			a, hit, whole := memberAccess(f, u, name, member, patterns)
			if !hit && !whole {
				return true
			}
			access = a
			if !hit {
				via = "whole tag"
			}
		}
		if len(out.Uses) >= maxTagUses {
			out.Truncated = true
			return false
		}
		out.Uses = append(out.Uses, TagUse{Ref: u.ref, Kind: u.kind, Where: u.where, Text: clipUse(u.text), Full: strings.Join(strings.Fields(u.text), " "),
			Access: access, Via: via, Line: u.line, Routine: u.routine})
		return true
	})
	return out
}

func declares(p *Program, name string) bool {
	for _, t := range p.Tags {
		if strings.EqualFold(t.Name, name) {
			return true
		}
	}
	return false
}

// clip keeps a rung or line readable in a list.
func clipUse(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > 200 {
		return string(r[:200]) + "…"
	}
	return s
}
