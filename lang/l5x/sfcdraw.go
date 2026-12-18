package l5x

import (
	"encoding/xml"
	"fmt"
	"strings"

	"github.com/joyautomation/nautilus/lang/sfc"
)

// A Logix SFC routine drawn read-only as the SFC render model, so the
// extension's SFC view shows it. This is a view of the export, not an
// import: the routine is never converted to nautilus source (SFC-045).
//
// Logix stores an SFC as a graph: steps, transitions, branches with their
// legs, and directed links between them. The SFC model has no branch
// nodes, a transition says which steps it leaves and enters, so a branch
// and its legs are folded into the transitions around them.

type sfcContent struct {
	Steps       []sfcStepXML   `xml:"Step"`
	Transitions []sfcTransXML  `xml:"Transition"`
	Branches    []sfcBranchXML `xml:"Branch"`
	Links       []sfcLinkXML   `xml:"DirectedLink"`
	TextBoxes   []struct {
		ID   string `xml:"ID,attr"`
		Text struct {
			Plain     string `xml:",chardata"`
			Localized []struct {
				Lang string `xml:"Lang,attr"`
				Text string `xml:",chardata"`
			} `xml:"LocalizedText"`
		} `xml:"Text"`
	} `xml:"TextBox"`
	Attachments []sfcLinkXML `xml:"Attachment"`
}

type sfcStepXML struct {
	ID      string `xml:"ID,attr"`
	Operand string `xml:"Operand,attr"`
	Initial string `xml:"InitialStep,attr"`
	Actions []struct {
		ID        string       `xml:"ID,attr"`
		Operand   string       `xml:"Operand,attr"`
		Qualifier string       `xml:"Qualifier,attr"`
		Lines     []sfcLineXML `xml:"Body>STContent>Line"`
	} `xml:"Action"`
}

type sfcTransXML struct {
	ID      string       `xml:"ID,attr"`
	Operand string       `xml:"Operand,attr"`
	Lines   []sfcLineXML `xml:"Condition>STContent>Line"`
}

type sfcBranchXML struct {
	ID   string `xml:"ID,attr"`
	Flow string `xml:"BranchFlow,attr"` // Diverge | Converge
	Legs []struct {
		ID string `xml:"ID,attr"`
	} `xml:"Leg"`
}

type sfcLinkXML struct {
	From string `xml:"FromID,attr"`
	To   string `xml:"ToID,attr"`
}

type sfcLineXML struct {
	Text string `xml:",chardata"`
}

func sfcText(ls []sfcLineXML, sep string) string {
	var out []string
	for _, l := range ls {
		if t := strings.TrimSpace(l.Text); t != "" {
			out = append(out, t)
		}
	}
	return strings.Join(out, sep)
}

// sfcQualifiers maps the qualifier names an export writes to IEC's. One
// the export names that is not here is shown as written.
var sfcQualifiers = map[string]string{
	"NonStored": "N", "Stored": "S", "Reset": "R", "Pulse": "P",
	"PulseRisingEdge": "P1", "PulseFallingEdge": "P0",
}

func drawSFC(o owned) (*sfc.Model, error) {
	var c sfcContent
	if err := xml.Unmarshal(o.r.Raw, &c); err != nil {
		return nil, fmt.Errorf("l5x: %s/%s: %w", o.owner, o.r.Name, err)
	}
	m := &sfc.Model{Name: o.r.Name, Scope: o.scope, Steps: []sfc.GStep{}, Trans: []sfc.GTransition{}}

	stepName := map[string]string{}
	for _, s := range c.Steps {
		stepName[s.ID] = s.Operand
	}
	preds, succs := map[string][]string{}, map[string][]string{}
	for _, l := range c.Links {
		succs[l.From] = append(succs[l.From], l.To)
		preds[l.To] = append(preds[l.To], l.From)
	}
	// A leg belongs to a branch; what a leg connects to is what its
	// branch does: a diverging branch's legs leave from where the branch
	// is entered, a converging branch's legs lead to where it exits.
	legOf := map[string]*sfcBranchXML{}
	branch := map[string]*sfcBranchXML{}
	for i := range c.Branches {
		b := &c.Branches[i]
		branch[b.ID] = b
		for _, l := range b.Legs {
			legOf[l.ID] = b
		}
	}

	// back is the steps a link source stands for, looking upstream.
	var back func(id string, depth int) []string
	back = func(id string, depth int) []string {
		if depth > 64 {
			return nil
		}
		if _, ok := stepName[id]; ok {
			return []string{stepName[id]}
		}
		var out []string
		if b, ok := legOf[id]; ok && strings.EqualFold(b.Flow, "Diverge") {
			for _, p := range preds[b.ID] {
				out = append(out, back(p, depth+1)...)
			}
		} else if b, ok := branch[id]; ok && strings.EqualFold(b.Flow, "Converge") {
			for _, l := range b.Legs {
				for _, p := range preds[l.ID] {
					out = append(out, back(p, depth+1)...)
				}
			}
		}
		return out
	}
	// forward is the steps a link target stands for, looking downstream.
	var forward func(id string, depth int) []string
	forward = func(id string, depth int) []string {
		if depth > 64 {
			return nil
		}
		if _, ok := stepName[id]; ok {
			return []string{stepName[id]}
		}
		var out []string
		if b, ok := legOf[id]; ok && strings.EqualFold(b.Flow, "Converge") {
			for _, n := range succs[b.ID] {
				out = append(out, forward(n, depth+1)...)
			}
		} else if b, ok := branch[id]; ok && strings.EqualFold(b.Flow, "Diverge") {
			for _, l := range b.Legs {
				for _, n := range succs[l.ID] {
					out = append(out, forward(n, depth+1)...)
				}
			}
		}
		return out
	}

	for _, s := range c.Steps {
		gs := sfc.GStep{ID: "st:" + s.Operand, Name: s.Operand, Initial: strings.EqualFold(s.Initial, "true"), Line: o.r.Line, EndLine: o.r.Line}
		for _, a := range s.Actions {
			q := a.Qualifier
			if iec, ok := sfcQualifiers[q]; ok {
				q = iec
			}
			gs.Actions = append(gs.Actions, sfc.GAssoc{Qualifier: q, Target: a.Operand, Line: o.r.Line})
			m.Actions = append(m.Actions, sfc.GAction{ID: "ac:" + a.Operand, Name: a.Operand, Body: sfcText(a.Lines, "\n"), Line: o.r.Line, EndLine: o.r.Line})
		}
		m.Steps = append(m.Steps, gs)
	}

	fromCount := map[string]int{} // transitions leaving each step
	type tr struct{ from, to []string }
	var trs []tr
	for _, t := range c.Transitions {
		var x tr
		for _, p := range preds[t.ID] {
			x.from = append(x.from, back(p, 0)...)
		}
		for _, n := range succs[t.ID] {
			x.to = append(x.to, forward(n, 0)...)
		}
		trs = append(trs, x)
		for _, f := range x.from {
			fromCount[f]++
		}
	}
	for i, t := range c.Transitions {
		x := trs[i]
		kind := "normal"
		switch {
		case len(x.from) > 1:
			kind = "simConverge"
		case len(x.to) > 1:
			kind = "simDiverge"
		case len(x.from) == 1 && fromCount[x.from[0]] > 1:
			kind = "alt"
		}
		m.Trans = append(m.Trans, sfc.GTransition{
			ID: "tr:" + t.Operand, Name: t.Operand, From: nonNil(x.from), To: nonNil(x.to),
			Cond: sfcText(t.Lines, " "), Kind: kind, Line: o.r.Line, EndLine: o.r.Line,
		})
	}

	// A text box is a note; one attached to a step or a transition is
	// shown at that step (a transition's: the step it leaves).
	stepOf := map[string]string{}
	for _, s := range c.Steps {
		stepOf[s.ID] = "st:" + s.Operand
	}
	for i, t := range c.Transitions {
		if len(trs[i].from) > 0 {
			stepOf[t.ID] = "st:" + trs[i].from[0]
		}
	}
	at := map[string]string{}
	for _, a := range c.Attachments {
		at[a.From] = stepOf[a.To]
	}
	for _, b := range c.TextBoxes {
		text := b.Text.Plain
		// A documentation in several languages: the project's current one,
		// else the first that says something.
		for _, l := range b.Text.Localized {
			if strings.TrimSpace(l.Text) != "" && (strings.TrimSpace(text) == "" || strings.EqualFold(l.Lang, o.lang)) {
				text = l.Text
			}
		}
		if text = noteText(text); text != "" {
			m.Comments = append(m.Comments, sfc.Comment{Line: o.r.Line, EndLine: o.r.Line, Text: text, At: at[b.ID]})
		}
	}
	return m, nil
}

// noteText drops the blank lines a text box is padded with.
func noteText(s string) string {
	var out []string
	for _, l := range strings.Split(s, "\n") {
		if l = strings.TrimSpace(l); l != "" {
			out = append(out, l)
		}
	}
	return strings.Join(out, "\n")
}

// stepNotes adds the description of each step's operand (the step tag's
// comment) as a note on the step.
func stepNotes(f *File, program string, m *sfc.Model) {
	tags := f.Controller.Tags
	for _, p := range f.Controller.Programs {
		if p.Name == program {
			tags = append(append([]*Tag{}, p.Tags...), tags...)
		}
	}
	for _, s := range m.Steps {
		base, operand := s.Name, ""
		if i := strings.IndexAny(s.Name, "[."); i >= 0 {
			base, operand = s.Name[:i], s.Name[i:]
		}
		for _, t := range tags {
			if !strings.EqualFold(t.Name, base) {
				continue
			}
			for op, c := range t.Comments {
				if text := noteText(c); text != "" && strings.EqualFold(op, operand) {
					m.Comments = append(m.Comments, sfc.Comment{Line: s.Line, EndLine: s.EndLine, Text: text, At: s.ID})
				}
			}
			break
		}
	}
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}
