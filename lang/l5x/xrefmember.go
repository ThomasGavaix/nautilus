package l5x

import (
	"regexp"
	"strings"
)

// Uses of one member of a tag ("Exch.really_done"), and of an Add-On
// Instruction's own parameters and local tags.
//
// A member's uses are found by naming it in the code: the flow analysis
// knows whole tags only, so each mention of the member is first replaced by
// a name of its own and the flows are read again. A use of the whole tag
// (the tag passed to an instruction, copied with CPS) reaches every member:
// it is reported too, marked Via "whole tag".

const (
	memberMark = "zzMem0"
	otherMark  = "zzOth0"
)

// operandStart is what may precede a tag's name: not part of a longer name,
// nor a member of another tag, nor a \Program.Tag reference.
const operandStart = `(^|[^A-Za-z0-9_.\\])`

// memberPatterns builds what finds name.member, any other member of name,
// and the whole tag. member is "Run", ".Run", "[6].PRE" or "Result.fit_ok".
func memberPatterns(name, member string) (mem, other, whole *regexp.Regexp) {
	n := regexp.QuoteMeta(name)
	member = strings.TrimSpace(member)
	path, element := "", `(?:\[[^\]]*\])?`
	if strings.HasPrefix(member, "[") {
		// An element's member: the whole tag reaches it as the tag itself
		// or as that element, not as another one.
		path = regexp.QuoteMeta(member)
		if i := strings.Index(member, "]"); i > 0 {
			element = `(?:` + regexp.QuoteMeta(member[:i+1]) + `)?`
		}
	} else {
		path = `(?:\[[^\]]*\])?\.` + regexp.QuoteMeta(strings.TrimPrefix(member, "."))
	}
	mem = regexp.MustCompile(`(?i)` + operandStart + `(` + n + path + `)(?:[^A-Za-z0-9_]|$)`)
	other = regexp.MustCompile(`(?i)` + operandStart + `(` + n + `(?:\[[^\]]*\])?\.[A-Za-z_][A-Za-z0-9_]*)`)
	whole = regexp.MustCompile(`(?i)` + operandStart + n + element + `(?:[^A-Za-z0-9_.\[]|$)`)
	return mem, other, whole
}

// replaceGroup2 puts with in place of each match's second group.
func replaceGroup2(re *regexp.Regexp, s, with string) (string, bool) {
	var b strings.Builder
	found := false
	pos := 0
	for pos <= len(s) {
		m := re.FindStringSubmatchIndex(s[pos:])
		if m == nil {
			break
		}
		found = true
		b.WriteString(s[pos : pos+m[4]])
		b.WriteString(with)
		pos += m[5]
	}
	b.WriteString(s[pos:])
	return b.String(), found
}

// memberAccess reads one unit's flows for the member and for the whole tag.
// hit says the member is named; whole says the whole tag is.
func memberAccess(f *File, u codeUnit, name, member string, patterns [3]*regexp.Regexp) (access string, hit, whole bool) {
	text, hit := replaceGroup2(patterns[0], u.text, memberMark)
	text, _ = replaceGroup2(patterns[1], text, otherMark)
	whole = patterns[2].MatchString(text)
	if !hit && !whole {
		return "", false, false
	}
	u.text = text
	flows := unitFlows(f, u)
	var a string
	if hit {
		a = accessOf(flows, memberMark)
	}
	if whole {
		a = mergeAccess(a, accessOf(flows, name))
	}
	return a, hit, whole
}

// mergeAccess is what two accesses make together.
func mergeAccess(a, b string) string {
	if a == b || b == "" {
		return a
	}
	if a == "" {
		return b
	}
	if a == "?" {
		return b
	}
	if b == "?" {
		return a
	}
	return "read/write"
}
