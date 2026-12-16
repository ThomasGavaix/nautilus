package l5x

import (
	"strconv"
	"strings"
)

// codeUnit is the smallest piece of logic a search or a trace names: a
// rung, an ST line, an SFC step, transition or action, or an FBD element.
type codeUnit struct {
	program string // "" for an Add-On Instruction's routine
	ref     string
	routine string
	line    int
	kind    string
	where   string
	text    string
	comment string // a rung's comment
	// An FBD element's access to the operand it names (text).
	fbdAccess string
	fbdSheet  int
}

// walkUnits gives every unit of every program routine (and, with aois,
// every Add-On Instruction routine) to fn until it returns false.
func walkUnits(f *File, aois bool, fn func(codeUnit) bool) {
	for _, o := range allRoutines(f, aois) {
		u := codeUnit{ref: o.scope + "/" + o.r.Name, routine: o.owner + "/" + o.r.Name, line: o.r.Line}
		if strings.HasPrefix(o.scope, "Program:") {
			u.program = o.owner
		}
		emit := func(kind, where, text string) bool {
			u.kind, u.where, u.text = kind, where, text
			return fn(u)
		}
		switch o.r.Type {
		case "RLL":
			for _, ru := range o.r.Rungs {
				u.comment = ru.Comment
				if !emit("rung", "rung "+strconv.Itoa(ru.Number), ru.Text) {
					return
				}
			}
		case "ST":
			for i, l := range strings.Split(o.r.Text, "\n") {
				if !emit("line", "line "+strconv.Itoa(i+1), l) {
					return
				}
			}
		case "SFC":
			m, err := drawSFC(o)
			if err != nil {
				continue
			}
			for _, s := range m.Steps {
				if !emit("step", "step "+s.Name, s.Name) {
					return
				}
			}
			for _, t := range m.Trans {
				u.comment = t.Name
				if !emit("transition", "transition "+t.Name, t.Cond) {
					return
				}
			}
			u.comment = ""
			for _, a := range m.Actions {
				u.comment = a.Name
				if !emit("action", "action "+a.Name, a.Body) {
					return
				}
			}
		case "FBD":
			body, err := ParseFBD(o.r)
			if err != nil {
				continue
			}
			for _, sh := range body.Sheets {
				for _, el := range sh.Elements {
					if el.Operand == "" {
						continue
					}
					u.fbdSheet = sh.Number
					switch el.Kind {
					case "IRef":
						u.fbdAccess = "read"
					case "ORef":
						u.fbdAccess = "write"
					default:
						u.fbdAccess = "read/write"
					}
					if !emit("fbd", "sheet "+strconv.Itoa(sh.Number)+" "+el.Kind, el.Operand) {
						return
					}
				}
			}
		}
	}
}
