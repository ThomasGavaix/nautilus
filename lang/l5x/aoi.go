package l5x

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// What an Add-On Instruction is and how it is used: its parameters, and for
// every call the tag bound to each parameter. In the logic of an AOI a
// name is a parameter or a local tag, never a controller tag; the
// controller tag only appears in the calls, which is where this finds it.

// AOICall is one call of an Add-On Instruction.
type AOICall struct {
	Ref      string   // the routine that calls it, as OutlineRoutine.Ref
	Routine  string   // Program/Routine, for display
	Where    string   // "rung 0", "line 4", "action A[1]"
	Instance string   // the instance tag, the first argument
	Args     []string // the others, as written
	// Bound is what a call from a function block diagram has instead of
	// Args: each pin of the instruction with what is wired to it, by the
	// pin's name as the diagram writes it.
	Bound map[string]string
}

var remoteBack = regexp.MustCompile(regexp.QuoteMeta(remoteMark) + `([A-Za-z0-9_]+)` + regexp.QuoteMeta(remoteSep) + `([A-Za-z0-9_]+)`)

func decodeRemote(s string) string { return remoteBack.ReplaceAllString(s, `\$1.$2`) }

var blockComment = regexp.MustCompile(`(?s)\(\*.*?\*\)|/\*.*?\*/`)

// blankComments keeps the position of every character of ST text and
// blanks its comments out.
func blankComments(text string) string {
	b := []byte(text)
	blank := func(from, to int) {
		for i := from; i < to; i++ {
			if b[i] != '\n' {
				b[i] = ' '
			}
		}
	}
	for _, m := range blockComment.FindAllStringIndex(text, -1) {
		blank(m[0], m[1])
	}
	off := 0
	for _, line := range strings.SplitAfter(string(b), "\n") {
		if i := strings.Index(line, "//"); i >= 0 {
			blank(off+i, off+len(strings.TrimRight(line, "\n")))
		}
		off += len(line)
	}
	return string(b)
}

// aoiCalls finds every call of the Add-On Instruction in ladder, structured
// text and SFC actions. A call from a function block diagram is not seen.
func aoiCalls(f *File, name string) []AOICall {
	var out []AOICall
	add := func(o owned, where string, args []string) {
		if len(args) == 0 {
			return
		}
		c := AOICall{Ref: o.scope + "/" + o.r.Name, Routine: o.owner + "/" + o.r.Name, Where: where, Instance: decodeRemote(strings.TrimSpace(args[0]))}
		for _, a := range args[1:] {
			c.Args = append(c.Args, decodeRemote(strings.TrimSpace(a)))
		}
		out = append(out, c)
	}
	stCalls := func(o owned, text, wherePrefix string) {
		text = encodeRemote(blankComments(text))
		for from := 0; ; {
			loc := stCall.FindStringSubmatchIndex(text[from:])
			if loc == nil {
				return
			}
			open := from + loc[1]
			if !strings.EqualFold(text[from+loc[2]:from+loc[3]], name) {
				from = open
				continue
			}
			p := &rungParser{src: text, pos: open}
			args, err := p.args()
			if err != nil {
				from = open
				continue
			}
			add(o, wherePrefix+"line "+strconv.Itoa(1+strings.Count(text[:from+loc[2]], "\n")), args)
			from = p.pos
		}
	}
	for _, o := range allRoutines(f, true) {
		switch o.r.Type {
		case "FBD":
			out = append(out, fbdCalls(o, name)...)
		case "RLL":
			for _, ru := range o.r.Rungs {
				terms, err := ParseRung(encodeRemote(ru.Text))
				if err != nil {
					continue
				}
				var walk func([]Term)
				walk = func(ts []Term) {
					for _, t := range ts {
						for _, leg := range t.Legs {
							walk(leg)
						}
						if t.Instr != nil && strings.EqualFold(t.Instr.Mnemonic, name) {
							add(o, "rung "+strconv.Itoa(ru.Number), t.Instr.Args)
						}
					}
				}
				walk(terms)
			}
		case "ST":
			stCalls(o, o.r.Text, "")
		case "SFC":
			if m, err := drawSFC(o); err == nil {
				for _, a := range m.Actions {
					stCalls(o, a.Body, "action "+a.Name+" ")
				}
			}
		}
	}
	return out
}

// fbdCalls finds the calls of the Add-On Instruction in a function block
// diagram, with what is wired to each pin: a tag by an input or output
// reference, a connector by its name, another block by its output pin.
func fbdCalls(o owned, name string) []AOICall {
	body, err := ParseFBD(o.r)
	if err != nil {
		return nil
	}
	var out []AOICall
	for _, sh := range body.Sheets {
		el := map[string]FBDElement{}
		for _, e := range sh.Elements {
			el[e.ID] = e
		}
		// what stands for the other end of a wire
		other := func(id, pin string) string {
			e := el[id]
			switch e.Kind {
			case "IRef", "ORef":
				return decodeRemote(e.Operand)
			case "ICon", "OCon":
				return "connector " + e.Name
			case "AddOnInstruction":
				return decodeRemote(e.Operand) + "." + pin
			case "JSR":
				return "JSR " + e.Routine
			}
			if e.Type != "" {
				return e.Type + " " + pin
			}
			return e.Kind + " " + id
		}
		for _, e := range sh.Elements {
			if e.Kind != "AddOnInstruction" || !strings.EqualFold(e.Name, name) {
				continue
			}
			c := AOICall{Ref: o.scope + "/" + o.r.Name, Routine: o.owner + "/" + o.r.Name, Where: "sheet " + strconv.Itoa(sh.Number),
				Instance: decodeRemote(e.Operand), Bound: map[string]string{}}
			for _, w := range sh.Wires {
				switch {
				case w.ToID == e.ID && w.ToParam != "":
					c.Bound[strings.ToLower(w.ToParam)] = other(w.FromID, w.FromParam)
				case w.FromID == e.ID && w.FromParam != "":
					c.Bound[strings.ToLower(w.FromParam)] = other(w.ToID, w.ToParam)
				}
			}
			for _, pin := range e.VisiblePins {
				if _, ok := c.Bound[strings.ToLower(pin)]; !ok {
					c.Bound[strings.ToLower(pin)] = ""
				}
			}
			out = append(out, c)
		}
	}
	return out
}

// callParameters are the parameters a call lists after the instance: the
// required ones, in the order of the definition.
func callParameters(a *AddOnInstruction) []Parameter {
	var out []Parameter
	for _, p := range a.Parameters {
		if p.Required {
			out = append(out, p)
		}
	}
	return out
}

// AOIText describes one Add-On Instruction: its parameters, local tags and
// routines, the tags that are instances of it, and every call with what is
// bound to each parameter.
func AOIText(f *File, name string) (string, error) {
	a := findAOI(f, name)
	if a == nil {
		var names []string
		for _, x := range f.Controller.AOIs {
			names = append(names, x.Name)
		}
		return "", fmt.Errorf("l5x: no Add-On Instruction %q (have: %s)", name, strings.Join(names, ", "))
	}
	var b strings.Builder
	fmt.Fprintf(&b, "Add-On Instruction %s", a.Name)
	if a.Revision != "" {
		fmt.Fprintf(&b, " revision %s", a.Revision)
	}
	b.WriteString("\n")
	if d := strings.TrimSpace(a.Description); d != "" {
		fmt.Fprintf(&b, "%s\n", d)
	}
	required := callParameters(a)
	inCall := map[string]bool{}
	for _, p := range required {
		inCall[p.Name] = true
	}
	b.WriteString("\nParameters (* = listed in each call, after the instance, in this order)\n")
	for _, p := range a.Parameters {
		if p.Name == "EnableIn" || p.Name == "EnableOut" {
			continue
		}
		star := " "
		if inCall[p.Name] {
			star = "*"
		}
		kind := p.DataType
		if p.Dimension > 0 {
			kind += "[" + strconv.Itoa(p.Dimension) + "]"
		}
		fmt.Fprintf(&b, "  %s %s : %s %s", star, p.Name, p.Usage, kind)
		if d := strings.TrimSpace(p.Description); d != "" {
			fmt.Fprintf(&b, " — %s", strings.ReplaceAll(d, "\n", " "))
		}
		b.WriteString("\n")
	}
	if len(a.LocalTags) > 0 {
		b.WriteString("\nLocal tags\n")
		for _, t := range a.LocalTags {
			fmt.Fprintf(&b, "  %s : %s", t.Name, t.DataType)
			if d := strings.TrimSpace(t.Description); d != "" {
				fmt.Fprintf(&b, " — %s", strings.ReplaceAll(d, "\n", " "))
			}
			b.WriteString("\n")
		}
	}
	b.WriteString("\nRoutines\n")
	for _, r := range a.Routines {
		fmt.Fprintf(&b, "  AOI:%s/%s (%s)\n", a.Name, r.Name, r.Type)
	}
	for _, oa := range ProjectOutline(f).AOIs {
		if !strings.EqualFold(oa.Name, a.Name) || len(oa.Instances) == 0 {
			continue
		}
		b.WriteString("\nInstances (tags of this type)\n")
		for _, in := range oa.Instances {
			scope := in.Scope
			if scope == "" {
				scope = "controller"
			}
			fmt.Fprintf(&b, "  %s (%s)\n", in.Tag, scope)
		}
	}
	calls := aoiCalls(f, a.Name)
	fmt.Fprintf(&b, "\n%d calls", len(calls))
	if len(calls) == 0 {
		b.WriteString(" (searched in ladder, structured text, SFC actions and function block diagrams)")
	}
	b.WriteString("\n")
	for _, c := range calls {
		fmt.Fprintf(&b, "\n%s %s\n  instance %s\n", c.Ref, c.Where, c.Instance)
		if c.Bound != nil {
			unbound := []string{}
			for _, p := range a.Parameters {
				v, ok := c.Bound[strings.ToLower(p.Name)]
				switch {
				case !ok:
					continue
				case v == "":
					unbound = append(unbound, p.Name)
				default:
					fmt.Fprintf(&b, "  %s (%s) = %s\n", p.Name, p.Usage, v)
				}
			}
			if len(unbound) > 0 {
				fmt.Fprintf(&b, "  not wired: %s\n", strings.Join(unbound, ", "))
			}
			continue
		}
		for i, arg := range c.Args {
			if i < len(required) {
				p := required[i]
				fmt.Fprintf(&b, "  %s (%s) = %s\n", p.Name, p.Usage, arg)
			} else {
				fmt.Fprintf(&b, "  ? = %s\n", arg)
			}
		}
		if len(c.Args) < len(required) {
			fmt.Fprintf(&b, "  not bound here: %s\n", paramNames(required[len(c.Args):]))
		}
	}
	return b.String(), nil
}

func paramNames(ps []Parameter) string {
	var n []string
	for _, p := range ps {
		n = append(n, p.Name)
	}
	return strings.Join(n, ", ")
}

// UnknownTagHint explains why name has no use when it is no tag of the
// project: the name of an Add-On Instruction's parameter or local tag.
// "" when it is a tag, or nothing is known about it.
func UnknownTagHint(f *File, name string) string {
	if f == nil || f.Controller == nil || name == "" {
		return ""
	}
	has := func(tags []*Tag) bool {
		for _, t := range tags {
			if strings.EqualFold(t.Name, name) {
				return true
			}
		}
		return false
	}
	if has(f.Controller.Tags) {
		return ""
	}
	for _, p := range f.Controller.Programs {
		if has(p.Tags) {
			return ""
		}
	}
	var where []string
	for _, a := range f.Controller.AOIs {
		for _, p := range a.Parameters {
			if strings.EqualFold(p.Name, name) {
				where = append(where, fmt.Sprintf("a parameter of %s (%s %s): scope \"AOI:%s\"; the tag bound to it is in each call, see the aoi tool", a.Name, p.Usage, p.DataType, a.Name))
			}
		}
		if has(a.LocalTags) {
			where = append(where, fmt.Sprintf("a local tag of %s: scope \"AOI:%s\"", a.Name, a.Name))
		}
	}
	if len(where) == 0 {
		return fmt.Sprintf("%q is no tag of the project", name)
	}
	return fmt.Sprintf("%q is no tag of the project; it is %s", name, strings.Join(where, "; "))
}

// AOIScopeHint says, when name is no parameter or local tag of the Add-On
// Instruction, what it has.
func AOIScopeHint(f *File, aoi, name string) string {
	a := findAOI(f, aoi)
	if a == nil {
		return fmt.Sprintf("no Add-On Instruction %q", aoi)
	}
	var names []string
	for _, p := range a.Parameters {
		if strings.EqualFold(p.Name, name) {
			return ""
		}
		names = append(names, p.Name)
	}
	for _, t := range a.LocalTags {
		if strings.EqualFold(t.Name, name) {
			return ""
		}
		names = append(names, t.Name)
	}
	return fmt.Sprintf("%s has no parameter or local tag %q (it has: %s)", a.Name, name, strings.Join(names, ", "))
}
