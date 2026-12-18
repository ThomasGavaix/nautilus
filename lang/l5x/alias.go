package l5x

import (
	"strings"
)

// Alias tags. A name an alias stands for is used wherever the alias is, so
// the uses of a tag, or of one of its members, include those of the aliases
// that point at it, and the uses of an alias include those of its target.

// AliasHit is one alias of a tag and where it is used.
type AliasHit struct {
	Alias  string
	Scope  string // "" for a controller tag, else "Program:<name>"
	Target string // as the alias writes it: "HMI_PV1.Alarm.31"
	Refs   TagRefs
}

// splitTarget cuts "Tag.Member[2].Bit" into the tag and the rest of the path.
func splitTarget(target string) (base, path string) {
	target = strings.TrimSpace(target)
	if i := strings.IndexAny(target, ".["); i >= 0 {
		return target[:i], target[i:]
	}
	return target, ""
}

// samePath says two member paths overlap: one names the other or a part of it.
func samePath(a, b string) bool {
	a, b = strings.ToLower(strings.TrimPrefix(a, ".")), strings.ToLower(strings.TrimPrefix(b, "."))
	if a == "" || b == "" {
		return true
	}
	within := func(long, short string) bool {
		if !strings.HasPrefix(long, short) {
			return false
		}
		rest := long[len(short):]
		return rest == "" || rest[0] == '.' || rest[0] == '['
	}
	return within(a, b) || within(b, a)
}

// AliasUses lists the aliases of a tag (or of its member, when asked for
// one), also aliases of aliases, each with its uses.
func AliasUses(f *File, name, scope, member string) []AliasHit {
	var out []AliasHit
	if f == nil || f.Controller == nil {
		return out
	}
	type decl struct {
		t     *Tag
		scope string
	}
	var all []decl
	for _, t := range f.Controller.Tags {
		all = append(all, decl{t, ""})
	}
	for _, p := range f.Controller.Programs {
		for _, t := range p.Tags {
			all = append(all, decl{t, "Program:" + p.Name})
		}
	}
	seen := map[string]bool{strings.ToLower(scope + "." + name): true}
	var walk func(name, scope, member string)
	walk = func(name, scope, member string) {
		for _, d := range all {
			if d.t.AliasFor == "" {
				continue
			}
			// A controller tag is reached from every program, a program's own
			// tag from that program only.
			if scope != "" && !strings.EqualFold(d.scope, scope) {
				continue
			}
			base, path := splitTarget(d.t.AliasFor)
			if !strings.EqualFold(base, name) || !samePath(member, path) {
				continue
			}
			key := strings.ToLower(d.scope + "." + d.t.Name)
			if seen[key] {
				continue
			}
			seen[key] = true
			out = append(out, AliasHit{Alias: d.t.Name, Scope: d.scope, Target: d.t.AliasFor, Refs: TagReferences(f, d.t.Name, d.scope)})
			walk(d.t.Name, d.scope, "")
		}
	}
	walk(name, scope, member)
	return out
}

// AliasTarget is what the tag name is an alias of: its tag, that tag's
// scope and the path inside it. ok is false for a tag that is no alias.
func AliasTarget(f *File, name, scope string) (base, tscope, path string, ok bool) {
	if f == nil || f.Controller == nil {
		return
	}
	find := func(tags []*Tag) *Tag {
		for _, t := range tags {
			if strings.EqualFold(t.Name, name) && t.AliasFor != "" {
				return t
			}
		}
		return nil
	}
	var t *Tag
	if scope == "" {
		t = find(f.Controller.Tags)
	} else {
		for _, p := range f.Controller.Programs {
			if strings.EqualFold("Program:"+p.Name, scope) {
				t = find(p.Tags)
			}
		}
	}
	if t == nil {
		return
	}
	base, path = splitTarget(t.AliasFor)
	// The target is the program's own tag when it declares one of that name.
	tscope = ""
	for _, p := range f.Controller.Programs {
		if strings.EqualFold("Program:"+p.Name, scope) {
			for _, x := range p.Tags {
				if strings.EqualFold(x.Name, base) {
					tscope = scope
				}
			}
		}
	}
	return base, tscope, path, true
}
